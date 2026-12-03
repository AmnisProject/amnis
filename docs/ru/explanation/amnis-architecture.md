# Архитектура Amnis

**Amnis** (от лат. *«поток»*) — единый статический Go-демон выборочной VPN-маршрутизации и DNS микро-прокси для встраиваемых Linux-роутеров: **Keenetic (Entware `/opt`, Kernel 4.9+)** через `cmd/amnis` и **OpenWrt `23.05` / `24.10` / `25.12+` (`fw4`/`nftables`, `procd`)** через `cmd/amnis-wrt` из одного монорепозитория (**88.1% общего Go-кода** и **100% единый Svelte 5 WebUI**).

Он заменяет хрупкие shell-скрипты и тяжёлые прокси-комбайны детерминированным движком на Go, который общается с KeeneticOS по **HTTP JSON RCI (`127.0.0.1:79`) + Netlink `ipset`/`iptables`**, а с OpenWrt — через **изолированную атомарную `table inet amnis` (`nft -f -`) + `procd` + `ubus`**, управляя единым 16-табличным PBR в ядре Linux (`vishvananda/netlink`).

---

## 1. Четыре архитектурных столпа

### 1.1 Строгий мандат AmneziaWG 3.1+ Mode A
Amnis поддерживает **исключительно AmneziaWG 3.1+ Mode A** и строго отклоняет legacy WireGuard и AWG `< 3.1` (`1.0`, `1.5`, `2.0`). Подробнее о причинах — в [анализе ТСПУ и AWG 3.1+ (EN)](/research/tspu-and-awg31-analysis).

Поддерживаются 3 пути поднятия туннеля (все поддерживают опциональный **Cascade Relay** без изменения исходного `.conf` и автоматический **HA Failover**):
- **Нативный RCI (KeeneticOS >= 5.2):** `NativeProvisioner` (`internal/platform/keenetic/keeneticvpn/`) создаёт интерфейс `Amnis_*` (`nwgX`) через HTTP RCI `/rci/interface` со всеми параметрами Mode A (`Jc`, `Jmin`, `Jmax`, `S1`–`S4`, `H1`–`H4`, `I1`–`I5`, `HeaderProtectionKey`, `ContentPaddingAddition`, `RandomTrailers`, `DisableCookies`), используя ядерную реализацию и аппаратный offload MediaTek PPE/WED.
- **Системный туннель (KeeneticOS 5.2+):** `SystemProvisioner` подключается к уже настроенному на роутере интерфейсу `WireguardX` (`nwgX`), применяя PBR/mangle и liveness-пробы без пересоздания туннеля; поддерживает RCI Relay с откатом `orig_endpoint`.
- **Userspace UAPI (KeeneticOS 4.x – 5.1 и OpenWrt `23.05+`):** `UserspaceProvisioner` (`internal/core/vpn/`) проверяет `/dev/net/tun` и маркер `header_protection_key` в `amneziawg-go` (`/opt/bin/amneziawg-go` на Keenetic, `/usr/bin/amneziawg-go` на OpenWrt), запускает `awg0` с watchdog свежести handshake (`supervisor.SelfHealer`) и настраивает через UNIX UAPI (`/var/run/amneziawg/awg0.sock`).

### 1.2 Встроенный DNS микро-прокси (`127.0.0.1:9753`, UDP + TCP) и встроенный DoH RFC 8484
- **Платформенный перехват DNS:**
  - **Keenetic:** NDM-хук `/opt/etc/ndm/netfilter.d/100-amnis-dns` перенаправляет UDP/TCP `:53` с защищённого моста (`br0` или `br2`) на `127.0.0.1:9753` с защитой от петель `! -s 127.0.0.0/8`.
  - **OpenWrt:** `route_localnet=1` + цепочка `dns_dstnat` (`dnat ip to 127.0.0.1:9753`) внутри изолированной `table inet amnis` (плюс `output` для Site-to-Site Split-DNS). При остановке `nft delete table inet amnis` за `<10 мс` возвращает клиентов на штатный `dnsmasq` без DNS-blackhole.
- **Синхронная запись в ядерные сеты:** при совпадении домена в Radix-дереве ULM (с `routeID != 0`) IPv4 `A`-записи синхронно добавляются в `amnis_unlock[_N]` (`ipset hash:net` на Keenetic / `nft` interval set на OpenWrt, таймаут 200 мс) **до** отправки DNS-ответа клиенту — утечки первых пакетов исключены.
- **Подавление IPv6-утечек:** при `network.disable_ipv6: true` запросы `AAAA` мгновенно получают пустой `NOERROR` (`NODATA`).
- **Встроенный Go DoH, Split-DNS зоны и цепочка апстримов:** внешние запросы шифруются через встроенный **Go DoH (RFC 8484)** (включается автоматически при `force_doh` на OpenWrt и опционально на Keenetic), локальный `dns.local_upstream` (AdGuard Home) или `127.0.0.1:53` (NDM DoH / `dnsmasq`), а корпоративные зоны (`amnis dns zone`) идут на указанный DNS-сервер. Открытый UDP-fallback (`1.1.1.1:53`) **выключен по умолчанию**.

### 1.3 Менеджер списков ULM 2.0 (L7 Radix-Tree + L3 CIDR)
- **L7 Radix-дерево:** поиск по перевёрнутым доменным меткам без лишних аллокаций; строгий приоритет `amnis-ru-bypass` (`route_id = 0`) над списками разблокировки.
- **13 встроенных + свои/внешние списки:** поддержка форматов `v2fly`, `dnsmasq`, Clash и ссылок GitHub (`blob → raw`), SSRF-защита (AST Guard), автоматическая загрузка L3 IPv4 CIDR в `ipset`/`nft` при старте и обновлении.
- **Теневой кэш и атомарная подмена:** списки кэшируются в `<CacheDir>` (`/opt/var/amnis/cache/` на Keenetic, `/var/cache/amnis/` на OpenWrt) и подменяются через `atomic.Pointer[Engine]`.

### 1.4 Два Data Plane (`iptables/ipset` и `fw4/nftables`), политики устройств и единый WebUI
- **Канонические параметры ядра:** 8-битная маска `CONNMARK 0x64..0x73/0xff` (`route_id 1..16`, сохраняет старшие 24 бита для OpenWrt `mwan3`/`SQM`), таблицы маршрутизации `100..115`, приоритеты `ip rule 90..105`, сеты `amnis_unlock[_2..16]`.
- **Site-to-Site и обход LAN (RFC1918 Bypass):** маршруты Site-to-Site (`amnis route add`) проверяются **до** общего обхода `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `224.0.0.0/4`, поэтому домашние NAS/принтеры и корпоративные подсети за туннелем работают одновременно.
- **Совместимость с Offload:** на Keenetic прямой WAN остаётся на MediaTek PPE/HWNAT; на OpenWrt include-хук `/usr/share/nftables.d/chain-pre/forward/100-amnis-vpn.nft` пропускает VPN-потоки до `flow offload @ft`, сохраняя `flow_offloading=1` для прямого WAN.
- **Политики по MAC и FastNAT-safe учёт:** клиенты LAN обнаруживаются через RCI `show ip hotspot` (Keenetic) либо `ubus call luci-rpc getHostHints` с фоллбэком на `/tmp/dhcp.leases` + `/proc/net/arp` (OpenWrt). Режимы `Split` / `Full VPN` / `Direct Only` применяются через `xt_mac` (Keenetic) или нативные сеты `ether saddr` в `nftables` (OpenWrt). Учёт VPN-трафика снимается каждые 5 с из `/proc/net/nf_conntrack`.
- **Блок QUIC в VPN:** при `network.block_quic: true` отклоняет `UDP/443` (`icmp-port-unreachable`) строго для помеченного VPN-трафика — чинит видео в SmartTube / AndroidTV без влияния на прямой WAN.
- **Единый встроенный WebUI (`:9780`):** адаптивный под платформу Svelte 5 SPA (`75.8 КБ` gzip, `bcrypt`, CSRF, живой SSE DNS-инспектор, 1-click OTA). **Выключен по умолчанию.**
- **Compile-time AST-изоляция (`TestPlatformIsolation`):** автотест в `internal/meta/` гарантирует на уровне AST, что бинарник OpenWrt (`cmd/amnis-wrt`) никогда не тянет пакеты Keenetic/RCI, а бинарник Keenetic (`cmd/amnis`) не тянет OpenWrt.

---

## 2. Топология прохождения трафика

```mermaid
flowchart TB
    subgraph SCOPE["Защищённый сегмент (Keenetic br0/br2 · OpenWrt br-lan)"]
        CLIENT["Устройство LAN (MAC: Split | Full VPN | Direct)"]
    end

    subgraph DAEMON["Единое ядро Amnis (cmd/amnis · cmd/amnis-wrt)"]
        BRIDGE["AmnisDNSBridge (:9753)\nВстроенный DoH + Split-DNS + AAAA + ULM 2.0 Radix"]
        ULM["ULM 2.0\nL7 домены + L3 CIDR"]
        SUP["Supervisor, HA Failover и Watchdog\nСверка правил / awg0 / nf_conntrack"]
    end

    subgraph KERNEL["Платформенный Data Plane и общий PBR (16 таблиц)"]
        KEEN["Keenetic: NDM-хук + Netlink ipset (hash:net)\n+ iptables AMNIS_MANGLE / AMNIS_DEVICES / AMNIS_QUIC"]
        OWRT["OpenWrt: Изолированная table inet amnis (атомарный nft -f -)\n+ dns_dstnat + хук fw4 flow_offloading + ether saddr"]
        PBR["ip rule pref 90..105\nfwmark 0x64..0x73/0xff -> table 100..115"]
    end

    subgraph EGRESS["Выходные каналы"]
        LAN["Домашняя сеть (RFC1918 Bypass)"]
        AWG["AmneziaWG 3.1+ Mode A\n(nwgX Keenetic 5.2+ / awg0 Userspace + Relay / S2S)"]
        WAN["Прямой WAN провайдера\n(Keenetic PPE/HWNAT · OpenWrt fw4 flow_offloading)"]
    end

    CLIENT -->|"DNS :53"| BRIDGE
    BRIDGE -->|"Синхр. A-запись (<=200мс)"| KEEN
    BRIDGE -->|"Синхр. A-запись (<=200мс)"| OWRT
    ULM -->|"L3 CIDR при старте"| KEEN
    ULM -->|"L3 CIDR при старте"| OWRT
    SUP -.->|"Сверка правил"| KEEN
    SUP -.->|"Сверка правил"| OWRT
    CLIENT -->|"Пакеты"| KEEN
    CLIENT -->|"Пакеты"| OWRT
    KEEN -->|"RFC1918"| LAN
    OWRT -->|"RFC1918"| LAN
    KEEN -->|"fwmark 0x64..0x73"| PBR
    OWRT -->|"fwmark 0x64..0x73"| PBR
    PBR --> AWG
    KEEN -->|"Без метки"| WAN
    OWRT -->|"Без метки"| WAN
```

---

## Смотрите также
- [Установка и настройка Amnis на OpenWrt (`fw4` / `nftables`)](../how-to/openwrt-setup.md)
- [Установка и настройка Amnis на Keenetic (Entware)](../how-to/installation-and-setup.md)
- [Справочник команд CLI и amnis.json](../reference/cli-and-config-spec.md)
- [ADR-0001: Цель OpenWrt в монорепозитории (EN)](/adr/0001-openwrt-monorepo-target)
- [Детальная оркестрация PBR (EN)](/explanation/ironclad-pbr-orchestration)

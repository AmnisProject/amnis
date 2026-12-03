# Архитектура Amnis

**Amnis** (от лат. *«поток»*) — единый статический Go-демон выборочной VPN-маршрутизации и DNS микро-прокси для роутеров Keenetic с Entware (`/opt`) на Linux Kernel 4.9+.

Он заменяет хрупкие shell-скрипты и тяжёлые прокси-комбайны детерминированным движком на Go, который напрямую общается с KeeneticOS по **HTTP JSON RCI** (`127.0.0.1:79`) и с ядром Linux через **Netlink (`vishvananda/netlink`) + `iptables`/`ipset`**.

---

## 1. Четыре архитектурных столпа

### 1.1 Строгий мандат AmneziaWG 3.1+ Mode A
Amnis поддерживает **исключительно AmneziaWG 3.1+ Mode A** и строго отклоняет legacy WireGuard и AWG `< 3.1` (`1.0`, `1.5`, `2.0`). Подробнее о причинах — в [анализе ТСПУ и AWG 3.1+ (EN)](/research/tspu-and-awg31-analysis).

Поддерживаются 3 пути поднятия туннеля (все поддерживают опциональный **Cascade Relay** без изменения исходного `.conf`):
- **Нативный RCI (KeeneticOS >= 5.2):** `NativeProvisioner` создаёт интерфейс `Amnis_*` (`nwgX`) через HTTP RCI `/rci/interface` со всеми параметрами Mode A (`Jc`, `Jmin`, `Jmax`, `S1`–`S4`, `H1`–`H4`, `I1`–`I5`, `HeaderProtectionKey`, `ContentPaddingAddition`, `RandomTrailers`, `DisableCookies`), используя ядерную реализацию и аппаратный offload MediaTek PPE/WED.
- **Системный туннель (KeeneticOS 5.2+):** `SystemProvisioner` подключается к уже настроенному на роутере интерфейсу `WireguardX` (`nwgX`), применяя PBR/mangle и liveness-пробы без пересоздания туннеля; поддерживает RCI Relay с откатом `orig_endpoint`.
- **Userspace UAPI (KeeneticOS 4.x – 5.1):** `UserspaceProvisioner` проверяет `/dev/net/tun` и маркер `header_protection_key` в `/opt/bin/amneziawg-go`, запускает `awg0` с watchdog свежести handshake (`supervisor.SelfHealer`) и настраивает через UNIX UAPI (`/var/run/amneziawg/awg0.sock`).

### 1.2 Встроенный DNS микро-прокси (`127.0.0.1:9753`, UDP + TCP)
- **NDM-хук:** `/opt/etc/ndm/netfilter.d/100-amnis-dns` перенаправляет UDP/TCP `:53` с защищённого моста (`br0` или `br2`) на `127.0.0.1:9753` с защитой от петель `! -s 127.0.0.0/8`.
- **Синхронная запись в IPSet:** при совпадении домена в Radix-дереве ULM (с `routeID != 0`) IPv4 `A`-записи синхронно добавляются в `ipset amnis_unlock[_N]` (`hash:net`, таймаут 200 мс) **до** отправки DNS-ответа клиенту — утечки первых пакетов исключены.
- **Подавление IPv6-утечек:** при `network.disable_ipv6: true` запросы `AAAA` мгновенно получают пустой `NOERROR` (`NODATA`).
- **Цепочка апстримов:** пересылка на `dns.local_upstream` (например, AdGuard Home) или встроенный NDM DoH (`127.0.0.1:53`) с отказоустойчивым переключением; открытый UDP-fallback (`1.1.1.1:53`) **выключен по умолчанию**.

### 1.3 Менеджер списков ULM 2.0 (L7 Radix-Tree + L3 CIDR)
- **L7 Radix-дерево:** поиск по перевёрнутым доменным меткам без лишних аллокаций; строгий приоритет `amnis-ru-bypass` (`route_id = 0`) над списками разблокировки.
- **13 встроенных + свои/внешние списки:** поддержка форматов `v2fly`, `dnsmasq`, Clash и ссылок GitHub (`blob → raw`), SSRF-защита (AST Guard), автоматическая загрузка L3 IPv4 CIDR в `ipset` при старте и обновлении.
- **Теневой кэш и атомарная подмена:** списки кэшируются в `/opt/var/amnis/cache/` и подменяются через `atomic.Pointer[Engine]`.

### 1.4 Data Plane, политики устройств и опциональный WebUI
- **Канонические параметры ядра:** `CONNMARK 0x64..0x73/0xff` (`route_id 1..16`), таблицы маршрутизации `100..115`, приоритеты `ip rule 90..105`, IPSets `amnis_unlock[_2..16]` (`hash:net`, `maxelem 131072`).
- **Обход локальной сети (RFC1918 Bypass):** `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16` и `224.0.0.0/4` сразу выходят по `RETURN` — домашние NAS/принтеры доступны даже из Split Wi-Fi (`br2`).
- **Политики по MAC и FastNAT-safe учёт:** клиенты LAN обнаруживаются через RCI `show ip hotspot`; правила `AMNIS_DEVICES` (`Split`, `Full VPN`, `Direct Only`) применяются по `xt_mac` (с авто-фоллбэком на IPSet). VPN-трафик по устройствам снимается каждые 5 с из `/proc/net/nf_conntrack` (`mark=100..115`) — работает с аппаратным FastNAT/PPE при нагрузке CPU ~`0.15–0.2%`.
- **Блок QUIC в VPN (`AMNIS_QUIC`):** при `network.block_quic: true` отклоняет `UDP/443` (`icmp-port-unreachable`) строго для помеченного VPN-трафика — чинит видео в SmartTube / AndroidTV без влияния на прямой WAN.
- **Встроенный WebUI (`br0:9780`):** Svelte 5 SPA (`72 КБ` gzip, `bcrypt`, CSRF, живой SSE DNS-инспектор, 1-click OTA). **Выключен по умолчанию.**

---

## 2. Топология прохождения трафика

```mermaid
flowchart TB
    subgraph SCOPE["Защищённый сегмент (br0 Основная сеть или br2 Split Wi-Fi)"]
        CLIENT["Устройство LAN"]
    end

    subgraph DAEMON["Демон Amnis (/opt/sbin/amnis)"]
        DNAT["NDM-хук 100-amnis-dns\nUDP+TCP :53 -> 127.0.0.1:9753"]
        BRIDGE["AmnisDNSBridge (:9753)\nФильтр AAAA + ULM 2.0 Radix"]
        ULM["ULM 2.0\nL7 домены + L3 CIDR"]
        UPSTREAM["NDM DoH (127.0.0.1:53)\nили локальный AGH"]
        SUP["Supervisor + Watchdog\nСверка PBR / awg0 / nf_conntrack"]
    end

    subgraph KERNEL["Linux Kernel 4.9+ Netfilter и Netlink"]
        IPSET[("ipset: amnis_unlock[_N]\n(hash:net, maxelem 131072)")]
        MANGLE["AMNIS_MANGLE + AMNIS_DEVICES + AMNIS_QUIC\n1. RFC1918 & Multicast -> RETURN\n2. CONNMARK --restore-mark (0xff)\n3. Политики устройств / IPSet -> MARK 0x64..0x73"]
        PBR["ip rule pref 90..105\nfwmark 0x64..0x73/0xff -> table 100..115"]
    end

    subgraph EGRESS["Выходные каналы"]
        LAN["Домашняя сеть (br0)"]
        AWG["AmneziaWG 3.1+ Mode A\n(nwgX Kernel / awg0 Userspace)"]
        WAN["Прямой WAN провайдера\n(MediaTek PPE / HWNAT)"]
    end

    CLIENT -->|"DNS :53"| DNAT --> BRIDGE --> UPSTREAM
    BRIDGE -->|"Синхр. A-запись (<=200мс)"| IPSET
    ULM -->|"L3 CIDR при старте"| IPSET
    SUP -.->|"Сверка правил"| MANGLE
    CLIENT -->|"Пакеты"| MANGLE
    IPSET -.-> MANGLE
    MANGLE -->|"RFC1918"| LAN
    MANGLE -->|"fwmark 0x64..0x73"| PBR --> AWG
    MANGLE -->|"Без метки"| WAN
```

---

## Смотрите также
- [Установка Entware на Keenetic](../how-to/entware-setup.md)
- [Установка и настройка Amnis](../how-to/installation-and-setup.md)
- [Справочник команд CLI и amnis.json](../reference/cli-and-config-spec.md)
- [Детальная оркестрация PBR (EN)](/explanation/ironclad-pbr-orchestration)

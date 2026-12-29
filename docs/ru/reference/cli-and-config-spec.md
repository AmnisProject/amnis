---
description: "Мультиплатформенный справочник всех подкоманд CLI amnis, схемы конфигурации amnis.json и системных файлов для Keenetic (Entware) и OpenWrt (fw4)."
---

# Справочник CLI и конфигурации (`amnis.json`)

## 1. Интерфейс командной строки (`amnis`)

**Keenetic (`cmd/amnis`)** и **OpenWrt (`cmd/amnis-wrt`)** используют единый движок CLI (`internal/cli/`):

```text
amnis [глобальные флаги] <команда> [параметры]
```

### Глобальные флаги

| Флаг | Сокр. | Назначение |
| :--- | :--- | :--- |
| `--sysctx-debug <file>` | `-sd` | Сохранить собранный системный контекст Keenetic в JSON *(только Keenetic)*. |
| `--log-file <file>` | `-l` | Запись системных logfmt-логов (лимит `2 МБ` + `.1`) и DNS-запросов в `<LogDir>/amnis-queries.log`. |
| `--debug` | `-d` | Включить уровень логирования `DEBUG`. |
| `--version` | `-v` | Вывести версию бинарника, коммит, дату сборки и `GOOS/GOARCH`. |

### Подкоманды

| Команда | Назначение |
| :--- | :--- |
| `amnis setup [--cli\|--webui\|--preset <file.json>]` | Мастер настройки Dual Wizard (`CLI` или `Web-UI` + QR) либо headless JSON-пресет (`-` для stdin). |
| `amnis start` | Запуск демона Amnis (DNS микро-прокси `:9753`, встроенный DoH, ULM 2.0, AWG 3.1+ supervisor/watchdog, IPSet/`nftables` PBR, политики устройств и опциональный WebUI). |
| `amnis stop` / `amnis restart` | Остановка или перезапуск сервиса (`/opt/etc/init.d/S96amnis` на Keenetic · `/etc/init.d/amnis` `procd` на OpenWrt). |
| `amnis pause` / `amnis resume` | Временная приостановка/возобновление перехвата трафика без отключения туннеля. |
| `amnis status [-w\|--watch] [--json]` | Сводка состояния (туннель, DNS-харденинг, ULM + IPSet/`nft`, `VmRSS`, RX/TX, последние логи). `-w` — живое обновление. |
| `amnis doctor [--json]` | 5-этапная живая E2E-самодиагностика (PID демона, AWG, PBR и `iptables`/`nftables`, DNS `:9753`, выход в туннель). |
| `amnis update [--check] [--version vX.Y.Z] [--force]` | OTA-обновление `amnis` и `amneziawg-go` с проверкой SHA-256 (`checksums-<arch>.txt` на Keenetic, `checksums-openwrt.txt` на OpenWrt), smoke-check и откатом `.bak`. |
| `amnis vpn [list\|inspect\|add\|set\|apply\|del\|relay\|failover]` | Управление профилями AWG 3.1+ Mode A (`inspect [--json]`, `--backend auto\|native\|userspace`, `relay`, `failover status\|set\|on\|off\|clear`). |
| `amnis ulm [catalog\|list\|add-domain\|remove-domain\|add-list\|remove-list\|sync\|update]` | Управление 13 встроенными и внешними списками (`--bypass` для `route_id=0`, GitHub `blob → raw`), OTA-фидом (`update`) и локальными доменами/CIDR. |
| `amnis devices [list\|set\|reset] [--json]` | Список клиентов LAN (`RCI show ip hotspot` на Keenetic · `ubus`/DHCP/ARP на OpenWrt), MAC-политики (`split`, `full`, `direct`) и FastNAT-safe учёт VPN-трафика. |
| `amnis webui [status\|enable\|disable\|passwd]` | Включение/отключение единого локального WebUI (`br0:9780` на Keenetic · `br-lan:9780` на OpenWrt), QR-код и смена пароля (`bcrypt`). |
| `amnis dns [list\|add\|del\|doh\|doh-builtin\|quic\|zone] [--json]` | Доверенные DoH-серверы, `ForceDoH`, встроенный Go DoH (`doh-builtin on\|off`), приватные зоны Split-DNS (`zone list\|add\|del`) и VPN-блокировка QUIC (`quic on\|off`). |
| `amnis route [list\|add\|del] [--json]` | Маршрутизация подсетей Site-to-Site RFC1918 (`AMNIS_S2S` / `amnis_s2s` исходящий + `AMNIS_S2S_IN` / `fw4` входящий по умолчанию; `--no-inbound` для одностороннего режима, с анти-lockout проверкой). |
| `amnis service <start\|stop\|restart\|status\|pause\|resume\|logs\|uninstall>` | Управление init-скриптом (`S96amnis` или `procd`), просмотр логов (`logs [--queries\|--resources] [--level info\|warn\|error]`) или удаление. |
| `amnis probe [--trace <domain>] [--json]` | Инвентаризация роутера или живая трассировка домена: ULM (`Matched List`) → DNS → IPSet/`nft` → PBR. |
| `amnis collect [-o <archive.tar.gz>]` | Сбор обезличенного (`[REDACTED]`) архива диагностики (конфиг, `iptables-save` или `nft list table inet amnis`, маршруты, логи). |
| `amnis uninstall [--full] [--yes]` | Безопасное удаление правил/хуков и (`--full`) чистый откат (снимок RCI на Keenetic / удаление хука `fw4` на OpenWrt) + удаление конфигурации. |

---

## 2. Файл конфигурации (`amnis.json`)

Расположен в **`/opt/etc/amnis/amnis.json`** (Keenetic Entware) или **`/etc/amnis/amnis.json`** (OpenWrt). Записывается атомарно через `atomicfs` (`temp -> fsync -> rename -> dir fsync` с резервной копией `.bak`). Максимальный размер — `1 МБ`.

### Канонические параметры ядра

| Константа | Значение | Назначение |
| :--- | :--- | :--- |
| `DefaultFwmark` | `0x64..0x73` (`mask 0xff`) | 8-битные `CONNMARK` / `fwmark` для `route_id 1..16` (сохраняют старшие 24 бита для OpenWrt `mwan3`/`SQM`). |
| `DefaultTableID` | `100..115` | Таблицы маршрутизации Linux (`< 255` для Kernel 4.9). |
| `DefaultPBRPriority` | `90..105` | Приоритеты `ip rule` выше стандартных политик роутера. |
| `DefaultIPSetName` | `amnis_unlock`, `amnis_unlock_2..16` | Сеты `ipset hash:net` (Keenetic) или `nft` interval-сеты в `table inet amnis` (OpenWrt). |
| `DefaultListenPort` | `9753` | Порт DNS микро-прокси (`127.0.0.1:9753`, UDP + TCP). |
| `DefaultWebUIPort` | `9780` (`OFF` по умолчанию) | Порт локальной панели WebUI (`br0:9780` / `br-lan:9780`). |

### Основные секции `amnis.json`

- `network.anchor_interface` — управляемый сегмент (`br0` или `br2..br9` на Keenetic; `br-lan` на OpenWrt).
- `network.disable_ipv6` — отключение IPv6 и вырезание `AAAA`-записей (`true` по умолчанию).
- `network.block_quic` — блокировка `UDP/443` строго для VPN-трафика (фикс видео в SmartTube/AndroidTV).
- `network.site_to_site_subnets` — подсети Site-to-Site (`cidr`, `route_id`, `comment`, `allow_inbound`, `allow_router_input`), маршрутизируемые до обхода RFC1918 (с анти-lockout проверкой LAN); `allow_inbound` по умолчанию `true` (разрешает входящий `FORWARD` VPN → LAN строго для указанных CIDR; `false` — только исходящий); `allow_router_input` выключен по умолчанию (opt-in, открывает `INPUT` к самому роутеру — WebUI/SSH/DNS — строго для указанного CIDR).
- `dns.force_doh` / `dns.builtin_doh` / `dns.upstreams` / `dns.split_zones` / `dns.local_upstream` — доверенные DoH-апстримы, встроенный Go DoH (RFC 8484 — включается автоматически с `force_doh` на OpenWrt), приватные зоны Split-DNS (`domain → ip:port`) и опциональный локальный AdGuard Home.
- `active_connections[]` — активные туннели (`profile`, `interface`, `backend`, `route_id`, опциональные `relay` и `failover { enabled, mode, backup_profile, fail_threshold, cooldown_sec, auto_failback }`).
- `devices[]` — политики устройств по MAC (`mac`, `mode`: `split` | `full` | `direct`, `route_id`, `name`).
- `webui` — настройки опционального WebUI (`enabled: false`, `port: 9780`, `password_hash`).

---

## 3. Карта путей: Keenetic (Entware) vs OpenWrt (`fw4`)

| Компонент | Keenetic (Entware) | OpenWrt (`fw4` / `procd`) |
| :--- | :--- | :--- |
| **Бинарник Amnis** | `/opt/sbin/amnis` (`/opt/bin/amnis`) | `/usr/sbin/amnis` (`/usr/bin/amnis`) |
| **Userspace AWG 3.1+** | `/opt/bin/amneziawg-go` | `/usr/bin/amneziawg-go` |
| **Конфигурация** | `/opt/etc/amnis/amnis.json` | `/etc/amnis/amnis.json` |
| **Профили VPN (`0600`)** | `/opt/etc/amnis/vpn/*.conf` | `/etc/amnis/vpn/*.conf` |
| **Списки ULM и свои домены** | `/opt/etc/amnis/lists/`, `custom_domains.list` | `/etc/amnis/lists/`, `custom_domains.list` |
| **Кэш списков** | `/opt/var/amnis/cache` | `/var/cache/amnis` |
| **Сервис (Init)** | `/opt/etc/init.d/S96amnis` | `/etc/init.d/amnis` (`USE_PROCD=1`) |
| **Хук фаервола / DNS** | `/opt/etc/ndm/netfilter.d/100-amnis-dns` | `/usr/share/nftables.d/chain-pre/forward/100-amnis-vpn.nft` + `table inet amnis` |
| **Логи (logfmt, 2 МБ)** | `/opt/var/log/amnis.log`, `amnis-queries.log` | `/var/log/amnis.log`, `amnis-queries.log` |
| **PID-файл (tmpfs)** | `/var/run/amnis.pid` | `/var/run/amnis.pid` |
| **Мост LAN по умолчанию** | `br0` (или Split Wi-Fi `br2`) | `br-lan` |
| **OTA-манифест SHA-256** | `checksums-<arch>.txt` | `checksums-openwrt.txt` |

---

## Смотрите также
- [Установка и настройка Amnis на OpenWrt (`fw4` / `nftables`)](../how-to/openwrt-setup.md)
- [Установка и настройка Amnis на Keenetic (Entware)](../how-to/installation-and-setup.md)
- [Архитектура Amnis](../explanation/amnis-architecture.md)
- [Полная английская спецификация CLI & JSON Schema (EN)](/reference/cli-and-config-spec)

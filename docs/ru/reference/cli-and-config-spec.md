---
description: "Справочник всех подкоманд CLI amnis, схемы конфигурации amnis.json и системных файлов роутера."
---

# Справочник CLI и конфигурации (`amnis.json`)

## 1. Интерфейс командной строки (`amnis`)

```text
amnis [глобальные флаги] <команда> [параметры]
```

### Глобальные флаги

| Флаг | Сокр. | Назначение |
| :--- | :--- | :--- |
| `--sysctx-debug <file>` | `-sd` | Сохранить собранный системный контекст Keenetic в JSON. |
| `--log-file <file>` | `-l` | Запись системных logfmt-логов (лимит `2 МБ` + `.1`) и DNS-запросов в `/opt/var/log/amnis-queries.log`. |
| `--debug` | `-d` | Включить уровень логирования `DEBUG`. |
| `--version` | `-v` | Вывести версию бинарника, коммит, дату сборки и `GOOS/GOARCH`. |

### Подкоманды

| Команда | Назначение |
| :--- | :--- |
| `amnis setup [--cli\|--webui\|--preset <file.json>]` | Мастер настройки Dual Wizard (`CLI` или `Web-UI` + QR) либо headless JSON-пресет (`-` для stdin). |
| `amnis start` | Запуск демона Amnis (DNS микро-прокси `:9753`, ULM 2.0, AWG 3.1+ supervisor/watchdog, Netlink IPSet/PBR, политики устройств и опциональный WebUI). |
| `amnis stop` / `amnis restart` | Остановка или перезапуск сервиса `/opt/etc/init.d/S96amnis`. |
| `amnis pause` / `amnis resume` | Временная приостановка/возобновление перехвата `AMNIS_DNAT` / `AMNIS_MANGLE` без отключения туннеля. |
| `amnis status [-w\|--watch] [--json]` | Сводка состояния (туннель, DNS-харденинг, ULM/IPSet, `VmRSS`, RX/TX, последние логи). `-w` — живое обновление. |
| `amnis doctor [--json]` | 5-этапная живая E2E-самодиагностика (конфиг, DNS-прокси, IPSet, PBR/mangle, handshake VPN). |
| `amnis update [--check] [--version vX.Y.Z] [--force]` | OTA-обновление `/opt/sbin/amnis` и `/opt/bin/amneziawg-go` с проверкой SHA-256, smoke-check и откатом `.bak`. |
| `amnis vpn [list\|inspect\|add\|set\|apply\|del\|relay\|failover]` | Управление профилями AWG 3.1+ Mode A (`inspect [--json]`, `--backend auto\|native\|userspace`, `relay`, `failover status\|set\|on\|off\|clear`). |
| `amnis ulm [catalog\|list\|add-domain\|remove-domain\|add-list\|remove-list\|sync\|update]` | Управление 13 встроенными и своими/внешними списками (`--bypass` для `route_id=0`, GitHub `blob → raw`), OTA-фидом (`update`) и локальными доменами/CIDR. |
| `amnis devices [list\|set\|reset] [--json]` | Список клиентов LAN (`show ip hotspot`), MAC-политики (`split`, `full`, `direct`) и FastNAT-safe учёт VPN-трафика. |
| `amnis webui [status\|enable\|disable\|passwd]` | Включение/отключение локального WebUI (`br0:9780`), QR-код для входа и смена пароля (`bcrypt`). |
| `amnis dns [list\|add\|del\|doh\|doh-builtin\|quic\|zone] [--json]` | Управление доверенными DoH-серверами, `ForceDoH`, встроенным Go DoH (`doh-builtin on\|off`), приватными зонами Split-DNS (`zone list\|add\|del`) и VPN-блокировкой QUIC (`quic on\|off`). |
| `amnis route [list\|add\|del] [--json]` | Маршрутизация подсетей Site-to-Site RFC1918 (`AMNIS_S2S` до обхода LAN, с анти-lockout защитой локального LAN). |
| `amnis service <start\|stop\|restart\|status\|pause\|resume\|logs\|uninstall>` | Управление init-скриптом, просмотр логов (`logs [--queries\|--resources] [--level info\|warn\|error]`) или удаление. |
| `amnis probe [--trace <domain>] [--json]` | Инвентаризация роутера или живая трассировка домена: ULM (`Matched List`) → DNS → IPSet → PBR. |
| `amnis collect [-o <archive.tar.gz>]` | Сбор обезличенного (`[REDACTED]`) архива диагностики (конфиг, `iptables-save`, `ipset`, маршруты, логи). |
| `amnis uninstall [--full] [--yes]` | Безопасное удаление правил/хуков и (`--full`) возврат исходного снимка RCI DNS/IPv6 + удаление конфигурации. |

---

## 2. Файл конфигурации (`/opt/etc/amnis/amnis.json`)

Записывается атомарно через `atomicfs` (`temp -> fsync -> rename -> dir fsync` с резервной копией `.bak`). Максимальный размер — `1 МБ`.

### Канонические параметры ядра

| Константа | Значение | Назначение |
| :--- | :--- | :--- |
| `DefaultFwmark` | `0x64..0x73` (`mask 0xff`) | Значения `CONNMARK` / `fwmark` для `route_id 1..16`. |
| `DefaultTableID` | `100..115` | Таблицы маршрутизации Linux (`< 255` для Kernel 4.9). |
| `DefaultPBRPriority` | `90..105` | Приоритеты `ip rule` выше стандартных политик Keenetic NDM. |
| `DefaultIPSetName` | `amnis_unlock`, `amnis_unlock_2..16` | Таблицы `ipset hash:net` (`maxelem 131072`). |
| `DefaultListenPort` | `9753` | Порт DNS микро-прокси (`127.0.0.1:9753`, UDP + TCP). |
| `DefaultWebUIPort` | `9780` (`OFF` по умолчанию) | Порт локальной панели WebUI (`br0:9780`). |

### Основные секции `amnis.json`

- `network.anchor_interface` — управляемый сегмент (`br0` или `br2..br9` для Split Wi-Fi).
- `network.disable_ipv6` — отключение IPv6 и вырезание `AAAA`-записей (`true` по умолчанию).
- `network.block_quic` — блокировка `UDP/443` строго для VPN-трафика (`AMNIS_QUIC`, фикс видео в SmartTube/AndroidTV).
- `network.site_to_site_subnets` — подсети Site-to-Site (`cidr`, `route_id`, `comment`), маршрутизируемые через `AMNIS_S2S` до обхода RFC1918 (с анти-lockout проверкой LAN).
- `dns.force_doh` / `dns.builtin_doh` / `dns.upstreams` / `dns.split_zones` / `dns.local_upstream` — доверенные DoH-апстримы, встроенный Go DoH (RFC 8484), приватные зоны Split-DNS (`domain → ip:port`) и опциональный локальный AdGuard Home.
- `active_connections[]` — активные туннели (`profile`, `interface`, `backend`, `route_id`, опциональные `relay` и `failover { enabled, mode, backup_profile, fail_threshold, cooldown_sec, auto_failback }`).
- `devices[]` — политики устройств по MAC (`mac`, `mode`: `split` | `full` | `direct`, `route_id`, `name`).
- `webui` — настройки опционального WebUI (`enabled: false`, `port: 9780`, `password_hash`).

---

## 3. Основные рабочие файлы на роутере

| Путь | Назначение |
| :--- | :--- |
| `/opt/sbin/amnis` | Главный бинарник Amnis (`mipsle` softfloat или `arm64`). |
| `/opt/bin/amneziawg-go` | Встроенный userspace `amneziawg-go` 3.1+ (для KeeneticOS `< 5.2`). |
| `/opt/etc/amnis/amnis.json` | Главный файл конфигурации (атомарная запись + `.bak`). |
| `/opt/etc/amnis/vpn/*.conf` | Сохранённые профили AmneziaWG 3.1+ Mode A (`0600`). |
| `/opt/etc/amnis/lists/*.list` | Встроенные списки ULM 2.0 и пользовательские списки (`user-*.list`). |
| `/opt/etc/amnis/custom_domains.list` | Локальные домены/CIDR для разблокировки (`custom_bypass.list` — для исключений). |
| `/opt/etc/init.d/S96amnis` | Init-скрипт Entware (flock-защита, запуск демона, очистка `awg0.sock`). |
| `/opt/etc/ndm/netfilter.d/100-amnis-dns` | NDM-хук для перехвата DNS `:53 -> 127.0.0.1:9753`. |
| `/opt/var/log/amnis.log` | Системный лог (logfmt, лимит 2 МБ + `.1`). |
| `/opt/var/log/amnis-queries.log` | Лог DNS-запросов (logfmt, лимит 2 МБ + `.1`). |

---

## Смотрите также
- [Установка Entware на Keenetic](../how-to/entware-setup.md)
- [Установка и настройка Amnis](../how-to/installation-and-setup.md)
- [Архитектура Amnis](../explanation/amnis-architecture.md)
- [Полная английская спецификация CLI & JSON Schema (EN)](/reference/cli-and-config-spec)

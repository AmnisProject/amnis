<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/banner-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="assets/banner-light.svg">
  <img alt="Amnis — Выборочная маршрутизация и AmneziaWG 3.1+ для роутеров Keenetic и OpenWrt" src="assets/banner-light.svg" width="100%">
</picture>

<p>
  <a href="README.md">English</a> · <strong>Русский</strong>
</p>

<p>
  <a href="https://github.com/AmnisProject/amnis/releases"><img src="https://img.shields.io/github/v/release/AmnisProject/amnis?style=flat-square&color=b85a0a&label=release" alt="Release"></a>
  <a href="https://github.com/AmnisProject/amnis/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/AmnisProject/amnis/ci.yml?style=flat-square&color=0f6d63&label=ci" alt="CI Status"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.27.5%20%7C%20Tailscale%20Go-1f2229?style=flat-square&logo=go&logoColor=fbb26a" alt="Go 1.27.5"></a>
  <a href="docs/ru/how-to/openwrt-setup.md"><img src="https://img.shields.io/badge/platforms-Keenetic%20%7C%20OpenWrt%2023.05%2B-1f2229?style=flat-square&logo=openwrt&logoColor=2dd4bf" alt="Platforms"></a>
  <a href="docs/reference/mips-compatibility-standard.md"><img src="https://img.shields.io/badge/targets-MIPSle%20%7C%20ARMv7%20%7C%20ARM64%20%7C%20AMD64-1f2229?style=flat-square&logo=linux&logoColor=2dd4bf" alt="Targets"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0--only-c2410c?style=flat-square" alt="AGPL-3.0-only License"></a>
</p>

<p>
  <a href="#быстрый-старт">Быстрый старт</a> ·
  <a href="#превью-интерфейса">CLI и WebUI</a> ·
  <a href="#ключевые-возможности">Возможности</a> ·
  <a href="#архитектура">Архитектура</a> ·
  <a href="#совместимость-и-замеры">Замеры</a> ·
  <a href="#основные-команды-cli">CLI</a> ·
  <a href="https://amnisproject.github.io/amnis/ru/">Документация (RU)</a>
</p>

</div>

---

## Быстрый старт

### Keenetic (Entware · `mipsel-3.4` / `aarch64-3.10`)

Подключитесь по SSH в **Entware** (порт `222` — [инструкция по установке Entware на USB или встроенную память](https://amnisproject.github.io/amnis/ru/how-to/entware-setup)) и запустите установщик с проверкой SHA-256 (либо `opkg install amnis_<ver>_<arch>.ipk`):

```sh
curl -fsSL https://raw.githubusercontent.com/AmnisProject/amnis/main/scripts/install.sh | sh
amnis setup
```

### OpenWrt (`23.05` / `24.10` / `25.12+` · `fw4` / `nftables` · `x86_64` / `arm64` / `armv7` / `mipsel`)

Подключитесь по SSH (`ssh root@192.168.1.1`) и запустите установщик OpenWrt (работает с **`opkg`** и **`apk`**; подробное руководство: [Установка и настройка на OpenWrt](https://amnisproject.github.io/amnis/ru/how-to/openwrt-setup)):

```sh
wget -qO- https://raw.githubusercontent.com/AmnisProject/amnis/main/scripts/install-openwrt.sh | sh
amnis setup
```

`amnis setup` запускает мастер настройки (`[1] Нативный ANSI CLI`, `[2] LAN Web-UI + QR` или headless `--preset`).

<details>
<summary><b>Автоматическая настройка (<code>preset.json</code>) и проверка SHA-256</b></summary>

```sh
# Keenetic (Entware):
amnis setup --preset /opt/etc/amnis/preset.json
sha256sum -c checksums-arm64.txt --ignore-missing

# OpenWrt (fw4 / nftables):
amnis setup --preset /etc/amnis/preset.json
sha256sum -c checksums-openwrt.txt --ignore-missing
```

```json
{
  "bridge": "br0",
  "vpn_profile": "/opt/etc/amnis/vpn/awg31.conf",
  "ulm_providers": ["amnis-ai-dev", "amnis-youtube", "amnis-telegram", "amnis-ru-bypass", "custom-local"],
  "disable_ipv6": true,
  "force_doh": true,
  "local_dns_upstream": ""
}
```
*(Для OpenWrt укажите `"bridge": "br-lan"`, `"vpn_profile": "/etc/amnis/vpn/awg31.conf"` и `"local_dns_upstream": "127.0.0.1:53"`.)*
</details>

---

## Превью интерфейса

### Нативный ANSI CLI (`amnis status`, `amnis doctor`, `amnis probe --trace`)

<img src="assets/cli-preview.svg" alt="Превью CLI Amnis: status, doctor и probe --trace" width="100%">

### Единый встроенный Svelte 5 WebUI (`93.1 КБ` gzip · PWA · Мобильная нижняя навигация · Dark/Light/Auto · RU + EN · Выключен по умолчанию)

<img src="assets/webui-desktop-ru.png" alt="Десктопный Dashboard встроенного Svelte 5 WebUI Amnis: симметричные карточки Трафик VPN и Отклик DNS за 24ч, Ресурсы роутера" width="100%">

<p align="center">
  <img src="assets/webui-mobile-dashboard-ru.png" alt="Мобильный PWA Dashboard Amnis с нижней навигацией" width="44%">&nbsp;&nbsp;&nbsp;&nbsp;<img src="assets/webui-mobile-dns-ru.png" alt="Мобильный PWA DNS-инспектор Amnis в реальном времени" width="44%">
</p>

---

## Ключевые возможности

- **Мультиплатформенный монорепозиторий (`cmd/amnis` + `cmd/amnis-wrt`)** — **88.1% общего Go-кода** между **Keenetic (Entware)** и **OpenWrt `23.05`/`24.10`/`25.12+` (`fw4`/`nftables`)** с compile-time AST-изоляцией (`TestPlatformIsolation`).
- **Строгий стандарт AmneziaWG 3.1+ Mode A, Cascade Relay и HA Failover** — Legacy WireGuard и AWG `< 3.1` (`1.0`/`1.5`/`2.0`) намеренно отклоняются. Поддерживаются нативные туннели KeeneticOS 5.2+ (`nwg0`), системные туннели (`SystemProvisioner` с RCI Relay и откатом `orig_endpoint`), встроенный `amneziawg-go` (`awg0` + watchdog handshake) на Keenetic 4.x–5.1 и OpenWrt, плюс автоматический HA Failover (`amnis failover`).
- **Минимальный расход ресурсов (без USB-флешки)** — Статический Go-бинарник (`Tailscale Go 1.27.5` на MIPSle softfloat для Kernel 4.9): `~12–19 МБ VmRSS`, `<2 МБ` Go heap. Прямой WAN остаётся на аппаратном ускорении MediaTek PPE/HWNAT (Keenetic) или `fw4 flow_offloading=1` (OpenWrt).
- **ULM 2.0, встроенный Go DoH RFC 8484 и синхронный DNS микро-прокси (`:9753`)** — Перехват UDP+TCP `:53` (NDM-хук на Keenetic / anti-blackhole `table inet amnis` на OpenWrt), встроенный DoH + Split-DNS зоны, Radix-дерево (`MatchWithSource`) и синхронная запись IP/CIDR в ядерные сеты. Встроены **13 кураторских списков** (включая `amnis-ru-bypass`), внешние списки (`v2fly`/`dnsmasq`/Clash/GitHub `blob→raw`) и SHA-256 OTA-фид.
- **Мультипрофильный PBR (`1..16`), Site-to-Site, политики устройств и `BlockQUIC`** — До 16 таблиц маршрутизации (`100..115`, 8-битная `CONNMARK 0x64..0x73/0xff` с сохранением старших 24 бит для `mwan3`/`SQM`), Site-to-Site маршруты RFC1918, обнаружение клиентов через RCI / `ubus`+DHCP, MAC-политики `Split`/`Full VPN`/`Direct` (`xt_mac` или нативный `nftables ether saddr`), FastNAT-safe учёт `nf_conntrack`, VPN-блокировка QUIC (`UDP/443`) и опциональный Keenetic **Split Wi-Fi (`br2`)**.
- **Единый встроенный WebUI (PWA), OpenWrt LuCI Launcher и чистый откат** — Адаптивный под платформу Svelte 5 PWA (`93.1 КБ` gzip, `br0:9780` / `br-lan:9780`, установка на главный экран + мобильный Bottom Tab Bar и Bottom Sheet + Zero-Trust Service Worker, `bcrypt` + CSRF, SSE DNS-инспектор с 1-click root/точным фиксом и мгновенной синхронизацией IPSet, замером пинга через активный VPN, 1-click OTA, QR-мастер; **выключен по умолчанию**). На OpenWrt с LuCI автоматически добавляется лёгкий пункт **`Services → Amnis`** (без Lua). OTA с проверкой SHA-256 и откатом `.bak`, чистое удаление `amnis uninstall --full`.

---

## Архитектура

```mermaid
flowchart TB
    subgraph LAN["Сегмент LAN (Keenetic br0/br2 · OpenWrt br-lan)"]
        DEV["Политики устройств по MAC (xt_mac / nft ether saddr)\nSplit | Full VPN (route_id 1..16) | Direct Only"]
    end

    subgraph DAEMON["Единое ядро Amnis (cmd/amnis · cmd/amnis-wrt · 88% общего Go)"]
        DNS["DNS микро-прокси (:9753)\nВстроенный DoH RFC 8484 + Split-DNS + AAAA + ULM 2.0 Radix Tree"]
        ULM["Движок ULM 2.0\n13 кураторских + внешние списки + Bypass (route 0) + L3 CIDR"]
        WEB["Единый Control API и Svelte 5 PWA\nLAN :9780 (ВЫКЛ по умолчанию · 93.1 КБ gzip)"]
        WD["Watchdog, HA Failover и учёт Conntrack\nСамовосстановление + 5с nf_conntrack + UAPI awg0"]
    end

    subgraph KERNEL["Платформенный Data Plane и общий PBR (16 таблиц)"]
        KEEN["Keenetic: NDM-хук + Netlink ipset (hash:net)\n+ iptables AMNIS_MANGLE / AMNIS_QUIC"]
        OWRT["OpenWrt: Изолированная table inet amnis (атомарный nft -f -)\n+ хук fw4 flow_offloading + 8-бит ct mark (& 0xff)"]
        PBR["ip rule priority 90..105\nfwmark 0x64..0x73/0xff -> table 100..115"]
    end

    subgraph EGRESS["Выходные каналы"]
        LOCAL["Локальная сеть (RFC1918 Bypass)\nNAS / Принтеры / mDNS"]
        AWG["AmneziaWG 3.1+ Mode A\nnwg0 (Keenetic 5.2+) / awg0 (amneziawg-go) + Relay / S2S"]
        WAN["Прямой WAN провайдера\nKeenetic PPE/HWNAT · OpenWrt fw4 flow_offloading"]
    end

    DEV -->|"UDP/TCP :53"| DNS
    DNS -.->|"Синхронная запись (<=200мс)"| KEEN
    DNS -.->|"Синхронная запись (<=200мс)"| OWRT
    ULM -.->|"Загрузка CIDR"| KEEN
    ULM -.->|"Загрузка CIDR"| OWRT
    WEB -.->|"Hot-Apply / SSE"| DNS
    WD -.->|"Восстановление"| KEEN
    WD -.->|"Восстановление"| OWRT
    DEV -->|"Пакеты"| KEEN
    DEV -->|"Пакеты"| OWRT
    KEEN -->|"RFC1918"| LOCAL
    OWRT -->|"RFC1918"| LOCAL
    KEEN -->|"Помеченные"| PBR
    OWRT -->|"Помеченные"| PBR
    PBR --> AWG
    KEEN -->|"Обычные / Bypass"| WAN
    OWRT -->|"Обычные / Bypass"| WAN
```

---

## Совместимость и замеры

### Keenetic (Entware · Kernel 4.9+)

| Модель Keenetic | SoC / Архитектура | KeeneticOS | Туннель | RAM / Heap | Подтверждённый Soak |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **Giga (`KN-1011`)** | MT7621A (`mipsle` softfloat) | `4.3.x` – `5.1.10` | `awg0` (`amneziawg-go` 3.1+) | `~15 МБ` / `<1 МБ` | **66 ч без утечек**, старт за `927 мс`, ~30–50 Мбит/с |
| **Giga (`KN-1012`)** | MT7981B (`arm64` Filogic 820) | `4.x` – `5.2+` | `awg0` / `nwg0` | `~18 МБ` / `<1.5 МБ` | Эталон (`hwnat`/`ppe`/`wed`), ~200–400 Мбит/с |
| **Ultra (`KN-1811`)** | MT7986 (`arm64` Filogic 830) | `5.2 Beta+` | `nwg0` (нативный Kernel) | `18.0–19.1 МБ` / `1.3 МБ` | **60 ч soak (`207.3 ГБ` RX)**, `xt_mac`, `v1.2.0` `doctor` 5/5 |

### OpenWrt (`fw4` / `nftables` · `x86_64` / `arm64` / `armv7` / `mipsel`)

| Версия OpenWrt | Ядро / `nftables` | Пакетный менеджер | Лимит RAM | Факт `VmRSS` | Проверка E2E и OTA |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **OpenWrt `23.05.5`** | `5.15.167` / `nft v1.0.8` | `opkg` (`.ipk` / скрипт) | `128 МБ` | `14.6–15.0 МБ` | **10/10 E2E PASS**, `flow_offloading=1`, `doctor` 5/5 |
| **OpenWrt `24.10.8`** | `6.6.144` / `nft v1.1.1` | `opkg` (`.ipk` / скрипт) | `128 МБ` | `15.3–16.0 МБ` | **10/10 E2E PASS**, живой SHA-256 OTA, `doctor` 5/5 |
| **OpenWrt `25.12.6`** | `6.12.112` / `nft v1.1.6` | `apk` (установщик) | `128 МБ` | `11.9–15.9 МБ` | **10/10 E2E PASS**, холодный ребут `procd`, `doctor` 5/5 |

---

## Философия и границы применимости

Amnis спроектирован вокруг одного принципа: **сетевой демон на роутере должен вести себя как часть прошивки, а не как тяжёлый серверный стек.**

### Когда Amnis подходит лучше всего

- **Внутренняя флеш-память и жёсткий лимит RAM** — единый статический Go-бинарник (`~12–19 МБ VmRSS`) без USB-флешки и сторонних прокси-ядер.
- **Полная скорость прямого WAN** — обычный трафик остаётся на MediaTek PPE/HWNAT (Keenetic) или `fw4 flow_offloading=1` (OpenWrt), а в AmneziaWG 3.1+ уходят только нужные домены, CIDR и выбранные устройства по MAC.
- **Нативная интеграция с платформой** — Keenetic HTTP RCI (`127.0.0.1:79`) + NDM-хуки на KeeneticOS и изолированная атомарная `table inet amnis` + `procd` + `ubus` на OpenWrt без конфликтов со штатным фаерволом.
- **Опциональный WebUI без накладных расходов** — быстрый CLI, `--json` для автоматизации и logfmt-логи по умолчанию (`0` портов UI); встроенный SPA включается по команде `amnis webui enable`.

### Сознательные ограничения (Non-Goals)

- **Только KeeneticOS (Entware) и OpenWrt `23.05+` (`fw4`)** — устаревший OpenWrt `fw3`/`iptables` (≤ `21.02`) и десктопные Linux-дистрибутивы вне области проекта.
- **Строго AmneziaWG 3.1+ Mode A** — legacy WireGuard, AWG `<3.1`, Xray/VLESS и Shadowsocks сознательно исключены.
- **Потолок CPU на MIPSle** — на MT7621 (`KN-1011` / `mipsel_24kc`) скорость шифрования туннеля ограничена процессором (~30–50 Мбит/с); прямой WAN идёт на полной скорости тарифа.
- **Ноль телеметрии** — Amnis никогда не отправляет аналитику и отчёты наружу.

---

## Основные команды CLI

| Команда | Назначение |
| :--- | :--- |
| `amnis setup [--cli\|--webui\|--preset file]` | Мастер настройки (CLI или Web-UI + QR) либо headless JSON-пресет. |
| `amnis status [-w\|--watch] [--json]` | Сводка состояния (туннели, multi-profile PBR, DNS, IPSet/`nft`, `VmRSS`, RX/TX). |
| `amnis doctor [--json]` | Пошаговая 5-этапная самодиагностика с подсказками по исправлению. |
| `amnis probe [--trace <domain>] [--json]` | Инвентаризация роутера или трассировка домена: ULM → DNS → IPSet/`nft`. |
| `amnis devices [list\|set\|reset] [--json]` | Устройства LAN (`RCI` или `ubus`/DHCP) и политики по MAC (`split` / `full` / `direct`). |
| `amnis webui [status\|enable\|disable\|passwd]` | Управление опциональным LAN WebUI (`br0:9780` / `br-lan:9780`), QR-кодом и паролем. |
| `amnis vpn [list\|inspect\|add\|set\|apply\|del\|relay]` | Управление профилями AWG 3.1+ (`inspect`, `--backend`, `--json`) и Cascade Relay. |
| `amnis route [list\|add\|del]` | Управление Site-to-Site маршрутами RFC1918 через выбранный VPN-профиль. |
| `amnis failover [status\|enable\|disable\|set\|switch]` | Настройка HA-резервирования туннелей (active-standby) и ручное переключение. |
| `amnis ulm [catalog\|list\|add-list\|add-domain\|sync\|update]` | Управление 13 встроенными и внешними списками (`--bypass`, GitHub URL), доменами/CIDR и OTA-фидом. |
| `amnis dns [list\|add\|del\|doh\|doh-builtin\|quic\|zone]` | DoH-серверы, встроенный Go DoH, Split-DNS зоны, `ForceDoH` и VPN-блокировка QUIC (`UDP/443`). |
| `amnis start \| stop \| restart \| pause \| resume` | Управление демоном и фоновым сервисом (`S96amnis` на Keenetic / `procd` на OpenWrt). |
| `amnis logs [-q\|--queries] [-r\|--resources] [--level]` | Просмотр системных логов (с фильтром по уровню), DNS-запросов или метрик ресурсов. |
| `amnis update [--check] [--version vX.Y.Z] [--force]` | OTA-обновление с проверкой SHA-256 и откатом `.bak`. |
| `amnis collect [-o <file.tar.gz>]` | Сбор обезличенного (`[REDACTED]`) диагностического архива. |
| `amnis uninstall [--full] [--yes]` | Безопасное удаление с подтверждением и (`--full`) чистым откатом настроек роутера. |

---

## Документация и лицензия

Документация: [amnisproject.github.io/amnis/ru/](https://amnisproject.github.io/amnis/ru/) (RU) · [Инструкция OpenWrt](docs/ru/how-to/openwrt-setup.md) · [Инструкция Keenetic](docs/ru/how-to/installation-and-setup.md) · [amnisproject.github.io/amnis](https://amnisproject.github.io/amnis) (EN) · [История изменений](CHANGELOG.md) · [Безопасность](SECURITY.md) · [Лицензия AGPL-3.0-only](LICENSE).

<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/banner-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="assets/banner-light.svg">
  <img alt="Amnis — Выборочная маршрутизация и AmneziaWG 3.1+ для роутеров Keenetic" src="assets/banner-light.svg" width="100%">
</picture>

<p>
  <a href="README.md">English</a> · <strong>Русский</strong>
</p>

<p>
  <a href="https://github.com/AmnisProject/amnis/releases"><img src="https://img.shields.io/github/v/release/AmnisProject/amnis?style=flat-square&color=b85a0a&label=release" alt="Release"></a>
  <a href="https://github.com/AmnisProject/amnis/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/AmnisProject/amnis/ci.yml?style=flat-square&color=0f6d63&label=ci" alt="CI Status"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.27.4%20%7C%20Tailscale%20Go-1f2229?style=flat-square&logo=go&logoColor=fbb26a" alt="Go 1.27.4"></a>
  <a href="docs/reference/mips-compatibility-standard.md"><img src="https://img.shields.io/badge/targets-MIPSle%20%7C%20ARM64%20%7C%20AMD64-1f2229?style=flat-square&logo=linux&logoColor=2dd4bf" alt="Targets"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-0f6d63?style=flat-square" alt="MIT License"></a>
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

Подключитесь к роутеру по SSH в **Entware** (порт `222`) — [пошаговая инструкция по установке Entware на USB или встроенную память (ARM64 / MIPSle)](https://amnisproject.github.io/amnis/ru/how-to/entware-setup) — и запустите установщик с проверкой SHA-256:

```sh
curl -fsSL https://raw.githubusercontent.com/AmnisProject/amnis/main/scripts/install.sh | sh
```

Либо установите готовый Entware-пакет `.ipk` (`mipsel-3.4` или `aarch64-3.10`):

```sh
opkg install amnis_<version>_aarch64-3.10.ipk
```

Запустите мастер настройки (`[1] CLI` или `[2] Web-UI` с QR-кодом для смартфона, либо `--preset`):

```sh
amnis setup
```

<details>
<summary><b>Автоматическая настройка (<code>preset.json</code>) и проверка SHA-256</b></summary>

```sh
amnis setup --preset /opt/etc/amnis/preset.json
sha256sum -c checksums-arm64.txt --ignore-missing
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
</details>

---

## Превью интерфейса

### Нативный ANSI CLI (`amnis status`, `amnis doctor`, `amnis probe --trace`)

<img src="assets/cli-preview.svg" alt="Превью CLI Amnis: status, doctor и probe --trace" width="100%">

### Встроенный Svelte 5 WebUI по желанию (`72 КБ` gzip · Dark/Light/Auto · RU + EN · Выключен по умолчанию)

<img src="assets/webui-preview-ru.svg" alt="Превью встроенного Svelte 5 WebUI: состояние системы, трафик VPN, DNS и защита" width="100%">

---

## Ключевые возможности

- **Строгий стандарт AmneziaWG 3.1+ Mode A и Cascade Relay** — Legacy WireGuard и AWG `< 3.1` (`1.0`/`1.5`/`2.0`) намеренно отклоняются. Поддерживаются нативные туннели KeeneticOS 5.2+ (`nwg0`), существующие системные туннели (`SystemProvisioner` с RCI Relay и откатом `orig_endpoint`) и встроенный `amneziawg-go` (`awg0` + watchdog свежести handshake) на 4.x–5.1, плюс выбор `--backend` и `vpn inspect`.
- **Минимальный расход ресурсов (без USB-флешки)** — Один статический Go-бинарник (`Tailscale Go 1.27.4` на MIPSle softfloat для Kernel 4.9): `~15–19 МБ VmRSS`, `<2 МБ` Go heap. Прямой WAN-трафик остаётся на аппаратном ускорении MediaTek PPE/HWNAT.
- **ULM 2.0 и синхронный DNS микро-прокси (`:9753`)** — Перехват UDP+TCP `:53` через NDM-хук, поиск доменов по Radix-дереву (`MatchWithSource`) и синхронная запись IP/CIDR в `ipset hash:net` через Netlink. Встроены **13 кураторских списков** (включая `amnis-ru-bypass`), пользовательские/внешние списки (`v2fly`/`dnsmasq`/Clash/GitHub `blob→raw`, теги категорий, SSRF-safe превью) и OTA-фид с SHA-256.
- **Мультипрофильный PBR (`1..16`), политики устройств и `BlockQUIC`** — До 16 таблиц маршрутизации (`100..115`, `CONNMARK 0x64..0x73/0xff`), обнаружение клиентов через RCI (`show ip hotspot`), режимы `Split` / `Full VPN` / `Direct` по MAC (`xt_mac` + IPSet fallback), FastNAT-safe учёт VPN-трафика по `/proc/net/nf_conntrack` (`AMNIS_ACCT` fallback), блокировка QUIC `UDP/443` только в VPN (`AMNIS_QUIC` — фикс SmartTube/AndroidTV) и опциональный **Split Wi-Fi (`br2`)**.
- **Встроенный WebUI и Dual Wizard** — `72 КБ` gzip Svelte 5 SPA (`br0:9780`, `bcrypt` + CSRF, живой SSE DNS-инспектор с паузой и 1-click фиксом корневого домена, автосохранение списков, «Топ потребителей VPN», async restart, 1-click OTA-обновления, Dark/Light/Auto, RU/EN, адаптив под смартфон). **Выключен по умолчанию** (`0` портов и `0` лишней RAM).
- **Харденинг роутера и чистый откат** — Удаление ISP DNS, принудительный DoH, блокировка `AAAA`/IPv6, OTA-обновление с проверкой SHA-256 и откатом `.bak`, а также возврат исходного снимка роутера по `amnis uninstall --full`.

---

## Архитектура

```mermaid
flowchart TB
    subgraph LAN["Сегмент LAN (br0 Основная сеть или br2 Split Wi-Fi)"]
        DEV["Устройства LAN · AMNIS_DEVICES (xt_mac / IPSet)\nSplit | Full VPN (route_id 1..16) | Direct Only"]
    end

    subgraph DAEMON["Демон Amnis (/opt/sbin/amnis · единый Go-бинарник)"]
        DNAT["NDM-хук 100-amnis-dns\nUDP/TCP :53 -> 127.0.0.1:9753"]
        DNS["DNS микро-прокси (:9753)\nФильтр AAAA + ULM 2.0 Radix Tree + IP->MAC"]
        ULM["Движок ULM 2.0\n13 встроенных + свои/внешние списки + Bypass (route 0) + L3 CIDR"]
        WEB["Опциональный Control API и Svelte 5 SPA\nbr0:9780 (ВЫКЛ по умолчанию · 72 КБ gzip)"]
        WD["Watchdog, учёт Conntrack и самовосстановление\nСверка netfilter 60с + 5с nf_conntrack + UAPI awg0"]
    end

    subgraph KERNEL["Linux Kernel 4.9 Netfilter и PBR"]
        IPSET[("ipset: amnis_unlock[_N]\nhash:net · прямой Netlink")]
        MANGLE["iptables AMNIS_MANGLE + AMNIS_QUIC\n1. RFC1918 / Multicast -> RETURN\n2. Политики устройств / IPSet -> CONNMARK 0x64..0x73"]
        PBR["ip rule priority 90..105\nfwmark 0x64..0x73/0xff -> table 100..115"]
    end

    subgraph EGRESS["Выходные каналы"]
        LOCAL["Локальная сеть (br0)\nNAS / Принтеры / mDNS"]
        AWG["AmneziaWG 3.1+ Mode A\nnwg0 (Kernel) / awg0 (UAPI) + опциональный Relay"]
        WAN["Прямой WAN провайдера\nАппаратное ускорение PPE / HWNAT"]
    end

    DEV -->|"DNS"| DNAT --> DNS
    DNS -.->|"Синхронная запись (<=200мс)"| IPSET
    ULM -.->|"Загрузка CIDR"| IPSET
    WEB -.->|"Hot-Apply / SSE"| DNS
    WD -.->|"Восстановление"| MANGLE
    DEV -->|"Пакеты"| MANGLE
    IPSET -.-> MANGLE
    MANGLE -->|"RFC1918"| LOCAL
    MANGLE -->|"Помеченные"| PBR --> AWG
    MANGLE -->|"Обычные / Bypass"| WAN
```

---

## Совместимость и замеры

| Модель Keenetic | SoC / Архитектура | KeeneticOS | Туннель | RAM / Heap | Подтверждённый Soak |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **Giga (`KN-1011`)** | MT7621A (`mipsle` softfloat) | `4.3.x` – `5.1.10` | `awg0` (`amneziawg-go` 3.1+) | `~15 МБ` / `<1 МБ` | **66 ч без утечек**, старт за `927 мс`, ~30–50 Мбит/с |
| **Giga (`KN-1012`)** | MT7981B (`arm64` Filogic 820) | `4.x` – `5.2+` | `awg0` / `nwg0` | `~18 МБ` / `<1.5 МБ` | Эталон (`hwnat`/`ppe`/`wed`), ~200–400 Мбит/с |
| **Ultra (`KN-1811`)** | MT7986 (`arm64` Filogic 830) | `5.2 Beta+` | `nwg0` (нативный Kernel) | `18.0 МБ` / `1.3 МБ` | **60 ч soak (`207.3 ГБ` RX)**, `xt_mac`, `doctor` 5/5 |

---

## Философия и границы применимости

Amnis спроектирован вокруг одного принципа: **сетевой демон на роутере должен вести себя как часть прошивки, а не как тяжёлый серверный стек.**

### Когда Amnis подходит лучше всего

- **Внутренняя флеш-память и жёсткий лимит RAM** — единый статический Go-бинарник (`~15–18 МБ VmRSS`) без USB-флешки и сторонних прокси-ядер.
- **Полная скорость прямого WAN** — обычный трафик остаётся на MediaTek PPE/HWNAT, а в AmneziaWG 3.1+ уходят только нужные домены, CIDR и выбранные устройства по MAC.
- **Нативная интеграция с KeeneticOS** — единый цикл через HTTP RCI (`127.0.0.1:79`): харденинг DoH/IPv6, Split Wi-Fi (`br2`), обнаружение клиентов и чистый откат снимка.
- **Опциональный WebUI без накладных расходов** — быстрый CLI, `--json` для автоматизации и logfmt-логи по умолчанию (`0` портов UI); встроенный SPA включается по команде `amnis webui enable`.

### Сознательные ограничения (Non-Goals)

- **Только KeeneticOS + Entware** — архитектура завязана на Keenetic HTTP RCI и NDM-хуки; OpenWrt и обычные Linux-дистрибутивы вне области проекта.
- **Строго AmneziaWG 3.1+ Mode A** — legacy WireGuard, AWG `<3.1`, Xray/VLESS и Shadowsocks сознательно исключены.
- **Потолок CPU на MIPSle** — на MT7621 (`KN-1011`) скорость шифрования туннеля ограничена процессором (~30–50 Мбит/с); прямой WAN идёт на полной скорости тарифа.
- **Ноль телеметрии** — Amnis никогда не отправляет аналитику и отчёты наружу.

---

## Основные команды CLI

| Команда | Назначение |
| :--- | :--- |
| `amnis setup [--cli\|--webui\|--preset file]` | Мастер настройки (CLI или Web-UI + QR) либо headless JSON-пресет. |
| `amnis status [-w\|--watch] [--json]` | Сводка состояния (туннели, multi-profile PBR, DNS, IPSet, `VmRSS`, RX/TX). |
| `amnis doctor [--json]` | Пошаговая 5-этапная самодиагностика с подсказками по исправлению. |
| `amnis probe [--trace <domain>] [--json]` | Инвентаризация роутера или трассировка домена: ULM → DNS → IPSet. |
| `amnis devices [list\|set\|reset] [--json]` | Устройства LAN и политики по MAC (`split` / `full` / `direct`). |
| `amnis webui [status\|enable\|disable\|passwd]` | Управление опциональным LAN WebUI (`br0:9780`), QR-кодом и паролем (без echo). |
| `amnis vpn [list\|inspect\|add\|set\|apply\|del\|relay]` | Управление профилями AWG 3.1+ (`inspect`, `--backend`, `--json`) и Cascade Relay. |
| `amnis ulm [catalog\|list\|add-list\|add-domain\|sync\|update]` | Управление 13 встроенными и своими/внешними списками (`--bypass`, GitHub URL), доменами/CIDR и OTA-фидом. |
| `amnis dns [list\|add\|del\|doh\|quic] [--json]` | Управление доверенными DoH-серверами, `ForceDoH` и VPN-блокировкой QUIC (`UDP/443`). |
| `amnis start \| stop \| restart \| pause \| resume` | Управление демоном и фоновым сервисом `S96amnis`. |
| `amnis logs [-q\|--queries] [-r\|--resources] [--level]` | Просмотр системных логов (с фильтром по уровню), DNS-запросов или метрик ресурсов. |
| `amnis update [--check] [--version vX.Y.Z] [--force]` | OTA-обновление с проверкой SHA-256 и откатом `.bak`. |
| `amnis collect [-o <file.tar.gz>]` | Сбор обезличенного (`[REDACTED]`) диагностического архива. |
| `amnis uninstall [--full] [--yes]` | Безопасное удаление с подтверждением и (`--full`) откатом снимка роутера. |

---

## Документация и лицензия

Документация: [amnisproject.github.io/amnis/ru/](https://amnisproject.github.io/amnis/ru/) (RU) · [amnisproject.github.io/amnis](https://amnisproject.github.io/amnis) (EN) · [История изменений](CHANGELOG.md) · [Безопасность](SECURITY.md) · [Лицензия MIT](LICENSE).

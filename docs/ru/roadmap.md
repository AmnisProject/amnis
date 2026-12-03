---
description: "История вех и дорожная карта развития Amnis."
---

# Дорожная карта Amnis

## Завершённые этапы (`v1.0.0` – `v1.2.0` GA)

- **Фазы 1–6 (Ядро, RCI, Netlink и AWG 3.1+ Mode A):** Чистая архитектура (`internal/core` vs `internal/platform`), прямой HTTP RCI (`127.0.0.1:79`), строгий мандат AmneziaWG 3.1+ Mode A (нативный `nwg0` на KeeneticOS 5.2+ и `amneziawg-go` `awg0` на 4.x–5.1), DNS микро-прокси (`:9753`), Netlink `hash:net` IPSet, Split Wi-Fi (`br2`), 66-часовой soak-тест без утечек на `KN-1011` (`mipsle` softfloat).
- **Фаза 7 (Мультипрофильный PBR и Entware `.ipk`):** До 16 таблиц маршрутизации (`100..115`, `CONNMARK 0x64..0x73/0xff`), системный провайдер (`SystemProvisioner`), нативные пакеты `.ipk` (`mipsel-3.4`, `aarch64-3.10`), OTA с проверкой SHA-256 и откатом `.bak`, watchdog свежести handshake для `awg0`, 60-часовой soak-тест на `KN-1811` (`207.3 ГБ` RX).
- **Фаза 8 (ULM 2.0 и Cascade Relay):** Декларативный каталог (`lists/catalog.yaml`), **13 кураторских встроенных списков** (включая `amnis-ru-bypass` с приоритетом `route_id=0`), пользовательские/внешние списки (`v2fly`/`dnsmasq`/Clash/GitHub `blob → raw`), независимый SHA-256 OTA-фид списков и каскадный **Relay** (для `Native`, `Userspace` и системных туннелей `Wireguard*`).
- **Фаза 9 (Control API, WebUI и политики устройств):** Встроенный опциональный Svelte 5 SPA (`75.8 КБ` gzip, RU/EN, Dark/Light/Auto, `bcrypt` + CSRF, живой SSE DNS-инспектор, 1-click OTA, автосохранение списков), Dual Wizard с QR-кодом, политики устройств по MAC (`AMNIS_DEVICES`), FastNAT-safe учёт VPN-трафика по `/proc/net/nf_conntrack` и VPN-блокировка QUIC (`AMNIS_QUIC`).
- **Фазы 10–11 (Публичный запуск `v1.0.0`):** Двуязычные README и документация (GitHub Pages `/`, `/ru/`, `/lists`, `/opkg`), публичные Docker-билдеры в GHCR (`Tailscale Go 1.27.4` + Zig CC), подписи Sigstore Cosign, SPDX SBOM и Build Provenance.
- **Релиз `v1.1.0` (Отказоустойчивость ядра, DoH и абстракция платформы):**
  - [x] **Автоматический Failover туннелей и Relay:** `FailoverController` (`relay_fallback` | `backup_profile` | `both`), защита от флаппинга, опциональный `auto_failback`, CLI (`amnis vpn failover`), API и WebUI.
  - [x] **Встроенный Go DoH RFC 8484, Private Split-DNS и Site-to-Site RFC1918:** `PlatformPaths` + AST-защита `TestNoHardcodedOptPaths`, встроенный zero-dependency DoH-клиент, `SplitZoneRouter` и маршрутизация Site-to-Site подсетей (`amnis route`) с анти-lockout проверкой LAN.
- **Релиз `v1.2.0` GA (Мультиплатформенный монорепозиторий и OpenWrt `fw4`/`nftables`):**
  - [x] **Цель OpenWrt (`cmd/amnis-wrt/`):** второй бинарник в том же монорепозитории (**88.1%** общего Go-кода, единый `internal/cli/` и **100%** общий адаптивный Svelte 5 WebUI `75.8 КБ` gzip) поверх изолированной `table inet amnis` (`nft -f -`, `procd`, `ubus`/DHCP/ARP, совместимость с `fw4 flow_offloading=1` и `mwan3`/`SQM`) с compile-time AST-изоляцией (`TestPlatformIsolation`).
  - [x] **Полная валидация и CI/CD (34 артефакта):** подтверждено на Proxmox VE (`128 МБ RAM`) на **OpenWrt `23.05.5` (`opkg`), `24.10.8` (`opkg` + живой OTA) и `25.12.6` (`apk`)** (`10/10 E2E`, `VmRSS 11.9–16.0 МБ`, `doctor 5/5`) и на **Keenetic KN-1811 Ultra** (`v1.2.0` GA OTA + `doctor 5/5`).

---

## Планы развития

- [ ] Расширенный экспорт длительных soak-метрик из `amnis-testbench`.
- [ ] Дополнительные целевые профили и расширенная телеметрия мультитуннельного Failover.

---

## Смотрите также
- [Полная английская дорожная карта (EN)](/roadmap)
- [Установка и настройка Amnis на OpenWrt (`fw4` / `nftables`)](how-to/openwrt-setup.md)
- [Архитектура Amnis](explanation/amnis-architecture.md)
- [Установка Entware на Keenetic](how-to/entware-setup.md)

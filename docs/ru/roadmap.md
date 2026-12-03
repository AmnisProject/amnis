---
description: "История вех и дорожная карта развития Amnis."
---

# Дорожная карта Amnis

## Завершённые этапы (`v1.0.0` GA)

- **Фазы 1–6 (Ядро, RCI, Netlink и AWG 3.1+ Mode A):** Чистая архитектура (`internal/core` vs `internal/platform`), прямой HTTP RCI (`127.0.0.1:79`), строгий мандат AmneziaWG 3.1+ Mode A (нативный `nwg0` на KeeneticOS 5.2+ и `amneziawg-go` `awg0` на 4.x–5.1), DNS микро-прокси (`:9753`), Netlink `hash:net` IPSet, Split Wi-Fi (`br2`), 66-часовой soak-тест без утечек на `KN-1011` (`mipsle` softfloat).
- **Фаза 7 (Мультипрофильный PBR и Entware `.ipk`):** До 16 таблиц маршрутизации (`100..115`, `CONNMARK 0x64..0x73/0xff`), системный провайдер (`SystemProvisioner`), нативные пакеты `.ipk` (`mipsel-3.4`, `aarch64-3.10`), OTA с проверкой SHA-256 и откатом `.bak`, watchdog свежести handshake для `awg0`, 60-часовой soak-тест на `KN-1811` (`207.3 ГБ` RX).
- **Фаза 8 (ULM 2.0 и Cascade Relay):** Декларативный каталог (`lists/catalog.yaml`), **13 кураторских встроенных списков** (включая `amnis-ru-bypass` с приоритетом `route_id=0`), пользовательские/внешние списки (`v2fly`/`dnsmasq`/Clash/GitHub `blob → raw`), независимый SHA-256 OTA-фид списков и каскадный **Relay** (для `Native`, `Userspace` и системных туннелей `Wireguard*`).
- **Фаза 9 (Control API, WebUI и политики устройств):** Встроенный опциональный Svelte 5 SPA (`72 КБ` gzip, RU/EN, Dark/Light/Auto, `bcrypt` + CSRF, живой SSE DNS-инспектор, 1-click OTA, автосохранение списков), Dual Wizard с QR-кодом, политики устройств по MAC (`AMNIS_DEVICES`), FastNAT-safe учёт VPN-трафика по `/proc/net/nf_conntrack` и VPN-блокировка QUIC (`AMNIS_QUIC`).
- **Фазы 10–11 (Публичный запуск `v1.0.0`):** Двуязычные README и документация (GitHub Pages `/`, `/ru/`, `/lists`, `/opkg`), публичные Docker-билдеры в GHCR (`Tailscale Go 1.27.4` + Zig CC), подписи Sigstore Cosign, SPDX SBOM и Build Provenance.

---

## Планы после `v1.0.0`

### `v1.1` — Отказоустойчивость ядра и абстракция платформы
- [ ] **Автоматический Failover туннелей и Relay:** переключение `Primary -> Backup VPN` и `Direct <-> Relay` при устойчивом отказе handshake/пробы.
- [ ] **Встроенный Go DoH, Private Split-DNS и абстракция `RouterPlatform`:** выделение `PlatformPaths` / `RouterPlatform` (изоляция Keenetic RCI/`iptables`), встроенный zero-dependency Go DoH-клиент, приватные зоны Split-DNS и явная маршрутизация Site-to-Site подсетей RFC1918.

### `v1.2-beta` — Поддержка OpenWrt (`cmd/amnis-wrt/`)
- [ ] **Второй бинарник в этом же монорепо (`cmd/amnis-wrt/`):** 100% общее ядро (`internal/core/*`, `web/`, `lists/`, `pkg/parsers/`) поверх нативного `fw4` / `nftables` (`inet amnis`, interval sets, `procd`, `ubus`) с compile-time AST-изоляцией от Keenetic. Таргет: чистый OpenWrt 23.05/24.10+ (≥ 128 МБ RAM, ≥ 32–40 МБ flash).
- [ ] Расширенный экспорт длительных soak-метрик из `amnis-testbench`.

---

## Смотрите также
- [Полная английская дорожная карта (EN)](/roadmap)
- [Архитектура Amnis](explanation/amnis-architecture.md)
- [Установка Entware на Keenetic](how-to/entware-setup.md)

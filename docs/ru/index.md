---
layout: home

hero:
  name: AMNIS
  text: Выборочная маршрутизация и AmneziaWG 3.1+ для Keenetic и OpenWrt
  tagline: Единый Go-демон (~15–19 МБ RAM) с DNS микро-прокси, IPSet / fw4 nftables PBR, политиками устройств по MAC и общим опциональным Svelte 5 WebUI (75.8 КБ gzip).
  image:
    light: /logo-mark-light.svg
    dark: /logo-mark.svg
    alt: Amnis
  actions:
    - theme: brand
      text: Установка на Keenetic
      link: /ru/how-to/installation-and-setup
    - theme: brand
      text: Установка на OpenWrt
      link: /ru/how-to/openwrt-setup
    - theme: alt
      text: Архитектура
      link: /ru/explanation/amnis-architecture
    - theme: alt
      text: Справочник CLI
      link: /ru/reference/cli-and-config-spec

features:
  - icon: 🛡️
    title: AmneziaWG 3.1+ Mode A, Relay и Failover
    details: Нативные ядерные туннели KeeneticOS 5.2+ (nwg0), системные туннели (SystemProvisioner) или встроенный amneziawg-go (awg0 + watchdog) на Keenetic 4.x–5.1 и OpenWrt 23.05–25.12+, плюс Cascade Relay и HA-резервирование.
  - icon: ⚡
    title: Мультиплатформенный минимализм
    details: Статические бинарники Go 1.27.5 / Tailscale Go 1.27.5 для MIPSle softfloat, ARMv7, ARM64 и AMD64 (~12–19 МБ VmRSS). Сохраняет MediaTek PPE/HWNAT на Keenetic и fw4 flow_offloading=1 на OpenWrt.
  - icon: 🧭
    title: ULM 2.0, встроенный DoH и синхронный DNS
    details: UDP+TCP DNS микро-прокси (:9753) с Radix-деревом, встроенный Go DoH RFC 8484, Split-DNS зоны, 13 кураторских списков (включая amnis-ru-bypass), внешние списки (v2fly/dnsmasq/Clash/GitHub) и L3 CIDR.
  - icon: 🧩
    title: Два Data Plane (IPSet и fw4 nftables)
    details: До 16 таблиц маршрутизации (0x64..0x73/0xff, совместимо с mwan3/SQM), Netlink hash:net IPSet + iptables на Keenetic или изолированная атомарная table inet amnis на OpenWrt, MAC-политики, FastNAT-safe учёт и BlockQUIC.
  - icon: 🖥️
    title: Единый опциональный WebUI (75.8 КБ gzip)
    details: Адаптивный под платформу Svelte 5 SPA (RU + EN, Dark/Light/Auto, LAN-only :9780, bcrypt + CSRF, живой SSE DNS-инспектор с 1-click фиксом домена, 1-click OTA и QR-мастер). Выключен по умолчанию — 0 портов, 0 лишней RAM.
  - icon: 🔒
    title: Защита от утечек и чистый откат
    details: Anti-blackhole перехват DNS, удаление DNS провайдера, принудительный DoH, блокировка AAAA/IPv6, OTA-обновления с проверкой SHA-256 и откатом .bak, чистое удаление без хвостов на обеих платформах.
---

## Быстрый старт

### Keenetic (Entware · MIPSle и ARM64)

Если на роутере ещё нет Entware — начните с [пошаговой инструкции по установке Entware (USB и встроенная память)](/ru/how-to/entware-setup).

```sh
curl -fsSL https://raw.githubusercontent.com/AmnisProject/amnis/main/scripts/install.sh | sh
amnis setup
```

### OpenWrt (`23.05` / `24.10` / `25.12+` · `fw4` / `nftables` · `x86_64` / `arm64` / `armv7` / `mipsel`)

Подробное руководство: [Установка и настройка Amnis на OpenWrt](/ru/how-to/openwrt-setup).

```sh
wget -qO- https://raw.githubusercontent.com/AmnisProject/amnis/main/scripts/install-openwrt.sh | sh
amnis setup
```

<div style="display: grid; gap: 16px; margin: 20px 0;">
  <img src="/cli-preview.svg" alt="Превью Amnis CLI" style="width: 100%; border-radius: 12px;" />
  <img src="/webui-desktop-ru.png" alt="Десктопный Dashboard встроенного Svelte 5 WebUI Amnis на русском" style="width: 100%; border-radius: 12px;" />
  <div style="display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 16px; max-width: 720px; margin: 0 auto;">
    <img src="/webui-mobile-dashboard-ru.png" alt="Мобильный PWA Dashboard Amnis" style="width: 100%; border-radius: 16px;" />
    <img src="/webui-mobile-dns-ru.png" alt="Мобильный PWA DNS-инспектор Amnis" style="width: 100%; border-radius: 16px;" />
  </div>
</div>

## Карта документации

| Раздел | С чего начать |
| :--- | :--- |
| **Руководства (How-To)** | [Keenetic: Установка Entware](/ru/how-to/entware-setup) · [Keenetic: Установка Amnis](/ru/how-to/installation-and-setup) · [OpenWrt: Установка Amnis (fw4)](/ru/how-to/openwrt-setup) · [CI/CD и разработка (EN)](/how-to/amnis-development-pipeline) · [Валидация Keenetic (EN)](/how-to/hardware-validation-pipeline) · [Стенд OpenWrt на PVE (EN)](/how-to/openwrt-pve-validation-lab) |
| **Объяснения (Explanation)** | [Архитектура Amnis](/ru/explanation/amnis-architecture) · [Оркестрация PBR (EN)](/explanation/ironclad-pbr-orchestration) · [Манифест ULM (EN)](/explanation/ulm-manifesto) · [ADR-0001: Цель OpenWrt (EN)](/adr/0001-openwrt-monorepo-target) |
| **Справочник (Reference)** | [Команды CLI и amnis.json](/ru/reference/cli-and-config-spec) · [Ядро DNS (EN)](/reference/ironclad-dns-core-spec) · [Спецификация RCI (EN)](/reference/keenetic-rci-ultimate-spec) · [Стандарт MIPS (EN)](/reference/mips-compatibility-standard) |
| **Исследования (Research)** | [Профили железа (EN)](/research/hardware-profiles) · [Анализ ТСПУ и AWG 3.1+ (EN)](/research/tspu-and-awg31-analysis) · [Аппаратный offload PPE/WED (EN)](/research/hardware-acceleration-ppe-wed) |
| **Проект** | [Дорожная карта](/ru/roadmap) · [AGENTS.md](https://github.com/AmnisProject/amnis/blob/main/AGENTS.md) · [Безопасность](https://github.com/AmnisProject/amnis/blob/main/SECURITY.md) |

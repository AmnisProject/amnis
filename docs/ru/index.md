---
layout: home

hero:
  name: AMNIS
  text: Выборочная маршрутизация и AmneziaWG 3.1+ для Keenetic
  tagline: Единый Go-демон (~18 МБ RAM) с DNS микро-прокси, Netlink IPSet, политиками устройств по MAC и опциональным Svelte 5 WebUI (72 КБ gzip).
  image:
    light: /logo-mark-light.svg
    dark: /logo-mark.svg
    alt: Amnis
  actions:
    - theme: brand
      text: Установка Entware
      link: /ru/how-to/entware-setup
    - theme: alt
      text: Установка Amnis
      link: /ru/how-to/installation-and-setup
    - theme: alt
      text: Архитектура
      link: /ru/explanation/amnis-architecture
    - theme: alt
      text: Справочник CLI
      link: /ru/reference/cli-and-config-spec

features:
  - icon: 🛡️
    title: AmneziaWG 3.1+ Mode A и Cascade Relay
    details: Нативные ядерные туннели KeeneticOS 5.2+ (nwg0), существующие системные туннели (SystemProvisioner) или встроенный amneziawg-go (awg0 + watchdog handshake) с опциональным Cascade Relay.
  - icon: ⚡
    title: Встроенная память (без USB-флешки)
    details: Собран Go 1.27.4 и Tailscale Go 1.27.4 для MIPSle softfloat и ARM64 Kernel 4.9. Помещается во внутренний flash и сохраняет аппаратное ускорение MediaTek PPE/HWNAT для прямого WAN.
  - icon: 🧭
    title: ULM 2.0 и синхронный DNS микро-прокси
    details: UDP+TCP DNS микро-прокси (:9753) с Radix-деревом, 13 встроенными списками (включая amnis-ru-bypass), своими/внешними списками (v2fly/dnsmasq/Clash/GitHub), L3 CIDR Netlink и SHA-256 OTA-фидом.
  - icon: 🧩
    title: Политики устройств и FastNAT-safe учёт
    details: До 16 таблиц маршрутизации (0x64..0x73/0xff), обнаружение клиентов RCI hotspot, MAC-политики Split/Full/Direct (xt_mac + IPSet fallback), учёт VPN-трафика через nf_conntrack и блок QUIC в VPN (AMNIS_QUIC).
  - icon: 🖥️
    title: Опциональный WebUI (72 КБ gzip)
    details: Встроенный Svelte 5 SPA (RU + EN, Dark/Light/Auto, br0:9780, bcrypt + CSRF, живой SSE DNS-инспектор с 1-click фиксом домена, 1-click OTA и QR-мастер). Выключен по умолчанию — 0 портов, 0 лишней RAM.
  - icon: 🔒
    title: Защита от утечек и чистый откат
    details: Удаление DNS провайдера, принудительный DoH, блокировка AAAA/IPv6, OTA-обновления с проверкой SHA-256 и откатом .bak, а также возврат снимка роутера при удалении.
---

## Быстрый старт

Если на роутере ещё нет Entware — начните с [пошаговой инструкции по установке Entware (USB и встроенная память, ARM64 / MIPSle)](/ru/how-to/entware-setup).

```sh
curl -fsSL https://raw.githubusercontent.com/AmnisProject/amnis/main/scripts/install.sh | sh
amnis setup
```

<div style="display: grid; gap: 16px; margin: 20px 0;">
  <img src="/cli-preview.svg" alt="Превью Amnis CLI" style="width: 100%; border-radius: 12px;" />
  <img src="/webui-preview-ru.svg" alt="Превью встроенного Svelte 5 WebUI Amnis на русском" style="width: 100%; border-radius: 12px;" />
</div>

## Карта документации

| Раздел | С чего начать |
| :--- | :--- |
| **Руководства (How-To)** | [Установка Entware (USB / Встроенная память)](/ru/how-to/entware-setup) · [Установка и настройка Amnis](/ru/how-to/installation-and-setup) · [CI/CD и разработка (EN)](/how-to/amnis-development-pipeline) · [Валидация на железе (EN)](/how-to/hardware-validation-pipeline) |
| **Объяснения (Explanation)** | [Архитектура Amnis](/ru/explanation/amnis-architecture) · [Оркестрация PBR (EN)](/explanation/ironclad-pbr-orchestration) · [Манифест ULM (EN)](/explanation/ulm-manifesto) |
| **Справочник (Reference)** | [Команды CLI и amnis.json](/ru/reference/cli-and-config-spec) · [Ядро DNS (EN)](/reference/ironclad-dns-core-spec) · [Спецификация RCI (EN)](/reference/keenetic-rci-ultimate-spec) · [Стандарт MIPS (EN)](/reference/mips-compatibility-standard) |
| **Исследования (Research)** | [Профили железа (EN)](/research/hardware-profiles) · [Анализ ТСПУ и AWG 3.1+ (EN)](/research/tspu-and-awg31-analysis) · [Аппаратный offload PPE/WED (EN)](/research/hardware-acceleration-ppe-wed) |
| **Проект** | [Дорожная карта](/ru/roadmap) · [AGENTS.md](https://github.com/AmnisProject/amnis/blob/main/AGENTS.md) · [Безопасность](https://github.com/AmnisProject/amnis/blob/main/SECURITY.md) |

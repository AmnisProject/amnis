---
description: "Пошаговая инструкция по установке, настройке, интеграции с fw4/nftables, OTA-обновлению и диагностике Amnis на OpenWrt 23.05, 24.10 и 25.12+."
---

# Установка и настройка Amnis на OpenWrt (`fw4` / `nftables`)

Это руководство описывает развёртывание **Amnis (`cmd/amnis-wrt`)** на роутерах под управлением **OpenWrt `23.05`**, **`24.10`** и **`25.12+`** с фаерволом `fw4` (`nftables`) и системой инициализации `procd`. Если у вас роутер **Keenetic (Entware)** — перейдите к [инструкции для Keenetic](installation-and-setup.md).

---

## 1. Требования и поддерживаемые архитектуры

| Требование | Поддерживаемая конфигурация |
| :--- | :--- |
| **Версия OpenWrt** | **`23.05`**, **`24.10`**, **`25.12+`** с **`fw4` (`nftables`)** и `procd` (устаревшие OpenWrt ≤ `21.02` на `fw3`/`iptables` не поддерживаются) |
| **Оперативная память** | **≥ 128 МБ RAM** (фактическое потребление `VmRSS`: `~12–16 МБ` на версиях `23.05`–`25.12`) |
| **Свободное место (Flash)** | **≥ 25–32 МБ** (для `/usr/sbin/amnis`, встроенного `/usr/bin/amneziawg-go` и кэша списков ULM) |
| **Системные пакеты** | `kmod-tun`, `ca-bundle`, `curl` (и `nftables-json` на `opkg` — устанавливаются установщиком автоматически) |
| **Протокол VPN** | **Строго AmneziaWG 3.1+ Mode A** (`HeaderProtectionKey`, `ContentPaddingAddition`, `RandomTrailers`, `DisableCookies`, `I1`–`I5`) — legacy WireGuard и AWG `< 3.1` отклоняются |

### Таблица архитектур (официальные артефакты `v1.2.0+`)

Узнайте архитектуру вашего роутера командой `uname -m`:

| `uname -m` | Архитектура OpenWrt | Архив `.tar.gz` | Пакет `.ipk` (`opkg`) |
| :--- | :--- | :--- | :--- |
| `x86_64` | `x86_64` | `amnis-wrt_<ver>_linux_amd64.tar.gz` | `amnis_<ver>_x86_64.ipk` |
| `aarch64` | `aarch64_generic` | `amnis-wrt_<ver>_linux_arm64.tar.gz` | `amnis_<ver>_aarch64_generic.ipk` |
| `armv7l` | `arm_cortex-a7_neon-vfpv4` | `amnis-wrt_<ver>_linux_armv7.tar.gz` | `amnis_<ver>_arm_cortex-a7_neon-vfpv4.ipk` |
| `mipsel` | `mipsel_24kc` | `amnis-wrt_<ver>_linux_mipsle_softfloat.tar.gz` | `amnis_<ver>_mipsel_24kc.ipk` |

> [!TIP]
> **Примечание для OpenWrt `23.05` (EOL):** Официальный сервер `downloads.openwrt.org` может возвращать ошибку HTTP `503` для репозиториев `23.05`. Перед установкой пакетов замените домен в `/etc/opkg/distfeeds.conf` на `https://archive.openwrt.org/releases/23.05.5/...` и выполните `opkg update`.

---

## 2. Установка

Подключитесь к роутеру OpenWrt по SSH (`ssh root@192.168.1.1`) и выберите один из трёх способов установки.

### Способ A: Автоматический установщик (Рекомендуется — `opkg` и `apk`)

Одинаково работает на **OpenWrt `23.05`/`24.10` (`opkg`)** и **`25.12+` (`apk`)**. Скрипт сам доставит зависимости (`kmod-tun`, `ca-bundle`, `curl`), скачает актуальный `.tar.gz` и `checksums-openwrt.txt`, проверит **SHA-256** (fail-closed), выполнит smoke-тест и установит `/usr/sbin/amnis` + `/usr/bin/amneziawg-go`:

```sh
wget -qO- https://raw.githubusercontent.com/AmnisProject/amnis/main/scripts/install-openwrt.sh | sh
```

Либо через `curl` (можно зафиксировать конкретную версию через `AMNIS_VERSION=v1.2.0`):

```sh
curl -fsSL https://raw.githubusercontent.com/AmnisProject/amnis/main/scripts/install-openwrt.sh | sh
```

### Способ B: Официальный пакет `.ipk` (`opkg` на OpenWrt `23.05` / `24.10`)

Скачайте `.ipk` под вашу архитектуру и `checksums-openwrt.txt` со страницы [GitHub Releases](https://github.com/AmnisProject/amnis/releases/latest), сверьте контрольную сумму и установите пакет:

```sh
opkg update
opkg install kmod-tun ca-bundle curl nftables-json
sha256sum -c checksums-openwrt.txt --ignore-missing
opkg install ./amnis_<ver>_<arch>.ipk
```

### Способ C: Ручная установка из `.tar.gz` (офлайн / минимальные образы `apk`)

```sh
sha256sum -c checksums-openwrt.txt --ignore-missing
tar -xzf amnis-wrt_<ver>_linux_<arch>.tar.gz -C /tmp/amnis-pkg
install -m 0755 /tmp/amnis-pkg/amnis /usr/sbin/amnis
ln -sf /usr/sbin/amnis /usr/bin/amnis
install -m 0755 /tmp/amnis-pkg/amneziawg-go /usr/bin/amneziawg-go
```

---

## 3. Первоначальная настройка (`amnis setup`)

### Интерактивный мастер (CLI или одноразовый LAN WebUI + QR)

```sh
amnis setup
```

Выберите **`[1] Нативный ANSI CLI`** или **`[2] Одноразовый LAN Web-UI + QR`** (`http://<IP-br-lan>:9780`). Мастер проведёт по 4 шагам:
1. Выбор LAN-моста (по умолчанию **`br-lan`**).
2. Импорт конфига **AmneziaWG 3.1+ Mode A** (вставка текста, загрузка файла или путь в `/etc/amnis/vpn/`).
3. Выбор кураторских списков ULM 2.0 (например, `amnis-ai-dev`, `amnis-youtube`, `amnis-telegram`, `amnis-ru-bypass`, `custom-local`).
4. Подтверждение харденинга DNS/IPv6 (`force_doh: true` автоматически включает **встроенный Go DoH RFC 8484** внутри Amnis; `disable_ipv6: true` режет утечки `AAAA`).

### Автоматическая настройка без интерактива (`--preset`)

Удобно для скриптов развёртывания, лабораторных стендов и восстановления после перепрошивки:

```sh
mkdir -p /etc/amnis/vpn
cat <<'EOF' > /etc/amnis/preset.json
{
  "bridge": "br-lan",
  "vpn_profile": "/etc/amnis/vpn/awg31.conf",
  "ulm_providers": ["amnis-ai-dev", "amnis-youtube", "amnis-telegram", "amnis-ru-bypass", "custom-local"],
  "disable_ipv6": true,
  "force_doh": true,
  "local_dns_upstream": "127.0.0.1:53"
}
EOF
amnis setup --preset /etc/amnis/preset.json
```

Команда `amnis setup` сама создаст и включит нативный сервис **`procd`** (`/etc/init.d/amnis`), добавит include-хук `fw4` (`/usr/share/nftables.d/chain-pre/forward/100-amnis-vpn.nft`), запустит демон и проверит работу DNS и туннеля.

---

## 4. Как Amnis интегрируется с OpenWrt (`fw4`, `procd`, DNS)

- **Изолированная таблица `table inet amnis`:** Amnis никогда не переписывает правила `table inet fw4`. Все изменения применяются атомарно через `nft -f -`, поэтому `fw4 reload` не ломает маршрутизацию и сеты Amnis.
- **8-битная маска меток (`& 0xff`):** Amnis использует только младшие 8 бит `ct mark`/`meta mark` (`0x64..0x73/0xff`), оставляя старшие 24 бита свободными для **`mwan3`** и **`SQM` (`cake`/`fq_codel`)**.
- **Совместимость с Flow Offloading (`flow_offloading=1`):** Файл `/usr/share/nftables.d/chain-pre/forward/100-amnis-vpn.nft` пропускает помеченный VPN-трафик (`meta mark & 0xff != 0`) до правила `flow offload @ft` внутри `fw4`. Прямой WAN остаётся на ускорении, а VPN-соединения не обходят туннель.
- **Anti-Blackhole перехват DNS:** Amnis включает `net.ipv4.conf.<bridge>.route_localnet=1` и перенаправляет LAN UDP/TCP `:53` на `127.0.0.1:9753` внутри `table inet amnis`. При `amnis stop` таблица удаляется за `<10 мс`, мгновенно возвращая клиентов к штатному `dnsmasq` без обрыва DNS.
- **Встроенный DoH RFC 8484 + локальные зоны:** Внешние запросы шифруются через встроенный Go DoH (Cloudflare / Quad9 / Google) без сторонних пакетов вроде `https-dns-proxy`, а `.lan` и корпоративные Split-DNS зоны (`amnis dns zone add`) уходят на `127.0.0.1:53` или корпоративный DNS за туннелем.
- **Нативные политики по MAC и список устройств:** Режимы `split` / `full` / `direct` работают через нативные сеты `ether saddr` в `nftables` (модуль `xt_mac` не требуется). Имена клиентов подтягиваются через `ubus call luci-rpc getHostHints` с автоматическим откатом на `/tmp/dhcp.leases` + `/proc/net/arp` (работает даже на минимальных образах без LuCI).

---

## 5. Проверка работы, CLI и WebUI

```sh
amnis doctor                     # 5-этапная диагностика (Демон, AWG, nftables/PBR, DNS, Egress)
amnis status                     # Живая сводка (VmRSS, awg0, маршруты, nft-сеты, трафик)
amnis probe --trace chatgpt.com  # Трассировка домена: ULM -> DNS -> nft set -> PBR
nft list table inet amnis        # Просмотр атомарных правил и интервалов nftables
amnis devices list               # Список LAN-устройств (ubus / DHCP / ARP)
```

### Встроенный WebUI (`77.5 КБ` gzip · PWA · выключен по умолчанию) и нативный LuCI Launcher

```sh
amnis webui enable               # Включить LAN-only WebUI на http://<IP-br-lan>:9780 (выведет QR)
amnis webui passwd               # Сменить пароль WebUI (bcrypt, ввод скрыт)
amnis webui disable              # Остановить сервер (0 открытых портов, 0 лишней RAM)
```

- **Нативный LuCI Launcher (`Services → Amnis`):** На роутерах OpenWrt с установленным LuCI Amnis автоматически регистрирует лёгкий декларативный пункт меню **Services → Amnis** (`~4 КБ`, без Lua; на headless-образах без LuCI безопасно пропускается). На странице отображаются статус/PID `procd`, кнопки Start/Restart/Stop и кнопка **Open Amnis WebUI**, открывающая `:9780` в новой вкладке (`noopener,noreferrer` — сохраняет `X-Frame-Options: DENY` и исключает Mixed Content при HTTPS LuCI). ACL `rpcd` минимален (`service.list`, `rc.list`, `rc.init` и чтение строго `/var/run/amnis-webui.port`, без доступа к `/etc/amnis/amnis.json`).
- **Установка как PWA:** Встроенный WebUI содержит Web App Manifest, фирменные иконки и Zero-Trust Service Worker (`/api/*` строго `NetworkOnly`) — панель можно добавить на главный экран смартфона или ПК.

> [!NOTE]
> На OpenWrt работает тот же единый Svelte 5 WebUI, что и на Keenetic: интерфейс автоматически подстраивается под платформу (скрывает специфичный для Keenetic Split Wi-Fi `br2`, подставляет `br-lan` и показывает статистику сетов `nftables`).

---

## 6. OTA-обновление и чистое удаление

### Безопасное OTA-обновление с проверкой SHA-256

```sh
amnis update --check             # Проверить наличие новой версии без установки
amnis update                     # Скачать amnis-wrt_<ver>_<arch>.tar.gz, сверить checksums-openwrt.txt, перезапустить procd
amnis update --version v1.2.0    # Установить конкретный релиз
```

### Полное удаление без «хвостов»

```sh
amnis uninstall --full           # Остановит procd, удалит table inet amnis, хук fw4, LuCI launcher, /etc/init.d/amnis, бинарники и конфиг
```

---

## 7. Решение проблем и практические заметки

| Симптом | Причина | Решение |
| :--- | :--- | :--- |
| **`uclient-fetch` зависает при скачивании с GitHub Releases** | Штатный `uclient-fetch` в OpenWrt может зависать на 302-редиректах `objects.githubusercontent.com`. | Установите `curl` и `ca-bundle` (`opkg install curl ca-bundle` или `apk add curl ca-bundle`) и повторите `install-openwrt.sh`. |
| **`opkg update` выдаёт HTTP `503` на OpenWrt `23.05`** | Репозитории OpenWrt `23.05` перенесены в архив после окончания поддержки (EOL). | Замените `downloads.openwrt.org` на `archive.openwrt.org` в `/etc/opkg/distfeeds.conf`. |
| **`amnis doctor [2/5]` падает с ошибкой устройства `tun`** | Не установлен модуль ядра `kmod-tun`. | Выполните `opkg install kmod-tun` (или `apk add kmod-tun`) и `amnis restart`. |
| **DNS-запросы из LAN не проходят при запущенном демоне** | Сторонний скрипт сбросил `route_localnet=1`. | Выполните `amnis restart` или `sysctl -w net.ipv4.conf.br-lan.route_localnet=1`, проверьте `nft list chain inet amnis dns_dstnat`. |
| **VPN-трафик обходит `awg0` при включённом `flow_offloading=1`** | Удалён include-файл `fw4` после обновления системы. | Убедитесь, что существует `/usr/share/nftables.d/chain-pre/forward/100-amnis-vpn.nft`, затем выполните `fw4 reload && amnis restart`. |
| **Нужно воспроизвести стенд для тестов перед продом** | — | См. [OpenWrt Multi-Version PVE Validation Lab (EN)](/how-to/openwrt-pve-validation-lab) — пошаговый стенд на `128 МБ RAM` (`23.05` / `24.10` / `25.12`). |

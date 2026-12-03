# Установка и настройка Amnis на Keenetic (Entware)

Пошаговое руководство по установке, первичной настройке, обновлению и чистому удалению **Amnis (`cmd/amnis`)** на роутере **Keenetic** с Entware (`/opt`). Если у вас роутер на **OpenWrt (`23.05` / `24.10` / `25.12+` · `fw4`/`nftables`)** — перейдите к отдельному [руководству по установке Amnis на OpenWrt](openwrt-setup.md).

---

## 1. Требования

- **Роутер:** Keenetic с установленным Entware в `/opt` (MIPSle `MT7621` или ARM64 `MT7622`/`MT7981`/`MT7986`). Если Entware ещё не установлен — начните с [инструкции по установке Entware (USB и встроенная память, ARM64 / MIPSle)](entware-setup.md).
- **Прошивка:**
  - **KeeneticOS 5.2+:** нативные ядерные туннели AmneziaWG 3.1+ Mode A через RCI (`nwgX`) либо привязка существующего системного туннеля (`Wireguard*`).
  - **KeeneticOS 4.x – 5.1:** встроенный userspace `amneziawg-go` v3.1+ Mode A (`awg0` через `/dev/net/tun`).
- **VPN-профиль:** валидный профиль **AmneziaWG 3.1+ Mode A** (`.conf` или строка `vpn://`). Устаревшие WireGuard и AWG `< 3.1` (`1.0`/`1.5`/`2.0`) намеренно отклоняются.
- **Доступ по SSH:** Entware SSH (по умолчанию порт `222`).

---

## 2. Установка

### Вариант A: Автоматический установщик с проверкой SHA-256 (рекомендуется)

Подключитесь к роутеру по SSH (`ssh root@192.168.1.1 -p 222`) и выполните:

```sh
curl -fsSL https://raw.githubusercontent.com/AmnisProject/amnis/main/scripts/install.sh | sh
```

Что делает `install.sh`:
1. Автоматически определяет архитектуру (`linux_mipsle_softfloat`, `linux_arm64` или `linux_amd64`).
2. Проверяет конфликтующие установки **KVAS** (предлагает аккуратное удаление в интерактивном режиме; в неинтерактивном — пропускает, если не передан `--purge-kvas`).
3. Ставит недостающие пакеты Entware (`iptables`, `ipset`, `libipset`, `ca-bundle`, `curl`) и подгружает `tun.ko`, если отсутствует `/dev/net/tun`.
4. Скачивает архив релиза и `checksums-<arch>.txt` во временную директорию и проверяет **SHA-256 (fail-closed)**.
5. Атомарно устанавливает `/opt/sbin/amnis` (симлинк `/opt/bin/amnis`) и верифицированный `/opt/bin/amneziawg-go` v3.1+.
6. Запускает интерактивный мастер `amnis setup`.

### Вариант B: Нативный пакет Entware `.ipk`

Скачайте `.ipk` вашей архитектуры (`mipsel-3.4` или `aarch64-3.10`) из [GitHub Releases](https://github.com/AmnisProject/amnis/releases), проверьте SHA-256 и установите через `opkg`:

```sh
opkg install amnis_<version>_aarch64-3.10.ipk
amnis setup
```

---

## 3. Мастер настройки Dual Wizard (`amnis setup`)

`amnis setup` предлагает два равноценных режима на выбор:
- **`[1]` Нативный ANSI CLI** — быстрый 4-шаговый мастер в терминале (WebUI остаётся выключенным: `0` открытых портов и `0` лишней RAM).
- **`[2]` Локальный WebUI (`br0:9780`)** — запускает встроенный Svelte 5 SPA (`75.8 КБ` gzip, RU/EN, Dark/Light/Auto, мобильная вёрстка) с одноразовым токеном и выводит **компактный QR-код прямо в терминале**, чтобы завершить настройку со смартфона.

Оба режима работают через единое ядро (`internal/core/setup/`):

1. **Аудит системы и сегмент сети:**
   - Проверка версии KeeneticOS, компонентов DoH, готовности AWG 3.1 и конфликтов KVAS.
   - Выбор **`[1]` Основная домашняя сеть (`br0`)** или **`[2]` Отдельный Split Wi-Fi (`br2`)** (автоматически создаёт сегмент с отдельным SSID, паролем WPA2 и подсетью, сохраняя доступ к домашней LAN через RFC1918 bypass).
2. **Профиль AmneziaWG 3.1+ Mode A и опциональный Cascade Relay:**
   - Выбор `.conf` из `/opt/etc/amnis/vpn/`, привязка существующего системного туннеля KeeneticOS 5.2+ (`SystemProvisioner`) либо вставка `vpn://` / `[Interface]` напрямую (поля каскада AmneziaVPN 5.1.1.10+ подхватываются автоматически).
3. **Списки разблокировки и исключений ULM 2.0:**
   - Выбор из **13 кураторских встроенных списков** (`amnis-ai-dev`, `amnis-dev-tools`, `amnis-youtube`, `amnis-music`, `amnis-telegram` L7+L3, `amnis-discord`, `amnis-meta`, `amnis-x`, `amnis-ru-bypass` с `route_id=0`, плюс категории streaming/calls/social/gaming и внешние списки).
4. **Харденинг роутера и запуск:**
   - Блокировка IPv6 и вырезание `AAAA`-записей (рекомендуется: `Y`).
   - Принудительный доверенный DoH и отключение DNS провайдера (рекомендуется: `Y`).
   - Опционально: адрес локального DNS-апстрима (например, AdGuard Home `192.168.1.2:5353`).
   - Сохранение `/opt/etc/amnis/amnis.json`, установка хука `/opt/etc/ndm/netfilter.d/100-amnis-dns` и init-скрипта `/opt/etc/init.d/S96amnis`, запуск демона.

---

## 4. Автоматическая установка по пресету (`preset.json`)

```sh
amnis setup --preset /opt/etc/amnis/preset.json
# или через stdin:
cat preset.json | amnis setup --stdin-json
```

Пример `preset.json`:

```json
{
  "bridge": "br0",
  "vpn_profile": "my-awg31.conf",
  "ulm_providers": ["amnis-ai-dev", "amnis-youtube", "amnis-telegram", "amnis-ru-bypass", "custom-local"],
  "disable_ipv6": true,
  "force_doh": true,
  "local_dns_upstream": ""
}
```

---

## 5. Проверка работы, обновления и удаление

### Диагностика и управление
```sh
amnis status                    # Мгновенная сводка (-w для автообновления каждые 2с)
amnis doctor                    # 5-этапная E2E-проверка: PID, AWG, PBR, DNS :9753, выход
amnis probe --trace chatgpt.com # Трассировка домена: ULM -> DNS -> IPSet -> маршрут
amnis devices list              # Клиенты LAN, MAC-политики (split/full/direct) и VPN-трафик
amnis dns quic on               # Опционально: блок UDP/443 QUIC в VPN (фикс SmartTube / AndroidTV)
amnis webui enable              # Опционально: включить локальный WebUI (br0:9780) + QR
```

### Обновление по воздуху (OTA)
```sh
amnis update                    # Скачивает последний релиз, проверяет SHA-256, обновляет и перезапускает
amnis update --version v1.2.0
```

### Чистое удаление
```sh
amnis uninstall         # Останавливает демон, чистит iptables/PBR/NDM-хуки, сохраняет конфиг
amnis uninstall --full  # То же + удаляет /opt/etc/amnis, /opt/var/amnis и откатывает снимок роутера
```

## Смотрите также
- [Установка и настройка Amnis на OpenWrt (`fw4` / `nftables`)](openwrt-setup.md)
- [Установка Entware на Keenetic (USB и встроенная память)](entware-setup.md)
- [Справочник команд CLI и amnis.json](../reference/cli-and-config-spec.md)
- [Архитектура Amnis](../explanation/amnis-architecture.md)

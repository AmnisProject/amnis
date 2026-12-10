#!/bin/sh
# Copyright (c) 2026 Amnis Project
# SPDX-License-Identifier: AGPL-3.0-only
# -----------------------------------------------------------------------------
# Build a native Entware/opkg .ipk package for Keenetic routers (mipsel-3.4 / aarch64-3.10).
# Usage:
#   scripts/build-ipk.sh --version 0.51.0 --arch mipsel-3.4 --bin ./amnis [--awg ./amneziawg-go] --out dist/amnis_0.51.0_mipsel-3.4.ipk
# -----------------------------------------------------------------------------
set -eu

VERSION=""
ARCH=""
BIN_PATH=""
AWG_PATH=""
OUT_PATH=""

while [ "$#" -gt 0 ]; do
    case "$1" in
        --version) VERSION="${2#v}"; shift 2 ;;
        --arch)    ARCH="$2"; shift 2 ;;
        --bin)     BIN_PATH="$2"; shift 2 ;;
        --awg)     AWG_PATH="$2"; shift 2 ;;
        --out)     OUT_PATH="$2"; shift 2 ;;
        *) echo "Unknown argument: $1" >&2; exit 1 ;;
    esac
done

if [ -z "$VERSION" ] || [ -z "$ARCH" ] || [ -z "$BIN_PATH" ] || [ -z "$OUT_PATH" ]; then
    echo "Usage: $0 --version <ver> --arch <mipsel-3.4|aarch64-3.10> --bin <path> [--awg <path>] --out <file.ipk>" >&2
    exit 1
fi
if [ ! -f "$BIN_PATH" ]; then
    echo "Error: amnis binary not found: $BIN_PATH" >&2
    exit 1
fi

REPO_ROOT="$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)"
INIT_SRC="${REPO_ROOT}/internal/platform/deploy/keenetic/S96amnis"
AI_LIST_SRC="${REPO_ROOT}/lists/builtin/ai/amnis-ai-dev.list"
YT_LIST_SRC="${REPO_ROOT}/lists/builtin/media/amnis-youtube.list"
TG_LIST_SRC="${REPO_ROOT}/lists/builtin/messengers/amnis-telegram.list"

WORK_DIR="$(mktemp -d)"
trap 'rm -rf "$WORK_DIR"' EXIT

DATA_DIR="${WORK_DIR}/data"
CTRL_DIR="${WORK_DIR}/control"
PKG_DIR="${WORK_DIR}/pkg"
mkdir -p "${DATA_DIR}/opt/sbin" "${DATA_DIR}/opt/bin" "${DATA_DIR}/opt/etc/init.d" \
         "${DATA_DIR}/opt/etc/amnis/vpn" "${DATA_DIR}/opt/var/amnis/cache" "${DATA_DIR}/opt/var/log" \
         "${CTRL_DIR}" "${PKG_DIR}"

cp "$BIN_PATH" "${DATA_DIR}/opt/sbin/amnis"
chmod 0755 "${DATA_DIR}/opt/sbin/amnis"
ln -sf /opt/sbin/amnis "${DATA_DIR}/opt/bin/amnis"

if [ -n "$AWG_PATH" ] && [ -f "$AWG_PATH" ]; then
    cp "$AWG_PATH" "${DATA_DIR}/opt/bin/amneziawg-go"
    chmod 0755 "${DATA_DIR}/opt/bin/amneziawg-go"
fi

cp "$INIT_SRC" "${DATA_DIR}/opt/etc/init.d/S96amnis"
chmod 0755 "${DATA_DIR}/opt/etc/init.d/S96amnis"
cp "$AI_LIST_SRC" "${DATA_DIR}/opt/etc/amnis/ai_domains.list"
chmod 0644 "${DATA_DIR}/opt/etc/amnis/ai_domains.list"
cp "$YT_LIST_SRC" "${DATA_DIR}/opt/etc/amnis/youtube_domains.list"
chmod 0644 "${DATA_DIR}/opt/etc/amnis/youtube_domains.list"
cp "$TG_LIST_SRC" "${DATA_DIR}/opt/etc/amnis/telegram_domains.list"
chmod 0644 "${DATA_DIR}/opt/etc/amnis/telegram_domains.list"

INSTALLED_SIZE="$(du -sk "${DATA_DIR}" | awk '{print $1}')"

cat > "${CTRL_DIR}/control" <<EOF
Package: amnis
Version: ${VERSION}
Depends: iptables, ipset, libipset, ca-bundle, curl
Section: net
Architecture: ${ARCH}
Installed-Size: ${INSTALLED_SIZE}
Maintainer: Amnis Project <https://github.com/AmnisProject/amnis>
License: AGPL-3.0-only
Description: Policy-based AmneziaWG 3.1+ VPN routing and DNS micro-proxy daemon for Keenetic routers.
EOF

cat > "${CTRL_DIR}/postinst" <<'EOF'
#!/bin/sh
mkdir -p /opt/etc/amnis/vpn /opt/var/amnis/cache /opt/var/log
touch /opt/etc/amnis/custom_domains.list
chmod 0755 /opt/sbin/amnis /opt/etc/init.d/S96amnis
[ -f /opt/bin/amneziawg-go ] && chmod 0755 /opt/bin/amneziawg-go
if [ -f /opt/etc/amnis/amnis.json ]; then
    /opt/etc/init.d/S96amnis restart || true
else
    echo "Amnis installed. Run 'amnis setup' to configure your VPN profile and unlock lists."
fi
exit 0
EOF
chmod 0755 "${CTRL_DIR}/postinst"

cat > "${CTRL_DIR}/prerm" <<'EOF'
#!/bin/sh
if [ -x /opt/etc/init.d/S96amnis ]; then
    /opt/etc/init.d/S96amnis stop >/dev/null 2>&1 || true
fi
exit 0
EOF
chmod 0755 "${CTRL_DIR}/prerm"

printf '2.0\n' > "${PKG_DIR}/debian-binary"
(cd "${CTRL_DIR}" && tar --numeric-owner --owner=0 --group=0 -czf "${PKG_DIR}/control.tar.gz" ./control ./postinst ./prerm)
(cd "${DATA_DIR}" && tar --numeric-owner --owner=0 --group=0 -czf "${PKG_DIR}/data.tar.gz" ./opt)

mkdir -p "$(dirname "$OUT_PATH")"
OUT_ABS="$(CDPATH='' cd -- "$(dirname "$OUT_PATH")" && pwd)/$(basename "$OUT_PATH")"
(cd "${PKG_DIR}" && tar --numeric-owner --owner=0 --group=0 -czf "${OUT_ABS}" ./debian-binary ./control.tar.gz ./data.tar.gz)

echo "Built Entware IPK: ${OUT_ABS}"

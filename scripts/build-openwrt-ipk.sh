#!/bin/sh
# Copyright (c) 2026 Amnis Project
# SPDX-License-Identifier: AGPL-3.0-only
# -----------------------------------------------------------------------------
# Build a native OpenWrt 23.05 / 24.10+ .ipk package for cmd/amnis-wrt.
# Usage:
#   scripts/build-openwrt-ipk.sh --version 1.2.0 --arch x86_64 --bin ./amnis-wrt [--awg ./amneziawg-go] --out dist/amnis-wrt_1.2.0_x86_64.ipk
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
    echo "Usage: $0 --version <ver> --arch <x86_64|aarch64_generic|mipsel_24kc> --bin <path> [--awg <path>] --out <file.ipk>" >&2
    exit 1
fi
if [ ! -f "$BIN_PATH" ]; then
    echo "Error: amnis-wrt binary not found: $BIN_PATH" >&2
    exit 1
fi

REPO_ROOT="$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)"
INIT_SRC="${REPO_ROOT}/internal/platform/openwrt/amnis.init"
LUCI_DIR="${REPO_ROOT}/internal/platform/openwrt/luci"

WORK_DIR="$(mktemp -d)"
trap 'rm -rf "$WORK_DIR"' EXIT

DATA_DIR="${WORK_DIR}/data"
CTRL_DIR="${WORK_DIR}/control"
PKG_DIR="${WORK_DIR}/pkg"
mkdir -p "${DATA_DIR}/usr/sbin" "${DATA_DIR}/usr/bin" "${DATA_DIR}/etc/init.d" \
         "${DATA_DIR}/etc/amnis/vpn" "${DATA_DIR}/var/lib/amnis" "${DATA_DIR}/var/cache/amnis" \
         "${DATA_DIR}/usr/share/luci/menu.d" "${DATA_DIR}/usr/share/rpcd/acl.d" \
         "${DATA_DIR}/www/luci-static/resources/view/amnis" \
         "${CTRL_DIR}" "${PKG_DIR}"

cp "$BIN_PATH" "${DATA_DIR}/usr/sbin/amnis"
chmod 0755 "${DATA_DIR}/usr/sbin/amnis"
ln -sf /usr/sbin/amnis "${DATA_DIR}/usr/bin/amnis"

if [ -n "$AWG_PATH" ] && [ -f "$AWG_PATH" ]; then
    cp "$AWG_PATH" "${DATA_DIR}/usr/bin/amneziawg-go"
    chmod 0755 "${DATA_DIR}/usr/bin/amneziawg-go"
fi

cp "$INIT_SRC" "${DATA_DIR}/etc/init.d/amnis"
chmod 0755 "${DATA_DIR}/etc/init.d/amnis"

cp "${LUCI_DIR}/luci-app-amnis.json" "${DATA_DIR}/usr/share/luci/menu.d/luci-app-amnis.json"
cp "${LUCI_DIR}/luci-app-amnis.acl.json" "${DATA_DIR}/usr/share/rpcd/acl.d/luci-app-amnis.json"
cp "${LUCI_DIR}/amnis.view.js" "${DATA_DIR}/www/luci-static/resources/view/amnis/index.js"
chmod 0644 \
    "${DATA_DIR}/usr/share/luci/menu.d/luci-app-amnis.json" \
    "${DATA_DIR}/usr/share/rpcd/acl.d/luci-app-amnis.json" \
    "${DATA_DIR}/www/luci-static/resources/view/amnis/index.js"

INSTALLED_SIZE="$(du -sk "${DATA_DIR}" | awk '{print $1}')"

cat > "${CTRL_DIR}/control" <<EOF
Package: amnis
Version: ${VERSION}
Depends: nftables-json, kmod-tun, ca-bundle
Section: net
Architecture: ${ARCH}
Installed-Size: ${INSTALLED_SIZE}
Maintainer: Amnis Project <https://github.com/AmnisProject/amnis>
License: AGPL-3.0-only
Description: Policy-based AmneziaWG 3.1+ VPN routing and DNS micro-proxy daemon for OpenWrt (fw4/nftables).
EOF

cat > "${CTRL_DIR}/postinst" <<'EOF'
#!/bin/sh
mkdir -p /etc/amnis/vpn /var/lib/amnis /var/cache/amnis /var/log /var/run
touch /etc/amnis/custom_domains.list
chmod 0755 /usr/sbin/amnis /etc/init.d/amnis
[ -f /usr/bin/amneziawg-go ] && chmod 0755 /usr/bin/amneziawg-go
/etc/init.d/amnis enable >/dev/null 2>&1 || true
rm -f /tmp/luci-indexcache* >/dev/null 2>&1 || true
[ -x /etc/init.d/rpcd ] && /etc/init.d/rpcd reload >/dev/null 2>&1 || true
if [ -f /etc/amnis/amnis.json ]; then
    /etc/init.d/amnis restart || true
else
    echo "Amnis installed. Run 'amnis setup' to configure your AmneziaWG 3.1+ profile and unlock lists."
fi
exit 0
EOF
chmod 0755 "${CTRL_DIR}/postinst"

cat > "${CTRL_DIR}/prerm" <<'EOF'
#!/bin/sh
if [ -x /etc/init.d/amnis ]; then
    /etc/init.d/amnis stop >/dev/null 2>&1 || true
    /etc/init.d/amnis disable >/dev/null 2>&1 || true
fi
nft delete table inet amnis >/dev/null 2>&1 || true
rm -f /usr/share/nftables.d/chain-pre/forward/100-amnis-vpn.nft /tmp/luci-indexcache* /var/run/amnis-webui.port
exit 0
EOF
chmod 0755 "${CTRL_DIR}/prerm"

printf '2.0\n' > "${PKG_DIR}/debian-binary"
(cd "${CTRL_DIR}" && tar --numeric-owner --owner=0 --group=0 -czf "${PKG_DIR}/control.tar.gz" ./control ./postinst ./prerm)
(cd "${DATA_DIR}" && tar --numeric-owner --owner=0 --group=0 -czf "${PKG_DIR}/data.tar.gz" ./usr ./etc ./var ./www)

mkdir -p "$(dirname "$OUT_PATH")"
OUT_ABS="$(CDPATH='' cd -- "$(dirname "$OUT_PATH")" && pwd)/$(basename "$OUT_PATH")"
(cd "${PKG_DIR}" && tar --numeric-owner --owner=0 --group=0 -czf "${OUT_ABS}" ./debian-binary ./control.tar.gz ./data.tar.gz)

echo "Built OpenWrt IPK: ${OUT_ABS}"

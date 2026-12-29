#!/bin/sh
# Copyright (c) 2026 Amnis Project
# SPDX-License-Identifier: AGPL-3.0-only
# -----------------------------------------------------------------------------
# Amnis Installer & Upgrader for OpenWrt 23.05 / 24.10 / 25.12+ (fw4/nftables)
# Usage:
#   wget -qO- https://raw.githubusercontent.com/AmnisProject/amnis/main/scripts/install-openwrt.sh | sh
#   curl -fsSL https://raw.githubusercontent.com/AmnisProject/amnis/main/scripts/install-openwrt.sh | sh
# -----------------------------------------------------------------------------
set -eu

AMNIS_REPO="${AMNIS_REPO:-https://github.com/AmnisProject/amnis}"
AMNIS_API="${AMNIS_API:-https://api.github.com/repos/AmnisProject/amnis}"
AMNIS_BIN="/usr/sbin/amnis"
AMNIS_LINK="/usr/bin/amnis"
AWG_BIN="/usr/bin/amneziawg-go"

fetch_stdout() {
    if command -v curl >/dev/null 2>&1; then
        curl -fsSL --max-time 30 "$1"
    elif command -v wget >/dev/null 2>&1; then
        wget -T 30 -qO- "$1"
    elif command -v uclient-fetch >/dev/null 2>&1; then
        uclient-fetch -T 30 -qO- "$1"
    else
        echo "Error: curl, wget, or uclient-fetch is required." >&2
        exit 1
    fi
}

fetch_file() {
    if command -v curl >/dev/null 2>&1; then
        curl -fsSL --max-time 60 -o "$2" "$1"
    elif command -v wget >/dev/null 2>&1; then
        wget -T 60 -qO "$2" "$1"
    elif command -v uclient-fetch >/dev/null 2>&1; then
        uclient-fetch -T 60 -qO "$2" "$1"
    else
        echo "Error: curl, wget, or uclient-fetch is required." >&2
        exit 1
    fi
}

if [ ! -f /etc/openwrt_release ]; then
    echo "Error: /etc/openwrt_release not found. This installer targets OpenWrt 23.05+ (fw4/nftables)." >&2
    exit 1
fi
if ! command -v nft >/dev/null 2>&1; then
    echo "Error: nftables (fw4) is required. Legacy iptables OpenWrt (< 22.03) is unsupported." >&2
    exit 1
fi

# Detect architecture via DISTRIB_ARCH from /etc/openwrt_release first because uname -m
# reports "mips" (not "mipsel") on little-endian mipsel_24kc OpenWrt routers.
DISTRIB_ARCH="$(sed -n "s/^DISTRIB_ARCH=['\"]*\\([^'\"]*\\)['\"]*/\\1/p" /etc/openwrt_release | head -n 1 || true)"
case "${DISTRIB_ARCH}" in
    x86_64)         TARGET_ARCH="linux_amd64" ;;
    aarch64*)       TARGET_ARCH="linux_arm64" ;;
    arm_*)          TARGET_ARCH="linux_armv7" ;;
    mipsel_*)       TARGET_ARCH="linux_mipsle_softfloat" ;;
    mips_*)
        echo "Error: Big-endian MIPS (${DISTRIB_ARCH}) is unsupported; only little-endian mipsel is supported." >&2
        exit 1
        ;;
    *)
        ARCH_RAW="$(uname -m)"
        case "${ARCH_RAW}" in
            x86_64|amd64)   TARGET_ARCH="linux_amd64" ;;
            aarch64|arm64)  TARGET_ARCH="linux_arm64" ;;
            armv7*)         TARGET_ARCH="linux_armv7" ;;
            mipsel|mips*el) TARGET_ARCH="linux_mipsle_softfloat" ;;
            *)
                echo "Error: Unsupported OpenWrt architecture: ${DISTRIB_ARCH:-${ARCH_RAW}}" >&2
                exit 1
                ;;
        esac
        ;;
esac

echo "[1/4] Installing runtime prerequisites (kmod-tun, ca-bundle, curl)..."
if command -v apk >/dev/null 2>&1; then
    apk update >/dev/null 2>&1 || true
    apk add --no-cache kmod-tun ca-bundle curl >/dev/null 2>&1 || true
elif command -v opkg >/dev/null 2>&1; then
    opkg update >/dev/null 2>&1 || true
    for pkg in kmod-tun ca-bundle curl nftables-json; do
        opkg list-installed 2>/dev/null | grep -q "^${pkg} " || opkg install "${pkg}" >/dev/null 2>&1 || true
    done
fi

if [ -z "${AMNIS_VERSION:-}" ]; then
    if command -v curl >/dev/null 2>&1; then
        LATEST_URL="$(curl -fsSLI --max-time 8 -o /dev/null -w '%{url_effective}' "${AMNIS_REPO}/releases/latest" 2>/dev/null || true)"
        case "${LATEST_URL}" in
            */releases/tag/*) AMNIS_VERSION="${LATEST_URL##*/releases/tag/}" ;;
        esac
    fi
    if [ -z "${AMNIS_VERSION:-}" ]; then
        AMNIS_VERSION="$(fetch_stdout "${AMNIS_API}/releases/latest" 2>/dev/null | grep -o '"tag_name":[[:space:]]*"[^"]*"' | head -n 1 | cut -d'"' -f4 || true)"
    fi
    if [ -z "${AMNIS_VERSION:-}" ]; then
        echo "Error: Could not resolve latest release tag from ${AMNIS_REPO}. Set AMNIS_VERSION=vX.Y.Z explicitly." >&2
        exit 1
    fi
fi

if ! printf '%s\n' "${AMNIS_VERSION}" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$'; then
    echo "Error: Invalid AMNIS_VERSION '${AMNIS_VERSION}' (expected SemVer tag like v1.2.18)." >&2
    exit 1
fi

echo "=== Amnis OpenWrt Installer (${AMNIS_VERSION} · ${TARGET_ARCH}) ==="

VER_NO_V="${AMNIS_VERSION#v}"
TAR_NAME="amnis-wrt_${VER_NO_V}_${TARGET_ARCH}.tar.gz"
TAR_URL="${AMNIS_REPO}/releases/download/${AMNIS_VERSION}/${TAR_NAME}"
SUM_URL="${AMNIS_REPO}/releases/download/${AMNIS_VERSION}/checksums-openwrt.txt"

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "${TMP_DIR}"' EXIT INT TERM HUP

echo "[2/4] Downloading ${TAR_NAME} and verifying SHA-256..."
fetch_file "${TAR_URL}" "${TMP_DIR}/${TAR_NAME}"
fetch_file "${SUM_URL}" "${TMP_DIR}/checksums.txt"

EXPECTED="$(awk -v f="${TAR_NAME}" '{name=$2; sub(/^\*/, "", name); if (name == f) { print tolower($1); exit }}' "${TMP_DIR}/checksums.txt")"
if [ -z "${EXPECTED}" ]; then
    echo "Error: Checksum entry for ${TAR_NAME} not found in checksums-openwrt.txt (fail-closed)." >&2
    exit 1
fi
if command -v sha256sum >/dev/null 2>&1; then
    ACTUAL="$(sha256sum "${TMP_DIR}/${TAR_NAME}" | awk '{print tolower($1)}')"
elif command -v openssl >/dev/null 2>&1; then
    ACTUAL="$(openssl dgst -sha256 "${TMP_DIR}/${TAR_NAME}" | awk '{print tolower($NF)}')"
else
    echo "Error: sha256sum or openssl is required for SHA-256 verification." >&2
    exit 1
fi
if [ "${ACTUAL}" != "${EXPECTED}" ]; then
    echo "Error: SHA-256 mismatch for ${TAR_NAME}: got ${ACTUAL}, want ${EXPECTED}" >&2
    exit 1
fi

echo "[3/4] Installing binaries into /usr/sbin and /usr/bin..."
tar -xzf "${TMP_DIR}/${TAR_NAME}" -C "${TMP_DIR}"
mkdir -p /usr/sbin /usr/bin /etc/amnis/vpn /var/lib/amnis /var/cache/amnis /var/log /var/run
touch /etc/amnis/custom_domains.list

cp "${TMP_DIR}/amnis" "${AMNIS_BIN}.new"
chmod 0755 "${AMNIS_BIN}.new"
"${AMNIS_BIN}.new" version >/dev/null
mv -f "${AMNIS_BIN}.new" "${AMNIS_BIN}"
ln -sf "${AMNIS_BIN}" "${AMNIS_LINK}"

if [ -f "${TMP_DIR}/amneziawg-go" ]; then
    cp "${TMP_DIR}/amneziawg-go" "${AWG_BIN}.new"
    chmod 0755 "${AWG_BIN}.new"
    mv -f "${AWG_BIN}.new" "${AWG_BIN}"
fi

echo "[4/4] Finalizing service..."
if [ -f /etc/amnis/amnis.json ] && [ -x /etc/init.d/amnis ]; then
    /etc/init.d/amnis restart || true
    echo "Amnis upgraded to ${AMNIS_VERSION}. Run 'amnis doctor' to verify."
else
    echo "Amnis ${AMNIS_VERSION} installed cleanly!"
    echo "Next step: run 'amnis setup' to launch the one-time LAN WebUI setup wizard."
fi

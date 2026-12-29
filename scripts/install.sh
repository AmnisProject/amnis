#!/bin/sh
# Copyright (c) 2026 Amnis Project
# SPDX-License-Identifier: AGPL-3.0-only
# -----------------------------------------------------------------------------
# Amnis Zero-User Entware Installer for Keenetic Routers (MIPSle / ARM64)
# Usage: curl -fsSL https://raw.githubusercontent.com/AmnisProject/amnis/main/scripts/install.sh | sh
# Options: --purge-kvas (non-interactively remove conflicting KVAS installation)
# -----------------------------------------------------------------------------
set -eu

AMNIS_REPO="${AMNIS_REPO:-https://github.com/AmnisProject/amnis}"
AMNIS_API="${AMNIS_API:-https://api.github.com/repos/AmnisProject/amnis}"
AMNIS_BIN="/opt/sbin/amnis"
FORCE_PURGE_KVAS="n"

for arg in "$@"; do
    case "$arg" in
        --purge-kvas) FORCE_PURGE_KVAS="y" ;;
    esac
done

if [ -z "${AMNIS_VERSION:-}" ]; then
    # Resolve latest tag via HTTP redirect first (zero GitHub API rate-limit usage).
    LATEST_URL="$(curl -fsSLI --max-time 8 -o /dev/null -w '%{url_effective}' "${AMNIS_REPO}/releases/latest" 2>/dev/null || true)"
    case "${LATEST_URL}" in
        */releases/tag/*) AMNIS_VERSION="${LATEST_URL##*/releases/tag/}" ;;
    esac
    if [ -z "${AMNIS_VERSION:-}" ]; then
        AMNIS_VERSION="$(curl -fsSL --max-time 8 -H 'Accept: application/vnd.github+json' "${AMNIS_API}/releases/latest" 2>/dev/null | grep -o '"tag_name":[[:space:]]*"[^"]*"' | head -n 1 | cut -d'"' -f4 || true)"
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

IS_UPGRADE="n"
if [ -f "/opt/etc/amnis/amnis.json" ] && [ -x "/opt/etc/init.d/S96amnis" ]; then
    IS_UPGRADE="y"
    echo "=== Amnis Upgrader (${AMNIS_VERSION}) ==="
else
    echo "=== Amnis Installer (${AMNIS_VERSION}) ==="
fi

# 1. Verify Entware environment
if [ ! -d "/opt/etc" ] || ! command -v opkg >/dev/null 2>&1; then
    echo "Error: Entware (/opt) not detected. Please install Entware on your Keenetic first." >&2
    exit 1
fi

# 2. Detect Router Architecture
ARCH_RAW="$(uname -m)"
OPKG_ARCH="$(opkg print-architecture 2>/dev/null | awk '{print $2}' | tail -n 1 || true)"

case "${ARCH_RAW}:${OPKG_ARCH}" in
    *aarch64*|*arm64*)
        TARGET_ARCH="linux_arm64"
        CHECKSUM_ARCH="arm64"
        AWG_ARCH="arm64"
        ;;
    *mips*el*|*mipsle*|*mips*)
        TARGET_ARCH="linux_mipsle_softfloat"
        CHECKSUM_ARCH="mipsle"
        AWG_ARCH="mipsle"
        ;;
    *x86_64*|*amd64*)
        TARGET_ARCH="linux_amd64"
        CHECKSUM_ARCH="amd64"
        AWG_ARCH=""
        ;;
    *)
        echo "Error: Unsupported architecture (${ARCH_RAW} / ${OPKG_ARCH})." >&2
        exit 1
        ;;
esac

echo "[1/4] Detected architecture: ${TARGET_ARCH}"

# 3. Detect and optionally remove KVAS if present
if [ -d "/opt/apps/kvas" ] || [ -f "/opt/bin/kvas" ] || opkg list-installed 2>/dev/null | grep -q "^kvas " || iptables-save -t nat 2>/dev/null | grep -q "KVAS"; then
    echo "[!] Conflicting package/rules KVAS detected on this router."
    PURGE_KVAS="${FORCE_PURGE_KVAS}"
    if [ "${PURGE_KVAS}" != "y" ] && [ -r /dev/tty ]; then
        printf "    Remove KVAS now so it does not conflict with Amnis DNS/PBR? [Y/n]: "
        read -r ans </dev/tty || ans="n"
        case "${ans}" in
            ""|[yY]*) PURGE_KVAS="y" ;;
            *) PURGE_KVAS="n" ;;
        esac
    fi
    if [ "${PURGE_KVAS}" = "y" ]; then
        echo "  -> Removing KVAS..."
        for s in /opt/etc/init.d/S*kvas*; do
            if [ -x "$s" ]; then "$s" stop 2>/dev/null || true; fi
        done
        opkg remove --force-removal-of-dependent-packages kvas >/dev/null 2>&1 || true
        rm -rf /opt/apps/kvas /opt/bin/kvas /opt/sbin/kvas /opt/etc/kvas* /opt/etc/init.d/S*kvas*
        rm -f /opt/etc/ndm/netfilter.d/*kvas* /opt/etc/ndm/ifstatechanged.d/*kvas* /opt/etc/ndm/wan.d/*kvas*
        for tbl in nat mangle; do
            iptables-save -t "$tbl" 2>/dev/null | grep -F KVAS | grep '^-A ' | sed 's/^-A /-D /' | while IFS= read -r r; do
                set -f
                # shellcheck disable=SC2086
                iptables -w -t "$tbl" $r 2>/dev/null || true
                set +f
            done
        done
        iptables -w -t nat -F KVAS_DNS 2>/dev/null || true
        iptables -w -t nat -X KVAS_DNS 2>/dev/null || true
        iptables -w -t mangle -F KVAS 2>/dev/null || true
        iptables -w -t mangle -X KVAS 2>/dev/null || true
    else
        echo "  -> Skipping KVAS removal (re-run with --purge-kvas or accept interactively in 'amnis setup')."
    fi
fi

# 4. Install Entware prerequisites
echo "[2/4] Updating opkg and installing required packages..."
opkg update >/dev/null 2>&1 || true

for pkg in iptables ipset libipset ca-bundle curl; do
    if ! opkg list-installed | grep -q "^${pkg} "; then
        echo "  -> Installing ${pkg}..."
        opkg install "${pkg}" >/dev/null 2>&1 || echo "  [!] Warning: ${pkg} could not be installed via opkg"
    fi
done

if [ ! -e /dev/net/tun ]; then
    insmod "/lib/modules/$(uname -r)/tun.ko" 2>/dev/null || modprobe tun 2>/dev/null || true
fi

verify_sha256() {
    file_path="$1"
    expected_name="$2"
    sum_file="$3"
    expected="$(awk -v name="$expected_name" '{sub(/^\*/, "", $2); if ($2 == name) {print tolower($1); exit}}' "$sum_file")"
    if [ -z "$expected" ]; then
        echo "Error: ${expected_name} not found in checksums file." >&2
        return 1
    fi
    if command -v sha256sum >/dev/null 2>&1; then
        actual="$(sha256sum "$file_path" | awk '{print tolower($1)}')"
    elif command -v openssl >/dev/null 2>&1; then
        actual="$(openssl dgst -sha256 "$file_path" | awk '{print tolower($NF)}')"
    else
        echo "Error: neither sha256sum nor openssl is available to verify release integrity." >&2
        return 1
    fi
    if [ "$actual" != "$expected" ]; then
        echo "Error: SHA-256 mismatch for ${expected_name} (got ${actual}, want ${expected})." >&2
        return 1
    fi
}

# 5. Prepare directories, download and verify Amnis release archive
echo "[3/4] Downloading and verifying Amnis (${AMNIS_VERSION} for ${TARGET_ARCH})..."
mkdir -p /opt/sbin /opt/bin /opt/etc/amnis/vpn /opt/var/amnis/cache /opt/var/log /opt/tmp
touch /opt/etc/amnis/custom_domains.list

VER_NO_V="${AMNIS_VERSION#v}"
TAR_NAME="amnis_${VER_NO_V}_${TARGET_ARCH}.tar.gz"
TARBALL_URL="${AMNIS_REPO}/releases/download/${AMNIS_VERSION}/${TAR_NAME}"
CHECKSUM_URL="${AMNIS_REPO}/releases/download/${AMNIS_VERSION}/checksums-${CHECKSUM_ARCH}.txt"

TMP_DIR="$(mktemp -d /opt/tmp/amnis-install.XXXXXX)"
trap 'rm -rf "$TMP_DIR"' EXIT INT TERM HUP

if ! curl -fsSL "${TARBALL_URL}" -o "${TMP_DIR}/${TAR_NAME}"; then
    echo "Error: Failed to download ${TARBALL_URL}" >&2
    exit 1
fi
if ! curl -fsSL "${CHECKSUM_URL}" -o "${TMP_DIR}/checksums.txt"; then
    echo "Error: Failed to download ${CHECKSUM_URL} (fail-closed integrity check)." >&2
    exit 1
fi
verify_sha256 "${TMP_DIR}/${TAR_NAME}" "${TAR_NAME}" "${TMP_DIR}/checksums.txt"
echo "  -> SHA-256 integrity verified."

tar -xzf "${TMP_DIR}/${TAR_NAME}" -C "${TMP_DIR}"
if [ -f "${TMP_DIR}/amnis" ]; then
    install_src="${TMP_DIR}/amnis"
elif [ -f "${TMP_DIR}/amnis-core" ]; then
    install_src="${TMP_DIR}/amnis-core"
else
    echo "Error: Release archive did not contain an amnis binary." >&2
    exit 1
fi

chmod 0755 "${install_src}"
mv -f "${install_src}" "${AMNIS_BIN}.new"
if ! "${AMNIS_BIN}.new" version >/dev/null 2>&1; then
    rm -f "${AMNIS_BIN}.new"
    echo "Error: Downloaded amnis binary failed smoke-check ('version'). Aborting upgrade." >&2
    exit 1
fi
mv -f "${AMNIS_BIN}.new" "${AMNIS_BIN}"
ln -sf "${AMNIS_BIN}" /opt/bin/amnis

if [ -f "${TMP_DIR}/amneziawg-go" ]; then
    if [ ! -f "/opt/bin/amneziawg-go" ] || ! cmp -s "${TMP_DIR}/amneziawg-go" /opt/bin/amneziawg-go 2>/dev/null; then
        echo "  -> Installing bundled amneziawg-go v3.1+ Mode A to /opt/bin/amneziawg-go..."
        chmod 0755 "${TMP_DIR}/amneziawg-go"
        mv -f "${TMP_DIR}/amneziawg-go" /opt/bin/amneziawg-go.new
        mv -f /opt/bin/amneziawg-go.new /opt/bin/amneziawg-go
    fi
elif [ -n "${AWG_ARCH}" ] && { [ ! -f "/opt/bin/amneziawg-go" ] || ! grep -q "header_protection_key" /opt/bin/amneziawg-go 2>/dev/null; }; then
    echo "  [!] Warning: bundled amneziawg-go v3.1+ not found in archive; native KeeneticOS 5.2+ still works." >&2
fi

if [ "${IS_UPGRADE}" = "y" ]; then
    echo "[4/4] Amnis upgraded in-place to ${AMNIS_VERSION}; restarting service..."
    /opt/etc/init.d/S96amnis restart
    echo "Done. Existing config preserved. Run 'amnis doctor' to verify or 'amnis setup' to reconfigure."
    exit 0
fi

echo "[4/4] Amnis installed to ${AMNIS_BIN}."
if [ -t 0 ]; then
    echo "Launching interactive setup wizard (amnis setup)..."
    exec "${AMNIS_BIN}" setup
elif [ -r /dev/tty ]; then
    echo "Launching interactive setup wizard (amnis setup) via /dev/tty..."
    exec "${AMNIS_BIN}" setup </dev/tty
else
    echo "Run 'amnis setup' to configure your VPN profile and unlock lists."
fi

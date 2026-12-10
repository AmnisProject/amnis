#!/bin/sh
# Copyright (c) 2026 Amnis Project
# SPDX-License-Identifier: AGPL-3.0-only
# -----------------------------------------------------------------------------
# Assemble a static Entware/opkg repository (Packages + Packages.gz) from the
# latest GitHub Release .ipk assets for GitHub Pages (/opkg/<arch>/).
# Usage:
#   scripts/build-opkg-feed.sh --repo AmnisProject/amnis --out _site/opkg
# -----------------------------------------------------------------------------
set -eu

REPO="${GITHUB_REPOSITORY:-AmnisProject/amnis}"
OUT_DIR="_site/opkg"

while [ "$#" -gt 0 ]; do
    case "$1" in
        --repo) REPO="$2"; shift 2 ;;
        --out)  OUT_DIR="$2"; shift 2 ;;
        *) echo "Unknown argument: $1" >&2; exit 1 ;;
    esac
done

WORK_DIR="$(mktemp -d)"
trap 'rm -rf "$WORK_DIR"' EXIT

for ARCH in mipsel-3.4 aarch64-3.10; do
    mkdir -p "${OUT_DIR}/${ARCH}"
    : > "${OUT_DIR}/${ARCH}/Packages"
done

AUTH_HEADER=""
if [ -n "${GITHUB_TOKEN:-}" ]; then
    AUTH_HEADER="Authorization: Bearer ${GITHUB_TOKEN}"
fi

REL_JSON="${WORK_DIR}/release.json"
if ! curl -fsSL -H "Accept: application/vnd.github+json" ${AUTH_HEADER:+-H "$AUTH_HEADER"} \
    "https://api.github.com/repos/${REPO}/releases/latest" -o "${REL_JSON}" 2>/dev/null; then
    echo "No published GitHub release found yet for ${REPO}; generating empty valid opkg indexes."
    for ARCH in mipsel-3.4 aarch64-3.10; do
        gzip -9 -c "${OUT_DIR}/${ARCH}/Packages" > "${OUT_DIR}/${ARCH}/Packages.gz"
    done
    exit 0
fi

ASSET_URLS="$(grep -o '"browser_download_url":[[:space:]]*"[^"]*\.ipk"' "${REL_JSON}" | cut -d'"' -f4 || true)"

for URL in ${ASSET_URLS}; do
    FNAME="$(basename "${URL}")"
    case "${FNAME}" in
        *_mipsel-3.4.ipk)   ARCH="mipsel-3.4" ;;
        *_aarch64-3.10.ipk) ARCH="aarch64-3.10" ;;
        *) continue ;;
    esac

    DST="${OUT_DIR}/${ARCH}/${FNAME}"
    curl -fsSL "${URL}" -o "${DST}"
    SIZE="$(wc -c < "${DST}" | tr -d ' ')"
    SHA256="$(sha256sum "${DST}" | awk '{print $1}')"

    CTRL_DIR="${WORK_DIR}/ctrl-${ARCH}"
    rm -rf "${CTRL_DIR}" && mkdir -p "${CTRL_DIR}"
    tar -xzf "${DST}" -C "${CTRL_DIR}" ./control.tar.gz 2>/dev/null || tar -xzf "${DST}" -C "${CTRL_DIR}" control.tar.gz
    tar -xzf "${CTRL_DIR}/control.tar.gz" -C "${CTRL_DIR}" ./control 2>/dev/null || tar -xzf "${CTRL_DIR}/control.tar.gz" -C "${CTRL_DIR}" control

    {
        cat "${CTRL_DIR}/control"
        printf 'Filename: %s\n' "${FNAME}"
        printf 'Size: %s\n' "${SIZE}"
        printf 'SHA256sum: %s\n\n' "${SHA256}"
    } >> "${OUT_DIR}/${ARCH}/Packages"
    echo "Indexed ${ARCH}/${FNAME} (${SIZE} bytes)"
done

for ARCH in mipsel-3.4 aarch64-3.10; do
    gzip -9 -c "${OUT_DIR}/${ARCH}/Packages" > "${OUT_DIR}/${ARCH}/Packages.gz"
done

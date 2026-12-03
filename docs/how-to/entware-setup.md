# Installing Entware (OPKG) on Keenetic

**Amnis** runs inside **Entware (`/opt`)** on Keenetic routers. This guide walks you through installing Entware on either **internal router flash (`storage`)** or a **USB drive (`ext4`)**, for both **ARM64 (`aarch64`)** and **MIPSle (`mipsel`)** models.

---

## 1. Pick Your Architecture & Storage Medium

```mermaid
flowchart TD
    A["Check Keenetic CPU Architecture"] -->|"ARM64 (Filogic / MT7622 / MT798x)"| B["Download aarch64-installer.tar.gz"]
    A -->|"MIPSle (MT7621 / MT7628)"| C["Download mipsel-installer.tar.gz"]
    B --> D{"Internal storage >= 40 MB free?"}
    C --> D
    D -->|"Yes (Ultra / Giga / Peak / Hopper)"| E["Option A: Internal Flash (/storage)\nNo USB stick needed"]
    D -->|"No / Prefer external media"| F["Option B: USB Drive (ext4)\nUniversal for all USB models"]
    E --> G["Enable OPKG -> Wait 1-3 min -> SSH :222 -> Install Amnis"]
    F --> G
```

### Architecture & Official Installer Archive

| Architecture | Typical Keenetic Models | Official Entware Archive (EN / RU log messages) |
| :--- | :--- | :--- |
| **`aarch64` (ARM64)** | Giga (`KN-1012`), Ultra (`KN-1811`), Viva (`KN-1912`), Extra (`KN-2112`), Peak (`KN-2710`), Hopper (`KN-3810`, `KN-3811`) | [`EN_aarch64-installer.tar.gz`](https://bin.entware.net/aarch64-k3.10/installer/EN_aarch64-installer.tar.gz) · [`aarch64-installer.tar.gz`](https://bin.entware.net/aarch64-k3.10/installer/aarch64-installer.tar.gz) |
| **`mipsel` (MIPSle softfloat)** | Giga (`KN-1010`, `KN-1011`), Ultra (`KN-1810`), Viva (`KN-1910`), Hero 4G (`KN-2310`, `KN-2311`), Skipper (`KN-2610`) | [`EN_mipsel-installer.tar.gz`](https://bin.entware.net/mipselsf-k3.4/installer/EN_mipsel-installer.tar.gz) · [`mipsel-installer.tar.gz`](https://bin.entware.net/mipselsf-k3.4/installer/mipsel-installer.tar.gz) |

> **Not sure about your architecture?** Open the Keenetic Web UI → **System Settings** → check **CPU Architecture** (`aarch64` or `mipsel`), or open `http://192.168.1.1/rci/show/version` and look at the `"arch"` field.

---

## 2. Install KeeneticOS Components

In the Keenetic Web UI, go to **Management → System Settings → Component Options** and enable:

1. **OPKG support** *(required — under Extension packages)*.
2. **EXT filesystem** *(required if installing to a USB drive formatted as `ext4`)*.
3. **SMB file server** *(convenient for copying the installer archive to internal `storage` over LAN)*.
4. **DNS-over-HTTPS proxy** *(recommended — used by Amnis for ISP DNS leak hardening)*.

Click **Install updates** and wait for the router to reboot.

---

## 3. Choose Installation Target

### Option A: Internal Router Flash (`storage`, No USB Required)

Recommended for models with **≥ 128 MB flash** (`KN-1011`, `KN-1012`, `KN-1811`, `KN-2710`, `KN-3811`, etc.) that expose an internal `storage` partition with at least **40 MB free**.

> **Flash wear safety:** Amnis is designed specifically for internal NAND flash — the binary + Entware dependencies use ~12–15 MB total, operational logs are capped by a 2 MB `RotatingWriter`, and background disk writes are minimal.

1. In Keenetic Web UI, check **Applications → USB Drives & Printers** (or **Storage**) and confirm the built-in **`storage`** volume is present and shared over SMB (or WebDAV).
2. Open the share from your computer:
   - **Windows:** `\\192.168.1.1\storage`
   - **macOS / Linux:** `smb://192.168.1.1/storage`
3. Create a folder named **`install`** (lowercase) in the root of `storage`.
4. Copy **one** downloaded `.tar.gz` installer archive into `storage/install/` — **do NOT unpack it**.
5. In Keenetic Web UI, open **Management → System Settings → OPKG** (or **Applications → OPKG**):
   - Select **`storage`** as the OPKG target disk.
   - Click **Save** — KeeneticOS automatically detects `install/*.tar.gz` and starts unpacking Entware.

### Option B: USB Drive (`ext4`, Universal)

Use this option if your router has limited internal flash or you prefer external storage.

1. Format a USB flash drive to **`ext4`** (MBR partition table, single primary partition, label e.g. `OPKG` — no spaces or non-ASCII characters):
   - **Linux:**
     ```sh
     sudo mkfs.ext4 -L OPKG /dev/sdX1
     ```
   - **Windows:** use *DiskGenius*, *MiniTool Partition Wizard*, or WSL2 to create an `ext4` partition *(FAT32 and NTFS are NOT supported by Entware)*.
   - **macOS:** use a Linux VM or `e2fsprogs` (`brew install e2fsprogs`).
2. Create a folder named **`install`** (lowercase) in the root of the `ext4` partition.
3. Copy **one** downloaded `.tar.gz` installer archive (`EN_aarch64-installer.tar.gz` or `EN_mipsel-installer.tar.gz`) into `install/` — **do NOT unpack it**.
4. Plug the USB drive into the router, wait for it to mount in Keenetic Web UI, then open **Applications → OPKG** (or **System Settings → OPKG**), select the **`OPKG`** (`ext4`) partition, and click **Save**.

---

## 4. Wait for Completion & First SSH Login

1. Open **Management → Diagnostics → System Log** in Keenetic Web UI and watch the live log.
2. Wait **1–3 minutes** until you see:
   ```text
   Info: Installation complete! / Congratulations! Entware installed.
   ```
   *(Do NOT unplug the USB drive or reboot the router before this message appears.)*
3. Connect to Entware SSH on port **`222`** (default password: **`keenetic`**):
   ```sh
   ssh root@192.168.1.1 -p 222
   ```
4. **Immediately change the default password** and verify `opkg`:
   ```sh
   passwd
   opkg update
   uname -m    # should print aarch64 or mips
   ```

---

## 5. Next Step: Install Amnis

You are ready to install Amnis with a single command:

```sh
curl -fsSL https://raw.githubusercontent.com/AmnisProject/amnis/main/scripts/install.sh | sh
```

Continue with the full [Installation & Setup Guide](installation-and-setup.md).

---

## Troubleshooting

| Symptom | Cause & Fix |
| :--- | :--- |
| **Installation never starts after clicking Save** | Verify the folder is named exactly `install` (lowercase), contains **only one** `.tar.gz` file (not unpacked), and the USB partition is `ext4`/`ext3` (not FAT32/NTFS). |
| **`ssh: connect to host 192.168.1.1 port 222: Connection refused`** | Entware is still unpacking in the background. Check **System Log** and wait until the completion message appears. |
| **`WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED`** | Expected after reinstalling Entware (new Dropbear host key). Run `ssh-keygen -R '[192.168.1.1]:222'` on your computer and reconnect. |
| **Wrong architecture error (`Exec format error`)** | You downloaded `mipsel` on an `aarch64` router (or vice versa). Clear `storage` / reformat USB, place the matching archive in `install/`, and re-select the disk in OPKG. |

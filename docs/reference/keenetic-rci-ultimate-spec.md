---
description: "Keenetic RCI (Router Control Interface) ultimate specification and undocumented endpoints."
---

# Keenetic RCI Ultimate Specification (2026 Edition) 🛰️

## 1. Architectural Overview
The Keenetic Router Configuration Interface (RCI) is a proprietary JSON-RPC-like API that mirrors the internal NDM CLI tree. This document provides a formal specification based on empirical data from the Amnis Project Scout and research from the `rci-tools` project.

### 1.1. Transport Protocol
*   **Endpoint**: `http://<router_ip>/rci/` (Standard) or `http://127.0.0.1:79/rci/` (Local Trusted).
*   **Authentication**: Requesting from `localhost` grants implicit trust (Level: Admin). External access requires the **NDM Challenge-Response Protocol** (See Section 2).
*   **Zero-CLI Optimization**: Amnis prioritizes the `localhost:79` path. Direct HTTP interaction is the "Ironclad" standard because:
    1.  **Bypasses Parser Bugs**: CLI wrappers (`ndmc`) frequently fail to parse URLs containing special characters (e.g., `https://1.1.1.1/dns-query` returns `argument parse error`).
    2.  **Concurrency**: Direct HTTP requests do not block the NDM shell, allowing Amnis to perform discovery while other system processes are active.
    3.  **Stability**: CLI command hierarchies change between firmware versions (e.g., the removal of `ip policy dns-proxy` in 4.3.C), while the underlying RCI resource tree remains significantly more stable.
*   **Batching**: Supports multiple commands in a single JSON POST to the root endpoint. Commands in an array are executed sequentially.
*   **Semantics**:
    *   `GET /rci/show/<path>`: Read-only status.
    *   `POST /rci/<path>`: Configuration modification or action execution.
    *   `DELETE /rci/<path>`: Entity removal or setting reset.

### 1.2. JSON Path Mapping Rules
CLI commands are mapped to RCI resources by replacing spaces with slashes.
*   **Rule**: A CLI command `a b c` corresponds to a REST resource `rci/a/b/c`.
*   **Arguments**: Command arguments are passed as parameters in the URL for GET (e.g., `?name=Home`) or in the body for POST.
*   **Nesting**: Command arguments occupy different positions in the RCI resource URL compared to CLI syntax.

---

## 2. Password-based Authentication Protocol (Pass-through Auth)
To authenticate an external HTTP session, Amnis Core follows the NDM Challenge-Response sequence.

### 2.1. Step 1: The Challenge Discovery
1.  **Request**: `GET /auth`
2.  **Expected Response**: `401 Unauthorized` (or `200 OK` if no password is set).
3.  **Mandatory Headers/Cookies**:
    *   `X-NDM-Challenge`: Hexadecimal salt string (token).
    *   `X-NDM-Realm`: Device identity string (realm).
    *   `Set-Cookie`: Initial session cookie required for the next step.

### 2.2. Step 2: Hashing Algorithm
The password is never sent in cleartext. Amnis MUST compute:
1.  `hash1 = md5(login + ":" + realm + ":" + password)`
2.  `hashedPassword = sha256(challenge + hash1)`

### 2.3. Step 3: Session Establishment
1.  **Request**: `POST /auth` with `Content-Type: application/json`.
2.  **Payload**: `{"login": "username", "password": "hashedPassword"}`.
3.  **Result**: `200 OK`. The session cookie is now valid for 10 minutes of inactivity.

---

## 3. Global Data Type Matrix (The "Flex" Standards)
KeeneticOS API is notorious for type inconsistency across versions. Implementations MUST use flexible decoders.

| Field Type | Observation (4.3.x / 5.0.x) | Behavioral Requirement |
| :--- | :--- | :--- |
| **Numerical** | `"170084/524288"` (Memory) | Must parse fractions. Take first part as numerator. |
| **Duration** | `"773289"` (String) | Must handle strings as seconds. |
| **Time-Float** | `"22007.863182"` (String) | Must parse as float and truncate to integer seconds. Used in `last-change`. |
| **Boolean** | `"yes"/"no"`, `"up"/"down"`, `true/false` | Must map all string states to boolean. |
| **Object/String** | `gateway: {"address": "..."}` vs `"1.1.1.1"` | Must accept both simple strings and complex objects. |
| **HEX-Mark** | `"ffffaac"` (32-bit mark) | **Modern 4.x Standard**. Must parse as string, convert to `uint32`, and prefix with `0x` for kernel use. |
| **Textual Config**| `proxy-config: "rpc_port = 54321..."` | Raw newline-separated string. Requires custom regex parsing. |
| **Unstructured**| `ipset: "\nname: ... Members: ..."` | Raw text output of kernel dump within JSON. Requires line-by-line parsing. |

---

## 4. System & Network Discovery (GET Tree)

### 4.1. Intelligence & The 5.0.x Paradox
The primary discovery command `GET show/version` provides the baseline.
*   **Critical Paradox**: Devices running KeeneticOS 5.0.4 (e.g., KN-1012) may still use the **4.x API Tree**. Commands sent to `/rci/show/ip/set` (5.x) return 404, while `/rci/show/ipset` (4.x) succeeds.
*   **Hardware Features (ndw.features)**: `dual_image`, `wifi_button`, `usb_3`, `usb_3_first`, `led_control`, `wifi5ghz`, `vht2ghz`, `bf2ghz`, `mimo5ghz`, `atf2ghz`, `atf5ghz`, `wifi6`, `wifi6_5ghz`, `wifi_ft`, `wpa3`, `wsa5ghz`, `hwnat`, `hwnat_mib`, `link_agg`, `cable_diag`, `sfp`.
*   **Software Components (ndw.components)**: `base`, `cloudcontrol`, `corewireless`, `ddns`, `dhcpd`, `dns-filter`, `dns-https`, `dns-tls`, `dot1x`, `easyconfig`, `exfat`, `ext`, `fat`, `hfsplus`, `igmp`, `ip6`, `l2tp`, `lang-en`, `lang-ru`, `mdns`, `miniupnpd`, `mws`, `nathelper-ftp`, `nathelper-h323`, `nathelper-pptp`, `nathelper-rtsp`, `nathelper-sip`, `ndmp`, `ndns`, `ntfs`, `opkg`, `opkg-kmod-audio`, `opkg-kmod-dvb-tuner`, `opkg-kmod-fs`, `opkg-kmod-netfilter`, `opkg-kmod-netfilter-addons`, `opkg-kmod-tc`, `opkg-kmod-usbip`, `opkg-kmod-video`, `pingcheck`, `ppe`, `pppoe`, `pptp`, `proxy`, `sftp`, `ssh`, `sstp-server`, `storage`, `trafficcontrol`, `tsmb`, `usb`, `usblte`, `usbmodem`, `usbnet`, `usbqmi`, `webdav`, `wireguard`.

### 4.2. Real-time Resources (`show/system`)
Provides live telemetry of the router's health.
*   **cpuload**: Integer percentage (e.g., `25`).
*   **memory**: Fractional string `"occupied/total"` (e.g., `"226100/524288"`). Essential for OOM prevention.
*   **memtotal / memfree**: Integers in KB.
*   **uptime**: Numeric string representing seconds (e.g., `"339928"`). Note: Fractional seconds are used in per-interface timestamps (see Section 8).
*   **conntotal / connfree**: Connection tracking limits.

**Structural Schema**:
```json
{
  "cpuload": int,
  "memory": "string (fraction)",
  "memtotal": int,
  "memfree": int,
  "uptime": "string (numeric)",
  "conntotal": int
}
```

### 4.3. Interface Orchestration (`show/interface`)
Returns a **Map (Object)** where keys are interface IDs.
*   **Key Attributes**: `id`, `interface-name`, `type`, `description`, `link`, `connected`, `state`, `mtu`, `address`, `mask`, `uptime`.
*   **Extended 5.0.x Fields**: `admin-only` (bool), `transceiver` (object), `sfp-combo` (bool).
*   **Traits Catalog**: `Mac`, `Switch`, `EthernetPort`, `MtkSwitch`, `MtkGigabitEthernet`, `Ethernet`, `Ip`, `Ip6`, `Supplicant`, `EthernetIp`, `Vlan`, `GigabitEthernet`, `GigabitEthernetPort`, `WifiRadio`, `WifiMaster`, `MtkWifiMaster`, `Wireless`, `Wifi`, `AccessPoint`, `MtkAccessPoint`, `WifiStation`, `MtkWifiStation`, `Bridge`, `Peer`, `Ppp`, `Pppoe`, `Proxy`, `Wireguard`.
*   **WireGuard Detail**: Nested `wireguard` object containing `public-key`, `listen-port`, and `peer` list with `rxbytes`, `txbytes`, `online` status.

**Structural Schema**:
```json
Map<string, {
  "id": "string",
  "traits": ["string"],
  "connected": "string (bool: yes/no)",
  "state": "string (up/down)",
  "port": Map<string, object>,
  "wireguard": {
    "peer": [ { "rxbytes": int, "online": bool, "fwmark": int } ]
  },
  "bridge": {
    "interface": [ { "interface": "string", "link": bool } ]
  }
}>
```

### 4.4. PBR & Routing (`show/ip/policy` and `show/ip/route`)
*   **Policy Map (Modern v4.x Standard)**: Returns an object where keys are policy names or IDs.
*   **Core Attributes (Critical for PBR Orchestration)**:
    - `description`: The human-readable name (e.g., "Amnis").
    - `mark`: The 32-bit HEX tag (e.g., `ffffaac`). This is the **Passport** for Linux PBR.
    - `table4`: The Linux Routing Table ID dynamically allocated by NDM. 
*   **Synchronization Invariant**: Amnis MUST NOT proceed with Netlink orchestration until `table4 > 0`. Early requests after policy creation may return 0, causing routes to land in table 0.

**Structural Schema (Policy)**:
```json
Map<string, {
  "description": "string",
  "mark": "string (hex)",
  "table4": int,
  "route4": {
    "route": [ { "destination": "string/cidr", "gateway": "string/obj", "interface": "string" } ]
  }
}>
```

#### Legacy PBR Identification (Deprecated)
Early Amnis versions attempted to parse `ndmc -c "show ip policy"` output using regex. This is now **Deprecated and Forbidden** because:
- **Regex Fragility**: Firmware 4.x changed indentation and spacing, causing parser failures.
- **Incompleteness**: CLI output often omits the `table4` ID, which is essential for deterministic Netlink orchestration.

### 4.5. DNS Intelligence (`show/dns-proxy`)
*   **Multi-Instance ndnproxy**: Each PBR policy spawns its own instance. Listener identified by `proxy-status[].dns_tcp_port`.
*   **Legacy Data (4.3.x)**: Textual `proxy-config` with `dns_server = 127.0.0.1:XXXX . # uri@format` lines.
*   **Modern Data (5.0.x)**: `rr_port` (e.g., `40901`) and `proxy-https` with DoH URIs.

**Structural Schema**:
```json
{
  "proxy-status": [
    {
      "proxy-name": "string",
      "proxy-config": "string (raw-text)",
      "proxy-https": {
        "server-https": [ { "uri": "string", "format": "string" } ]
      }
    }
  ]
}
```

---

## 5. Write Operations (POST Command Patterns)

### 5.1. Interface Configuration
*   **Endpoint**: `/rci/interface`
*   **Description Update**: `{"name": "GigabitEthernet0", "description": "AmnisLink"}`
*   **State Control**: `{"name": "Wireguard0", "up": true}` or `{"down": true}`.
*   **Virtual Creation (v5.x SUCCESS)**: To create a dummy interface, use the **key-based object syntax**:
    ```json
    POST /rci/interface
    { "Dummy0": { "dummy": true } }
    ```
    *   *Constraint*: Index MUST be sequential starting from 0. v4.x may return `unsupported interface type`.

### 5.2. PBR Policy Management
*   **Endpoint**: `/rci/ip/policy`
*   **Creation/Update**: `{"name": "AmnisScout", "description": "Managed by Amnis"}`
*   **Success Identifiers**:
    *   **Created**: `ident: "Network::PolicyTable"`, `code: "25362433"`
    *   **Updated**: `ident: "Network::PolicyTable"`, `code: "25362443"`

#### 🏺 Legacy CLI Binding (Deprecated)
Attempting to bind interfaces to policies via `/rci/ip/policy {"interface": "Bridge9"}` or CLI `ip policy Amnis interface Bridge9` is known to fail on OS 4.x with `exit status 127`. Amnis now uses **Netlink Rule Injection** as the primary binding mechanism.

### 5.3. DNS Isolation & Hardening (Zero-CLI Standard)
*   **DoH Global Registration (4.x Strategy)**:
    - **Endpoint**: `/rci/ip/name-server`
    - **Payload**: `{"address": "https://1.1.1.1/dns-query"}`
    - **Note**: This replaces the unstable `ip dns-server doh` CLI command.
*   **DNS Override Mechanism (Critical Hack)**:
    - **Endpoint**: `/rci/opkg/dns-override`
    - **Payload**: `{"enabled": true}`
    - **Dogmatic Rule**: This setting MUST be followed by a `system/configuration/save` operation to ensure NDM internal hooks propagate the change to the `ndns` hijacker.
*   **Global DNS Lock**: `POST /rci/dns-proxy {"no-public-dns": true}` (v4.x) or `POST /rci/ip/dns/proxy {"no-public-dns": true}` (v5.x).

---

## 6. Structural Inconsistency Matrix
| Endpoint | Structure Type | Observations |
| :--- | :--- | :--- |
| `show version` | Object | Singular metadata. |
| `show interface` | **Map (Object)** | Keys are interface IDs. |
| `show ip policy` | **Map (Object)** | Keys are policy IDs (e.g., "Policy0"). |
| `show ip route` | **Array** | Pure list of route entries. |
| `show components`| Object/Empty | Returns an object with empty map if successful. |
| `show ipset` | **Array** | List of objects with raw string values. |

---

## 7. Background Processes & Streaming

### 7.1. Long-running Actions
Commands returning `"continued": true` (e.g., `ping`, `ussd/send`, `components/list`).
*   **Polling Logic**: Start with `POST`. Keep sending `GET` to the same resource until `continued` is absent.

### 7.2. System Log Streaming
*   **Resource**: `/rci/show/log`
*   **Behavior**: Infinite stream. Returns current buffer on start, then pushes new lines with `continued: true`. Use for Live UI Logs.

---

## 8. Persistence & The "Dogmatic Save" Protocol
*   **Standard Save**: `POST /rci/system/configuration/save`
*   **Persistence Dogma**: In KeeneticOS 4.x, any modification to `/rci/opkg/` or `/rci/ip/name-server` MUST be followed by a `save` command. Failure to do so may result in transient settings that are ignored by the `ndns` kernel hooks.
*   **The 400 Lock Trap**: Fails with `HTTP 400 Bad Request` when concurrent background processes or manual CLI sessions hold the NDM configuration lock.
*   **Requirement**: Clients MUST implement retry logic:
    1.  Attempt RCI Save.
    2.  On HTTP 400: Retry 3 times with exponential backoff (1s, 3s, 10s).
    3.  Final Fallback: Execute `ndmc -c "system configuration save"` via CLI proxy.

---

## 9. IPSet Management & System Catalog

### 9.1. Data Plane Isolation (The 100x Rule)
Empirical verification confirms that RCI is **isolated** from kernel IPSet membership updates.
*   **Amnis Standard**: DO NOT use RCI or `ipset` shell subprocesses for IPSet updates.
*   **Action**: Use direct Netlink (`NETLINK_NETFILTER` / `NFNL_SUBSYS_IPSET`, Protocol 6, Revision 1) via `github.com/vishvananda/netlink` (`internal/platform/netstack/ipset.go`) to manage `amnis_unlock` (`hash:net`, `maxelem 131072`).
*   **Rationale**: Direct Netlink syscalls avoid fork/exec overhead and achieve sub-millisecond synchronous injection during DNS snooping.

### 9.2. IPSet System Inventory (KN-1012/1811)
Amnis MUST NOT collide with system-managed tables identified during Scout probes. Common prefixes include `_NDM_`, `_UPNP_`.

---

## 10. Advanced Monitoring (RRD History)
Available RCI telemetry endpoints for time-series resource inspection:
*   **CPU Usage History**: `GET /rci/show/system/rrd/cpu`
*   **Memory Usage History**: `GET /rci/show/system/rrd/memory`
*   **Interface Throughput**: `GET /rci/show/interface/rrd?name=<interface_id>`

---

## 11. Error Protocols & Diagnostics
*   **HTTP 200 OK with Internal Error**: API returns 200 even if the command is invalid. The client **MUST** inspect the body for the `status` array (`internal/platform/rci/`).
*   **exit status 127**: Received when an `ndmc` CLI command is sent to a firmware version that has removed/moved that command. Fundamental indicator to use direct JSON RCI.
*   **argument parse error**: Received when the `ndmc` shell fails to process special characters in URLs. Switch to direct RCI JSON POST.
*   **HTTP 401 Unauthorized**: Challenge-Response protocol (Section 2) required.
*   **HTTP 403 Forbidden**: Invalid session, missing headers (Referer/User-Agent), or firewall blocking.
*   **HTTP 404 Not Found**: Path not implemented in the current firmware version. Use path-probing to detect firmware branch.
*   **HTTP 400 Bad Request**: Malformed JSON or context violation (e.g., NDM configuration lock contention during `POST /rci/system/configuration/save`).

---

## See Also

- [Ironclad PBR Orchestration](../explanation/ironclad-pbr-orchestration.md)
- [Amnis Architecture](../explanation/amnis-architecture.md)
- [CLI & Configuration Reference](cli-and-config-spec.md)

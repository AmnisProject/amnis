---
description: "Authoritative multi-platform reference for all amnis CLI subcommands, amnis.json schema, Keenetic Entware vs OpenWrt fw4 paths, and system hooks."
---

# CLI & Configuration Reference

## 1. Command-Line Interface (`amnis`)

Both **Keenetic (`cmd/amnis`)** and **OpenWrt (`cmd/amnis-wrt`)** expose the same vendor-neutral CLI engine (`internal/cli/`):

```text
amnis [global options] <command> [options]
```

### Global Options

| Flag | Alias | Description |
| :--- | :--- | :--- |
| `--sysctx-debug <file>` | `-sd` | Dump discovered Keenetic system context to a JSON file *(Keenetic only)*. |
| `--log-file <file>` | `-l` | Write logfmt operational logs to a rotating file (`2 MB` cap) and DNS queries to `<LogDir>/amnis-queries.log`. |
| `--debug` | `-d` | Enable `DEBUG` log verbosity. |
| `--version` | `-v` | Print binary version, git commit, build date, and `GOOS/GOARCH`. |

### Subcommands

| Command | Description |
| :--- | :--- |
| `amnis setup [--preset <file.json>]` | Run the Dual Setup Wizard (`CLI` or `Web-UI` + QR) or apply a headless JSON preset (supports `-` for stdin). |
| `amnis start` | Run the foreground Amnis daemon (DNS micro-proxy `:9753`, Built-in DoH, ULM 2.0 L7+L3 engines, AWG 3.1+ tunnel supervisor & watchdog, IPSet/`nftables` PBR, per-device MAC rules, and optional LAN WebUI). |
| `amnis stop` / `amnis restart` | Stop or restart the system service (`/opt/etc/init.d/S96amnis` on Keenetic · `/etc/init.d/amnis` `procd` on OpenWrt). |
| `amnis pause` / `amnis resume` | Temporarily suspend or restore DNS/mangle traffic interception without stopping the tunnel. |
| `amnis status [-w\|--watch] [--json]` | Show operational health report (scope, DNS hardening + ForceDoH warning, AWG 3.1+ tunnel, ULM + IPSet/`nft` counters, `VmRSS`, VPN RX/TX, recent logs). `-w` refreshes live. |
| `amnis doctor [--json]` | Run 5-stage live end-to-end self-diagnostics (daemon PID, AWG link, PBR & `iptables`/`nftables`, DNS `:9753`, tunnel egress trace). |
| `amnis update [--check] [--version vX.Y.Z] [--force]` | Fail-closed OTA upgrade of `amnis` and bundled `amneziawg-go` with SHA-256 verification (`checksums-<arch>.txt` on Keenetic, `checksums-openwrt.txt` on OpenWrt), smoke-check, readiness wait, and `.bak` rollback. |
| `amnis vpn [list\|inspect\|add\|set\|apply\|del\|relay\|failover]` | Manage stored AmneziaWG 3.1+ Mode A profiles (`inspect [--json]` shows secret-free AWG 3.1+ params; `set`/`apply` accept `--backend auto\|native\|userspace`; `relay` manages Cascade Relay; `failover status\|set\|on\|off\|clear` configures multi-tunnel & relay auto-failover). |
| `amnis ulm [catalog\|list\|add-domain\|remove-domain\|add-list\|remove-list\|sync\|update]` | Manage the 13 built-in ULM 2.0 lists, custom/remote providers (`add-list --bypass` for `route_id=0`, automatic GitHub `blob -> raw` normalization), SHA-256 OTA list feed (`update [--feed-url]`), CIDR lists, and `<ConfigDir>/custom_domains.list`. |
| `amnis devices [list\|set\|reset] [--json]` | Discover LAN clients (`RCI show ip hotspot` on Keenetic · `ubus` / `/tmp/dhcp.leases` + ARP on OpenWrt) and assign per-device MAC policies (`split`, `full`, `direct`) with FastNAT-safe `/proc/net/nf_conntrack` VPN RX/TX accounting. |
| `amnis webui [status\|enable\|disable\|passwd]` | Manage the unified optional LAN-only Svelte 5 WebUI (`br0:9780` on Keenetic · `br-lan:9780` on OpenWrt), print mobile QR onboarding link, or reset the `bcrypt` password. |
| `amnis dns [list\|add\|del\|doh\|doh-builtin\|quic\|zone] [--json]` | Manage trusted DoH upstreams, toggle `ForceDoH` (`doh on\|off`), toggle the built-in RFC 8484 Go DoH client (`doh-builtin on\|off`), manage private Split-DNS zones (`zone list\|add\|del`), or hot-apply VPN-scoped QUIC blocking (`quic on\|off`). |
| `amnis route [list\|add\|del] [--json]` | Manage explicit Site-to-Site RFC1918 IPv4 CIDR routes (`AMNIS_S2S` / `amnis_s2s` outbound + scoped `AMNIS_S2S_IN` / `fw4` inbound by default; pass `--no-inbound` for outbound-only, with automatic local LAN anti-lockout validation). |
| `amnis service <start\|stop\|restart\|status\|pause\|resume\|logs\|uninstall>` | Control the platform init script (`S96amnis` or `procd`), tail logs (`logs [--queries\|--resources] [--level info\|warn\|error]`), or uninstall. |
| `amnis probe [--trace <domain>] [--json]` | Print router hardware/readiness inventory, or trace live ULM (`Matched List`) → DNS → IPSet/`nft` → PBR routing for a domain. |
| `amnis collect [-o <archive.tar.gz>]` | Package redacted (`[REDACTED]`) config, `iptables-save` or `nft list table inet amnis`, set dumps, routing tables, and rotating logs into a diagnostic tarball. |
| `amnis uninstall [--full]` | Stop daemon, flush netfilter/PBR/set state, remove hooks & init script, and (`--full`) restore pre-install RCI snapshot (Keenetic) / remove `fw4` include (OpenWrt) and delete config. |
| `amnis version` | Print binary version and build metadata. |

---

## 2. Configuration File (`amnis.json`)

Stored at **`/opt/etc/amnis/amnis.json`** (Keenetic Entware) or **`/etc/amnis/amnis.json`** (OpenWrt). Persisted exclusively via `internal/platform/atomicfs` (`WriteAtomic`: temp file -> `fsync` -> `os.Rename` -> dir `fsync` with `.bak` recovery). Maximum accepted size is `1 MB`.

### Canonical Data-Plane Constants (`internal/core/config/types.go`)

| Constant | Value | Purpose |
| :--- | :--- | :--- |
| `DefaultFwmark` | `0x64` (`0x64..0x73`, `mask 0xff`) | 8-bit `CONNMARK` / `fwmark` values for `route_id 1..16` (preserves upper 24 bits for OpenWrt `mwan3`/`SQM`). |
| `DefaultTableID` | `100` (`100..115`) | Dedicated Linux routing table IDs (`< 255` for Kernel 4.9). |
| `DefaultPBRPriority` | `90` (`90..105`) | `ip rule` priorities preempting Keenetic NDM and OpenWrt default routing policies. |
| `DefaultIPSetName` | `amnis_unlock` (`amnis_unlock_2..16`) | Kernel `ipset hash:net` (Keenetic) or `nft` `ipv4_addr` interval sets inside `table inet amnis` (OpenWrt). |
| `DefaultListenPort` | `9753` | Loopback UDP + TCP DNS Micro-Proxy listen port (`127.0.0.1:9753`). |
| `DefaultWebUIPort` | `9780` (OFF by default) | Optional LAN-only Control API & unified embedded Svelte 5 SPA (`br0:9780` / `br-lan:9780`). |
| `DefaultDNSMode` | `"standalone"` | Built-in Go DNS Micro-Proxy mode. |

### JSON Schema

```json
{
  "version": 1,
  "network": {
    "anchor_interface": "br0",
    "disable_ipv6": true,
    "block_quic": false,
    "bridge_dns_snapshot": []
  },
  "dns": {
    "mode": "standalone",
    "force_doh": true,
    "allow_plaintext_fallback": false,
    "local_upstream": "",
    "listen_port": 9753,
    "upstreams": [
      { "name": "Cloudflare", "host": "cloudflare-dns.com", "url": "https://1.1.1.1/dns-query" },
      { "name": "Google", "host": "dns.google", "url": "https://8.8.8.8/dns-query" },
      { "name": "Quad9", "host": "dns.quad9.net", "url": "https://9.9.9.9/dns-query" }
    ]
  },
  "ulm": {
    "cache_dir": "/opt/var/amnis/cache",
    "providers": [
      {
        "id": "antifilter-community",
        "name": "Community Anti-Filter List",
        "url": "https://antifilter.download/list/domains.lst",
        "route_id": 1,
        "tags": ["community", "ru"]
      }
    ]
  },
  "active_connections": [
    {
      "id": "default",
      "profile": "/opt/etc/amnis/vpn/default.conf",
      "interface": "awg0",
      "route_id": 1,
      "enabled": true
    }
  ],
  "payload": {
    "vpn_profiles_dir": "/opt/etc/amnis/vpn"
  }
}
```

### Field Notes

- `network.anchor_interface`: Managed bridge (`br0` for Main LAN or `br2`..`br9` for Split Wi-Fi).
- `network.block_quic`: Optional (`false` by default). When `true`, installs `filter/AMNIS_QUIC` to reject `UDP/443` (`icmp-port-unreachable`, fallback `DROP`) strictly for VPN-marked flows (`0x64..0x73/0xff`), forcing HTTP/3 clients (e.g. SmartTube/AndroidTV) onto TCP/HTTP2 with PMTU clamping without affecting Direct WAN.
- `network.site_to_site_subnets`: Optional list of `{ cidr, route_id, comment, allow_inbound, allow_router_input }` IPv4 CIDRs routed via `mangle/AMNIS_S2S` ahead of global RFC1918 LAN bypass, protected by local LAN anti-lockout checks. `allow_inbound` defaults to `true` (scoped VPN → LAN `FORWARD` accept for the configured CIDR only; set `false` for outbound-only). `allow_router_input` is opt-in (`false` by default) and opens scoped `INPUT` access (`AMNIS_S2S_ROUTER_IN` / OpenWrt `fw4 input`) directly to the router itself (WebUI/SSH/DNS) for that CIDR.
- `network.bridge_dns_snapshot`: Pre-install RCI DNS servers saved before hardening so `uninstall --full` restores router state cleanly.
- `dns.builtin_doh`: Optional (`false` by default on Keenetic). When `true` and `local_upstream` is empty, resolves public DNS queries directly over RFC 8484 HTTPS (`internal/core/dns/doh.go`) with upstream failover.
- `dns.split_zones`: Optional list of `{ domain, upstream }` private Split-DNS zones resolved via longest-suffix match strictly to `upstream` (`IP[:port]`) before public DoH/NDM.
- `dns.allow_plaintext_fallback`: Defaults to `false` (no silent plaintext DNS leaks). When `local_upstream` fails, Amnis first fails over to local NDM DoH (`127.0.0.1:53`); direct UDP `1.1.1.1:53` is only tried when explicitly opted in.
- `active_connections[].interface`: `nwg0` on KeeneticOS >= 5.2 (Native RCI kernel path) or `awg0` on KeeneticOS 4.x–5.1 (Userspace `amneziawg-go` 3.1+ UAPI path).
- `active_connections[].backend`: Optional transport selector (`""` / `"auto"` | `"native"` | `"userspace"`).
- `active_connections[].profile`: Path/name of a stored `.conf` profile, or an existing Keenetic system tunnel ID (e.g. `Wireguard0` / `nwg0`) bound via `SystemProvisioner`.
- `active_connections[].failover`: Optional auto-failover policy (`enabled`, `mode`: `relay_fallback` | `backup_profile` | `both`, `backup_profile`, `fail_threshold`, `cooldown_sec`, `auto_failback`, `failback_interval_sec`).
- `active_connections[].relay`: Optional `{ "enabled": true, "host": "198.51.100.10", "port": 51820, "orig_endpoint": "..." }` Cascade Relay overlay applied via `EffectiveEndpoint()` without mutating the source `.conf`. For system `Wireguard*` tunnels, `SystemProvisioner` updates the peer endpoint via RCI `ExecuteRaw` and stores `orig_endpoint` for clean rollback when disabled.
- `devices`: Optional array of per-device MAC policies (`[]DevicePolicy`: `mac`, `mode`: `split` | `full` | `direct`, `route_id`: `1..16`, optional `name`) applied via `AMNIS_DEVICES` (`xt_mac` or IPSet fallback) and tracked via FastNAT-safe `/proc/net/nf_conntrack` (`AMNIS_ACCT` fallback).
- `webui`: Optional LAN Control API settings (`enabled`: `false` by default, `port`: `9780`, `password_hash`: `bcrypt` cost 10). Supports async `/api/v1/service/{restart,pause,resume}`, 1-click OTA `/api/v1/update/{check,apply}`, active VPN latency probing (`POST /api/v1/vpn/ping`), SSRF-safe list preview, and SSE DNS Inspector. When disabled, zero ports are opened and zero UI memory is allocated.
- `amnis stop` / `restart`: Stops the daemon and cleans up Amnis PBR/mangle rules without reverting router-level DoH or IPv6 settings (full RCI restoration runs on `amnis uninstall --full`).

---

## 3. Headless Setup Preset (`--preset` / `--stdin-json`)

```json
{
  "bridge": "br2",
  "split_wifi_ssid": "Keenetic-Amnis",
  "split_wifi_password": "StrongPassword123",
  "split_wifi_subnet": "192.168.77.1/24",
  "vpn_profile": "/opt/etc/amnis/vpn/awg31.conf",
  "ulm_providers": ["itdog-inside", "itdog-youtube", "itdog-discord", "custom-local"],
  "disable_ipv6": true,
  "force_doh": true,
  "local_dns_upstream": ""
}
```

- `disable_ipv6` and `force_doh` are `*bool` internally: omitting them defaults to `true`, while explicitly passing `false` overrides the default.
- `bridge` is required and normalized (`Bridge2` -> `br2`).

---

## 4. Runtime Files, `PlatformPaths` & System Hooks

`internal/core/platform/paths.go` encapsulates all platform filesystem differences between **`KeeneticEntwarePaths()`** and **`OpenWrtPaths()`** (guarded by `TestNoHardcodedOptPaths`):

| Artifact | Keenetic (Entware) | OpenWrt (`fw4` / `procd`) | Purpose |
| :--- | :--- | :--- | :--- |
| **Main Binary** | `/opt/sbin/amnis` (symlink `/opt/bin/amnis`) | `/usr/sbin/amnis` (symlink `/usr/bin/amnis`) | Static Go binary (`cmd/amnis` or `cmd/amnis-wrt`). |
| **Userspace AWG 3.1+** | `/opt/bin/amneziawg-go` | `/usr/bin/amneziawg-go` | Bundled `amneziawg-go` 3.1+ Mode A daemon (`awg0`). |
| **Primary Config** | `/opt/etc/amnis/amnis.json` | `/etc/amnis/amnis.json` | Atomic JSON configuration (+ `.bak` recovery). |
| **VPN Profiles** | `/opt/etc/amnis/vpn/*.conf` | `/etc/amnis/vpn/*.conf` | Stored AmneziaWG 3.1+ Mode A profiles (`0600`). |
| **ULM & Custom Lists** | `/opt/etc/amnis/lists/*.list`, `custom_domains.list` | `/etc/amnis/lists/*.list`, `custom_domains.list` | Materialized ULM 2.0 lists, local overrides & bypass lists. |
| **Shadow Cache** | `/opt/var/amnis/cache` | `/var/cache/amnis` | Atomic shadow cache for remote ULM providers. |
| **Service Init Script** | `/opt/etc/init.d/S96amnis` | `/etc/init.d/amnis` (`USE_PROCD=1`) | Managed daemon lifecycle (`flock` on Keenetic, `procd` respawn on OpenWrt). |
| **Firewall / DNS Hook** | `/opt/etc/ndm/netfilter.d/100-amnis-dns` + `/opt/etc/amnis/amnis.env` | `/usr/share/nftables.d/chain-pre/forward/100-amnis-vpn.nft` + `table inet amnis` | NDM DNS DNAT hook (Keenetic) / `fw4` flow-offloading coexistence hook + atomic `nft` table (OpenWrt). |
| **Operational Logs** | `/opt/var/log/amnis.log` | `/var/log/amnis.log` | Rotating logfmt operational log (max 2 MB + `.1`). |
| **DNS Query Logs** | `/opt/var/log/amnis-queries.log` | `/var/log/amnis-queries.log` | Rotating DNS snooping logfmt log (`component=dns-query`, max 2 MB + `.1`). |
| **PID File** | `/var/run/amnis.pid` | `/var/run/amnis.pid` | Process PID file in RAM tmpfs checked via `kill(pid, 0)`. |
| **Default Bridge** | `br0` (or Split Wi-Fi `br2`) | `br-lan` | Default LAN bridge for DNS interception & WebUI bind. |
| **OTA Checksums** | `checksums-<arch>.txt` (`amnis_<ver>_<arch>.tar.gz`) | `checksums-openwrt.txt` (`amnis-wrt_<ver>_<arch>.tar.gz`) | Fail-closed SHA-256 verification manifest for `amnis update`. |

---

## See Also

- [Amnis Architecture](../explanation/amnis-architecture.md)
- [Keenetic Installation & Setup Guide](../how-to/installation-and-setup.md)
- [OpenWrt Installation & Setup Guide](../how-to/openwrt-setup.md)
- [Ironclad DNS Core Specification](ironclad-dns-core-spec.md)

// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

export interface AuthMeResponse {
  mode: 'authenticated' | 'unauthenticated' | 'setup_required' | 'setup_session';
  is_setup: boolean;
  has_password: boolean;
  setup_active: boolean;
  version: string;
  license?: string;
  source_url?: string;
}

export interface DNSUpstreamStat {
  target: string;
  role: 'primary' | 'ndm_failover' | 'fallback' | string;
  queries: number;
  avg_latency_ms: number;
}

export interface DNSClientStat {
  client_ip: string;
  device_name?: string;
  queries: number;
  hits: number;
}

export interface TelemetrySnapshot {
  timestamp: string;
  network: {
    vpn_handshake_age_ns?: number;
    vpn_rx_bytes: number;
    vpn_tx_bytes: number;
    vpn_rx_24h_bytes?: number;
    vpn_tx_24h_bytes?: number;
    vpn_active: boolean;
    vpn_protocol: string;
    vpn_endpoint: string;
    vpn_iface?: string;
  };
  services: {
    global_status: string;
    workers: Record<string, string>;
  };
  intelligence: {
    ipset_count: number;
  };
  dns: {
    queries_total: number;
    hits_total: number;
    bypass_total: number;
    direct_dev_total: number;
    blocked_aaaa?: number;
    qps: number;
    avg_latency_ms?: number;
    upstreams?: DNSUpstreamStat[];
    top_clients?: DNSClientStat[];
  };
  system: {
    uptime: number;
    system_uptime?: number;
    memory_used_mb: number;
    memory_free_mb: number;
    proc_rss_kb: number;
    go_heap_kb: number;
    go_sys_kb: number;
    goroutines: number;
    cpu_cores?: number;
    load_average?: number[];
  };
}

export interface StatusResponse {
  version: string;
  paused: boolean;
  snapshot?: TelemetrySnapshot;
  config?: {
    anchor_interface: string;
    disable_ipv6: boolean;
    block_quic?: boolean;
    force_doh: boolean;
    local_upstream?: string;
    providers_count: number;
    devices_count: number;
    connections: ActiveConnection[];
  };
}

export interface MetricPoint {
  ts: number;
  vpn_rx_bytes: number;
  vpn_tx_bytes: number;
  handshake_age_sec: number;
  dns_qps: number;
  dns_avg_latency_ms?: number;
  rss_kb: number;
  go_heap_kb: number;
  goroutines: number;
  ipset_count: number;
  vpn_active: boolean;
}

export interface QueryEvent {
  ts: string;
  took_us: number;
  client_ip: string;
  device_name?: string;
  domain: string;
  proto: string;
  status: string;
  route_id: number;
  list_name?: string;
  upstream?: string;
  ips?: string[];
}

export interface DNSInspectorContext {
  anchor_interface?: string;
  anchor_cidrs?: string[];
  active_clients_on_anchor: number;
  client_remote_ip?: string;
  client_in_anchor: boolean;
  hydrated: boolean;
}

export interface DNSRecentResponse {
  events: QueryEvent[];
  context?: DNSInspectorContext;
}

export interface DeviceInfo {
  vpn_rx_bytes: number;
  vpn_tx_bytes: number;
  mac: string;
  ip?: string;
  name: string;
  hostname?: string;
  interface?: string;
  active: boolean;
  rx_bytes: number;
  tx_bytes: number;
  mode: 'split' | 'full_vpn' | 'direct';
  route_id: number;
}

export interface DoHServer {
  name: string;
  host?: string;
  url: string;
}

export interface SplitDNSZone {
  domain: string;
  upstream: string;
}

export interface SubnetRoute {
  cidr: string;
  route_id: number;
  comment?: string;
  allow_inbound?: boolean;
  allow_router_input?: boolean;
}

export interface SubnetsResponse {
  subnets: SubnetRoute[];
  local_lan_cidrs: string[];
}

export interface FailoverConfig {
  enabled: boolean;
  mode?: string;
  backup_profile?: string;
  fail_threshold?: number;
  cooldown_sec?: number;
  auto_failback?: boolean;
  failback_interval_sec?: number;
}

export interface FailoverState {
  enabled: boolean;
  mode?: string;
  active_kind?: string;
  active_profile?: string;
  active_endpoint?: string;
  failover_active: boolean;
  slots_count: number;
  switch_count: number;
  consecutive_failures: number;
  last_switch_at?: string;
  last_reason?: string;
}

export interface FailoverResponse {
  config: FailoverConfig;
  state?: FailoverState | null;
}

export interface DNSConfigResponse {
  disable_ipv6: boolean;
  block_quic?: boolean;
  force_doh: boolean;
  builtin_doh?: boolean;
  allow_plaintext_fallback: boolean;
  local_upstream?: string;
  listen_port: number;
  upstreams: DoHServer[];
  split_zones?: SplitDNSZone[];
  default_upstreams: DoHServer[];
}

export interface DevicesResponse {
  backend: string;
  devices: DeviceInfo[];
}

export interface CatalogEntry {
  id: string;
  name: string;
  category: string;
  kind: string;
  description: string;
  route_id: number;
  default_enabled: boolean;
}

export interface ProviderConfig {
  id: string;
  name: string;
  url: string;
  route_id: number;
  tags?: string[];
}

export interface CatalogResponse {
  catalog: CatalogEntry[];
  active: ProviderConfig[];
  user_lists?: ProviderConfig[];
  provider_entries?: Record<string, number>;
  custom_unlock: string[];
  custom_bypass: string[];
  default_ids: Record<string, boolean>;
  max_route_id: number;
}

export interface ListPreviewResponse {
  resolved_url?: string;
  domains: number;
  cidrs: number;
  total: number;
  sample: string[];
}

export interface RelayConfig {
  enabled: boolean;
  host: string;
  port: number;
}

export interface ActiveConnection {
  id: string;
  profile: string;
  interface?: string;
  backend?: '' | 'auto' | 'native' | 'userspace';
  route_id: number;
  enabled: boolean;
  relay?: RelayConfig;
}

export interface VPNCapabilities {
  platform?: 'keenetic' | 'openwrt' | string;
  native_supported: boolean;
  userspace_available: boolean;
  os_release: string;
  awg_mode: string;
}

export interface VPNProfileDetails {
  description?: string;
  iface?: string;
  address?: string;
  mtu?: number;
  keepalive?: number;
  keepalive_range?: string;
  public_key_short?: string;
  connected?: boolean;
  handshake_age_sec?: number;
  rx_bytes?: number;
  tx_bytes?: number;
  header_protection?: boolean;
  disable_cookies?: boolean;
  cps_count?: number;
  obfs_params?: Record<string, string>;
  table_id?: number;
  fwmark?: string;
}

export interface VPNProfileView {
  name: string;
  endpoint: string;
  source: 'store' | 'system';
  backend?: string;
  active: boolean;
  route_id?: number;
  relay_host?: string;
  relay_port?: number;
  relay_enabled?: boolean;
  details?: VPNProfileDetails;
}

export interface VPNProfilesResponse {
  profiles: VPNProfileView[];
  connections: ActiveConnection[];
  capabilities?: VPNCapabilities;
}

export interface LatencyTargetResult {
  latency_ms: number;
  name: string;
  host: string;
  ok: boolean;
  error?: string;
}

export interface TunnelLatencyReport {
  iface: string;
  exit_ip?: string;
  location?: string;
  colo?: string;
  checked_at: string;
  targets: LatencyTargetResult[];
}

export interface SystemInfoResponse {
  version: string;
  license?: string;
  source_url?: string;
  platform?: 'keenetic' | 'openwrt' | string;
  supports_split_wifi?: boolean;
  model: string;
  arch: string;
  os_release: string;
  awg_mode: string;
  native_supported: boolean;
  userspace_available: boolean;
  segment: string;
  webui_addr: string;
  xt_mac_backend: string;
  disable_ipv6: boolean;
  force_doh: boolean;
  pid: number;
}

export interface SystemLogsResponse {
  path: string;
  lines: string[];
  note?: string;
}

export interface DoctorCheck {
  id: string;
  name: string;
  status: 'ok' | 'warn' | 'error';
  summary: string;
}

export interface DoctorReport {
  healthy: boolean;
  failures: number;
  checks: DoctorCheck[];
}

export interface ProbeTraceResult {
  latency_ms: number;
  domain: string;
  ulm_matched: boolean;
  ulm_action: string;
  list_name?: string;
  route_id: number;
  ipset_name?: string;
  dns_addr: string;
  resolved_ips?: string[];
  aaaa_count: number;
  ipset_hits?: string[];
  dns_error?: string;
}

export interface SetupSegmentView {
  id: string;
  bridge: string;
  description: string;
  address?: string;
}

export interface SetupAuditResponse {
  platform?: 'keenetic' | 'openwrt' | string;
  supports_split_wifi?: boolean;
  default_bridge?: string;
  audit?: {
    selected_bridge?: string;
    selected_bridge_id?: number;
    components?: {
      has_doh?: boolean;
      os_release?: string;
      awg_version?: string;
      awg_ready?: boolean;
    };
  };
  segments?: SetupSegmentView[];
  profiles?: VPNProfileView[];
  has_password?: boolean;
  current_bridge?: string;
  current_relay?: string;
  current_dns?: {
    disable_ipv6?: boolean;
    force_doh?: boolean;
    local_upstream?: string;
  };
  catalog: CatalogEntry[];
  default_ulm_ids: Record<string, boolean>;
  default_web_port?: number;
}

export interface UpdateCheckResponse {
  current: string;
  latest: string;
  available: boolean;
  release_url?: string;
  checked_at: string;
  error?: string;
}

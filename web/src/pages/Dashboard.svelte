<!-- Copyright (c) 2026 Amnis Project | SPDX-License-Identifier: AGPL-3.0-only -->
<script lang="ts">
  import { onMount } from 'svelte';
  import { api, APIError, formatBytes, formatDurationSec, formatRate, waitForReconnect } from '../lib/api';
  import { t } from '../lib/i18n.svelte';
  import { confirmAction, globalState, toast } from '../lib/ui.svelte';
  import HelpTip from '../components/HelpTip.svelte';
  import Icon from '../components/Icon.svelte';
  import Sparkline from '../components/Sparkline.svelte';
  import type { DeviceInfo, DevicesResponse, MetricPoint, StatusResponse } from '../lib/types';

  interface Props {
    onNavigate?: (tab: string, sub?: 'live' | 'settings', device?: string) => void;
  }

  let { onNavigate }: Props = $props();

  let status = $state<StatusResponse | null>(null);
  let history = $state<MetricPoint[]>([]);
  let devices = $state<DeviceInfo[]>([]);
  let loading = $state(true);
  let errorMsg = $state('');
  let actionBusy = $state(false);

  async function refresh() {
    if (document.hidden && !loading) return;
    try {
      const [st, hist, devs] = await Promise.all([
        api.get<StatusResponse>('/api/v1/status'),
        api.get<{ points: MetricPoint[] }>('/api/v1/metrics/history'),
        api.get<DevicesResponse>('/api/v1/devices').catch(() => null),
      ]);
      status = st;
      history = hist.points ?? [];
      if (devs?.devices) devices = devs.devices;
      globalState.paused = st.paused;
      if (st.snapshot) {
        globalState.vpnActive = st.snapshot.network.vpn_active;
        globalState.vpnIface = st.snapshot.network.vpn_iface ?? '';
        globalState.vpnLoaded = true;
      }
      errorMsg = '';
    } catch (err) {
      errorMsg = err instanceof APIError ? err.message : 'Failed to fetch status';
    } finally {
      loading = false;
    }
  }

  async function runService(action: 'pause' | 'resume' | 'restart') {
    if (action === 'pause') {
      const ok = await confirmAction({
        title: t('confirmPauseTitle'),
        message: t('confirmPauseMsg'),
        confirmLabel: t('pause'),
        danger: true,
      });
      if (!ok) return;
    } else if (action === 'restart') {
      const ok = await confirmAction({
        title: t('confirmRestartTitle'),
        message: t('confirmRestartMsg'),
        confirmLabel: t('restart'),
      });
      if (!ok) return;
    }

    actionBusy = true;
    try {
      await api.post(`/api/v1/service/${action}`).catch(() => null);
      await waitForReconnect(14, 900);
      if (action === 'restart') globalState.restartRequired = false;
      toast.ok(t('saved'));
      await refresh();
    } catch (err) {
      toast.err(err instanceof APIError ? err.message : 'Action failed');
    } finally {
      actionBusy = false;
    }
  }

  onMount(() => {
    void refresh();
    const id = window.setInterval(() => void refresh(), 5000);
    const onVis = () => { if (!document.hidden) void refresh(); };
    document.addEventListener('visibilitychange', onVis);
    return () => {
      window.clearInterval(id);
      document.removeEventListener('visibilitychange', onVis);
    };
  });

  const snap = $derived(status?.snapshot);
  const cfg = $derived(status?.config);

  const rates = $derived.by(() => {
    if (history.length < 2) return { total: [] as number[], rx: 0, tx: 0 };
    const total: number[] = [];
    let lastRx = 0;
    let lastTx = 0;
    for (let i = 1; i < history.length; i++) {
      const prev = history[i - 1];
      const cur = history[i];
      if (cur.ts <= prev.ts) continue;
      const dt = cur.ts - prev.ts;
      const dRx = Math.max(0, cur.vpn_rx_bytes - prev.vpn_rx_bytes) / dt;
      const dTx = Math.max(0, cur.vpn_tx_bytes - prev.vpn_tx_bytes) / dt;
      total.push(dRx + dTx);
      lastRx = dRx;
      lastTx = dTx;
    }
    return { total, rx: lastRx, tx: lastTx };
  });

  const latencySeries = $derived(
    history.map((p) => (typeof p.dns_avg_latency_ms === 'number' && p.dns_avg_latency_ms > 0 ? p.dns_avg_latency_ms : null)),
  );
  const historyWindowLabel = $derived.by(() => {
    if (history.length < 2) return '';
    const spanSec = Math.max(0, history[history.length - 1].ts - history[0].ts);
    if (spanSec < 60) return `${spanSec}s`;
    const mins = Math.max(1, Math.round(spanSec / 60));
    return `${t('dnsWindowLabel')}: ${mins}m`;
  });

  function formatUpstreamName(raw: string): string {
    if (raw === 'builtin-doh') return t('dnsUpstreamBuiltinDoh');
    if (raw === '127.0.0.1:53') {
      return cfg?.force_doh ? t('dnsUpstreamRouterDoh') : t('dnsUpstreamRouter');
    }
    return raw.replace(/^https?:\/\//i, '').replace(/\/dns-query.*$/i, '');
  }

  const primaryUpstreamName = $derived.by(() => {
    const target = snap?.dns.upstreams?.[0]?.target;
    return target ? formatUpstreamName(target) : '';
  });

  const hsAgeSec = $derived(
    snap?.network.vpn_handshake_age_ns && snap.network.vpn_handshake_age_ns > 0
      ? Math.floor(snap.network.vpn_handshake_age_ns / 1e9)
      : null,
  );
  const hsStale = $derived(hsAgeSec !== null && hsAgeSec > 240);
  const vpnRx24h = $derived(snap ? (snap.network.vpn_rx_24h_bytes ?? snap.network.vpn_rx_bytes) : 0);
  const vpnTx24h = $derived(snap ? (snap.network.vpn_tx_24h_bytes ?? snap.network.vpn_tx_bytes) : 0);
  const directDnsCount = $derived(
    snap ? Math.max(0, snap.dns.queries_total - snap.dns.hits_total) : 0,
  );
  const vpnDnsPct = $derived(
    snap && snap.dns.queries_total > 0 ? Math.round((snap.dns.hits_total / snap.dns.queries_total) * 100) : 0,
  );
  const memTotalMB = $derived(
    snap ? snap.system.memory_used_mb + snap.system.memory_free_mb : 0,
  );
  const memPct = $derived(
    memTotalMB > 0 && snap ? Math.min(100, Math.round((snap.system.memory_used_mb / memTotalMB) * 100)) : 0,
  );
  const onlineCount = $derived(devices.filter((d) => d.active).length);

  const topConsumers = $derived.by(() => {
    const withTraffic = devices
      .map((d) => ({
        mac: d.mac,
        name: d.name || d.hostname || d.ip || d.mac,
        active: d.active,
        rx: d.vpn_rx_bytes || 0,
        tx: d.vpn_tx_bytes || 0,
        total: (d.vpn_rx_bytes || 0) + (d.vpn_tx_bytes || 0),
      }))
      .filter((d) => d.total > 0)
      .sort((a, b) => b.total - a.total);
    const sum = withTraffic.reduce((acc, d) => acc + d.total, 0);
    return withTraffic.slice(0, 4).map((d) => ({
      ...d,
      pct: sum > 0 ? Math.max(2, Math.round((d.total / sum) * 100)) : 0,
    }));
  });

  const topDnsClients = $derived.by(() => {
    const raw = snap?.dns.top_clients ?? [];
    if (raw.length === 0) return [];
    const devByIP = new Map<string, DeviceInfo>();
    for (const d of devices) {
      if (d.ip) devByIP.set(d.ip, d);
    }
    const sum = raw.reduce((acc, c) => acc + c.queries, 0);
    return raw.slice(0, 4).map((c) => {
      const dev = devByIP.get(c.client_ip);
      return {
        ip: c.client_ip,
        name: dev?.name || dev?.hostname || c.device_name || c.client_ip,
        active: dev ? dev.active : true,
        queries: c.queries,
        hits: c.hits,
        pct: sum > 0 ? Math.max(2, Math.round((c.queries / sum) * 100)) : 0,
      };
    });
  });
</script>

<div class="stack dash-stack">
  <div class="page-head dash-head">
    <div>
      <h1>{t('dashTitle')}</h1>
      <p>{t('dashSub')}</p>
    </div>
    <div class="row">
      {#if status?.paused}
        <button class="primary sm" onclick={() => runService('resume')} disabled={actionBusy || loading}>
          <Icon name="play" size={14} /> {t('resume')}
        </button>
      {:else}
        <button class="sm" onclick={() => runService('pause')} disabled={actionBusy || loading}>
          <Icon name="pause" size={14} /> {t('pause')}
        </button>
      {/if}
      <button class="sm" onclick={() => runService('restart')} disabled={actionBusy || loading}>
        <Icon name="restart" size={14} /> {t('restart')}
      </button>
    </div>
  </div>

  {#if errorMsg}
    <div class="alert err" role="alert">
      <span>{errorMsg}</span>
      <button class="sm" onclick={() => void refresh()}>{t('refresh')}</button>
    </div>
  {/if}

  {#if cfg && !cfg.force_doh}
    <div class="alert warn" role="status">
      <span>
        {t('dohWarnBanner')}
        {#if cfg.local_upstream}
          <span class="mono">({t('dohWarnUpstream')}: {cfg.local_upstream})</span>
        {/if}
      </span>
      <button class="sm" onclick={() => onNavigate?.('dns', 'settings')}>
        {t('openDnsSettings')}
      </button>
    </div>
  {/if}

  <section class="card hero-status">
    {#if loading}
      <div class="row" style="gap: 12px;">
        <div class="skeleton" style="width: 110px; height: 24px;"></div>
        <div class="skeleton" style="width: 120px; height: 24px;"></div>
        <div class="skeleton" style="width: 240px; height: 18px;"></div>
      </div>
    {:else}
      <div class="between">
        <div class="row" style="gap: 10px;">
          <span class="badge badge-lg {status?.paused ? 'warn' : 'ok'}">
            <span class="dot {!status?.paused ? 'pulse' : ''}"></span>
            {status?.paused ? t('statusPaused') : t('statusRunning')}
          </span>
          <span class="badge badge-lg {snap?.network.vpn_active ? 'stream' : 'err'}">
            <span class="dot"></span>
            {snap?.network.vpn_active ? t('vpnActive') : t('vpnDown')}
          </span>
          {#if snap?.network.vpn_iface || snap?.network.vpn_endpoint}
            <span class="mono hero-meta">
              {snap.network.vpn_iface || 'wg'} · {snap.network.vpn_protocol || 'AWG 3.1+'} · {snap.network.vpn_endpoint}
            </span>
          {/if}
        </div>
        <div class="row" style="gap: 8px;">
          {#if hsAgeSec !== null}
            <span class="badge badge-lg {hsStale ? 'warn' : 'ok'} mono" title={t('handshakeAge')}>
              HS {formatDurationSec(hsAgeSec)}{#if hsStale} · {t('handshakeStale')}{/if}
            </span>
          {/if}
          {#if status?.version}
            <span class="badge mono">v{status.version}</span>
          {/if}
        </div>
      </div>
    {/if}
  </section>

  <section class="grid grid-2 dash-grid">
    <div class="card kpi-card">
      <div class="kpi-head">
        <strong class="card-title">{t('trafficLabel')}</strong>
        <span class="mono rate-pill">
          <span style="color: var(--stream);">↓ {formatRate(rates.rx)}</span>
          <span class="muted"> · </span>
          <span style="color: var(--accent);">↑ {formatRate(rates.tx)}</span>
        </span>
      </div>
      {#if loading}
        <div class="skeleton" style="width: 80%; height: 42px;"></div>
      {:else}
        <div
          class="kpi-metrics mono"
          title={snap ? `${t('trafficTotal')}: ↓ ${formatBytes(snap.network.vpn_rx_bytes)} · ↑ ${formatBytes(snap.network.vpn_tx_bytes)}` : ''}
        >
          <div>
            <span class="lbl">↓ {t('trafficDown')}</span>
            <div class="kpi-val" style="color: var(--stream);">{snap ? formatBytes(vpnRx24h) : '—'}</div>
          </div>
          <div>
            <span class="lbl">↑ {t('trafficUp')}</span>
            <div class="kpi-val" style="color: var(--accent);">{snap ? formatBytes(vpnTx24h) : '—'}</div>
          </div>
          <div>
            <span class="lbl">{t('traffic24hSum')}</span>
            <div class="kpi-val">{snap ? formatBytes(vpnRx24h + vpnTx24h) : '—'}</div>
          </div>
        </div>
      {/if}
      <Sparkline values={rates.total} color="var(--stream)" height={48} zeroFloor windowLabel={historyWindowLabel} formatValue={formatRate} />

      <div class="sub-box">
        <div class="between sub-head">
          <span class="lbl sub-title">{t('topConsumersTitle')}</span>
          <button class="ghost sm sub-link" onclick={() => onNavigate?.('devices')}>
            {t('navDevices')} →
          </button>
        </div>
        {#if topConsumers.length === 0}
          <div class="muted sub-empty">{t('topConsumersEmpty')}</div>
        {:else}
          <div class="top-list">
            {#each topConsumers as dev (dev.mac)}
              <div class="top-item">
                <div class="between top-row">
                  <span class="truncate top-name">
                    <span class="dot" style="color: {dev.active ? 'var(--ok)' : 'var(--muted)'}; margin-right: 6px;"></span>{dev.name}
                  </span>
                  <span class="mono top-val">
                    <strong style="color: var(--stream);">{formatBytes(dev.total)}</strong>
                    <span class="muted"> ({dev.pct}%)</span>
                  </span>
                </div>
                <div class="bar-track"><div class="bar-fill" style="width: {dev.pct}%;"></div></div>
              </div>
            {/each}
          </div>
        {/if}
      </div>
    </div>

    <div class="card kpi-card">
      <div class="kpi-head">
        <strong class="card-title">{t('dnsQpsLabel')}</strong>
        <span class="mono rate-pill">
          {#if primaryUpstreamName}
            <span class="muted">{primaryUpstreamName} · </span>
          {/if}
          <span style="color: var(--accent);">{snap ? snap.dns.queries_total : 0} {t('dnsReqShort')}</span>
          {#if snap?.dns.blocked_aaaa}
            <span class="muted"> · AAAA {snap.dns.blocked_aaaa}</span>
          {/if}
        </span>
      </div>
      {#if loading}
        <div class="skeleton" style="width: 80%; height: 42px;"></div>
      {:else}
        <div class="kpi-metrics mono">
          <div>
            <span class="lbl">{t('dnsAvgLatency')}</span>
            <div class="kpi-val" style="color: var(--accent);">
              {snap?.dns.avg_latency_ms ? `${snap.dns.avg_latency_ms.toFixed(1)} ms` : '—'}
            </div>
          </div>
          <div>
            <span class="lbl">{t('statusHit')}</span>
            <div class="kpi-val" style="color: var(--stream);">
              {snap?.dns.hits_total ?? 0}{#if snap && snap.dns.queries_total > 0}<span class="muted dns-pct"> ({vpnDnsPct}%)</span>{/if}
            </div>
          </div>
          <div>
            <span class="lbl">{t('statusPass')}</span>
            <div class="kpi-val">{directDnsCount}</div>
          </div>
        </div>
      {/if}
      <Sparkline
        values={latencySeries}
        color="var(--accent)"
        height={48}
        windowLabel={historyWindowLabel}
        emptyText={t('dnsNoSamples')}
        formatValue={(v) => `${v.toFixed(1)} ms`}
      />

      <div class="sub-box">
        <div class="between sub-head">
          <span class="lbl sub-title">{t('topDnsClientsTitle')}</span>
          <button class="ghost sm sub-link" onclick={() => onNavigate?.('dns', 'live')}>
            {t('navDns')} →
          </button>
        </div>
        {#if topDnsClients.length === 0}
          <div class="muted sub-empty">{t('topDnsClientsEmpty')}</div>
        {:else}
          <div class="top-list">
            {#each topDnsClients as client (client.ip)}
              <button
                type="button"
                class="top-item top-item-btn"
                title="{client.ip} · {t('statusHit')}: {client.hits} / {client.queries}"
                onclick={() => onNavigate?.('dns', 'live', client.ip)}
              >
                <div class="between top-row">
                  <span class="truncate top-name">
                    <span class="dot" style="color: {client.active ? 'var(--ok)' : 'var(--muted)'}; margin-right: 6px;"></span>{client.name}
                  </span>
                  <span class="mono top-val">
                    <strong style="color: var(--accent);">{client.queries} {t('dnsReqShort')}</strong>
                    <span class="muted"> ({client.pct}%)</span>
                  </span>
                </div>
                <div class="bar-track"><div class="bar-fill bar-fill-dns" style="width: {client.pct}%;"></div></div>
              </button>
            {/each}
          </div>
        {/if}
      </div>
    </div>
  </section>

  <section class="grid grid-2 dash-grid">
    <div class="card stack meta-card">
      <div class="between">
        <strong class="card-title">{t('protectionTitle')}</strong>
        <button class="ghost sm sub-link" onclick={() => onNavigate?.('lists')}>{t('navLists')} →</button>
      </div>
      <div class="meta-grid-3">
        <div class="panel stat-box">
          <span class="lbl">IPSet</span>
          <div class="stat-val mono">{snap?.intelligence.ipset_count ?? 0}</div>
        </div>
        <div class="panel stat-box">
          <span class="lbl">{t('listsActive')}</span>
          <div class="stat-val mono">{cfg?.providers_count ?? 0}</div>
        </div>
        <button type="button" class="panel stat-box stat-btn" onclick={() => onNavigate?.('devices')}>
          <span class="lbl">{t('onlineDevices')}</span>
          <div class="stat-val mono">{onlineCount}<span class="muted" style="font-size: 13px;">/{devices.length}</span></div>
        </button>
        <div class="panel stat-box">
          <span class="lbl">{t('ipv6Guard')}</span>
          <div><span class="badge badge-lg {cfg?.disable_ipv6 ? 'ok' : 'warn'}">{cfg?.disable_ipv6 ? t('enabledOn') : t('enabledOff')}</span></div>
        </div>
        <div class="panel stat-box">
          <span class="lbl">{t('dohGuard')}</span>
          <div><span class="badge badge-lg {cfg?.force_doh ? 'ok' : 'warn'}">{cfg?.force_doh ? t('enabledOn') : t('enabledOff')}</span></div>
        </div>
        <button type="button" class="panel stat-box stat-btn" onclick={() => onNavigate?.('dns', 'settings')}>
          <span class="lbl">{t('quicGuard')}</span>
          <div><span class="badge badge-lg {cfg?.block_quic ? 'ok' : ''}">{cfg?.block_quic ? t('enabledOn') : t('enabledOff')}</span></div>
        </button>
      </div>
    </div>

    <div class="card stack meta-card">
      <div class="between">
        <strong class="card-title">{t('routerResources')}</strong>
        <button class="ghost sm sub-link" onclick={() => onNavigate?.('diag')}>{t('navDiag')} →</button>
      </div>
      <div class="meta-grid">
        <div class="panel stat-box">
          <span class="lbl">{t('rssLabel')}</span>
          <div class="stat-val mono">{snap ? `${(snap.system.proc_rss_kb / 1024).toFixed(1)} MB` : '—'}</div>
          {#if snap && snap.system.go_heap_kb > 0}
            <div class="muted mono stat-sub">
              Heap {(snap.system.go_heap_kb / 1024).toFixed(1)} MB · {snap.system.goroutines} gr
            </div>
          {/if}
        </div>
        <div class="panel stat-box">
          <span class="lbl">{t('uptimeLabel')}</span>
          <div class="stat-val mono">{snap ? formatDurationSec(snap.system.uptime / 1e9) : '—'}</div>
          {#if snap?.system.system_uptime}
            <div class="muted mono stat-sub">
              {t('routerUptimePrefix')}: {formatDurationSec(snap.system.system_uptime / 1e9)}
            </div>
          {/if}
        </div>
        <div class="panel stat-box">
          <span class="lbl lbl-row">
            <span>{t('cpuLoadLabel')}</span>
            <HelpTip text={t('cpuLoadTip')} label={t('cpuLoadLabel')} />
          </span>
          <div class="stat-val mono" style="font-size: 17px;">
            {snap?.system.load_average?.length ? snap.system.load_average.map((v) => v.toFixed(2)).join(' · ') : '—'}
          </div>
          <div class="muted mono stat-sub">
            {t('cpuLoadSub')}{#if snap?.system.cpu_cores} · {snap.system.cpu_cores} {t('cpuCoresUnit')}{/if}
          </div>
        </div>
        <div class="panel stat-box">
          <span class="lbl">
            {t('routerRamLabel')}{#if snap && memTotalMB > 0} · {snap.system.memory_free_mb} MB {t('freeMem')}{/if}
          </span>
          <div class="stat-val mono" style="font-size: 16px;">
            {snap && memTotalMB > 0 ? `${snap.system.memory_used_mb} / ${memTotalMB} MB` : '—'}
            {#if memTotalMB > 0}<span class="muted" style="font-size: 12px;"> ({memPct}%)</span>{/if}
          </div>
          {#if memTotalMB > 0}
            <div class="ram-bar"><div class="ram-fill" style="width: {memPct}%;"></div></div>
          {/if}
        </div>
      </div>
    </div>
  </section>
</div>

<style>
  .dash-stack { gap: 11px; }
  .dash-head { margin-bottom: 0; }
  .dash-grid { gap: 11px; }
  .hero-status { padding: 9px 14px; }
  .hero-meta { font-size: 13.5px; color: var(--muted); }
  .badge-lg { font-size: 11.5px; padding: 3px 9px; }
  .card-title { font-size: 15.5px; font-weight: 600; }
  .kpi-card { display: flex; flex-direction: column; gap: 8px; padding: 13px 15px; }
  .meta-card { gap: 8px; padding: 13px 15px; }
  .kpi-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; flex-wrap: wrap; min-height: 24px; }
  .rate-pill { font-size: 13px; font-weight: 600; }
  .lbl { font-size: 12px; color: var(--muted); display: block; line-height: 1.25; }
  .lbl-row { display: inline-flex; align-items: center; gap: 5px; }
  .kpi-metrics {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 10px;
    align-items: end;
    min-height: 44px;
  }
  .kpi-val {
    font-size: 22px;
    font-weight: 700;
    letter-spacing: -0.02em;
    line-height: 1.15;
    margin-top: 2px;
    white-space: nowrap;
  }
  .dns-pct { font-size: 12.5px; font-weight: 500; }
  .sub-box {
    flex: 1 1 auto;
    display: flex;
    flex-direction: column;
    padding: 8px 11px;
    min-height: 146px;
    border-radius: var(--radius-sm);
    background: var(--bg-inset);
    border: 1px solid var(--border-subtle);
  }
  .sub-head { margin-bottom: 6px; }
  .sub-title { font-weight: 600; }
  .sub-link { min-height: 22px; padding: 1px 6px; font-size: 12px; }
  .sub-empty { font-size: 12.5px; margin: auto 0; }
  .top-list { display: flex; flex-direction: column; gap: 5px; }
  .top-item { display: flex; flex-direction: column; gap: 3px; width: 100%; }
  .top-item-btn {
    padding: 0;
    margin: 0;
    min-height: 0;
    border: 0;
    border-radius: 4px;
    background: transparent;
    text-align: left;
    font-weight: inherit;
    line-height: inherit;
    cursor: pointer;
    transition: opacity 0.14s ease;
  }
  .top-item-btn:hover { opacity: 0.86; border-color: transparent; }
  .top-item-btn:active { transform: none; }
  .top-row { gap: 8px; flex-wrap: nowrap; width: 100%; }
  .top-name { font-size: 13px; font-weight: 500; line-height: 1.3; }
  .top-val { font-size: 12.5px; white-space: nowrap; line-height: 1.3; }
  .bar-track { width: 100%; height: 4px; border-radius: 99px; background: var(--border); overflow: hidden; }
  .bar-fill { height: 100%; background: var(--stream); border-radius: 99px; transition: width 0.3s ease; }
  .bar-fill-dns { background: var(--accent); }
  .meta-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; align-items: stretch; }
  .meta-grid-3 { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 8px; align-items: stretch; }
  .stat-box {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    justify-content: space-between;
    gap: 4px;
    min-height: 62px;
    padding: 8px 11px;
    text-align: left;
  }
  .stat-sub { font-size: 11.5px; line-height: 1.2; }
  .stat-btn {
    margin: 0;
    width: 100%;
    background: var(--bg-inset);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-sm);
    font-weight: inherit;
    line-height: inherit;
    cursor: pointer;
    transition: border-color 0.15s;
  }
  .stat-btn:hover { border-color: var(--accent); }
  .stat-val { font-size: 19px; font-weight: 700; line-height: 1.15; }
  .ram-bar { width: 100%; height: 5px; border-radius: 99px; background: var(--border); overflow: hidden; margin-top: 2px; }
  .ram-fill { height: 100%; background: var(--accent); border-radius: 99px; }
  @media (max-width: 640px) {
    .hero-status { padding: 10px 12px; }
    .hero-meta { font-size: 12px; word-break: break-word; }
    .kpi-metrics { gap: 8px; }
    .kpi-val { font-size: 18px; }
    .sub-box { min-height: 0; }
    .meta-grid-3 { grid-template-columns: repeat(2, minmax(0, 1fr)); }
    .stat-box { min-height: 62px; gap: 4px; }
    .stat-val { font-size: 18px; }
  }
</style>

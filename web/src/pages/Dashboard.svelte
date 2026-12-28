<!-- Copyright (c) 2026 Amnis Project | SPDX-License-Identifier: AGPL-3.0-only -->
<script lang="ts">
  import { onMount } from 'svelte';
  import { api, APIError, formatBytes, formatDurationSec, formatRate } from '../lib/api';
  import { t } from '../lib/i18n.svelte';
  import { confirmAction, globalState, toast } from '../lib/ui.svelte';
  import Icon from '../components/Icon.svelte';
  import Sparkline from '../components/Sparkline.svelte';
  import type { DeviceInfo, DevicesResponse, MetricPoint, StatusResponse } from '../lib/types';

  interface Props {
    onNavigate?: (tab: string, sub?: 'live' | 'settings') => void;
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
      for (let i = 0; i < 14; i++) {
        await new Promise((r) => window.setTimeout(r, 900));
        try {
          const probe = await fetch('/api/v1/auth/me', { credentials: 'same-origin' });
          if (probe.ok) break;
        } catch {
          // waiting for daemon restart
        }
      }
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
      const dt = Math.max(1, cur.ts - prev.ts);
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
  const latencyActive = $derived(latencySeries.filter((v): v is number => v !== null));
  const latencyMin = $derived(latencyActive.length > 0 ? Math.min(...latencyActive) : null);
  const latencyMax = $derived(latencyActive.length > 0 ? Math.max(...latencyActive) : null);
  const historyWindowLabel = $derived.by(() => {
    if (history.length < 2) return '';
    const spanSec = Math.max(0, history[history.length - 1].ts - history[0].ts);
    if (spanSec < 60) return `${spanSec}s`;
    const mins = Math.max(1, Math.round(spanSec / 60));
    return `${t('dnsWindowLabel')}: ${mins}m`;
  });

  function shortUpstreamTarget(raw: string): string {
    return raw.replace(/^https?:\/\//i, '').replace(/\/dns-query.*$/i, '');
  }
  const hsAgeSec = $derived(
    snap?.network.vpn_handshake_age_ns && snap.network.vpn_handshake_age_ns > 0
      ? Math.floor(snap.network.vpn_handshake_age_ns / 1e9)
      : null,
  );
  const hsStale = $derived(hsAgeSec !== null && hsAgeSec > 240);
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
</script>

<div class="stack">
  <div class="page-head">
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

  <section class="grid grid-2">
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
        <div class="skeleton" style="width: 80%; height: 34px; margin: 8px 0;"></div>
      {:else}
        <div class="traffic-totals mono">
          <div>
            <span class="lbl">↓ {t('trafficDown')}</span>
            <div class="kpi" style="color: var(--stream);">{snap ? formatBytes(snap.network.vpn_rx_bytes) : '—'}</div>
          </div>
          <div>
            <span class="lbl">↑ {t('trafficUp')}</span>
            <div class="kpi" style="color: var(--accent);">{snap ? formatBytes(snap.network.vpn_tx_bytes) : '—'}</div>
          </div>
          <div>
            <span class="lbl">{t('trafficSessionSum')}</span>
            <div class="kpi-sub">{snap ? formatBytes(snap.network.vpn_rx_bytes + snap.network.vpn_tx_bytes) : '—'}</div>
          </div>
        </div>
      {/if}
      <Sparkline values={rates.total} color="var(--stream)" zeroFloor formatValue={formatRate} />

      <div class="top-box">
        <div class="between" style="margin-bottom: 6px;">
          <span class="lbl" style="font-weight: 600;">{t('topConsumersTitle')}</span>
          <button class="ghost sm" style="min-height: 24px; padding: 2px 6px;" onclick={() => onNavigate?.('devices')}>
            {t('navDevices')} →
          </button>
        </div>
        {#if topConsumers.length === 0}
          <div class="muted" style="font-size: 13px;">{t('topConsumersEmpty')}</div>
        {:else}
          <div class="top-list">
            {#each topConsumers as dev (dev.mac)}
              <div class="top-item">
                <div class="between" style="gap: 8px; flex-wrap: nowrap;">
                  <span class="truncate" style="font-size: 13.5px; font-weight: 500;">
                    <span class="dot" style="color: {dev.active ? 'var(--ok)' : 'var(--muted)'}; margin-right: 6px;"></span>{dev.name}
                  </span>
                  <span class="mono" style="font-size: 13px; white-space: nowrap;">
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
        {#if snap}
          <span class="badge mono">
            {snap.dns.queries_total} req{#if snap.dns.blocked_aaaa} · AAAA {snap.dns.blocked_aaaa}{/if}
          </span>
        {/if}
      </div>
      {#if loading}
        <div class="skeleton" style="width: 65%; height: 34px; margin: 8px 0;"></div>
      {:else}
        <div class="dns-kpi-row">
          <div>
            <span class="lbl">{t('dnsAvgLatency')}</span>
            <div class="kpi mono">
              {snap?.dns.avg_latency_ms ? `${snap.dns.avg_latency_ms.toFixed(1)} ms` : '—'}
            </div>
            {#if latencyMin !== null && latencyMax !== null}
              <div class="dns-range mono muted">
                min {latencyMin.toFixed(1)} · max {latencyMax.toFixed(1)} ms
              </div>
            {/if}
          </div>
          <div class="dns-split-box">
            <div class="dns-split-labels mono">
              <span style="color: var(--stream);">VPN {snap?.dns.hits_total ?? 0} ({vpnDnsPct}%)</span>
              <span class="muted">{t('statusPass')} {directDnsCount}</span>
            </div>
            <div class="split-track" role="img" aria-label="{t('dnsSummary')}: {vpnDnsPct}% VPN">
              <div class="split-vpn" style="width: {snap && snap.dns.queries_total > 0 ? vpnDnsPct : 0}%;"></div>
            </div>
          </div>
        </div>

        {#if snap?.dns.upstreams && snap.dns.upstreams.length > 0}
          <div class="upstream-list mono">
            {#each snap.dns.upstreams as u (u.target + u.role)}
              <div class="upstream-row">
                <div class="upstream-name">
                  <span class="truncate" title={u.target}>{shortUpstreamTarget(u.target)}</span>
                  <span class="upstream-role">{u.role}</span>
                </div>
                <div class="upstream-metrics">
                  <span class="muted">{u.queries}</span>
                  <strong>{u.avg_latency_ms > 0 ? `${u.avg_latency_ms.toFixed(1)} ms` : '—'}</strong>
                </div>
              </div>
            {/each}
          </div>
        {/if}
      {/if}
      <Sparkline
        values={latencySeries}
        color="var(--accent)"
        height={64}
        windowLabel={historyWindowLabel}
        emptyText={t('dnsNoSamples')}
        formatValue={(v) => `${v.toFixed(1)} ms`}
      />
    </div>
  </section>

  <section class="grid grid-2">
    <div class="card stack" style="gap: 10px;">
      <div class="between">
        <strong class="card-title">{t('protectionTitle')}</strong>
        <button class="ghost sm" onclick={() => onNavigate?.('lists')}>{t('navLists')} →</button>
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
          <div class="stat-val mono">{onlineCount}<span class="muted" style="font-size: 14px;">/{devices.length}</span></div>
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

    <div class="card stack" style="gap: 10px;">
      <div class="between">
        <strong class="card-title">{t('routerResources')}</strong>
        <button class="ghost sm" onclick={() => onNavigate?.('diag')}>{t('navDiag')} →</button>
      </div>
      <div class="meta-grid">
        <div class="panel stat-box">
          <span class="lbl">{t('rssLabel')}</span>
          <div class="stat-val mono">{snap ? `${(snap.system.proc_rss_kb / 1024).toFixed(1)} MB` : '—'}</div>
          {#if snap && snap.system.go_heap_kb > 0}
            <div class="muted mono" style="font-size: 12px;">
              Heap {(snap.system.go_heap_kb / 1024).toFixed(1)} MB · {snap.system.goroutines} gr
            </div>
          {/if}
        </div>
        <div class="panel stat-box">
          <span class="lbl">{t('uptimeLabel')}</span>
          <div class="stat-val mono">{snap ? formatDurationSec(snap.system.uptime / 1e9) : '—'}</div>
        </div>
        <div class="panel stat-box">
          <span class="lbl">Load Avg</span>
          <div class="stat-val mono" style="font-size: 18px;">
            {snap?.system.load_average?.length ? snap.system.load_average.map((v) => v.toFixed(2)).join(' · ') : '—'}
          </div>
        </div>
        <div class="panel stat-box">
          <span class="lbl">RAM ({t('freeMem')})</span>
          <div class="stat-val mono" style="font-size: 17px;">
            {snap && memTotalMB > 0 ? `${snap.system.memory_free_mb} / ${memTotalMB} MB` : '—'}
            {#if memTotalMB > 0}<span class="muted" style="font-size: 13px;"> ({memPct}%)</span>{/if}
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
  .hero-status { padding: 12px 16px; }
  .hero-meta { font-size: 14px; color: var(--muted); }
  .badge-lg { font-size: 12px; padding: 4px 10px; }
  .card-title { font-size: 16px; font-weight: 600; }
  .kpi-card { display: flex; flex-direction: column; justify-content: space-between; gap: 10px; }
  .kpi-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; flex-wrap: wrap; }
  .rate-pill { font-size: 14px; font-weight: 600; }
  .lbl { font-size: 12.5px; color: var(--muted); display: block; }
  .kpi { font-size: 26px; font-weight: 700; letter-spacing: -0.02em; line-height: 1.2; margin-top: 2px; }
  .kpi-sub { font-size: 20px; font-weight: 700; letter-spacing: -0.01em; line-height: 1.2; margin-top: 4px; }
  .traffic-totals { display: flex; gap: 24px; flex-wrap: wrap; align-items: flex-end; }
  .top-box { padding: 10px 12px; border-radius: var(--radius-sm); background: var(--bg-inset); border: 1px solid var(--border-subtle); }
  .top-list { display: flex; flex-direction: column; gap: 7px; }
  .top-item { display: flex; flex-direction: column; gap: 3px; }
  .bar-track { height: 5px; border-radius: 99px; background: var(--border); overflow: hidden; }
  .bar-fill { height: 100%; background: var(--stream); border-radius: 99px; transition: width 0.3s ease; }
  .dns-kpi-row {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    gap: 12px 16px;
    align-items: end;
    margin: 2px 0 4px;
  }
  .dns-range { font-size: 11.5px; margin-top: 3px; }
  .dns-split-box { display: flex; flex-direction: column; gap: 6px; min-width: 0; }
  .dns-split-labels {
    display: flex;
    justify-content: space-between;
    gap: 8px;
    font-size: 12px;
    font-weight: 500;
    flex-wrap: wrap;
  }
  .split-track { height: 7px; border-radius: 99px; background: var(--bg-elev); border: 1px solid var(--border-subtle); overflow: hidden; }
  .split-vpn { height: 100%; background: var(--stream); border-radius: 99px; transition: width 0.3s ease; }
  .upstream-list { display: flex; flex-direction: column; gap: 6px; font-size: 12.5px; padding: 9px 10px; border-radius: var(--radius-sm); background: var(--bg-inset); border: 1px solid var(--border-subtle); }
  .upstream-row { display: flex; align-items: center; justify-content: space-between; gap: 10px; min-width: 0; }
  .upstream-name { display: flex; align-items: center; gap: 6px; min-width: 0; flex: 1 1 auto; }
  .upstream-role {
    flex: 0 0 auto;
    font-size: 10px;
    text-transform: uppercase;
    letter-spacing: 0.03em;
    color: var(--muted);
    background: var(--bg-elev);
    border: 1px solid var(--border-subtle);
    border-radius: 4px;
    padding: 1px 5px;
  }
  .upstream-metrics { display: flex; align-items: center; gap: 8px; flex: 0 0 auto; white-space: nowrap; }
  .meta-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px; align-items: stretch; }
  .meta-grid-3 { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 10px; align-items: stretch; }
  .stat-box {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    justify-content: space-between;
    gap: 6px;
    min-height: 76px;
    text-align: left;
  }
  .stat-btn {
    padding: 10px 12px;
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
  .stat-val { font-size: 21px; font-weight: 700; line-height: 1.2; }
  .ram-bar { height: 6px; border-radius: 99px; background: var(--border); overflow: hidden; margin-top: 2px; }
  .ram-fill { height: 100%; background: var(--accent); border-radius: 99px; }
  @media (max-width: 640px) {
    .hero-status { padding: 12px 13px; }
    .hero-meta { font-size: 12px; word-break: break-word; }
    .traffic-totals { gap: 14px; justify-content: space-between; }
    .dns-kpi-row { grid-template-columns: 1fr; gap: 10px; }
    .meta-grid-3 { grid-template-columns: repeat(2, minmax(0, 1fr)); }
    .stat-box { min-height: 68px; gap: 4px; }
    .stat-val { font-size: 19px; }
    .kpi { font-size: 22px; }
  }
</style>

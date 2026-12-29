<!-- Copyright (c) 2026 Amnis Project | SPDX-License-Identifier: AGPL-3.0-only -->
<script lang="ts">
  import { api, APIError, extractRootDomain } from '../lib/api';
  import { t } from '../lib/i18n.svelte';
  import { toast } from '../lib/ui.svelte';
  import Icon from '../components/Icon.svelte';
  import DnsSettings from './DnsSettings.svelte';
  import type {
    DeviceInfo,
    DevicesResponse,
    DNSConfigResponse,
    DNSInspectorContext,
    DNSRecentResponse,
    QueryEvent,
  } from '../lib/types';

  interface Props {
    initialDevice?: string;
    subTab?: 'live' | 'settings';
    onSubTabChange?: (sub: 'live' | 'settings') => void;
    onClearInitialDevice?: () => void;
  }

  let { initialDevice = '', subTab = 'live', onSubTabChange, onClearInitialDevice }: Props = $props();

  let events = $state<QueryEvent[]>([]);
  let pending = $state<QueryEvent[]>([]);
  let knownDevices = $state<DeviceInfo[]>([]);
  let dnsCfg = $state<DNSConfigResponse | null>(null);
  let dnsCtx = $state<DNSInspectorContext | null>(null);
  let deviceFilter = $state('');
  let statusFilter = $state('ALL');
  let search = $state('');
  let live = $state(true);
  let hovering = $state(false);
  let showMobileFilters = $state(false);
  let sseState = $state<'connecting' | 'connected' | 'polling' | 'reconnecting'>('connecting');
  let loading = $state(true);
  let busyDomain = $state('');

  $effect(() => {
    deviceFilter = initialDevice;
    if (initialDevice) showMobileFilters = true;
  });

  $effect(() => {
    if (subTab !== 'settings' || dnsCfg !== null) return;
    let cancelled = false;
    void api
      .get<DNSConfigResponse>('/api/v1/dns/config')
      .then((c) => { if (!cancelled) dnsCfg = c; })
      .catch(() => {});
    return () => { cancelled = true; };
  });

  function eventKey(ev: QueryEvent): string {
    return `${ev.ts}|${ev.client_ip}|${ev.domain}|${ev.took_us}|${ev.status}`;
  }

  function mergeRecent(incoming: QueryEvent[]): void {
    if (!incoming.length) return;
    const seen = new Set(events.map(eventKey));
    const fresh = incoming.filter((ev) => !seen.has(eventKey(ev)));
    if (fresh.length === 0) return;
    if (!live || hovering) {
      const pSeen = new Set(pending.map(eventKey));
      const add = fresh.filter((ev) => !pSeen.has(eventKey(ev)));
      if (add.length > 0) pending = [...add, ...pending].slice(0, 100);
      return;
    }
    events = [...fresh, ...events].slice(0, 180);
  }

  $effect(() => {
    if (subTab !== 'live') return;

    let cancelled = false;
    let pollTimer: number | null = null;
    const stopPolling = () => {
      if (pollTimer !== null) {
        window.clearInterval(pollTimer);
        pollTimer = null;
      }
    };
    const startPolling = () => {
      if (cancelled || pollTimer !== null) return;
      sseState = 'polling';
      pollTimer = window.setInterval(() => {
        if (cancelled || document.hidden) return;
        void api
          .get<DNSRecentResponse>('/api/v1/dns/recent')
          .then((r) => {
            if (cancelled) return;
            if (r.context) dnsCtx = r.context;
            mergeRecent(r.events ?? []);
          })
          .catch(() => {
            if (!cancelled) sseState = 'reconnecting';
          });
      }, 3500);
    };

    loading = true;
    void Promise.all([
      api.get<DNSRecentResponse>('/api/v1/dns/recent').then((r) => {
        if (cancelled) return;
        events = r.events ?? [];
        dnsCtx = r.context ?? null;
      }),
      api.get<DevicesResponse>('/api/v1/devices').then((r) => { if (!cancelled) knownDevices = r.devices ?? []; }),
      api.get<DNSConfigResponse>('/api/v1/dns/config').then((c) => { if (!cancelled) dnsCfg = c; }),
    ]).catch((err) => {
      if (!cancelled) toast.err(err instanceof APIError ? err.message : 'Failed to load DNS events');
    }).finally(() => {
      if (!cancelled) loading = false;
    });

    sseState = 'connecting';
    const es = new EventSource('/api/v1/dns/stream');
    es.onopen = () => {
      if (cancelled) return;
      stopPolling();
      sseState = 'connected';
    };
    es.onerror = () => {
      if (!cancelled) startPolling();
    };
    es.addEventListener('dns_query', (msg) => {
      if (cancelled) return;
      stopPolling();
      sseState = 'connected';
      try {
        const ev = JSON.parse((msg as MessageEvent).data) as QueryEvent;
        if (dnsCtx?.hydrated) {
          dnsCtx = { ...dnsCtx, hydrated: false };
        }
        if (!live || hovering) {
          pending = [ev, ...pending].slice(0, 100);
          return;
        }
        events = [ev, ...events].slice(0, 180);
      } catch {
        // ignore malformed SSE frame
      }
    });
    return () => {
      cancelled = true;
      stopPolling();
      es.close();
    };
  });

  function flushPending() {
    if (pending.length > 0) {
      events = [...pending, ...events].slice(0, 180);
      pending = [];
    }
  }

  function toggleLive() {
    live = !live;
    if (live) flushPending();
  }

  function formatTime(ts: string): string {
    if (!ts) return '—';
    const d = new Date(ts);
    if (Number.isNaN(d.getTime())) return ts.slice(11, 19) || ts;
    return d.toTimeString().slice(0, 8);
  }

  const clientOptions = $derived.by(() => {
    const map = new Map<string, string>();
    for (const d of knownDevices) {
      if (d.ip) map.set(d.ip, `${d.name} (${d.ip})`);
    }
    for (const e of events) {
      if (e.client_ip && !map.has(e.client_ip)) {
        map.set(e.client_ip, e.device_name ? `${e.device_name} (${e.client_ip})` : e.client_ip);
      }
    }
    return Array.from(map.entries());
  });

  const filtered = $derived.by(() => {
    const q = search.trim().toLowerCase();
    return events.filter((e) => {
      if (deviceFilter && e.client_ip !== deviceFilter && e.device_name !== deviceFilter) return false;
      if (statusFilter !== 'ALL' && e.status !== statusFilter) return false;
      if (!q) return true;
      return (
        e.domain.toLowerCase().includes(q) ||
        e.client_ip.includes(q) ||
        (e.device_name ?? '').toLowerCase().includes(q) ||
        (e.list_name ?? '').toLowerCase().includes(q) ||
        (e.ips ?? []).some((ip) => ip.includes(q))
      );
    });
  });

  const segmentLabel = $derived.by(() => {
    if (!dnsCtx?.anchor_interface) return '';
    const cidr = dnsCtx.anchor_cidrs?.[0];
    return cidr ? `${dnsCtx.anchor_interface} · ${cidr}` : dnsCtx.anchor_interface;
  });

  const showSegmentBanner = $derived(
    Boolean(
      dnsCtx?.anchor_interface &&
        (filtered.length === 0 ||
          dnsCtx.hydrated ||
          !dnsCtx.client_in_anchor ||
          dnsCtx.active_clients_on_anchor === 0),
    ),
  );

  function matchesTargetDomain(fqdn: string, target: string): boolean {
    const d = fqdn.toLowerCase().replace(/\.$/, '');
    const tDom = target.toLowerCase().replace(/\.$/, '');
    return d === tDom || d.endsWith(`.${tDom}`);
  }

  async function quickFix(ev: QueryEvent, domain: string, action: 'unlock' | 'bypass') {
    busyDomain = `${domain}:${action}`;
    try {
      await api.post('/api/v1/ulm/custom', {
        entry: domain,
        action,
        route_id: action === 'unlock' ? 1 : 0,
        ips: ev.ips ?? [],
      });
      const applyUpdate = (list: QueryEvent[]) =>
        list.map((row) => {
          if (!matchesTargetDomain(row.domain, domain)) return row;
          if (row.status === 'DIRECT_DEV' || row.status === 'FULL_VPN') return row;
          return {
            ...row,
            status: action === 'unlock' ? 'HIT' : 'BYPASS',
            route_id: action === 'unlock' ? 1 : 0,
            list_name: action === 'unlock' ? 'Custom Local Domains' : 'Custom Direct Bypass',
          };
        });
      events = applyUpdate(events);
      pending = applyUpdate(pending);
      toast.ok(`${domain} → ${action === 'unlock' ? t('statusHit') : t('statusBypass')}`);
    } catch (err) {
      toast.err(err instanceof APIError ? err.message : 'Update failed');
    } finally {
      busyDomain = '';
    }
  }

  function badgeClass(status: string): string {
    if (status === 'HIT') return 'stream';
    if (status === 'BYPASS' || status === 'DIRECT_DEV') return 'warn';
    if (status === 'FULL_VPN') return 'accent';
    return '';
  }

  function cardStatusClass(status: string): string {
    if (status === 'HIT') return 'qcard-hit';
    if (status === 'BYPASS' || status === 'DIRECT_DEV') return 'qcard-bypass';
    if (status === 'FULL_VPN') return 'qcard-fullvpn';
    return 'qcard-pass';
  }

  function formatCompactUpstream(raw?: string): string {
    if (!raw || raw === '127.0.0.1:53') return '';
    if (raw === 'builtin-doh') return t('dnsUpstreamBuiltinDoh');
    return raw.replace(/^https?:\/\//i, '').replace(/\/dns-query.*$/i, '');
  }

  function statusLabel(st: string): string {
    switch (st) {
      case 'HIT': return t('statusHit');
      case 'PASS': return t('statusPass');
      case 'BYPASS': return t('statusBypass');
      case 'DIRECT_DEV': return t('statusDirectDev');
      case 'FULL_VPN': return t('statusFullVpn');
      default: return t('filterAll');
    }
  }

  const statuses = ['ALL', 'HIT', 'PASS', 'BYPASS', 'DIRECT_DEV', 'FULL_VPN'];
</script>

<div class="stack">
  <div class="page-head">
    <div>
      <h1>{subTab === 'settings' ? t('dnsSettingsTitle') : t('dnsLiveTitle')}</h1>
      <p>{subTab === 'settings' ? t('dnsSettingsSub') : t('dnsLiveSub')}</p>
    </div>
    <div class="row">
      <div class="segmented" role="tablist" aria-label="DNS views">
        <button
          role="tab"
          aria-selected={subTab === 'live'}
          class={subTab === 'live' ? 'active' : ''}
          onclick={() => onSubTabChange?.('live')}
        >
          {t('dnsLiveTab')}
        </button>
        <button
          role="tab"
          aria-selected={subTab === 'settings'}
          class={subTab === 'settings' ? 'active' : ''}
          onclick={() => onSubTabChange?.('settings')}
        >
          {t('dnsSettingsTab')}
        </button>
      </div>
    </div>
  </div>

  {#if dnsCfg && !dnsCfg.force_doh}
    <div class="alert warn" role="status">
      <span>
        {t('dohWarnBanner')}
        {#if dnsCfg.local_upstream}
          <span class="mono">({t('dohWarnUpstream')}: {dnsCfg.local_upstream})</span>
        {/if}
      </span>
      {#if subTab !== 'settings'}
        <button class="sm" onclick={() => onSubTabChange?.('settings')}>{t('openDnsSettings')}</button>
      {/if}
    </div>
  {/if}

  {#if subTab === 'settings'}
    <section class="card">
      <DnsSettings />
    </section>
  {:else}
    <section class="card stack dns-card">
      <div class="dns-toolbar">
        <div class="dns-search-row">
          <input
            aria-label={t('searchDomain')}
            class="dns-search-input"
            bind:value={search}
            placeholder={t('searchDomain')}
          />
          <button
            type="button"
            class="sm mobile-filter-btn {deviceFilter ? 'accent-btn' : ''}"
            aria-expanded={showMobileFilters}
            onclick={() => (showMobileFilters = !showMobileFilters)}
            title={t('dnsFiltersBtn')}
          >
            <Icon name="devices" size={14} />
            <span class="hide-xs">{t('dnsFiltersBtn')}</span>
            {#if deviceFilter}<span class="dot"></span>{/if}
          </button>
        </div>

        <div class="dns-device-wrap {showMobileFilters ? 'open' : ''}">
          <select
            aria-label={t('allDevices')}
            class="dns-device-select"
            value={deviceFilter}
            onchange={(e) => {
              deviceFilter = (e.currentTarget as HTMLSelectElement).value;
              if (!deviceFilter) onClearInitialDevice?.();
            }}
          >
            <option value="">{t('allDevices')}</option>
            {#each clientOptions as [ip, label] (ip)}
              <option value={ip}>{label}</option>
            {/each}
          </select>
        </div>

        <div class="dns-actions-row">
          {#if hovering && live}
            <span class="badge accent hide-sm">{t('hoverPaused')}{pending.length ? ` (+${pending.length})` : ''}</span>
          {/if}
          <button
            class="sm {live && (sseState === 'connected' || sseState === 'polling') ? 'stream' : ''}"
            aria-pressed={live}
            onclick={toggleLive}
          >
            <span class="dot {live && sseState === 'connected' ? 'pulse' : ''}"></span>
            {#if !live}
              {t('ssePaused')}{pending.length ? ` (+${pending.length})` : ''}
            {:else if sseState === 'polling'}
              {t('ssePolling')}
            {:else if sseState === 'reconnecting'}
              {t('sseReconnecting')}
            {:else}
              {t('sseConnected')}
            {/if}
          </button>
          <button
            class="sm"
            onclick={() => { events = []; pending = []; }}
            aria-label={t('clearLog')}
            title={t('clearLog')}
          >
            <Icon name="trash" size={14} />
            <span class="hide-xs">{t('clearLog')}</span>
          </button>
        </div>
      </div>

      <div class="status-strip" role="group" aria-label="Status filters">
        {#each statuses as st (st)}
          <button
            class="sm status-pill {statusFilter === st ? 'primary' : ''}"
            onclick={() => (statusFilter = st)}
          >
            {statusLabel(st)}
          </button>
        {/each}
      </div>

      {#if showSegmentBanner && dnsCtx}
        <div class="segment-bar">
          <div class="segment-head">
            <span class="badge mono">{t('dnsSegmentLabel')}: {segmentLabel}</span>
            <span class="badge mono {dnsCtx.active_clients_on_anchor > 0 ? 'ok' : 'warn'}">
              {dnsCtx.active_clients_on_anchor} {t('dnsSegmentClients')}
            </span>
          </div>
          {#if dnsCtx.hydrated}
            <div class="segment-note muted">{t('dnsHydratedHint')}</div>
          {/if}
          {#if !dnsCtx.client_in_anchor && dnsCtx.client_remote_ip}
            <div class="segment-note muted">
              {t('dnsSegmentOtherLan')} (<span class="mono">{dnsCtx.client_remote_ip}</span>).
            </div>
          {/if}
          {#if dnsCtx.active_clients_on_anchor === 0 && filtered.length === 0}
            <div class="segment-note muted">{t('dnsSegmentNoClients')}</div>
          {/if}
        </div>
      {/if}

      {#if loading}
        <div class="stack" style="gap: 10px;">
          <div class="skeleton" style="height: 36px;"></div>
          <div class="skeleton" style="height: 36px;"></div>
          <div class="skeleton" style="height: 36px;"></div>
        </div>
      {:else if filtered.length === 0}
        <div class="empty">{t('dnsEmpty')}</div>
      {:else}
        <!-- Desktop table view (> 720px) -->
        <!-- svelte-ignore a11y_no_static_element_interactions -->
        <div
          class="table-wrap dns-log-wrap dns-desktop-view"
          onmouseenter={() => { hovering = true; }}
          onmouseleave={() => { hovering = false; if (live) flushPending(); }}
        >
          <table class="dns-table">
            <thead>
              <tr>
                <th>{t('colTime')}</th>
                <th>{t('colClient')}</th>
                <th>{t('colDomain')}</th>
                <th>{t('colStatus')}</th>
                <th>IPs</th>
                <th>{t('colAction')}</th>
              </tr>
            </thead>
            <tbody>
              {#each filtered as ev, idx (`${ev.ts}-${ev.domain}-${idx}`)}
                {const root = $derived(extractRootDomain(ev.domain))}
                {const isSub = $derived(root !== ev.domain.toLowerCase())}
                {const ips = $derived(ev.ips ?? [])}
                {const up = $derived(formatCompactUpstream(ev.upstream))}
                <tr>
                  <td class="col-time mono muted">{formatTime(ev.ts)}</td>
                  <td class="col-client mono">
                    <span class="client-name">{ev.device_name || ev.client_ip}</span>
                    {#if ev.device_name}
                      <span class="client-ip muted">{ev.client_ip}</span>
                    {/if}
                  </td>
                  <td class="col-domain mono">
                    <div class="domain-name">{ev.domain}</div>
                    <div class="domain-chips">
                      <span class="meta-chip">{(ev.took_us / 1000).toFixed(1)} ms</span>
                      <span class="meta-chip">{ev.proto.toUpperCase()}{#if up} · {up}{/if}</span>
                      {#if ev.list_name}
                        <span class="meta-chip list-chip">{ev.list_name}</span>
                      {/if}
                    </div>
                  </td>
                  <td class="col-status">
                    <span class="badge {badgeClass(ev.status)}" title={ev.list_name ? `${t('listSource')}: ${ev.list_name}` : ev.status}>
                      {statusLabel(ev.status)}{ev.status === 'HIT' && ev.route_id > 1 ? ` #${ev.route_id}` : ''}
                    </span>
                  </td>
                  <td class="col-ips mono muted">
                    {ips.slice(0, 2).join(', ') || '—'}{#if ips.length > 2} <span class="muted">+{ips.length - 2}</span>{/if}
                  </td>
                  <td class="col-action">
                    <div class="action-row">
                      {#if ev.status === 'PASS' || ev.status === 'BYPASS'}
                        <button
                          class="sm"
                          title={isSub ? `${t('unlockRoot')}: ${root}` : ev.domain}
                          disabled={busyDomain !== ''}
                          onclick={() => quickFix(ev, root, 'unlock')}
                        >
                          + {t('unlockRoot')}{#if isSub} <span class="mono muted">.{root}</span>{/if}
                        </button>
                        {#if isSub}
                          <button
                            class="sm"
                            title={ev.domain}
                            disabled={busyDomain !== ''}
                            onclick={() => quickFix(ev, ev.domain, 'unlock')}
                          >
                            {t('unlockExact')}
                          </button>
                        {/if}
                      {:else if ev.status === 'HIT'}
                        <button
                          class="sm"
                          title={`${t('bypassBtn')}: ${root}`}
                          disabled={busyDomain !== ''}
                          onclick={() => quickFix(ev, root, 'bypass')}
                        >
                          {t('bypassBtn')}{#if isSub} <span class="mono muted">.{root}</span>{/if}
                        </button>
                        {#if isSub}
                          <button
                            class="sm"
                            title={`${t('bypassBtn')}: ${ev.domain}`}
                            disabled={busyDomain !== ''}
                            onclick={() => quickFix(ev, ev.domain, 'bypass')}
                          >
                            {t('unlockExact')}
                          </button>
                        {/if}
                      {:else}
                        <span class="muted" style="font-size: 12px;">{t('managedByDevice')}</span>
                      {/if}
                    </div>
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>

        <!-- Mobile native card list (<= 720px) -->
        <div class="dns-mobile-list">
          {#each filtered as ev, idx (`m-${ev.ts}-${ev.domain}-${idx}`)}
            {const root = $derived(extractRootDomain(ev.domain))}
            {const isSub = $derived(root !== ev.domain.toLowerCase())}
            {const ips = $derived(ev.ips ?? [])}
            {const up = $derived(formatCompactUpstream(ev.upstream))}
            <article class="qcard {cardStatusClass(ev.status)}">
              <div class="qcard-head">
                <div class="qcard-domain mono">{ev.domain}</div>
                <span class="badge {badgeClass(ev.status)} qcard-badge">
                  {statusLabel(ev.status)}{ev.status === 'HIT' && ev.route_id > 1 ? ` #${ev.route_id}` : ''}
                </span>
              </div>

              {#if ev.list_name}
                <div class="qcard-list-row">
                  <span class="qcard-list-pill">{ev.list_name}</span>
                </div>
              {/if}

              <div class="qcard-meta">
                <span class="qcard-client">
                  <span class="qcard-client-name">{ev.device_name || ev.client_ip}</span>
                  {#if ev.device_name}
                    <span class="mono muted">· {ev.client_ip}</span>
                  {/if}
                </span>
                <span class="qcard-tech mono muted">
                  {formatTime(ev.ts)} · {(ev.took_us / 1000).toFixed(1)} ms · {ev.proto.toUpperCase()}{#if up} · {up}{/if}
                </span>
              </div>

              {#if ips.length > 0}
                <div class="qcard-ips mono">
                  <span class="qcard-ip-lbl">IP</span>
                  <span class="qcard-ip-vals">
                    {ips.slice(0, 2).join(', ')}{#if ips.length > 2} <span class="muted">+{ips.length - 2}</span>{/if}
                  </span>
                </div>
              {/if}

              <div class="qcard-actions">
                {#if ev.status === 'PASS' || ev.status === 'BYPASS'}
                  <button
                    class="sm qbtn-main"
                    title={isSub ? `${t('unlockRoot')}: ${root}` : ev.domain}
                    disabled={busyDomain !== ''}
                    onclick={() => quickFix(ev, root, 'unlock')}
                  >
                    <span class="qbtn-lbl">+ {t('unlockRoot')}</span>
                    {#if isSub}<span class="mono qbtn-root">.{root}</span>{/if}
                  </button>
                  {#if isSub}
                    <button
                      class="sm qbtn-exact"
                      title={ev.domain}
                      disabled={busyDomain !== ''}
                      onclick={() => quickFix(ev, ev.domain, 'unlock')}
                    >
                      {t('unlockExact')}
                    </button>
                  {/if}
                {:else if ev.status === 'HIT'}
                  <button
                    class="sm qbtn-main"
                    title={`${t('bypassBtn')}: ${root}`}
                    disabled={busyDomain !== ''}
                    onclick={() => quickFix(ev, root, 'bypass')}
                  >
                    <span class="qbtn-lbl">{t('bypassBtn')}</span>
                    {#if isSub}<span class="mono qbtn-root">.{root}</span>{/if}
                  </button>
                  {#if isSub}
                    <button
                      class="sm qbtn-exact"
                      title={`${t('bypassBtn')}: ${ev.domain}`}
                      disabled={busyDomain !== ''}
                      onclick={() => quickFix(ev, ev.domain, 'bypass')}
                    >
                      {t('unlockExact')}
                    </button>
                  {/if}
                {:else}
                  <span class="muted qcard-managed">{t('managedByDevice')}</span>
                {/if}
              </div>
            </article>
          {/each}
        </div>
      {/if}
    </section>
  {/if}
</div>

<style>
  .dns-toolbar {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
  }
  .dns-search-row { display: flex; align-items: center; gap: 6px; flex: 1 1 220px; min-width: 0; }
  .dns-search-input { flex: 1; min-width: 0; }
  .dns-device-wrap { flex: 0 1 230px; min-width: 170px; }
  .dns-device-select { width: 100%; }
  .dns-actions-row { display: flex; align-items: center; gap: 6px; flex: 0 0 auto; }
  .mobile-filter-btn { display: none; flex: 0 0 auto; }
  .accent-btn { border-color: var(--accent); color: var(--accent); background: var(--accent-dim); }

  .status-strip {
    display: flex;
    align-items: center;
    gap: 6px;
    flex-wrap: wrap;
  }
  .status-pill { flex: 0 0 auto; white-space: nowrap; }

  .segment-bar {
    display: flex;
    flex-direction: column;
    gap: 5px;
    padding: 10px 12px;
    border-radius: var(--radius-sm);
    background: var(--bg-inset);
    border: 1px solid var(--border-subtle);
  }
  .segment-head { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
  .segment-note { font-size: 12.5px; line-height: 1.4; }

  .col-time, .col-ips { font-size: 12.5px; white-space: nowrap; }
  .col-client { font-size: 13px; white-space: nowrap; }
  .client-ip { display: block; font-size: 11.5px; }
  .col-domain { overflow-wrap: anywhere; }
  .domain-name { font-size: 13.5px; font-weight: 500; }
  .domain-chips { display: flex; flex-wrap: wrap; align-items: center; gap: 5px; margin-top: 4px; }
  .meta-chip {
    display: inline-flex;
    align-items: center;
    font-size: 11px;
    line-height: 1.2;
    color: var(--muted);
    background: var(--bg-elev);
    border: 1px solid var(--border-subtle);
    border-radius: 5px;
    padding: 2px 6px;
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .list-chip { color: var(--stream); background: var(--stream-dim); border-color: transparent; font-weight: 500; }
  .action-row { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
  .dns-mobile-list { display: none; }

  @media (max-width: 720px) {
    .dns-card { gap: 10px; }
    .dns-toolbar { gap: 8px; }
    .dns-search-row { flex: 1 1 100%; }
    .mobile-filter-btn { display: inline-flex; }
    .dns-device-wrap { display: none; flex: 1 1 100%; min-width: 0; }
    .dns-device-wrap.open { display: block; }
    .dns-actions-row { width: 100%; justify-content: space-between; }
    .dns-actions-row > button:first-child { flex: 1; }
    .status-strip {
      flex-wrap: nowrap;
      overflow-x: auto;
      scrollbar-width: none;
      -webkit-overflow-scrolling: touch;
      margin: 0 -2px;
      padding: 0 2px 2px;
    }
    .status-strip::-webkit-scrollbar { display: none; }
    .status-pill { min-height: 32px; padding: 4px 10px; font-size: 12px; }

    .dns-desktop-view { display: none; }
    .dns-mobile-list { display: flex; flex-direction: column; gap: 10px; }
    .qcard {
      display: flex;
      flex-direction: column;
      gap: 7px;
      padding: 11px 12px 10px;
      background: var(--bg-inset);
      border: 1px solid var(--border-subtle);
      border-left: 3px solid var(--border);
      border-radius: 10px;
      min-width: 0;
    }
    .qcard-hit { border-left-color: var(--stream); }
    .qcard-bypass { border-left-color: var(--warn); }
    .qcard-fullvpn { border-left-color: var(--accent); }
    .qcard-head {
      display: flex;
      align-items: flex-start;
      justify-content: space-between;
      gap: 10px;
      min-width: 0;
    }
    .qcard-domain {
      flex: 1 1 auto;
      min-width: 0;
      font-size: 14.5px;
      font-weight: 600;
      line-height: 1.3;
      overflow-wrap: anywhere;
      color: var(--text);
    }
    .qcard-badge { flex: 0 0 auto; white-space: nowrap; margin-top: 1px; }
    .qcard-list-row { display: flex; width: 100%; min-width: 0; }
    .qcard-list-pill {
      display: inline-block;
      max-width: 100%;
      font-size: 12px;
      font-weight: 500;
      line-height: 1.35;
      color: var(--stream);
      background: var(--stream-dim);
      border-radius: 6px;
      padding: 3px 8px;
      white-space: normal;
      overflow-wrap: anywhere;
    }
    .qcard-meta {
      display: flex;
      align-items: baseline;
      justify-content: space-between;
      gap: 4px 10px;
      flex-wrap: wrap;
      font-size: 12px;
      line-height: 1.35;
    }
    .qcard-client { display: inline-flex; align-items: baseline; gap: 5px; flex-wrap: wrap; min-width: 0; }
    .qcard-client-name { color: var(--text); font-weight: 500; }
    .qcard-tech { font-size: 11.5px; white-space: nowrap; }
    .qcard-ips {
      display: flex;
      align-items: baseline;
      gap: 6px;
      font-size: 11.5px;
      line-height: 1.35;
      color: var(--text);
      min-width: 0;
    }
    .qcard-ip-lbl {
      flex: 0 0 auto;
      font-size: 10px;
      font-weight: 600;
      letter-spacing: 0.04em;
      color: var(--muted);
      background: var(--bg-elev);
      border: 1px solid var(--border-subtle);
      border-radius: 4px;
      padding: 1px 4px;
    }
    .qcard-ip-vals { min-width: 0; overflow-wrap: anywhere; }
    .qcard-actions {
      display: flex;
      align-items: center;
      gap: 7px;
      padding-top: 8px;
      margin-top: 1px;
      border-top: 1px solid var(--border-subtle);
    }
    .qbtn-main {
      flex: 1 1 0;
      min-width: 0;
      min-height: 34px;
      font-size: 12.5px;
      justify-content: center;
      overflow: hidden;
    }
    .qbtn-lbl { flex: 0 0 auto; white-space: nowrap; }
    .qbtn-root {
      color: var(--muted);
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
      min-width: 0;
    }
    .qbtn-exact { flex: 0 0 auto; min-height: 34px; padding: 0 12px; font-size: 12.5px; white-space: nowrap; }
    .qcard-managed { font-size: 12px; }
  }
  @media (max-width: 420px) {
    .hide-xs { display: none; }
  }
</style>

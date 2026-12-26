<!-- Copyright (c) 2026 Amnis Project | SPDX-License-Identifier: AGPL-3.0-only -->
<script lang="ts">
  import { api, APIError, extractRootDomain } from '../lib/api';
  import { t } from '../lib/i18n.svelte';
  import { toast } from '../lib/ui.svelte';
  import Icon from '../components/Icon.svelte';
  import DnsSettings from './DnsSettings.svelte';
  import type { DeviceInfo, DevicesResponse, DNSConfigResponse, QueryEvent } from '../lib/types';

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
  let deviceFilter = $state('');
  let statusFilter = $state('ALL');
  let search = $state('');
  let live = $state(true);
  let hovering = $state(false);
  let sseState = $state<'connecting' | 'connected' | 'reconnecting'>('connecting');
  let loading = $state(true);
  let busyDomain = $state('');

  $effect(() => {
    deviceFilter = initialDevice;
  });

  $effect(() => {
    void api.get<DNSConfigResponse>('/api/v1/dns/config').then((c) => { dnsCfg = c; }).catch(() => {});
  });

  $effect(() => {
    if (subTab !== 'live') return;

    loading = true;
    void Promise.all([
      api.get<{ events: QueryEvent[] }>('/api/v1/dns/recent').then((r) => { events = r.events ?? []; }),
      api.get<DevicesResponse>('/api/v1/devices').then((r) => { knownDevices = r.devices ?? []; }),
      api.get<DNSConfigResponse>('/api/v1/dns/config').then((c) => { dnsCfg = c; }),
    ]).catch((err) => {
      toast.err(err instanceof APIError ? err.message : 'Failed to load DNS events');
    }).finally(() => {
      loading = false;
    });

    sseState = 'connecting';
    const es = new EventSource('/api/v1/dns/stream');
    es.onopen = () => { sseState = 'connected'; };
    es.onerror = () => { sseState = 'reconnecting'; };
    es.addEventListener('dns_query', (msg) => {
      sseState = 'connected';
      try {
        const ev = JSON.parse((msg as MessageEvent).data) as QueryEvent;
        if (!live || hovering) {
          pending = [ev, ...pending].slice(0, 100);
          return;
        }
        events = [ev, ...events].slice(0, 180);
      } catch {
        // ignore malformed SSE frame
      }
    });
    return () => es.close();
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
        (e.list_name ?? '').toLowerCase().includes(q)
      );
    });
  });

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
    <section class="card stack">
      <div class="between">
        <div class="row" style="flex: 1; min-width: 240px;">
          <select
            aria-label={t('allDevices')}
            style="flex: 0 1 240px; min-width: 170px;"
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
          <input
            aria-label={t('searchDomain')}
            style="flex: 1; min-width: 180px;"
            bind:value={search}
            placeholder={t('searchDomain')}
          />
        </div>

        <div class="row">
          {#if hovering && live}
            <span class="badge accent">{t('hoverPaused')}{pending.length ? ` (+${pending.length})` : ''}</span>
          {/if}
          <button
            class="sm {live && sseState === 'connected' ? 'stream' : ''}"
            aria-pressed={live}
            onclick={toggleLive}
          >
            <span class="dot {live && sseState === 'connected' ? 'pulse' : ''}"></span>
            {#if !live}
              {t('ssePaused')}{pending.length ? ` (+${pending.length})` : ''}
            {:else if sseState === 'reconnecting'}
              {t('sseReconnecting')}
            {:else}
              {t('sseConnected')}
            {/if}
          </button>
          <button class="sm" onclick={() => { events = []; pending = []; }}>
            <Icon name="trash" size={14} /> {t('clearLog')}
          </button>
        </div>
      </div>

      <div class="row" style="gap: 6px;">
        {#each statuses as st (st)}
          <button
            class="sm {statusFilter === st ? 'primary' : ''}"
            onclick={() => (statusFilter = st)}
          >
            {statusLabel(st)}
          </button>
        {/each}
      </div>

      {#if loading}
        <div class="stack" style="gap: 10px;">
          <div class="skeleton" style="height: 36px;"></div>
          <div class="skeleton" style="height: 36px;"></div>
          <div class="skeleton" style="height: 36px;"></div>
        </div>
      {:else if filtered.length === 0}
        <div class="empty">{t('dnsEmpty')}</div>
      {:else}
        <!-- svelte-ignore a11y_no_static_element_interactions -->
        <div
          class="table-wrap dns-log-wrap"
          onmouseenter={() => { hovering = true; }}
          onmouseleave={() => { hovering = false; if (live) flushPending(); }}
        >
          <table class="dns-table">
            <thead>
              <tr>
                <th class="hide-sm">{t('colTime')}</th>
                <th>{t('colClient')}</th>
                <th>{t('colDomain')}</th>
                <th>{t('colStatus')}</th>
                <th class="hide-sm">IPs</th>
                <th>{t('colAction')}</th>
              </tr>
            </thead>
            <tbody>
              {#each filtered as ev, idx (`${ev.ts}-${ev.domain}-${idx}`)}
                {const root = $derived(extractRootDomain(ev.domain))}
                {const isSub = $derived(root !== ev.domain.toLowerCase())}
                <tr>
                  <td class="col-time mono muted hide-sm">{formatTime(ev.ts)}</td>
                  <td class="col-client mono">
                    <span class="show-sm muted">{formatTime(ev.ts)} · </span>
                    <span class="client-name">{ev.device_name || ev.client_ip}</span>
                    {#if ev.device_name}
                      <span class="client-ip muted">{ev.client_ip}</span>
                    {/if}
                  </td>
                  <td class="col-domain mono">
                    <div class="domain-name">{ev.domain}</div>
                    <div class="domain-meta muted">
                      {(ev.took_us / 1000).toFixed(1)} ms · {ev.proto}{#if ev.upstream} · {ev.upstream}{/if}{#if ev.list_name} · <span style="color: var(--stream);">{ev.list_name}</span>{/if}
                    </div>
                  </td>
                  <td class="col-status">
                    <span class="badge {badgeClass(ev.status)}" title={ev.list_name ? `${t('listSource')}: ${ev.list_name}` : ev.status}>
                      {statusLabel(ev.status)}{ev.status === 'HIT' && ev.route_id > 1 ? ` #${ev.route_id}` : ''}
                    </span>
                  </td>
                  <td class="col-ips mono muted hide-sm">{(ev.ips ?? []).slice(0, 2).join(', ') || '—'}</td>
                  <td class="col-action">
                    <div class="row" style="gap: 6px; flex-wrap: wrap;">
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
      {/if}
    </section>
  {/if}
</div>

<style>
  .col-time, .col-ips { font-size: 12.5px; white-space: nowrap; }
  .col-client { font-size: 13px; white-space: nowrap; }
  .client-ip { display: block; font-size: 11.5px; }
  .col-domain { overflow-wrap: anywhere; }
  .domain-name { font-size: 13.5px; font-weight: 500; }
  .domain-meta { font-size: 11.5px; margin-top: 2px; }
  .show-sm { display: none; }

  @media (max-width: 720px) {
    .show-sm { display: inline; }
    .dns-table, .dns-table tbody { display: block; width: 100%; }
    .dns-table thead { display: none; }
    .dns-table tr {
      display: grid;
      grid-template-columns: minmax(0, 1fr) auto;
      gap: 6px 10px;
      padding: 12px;
      margin-bottom: 10px;
      background: var(--bg-inset);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-sm);
    }
    .dns-table td { display: block; padding: 0; border: 0; width: auto; min-width: 0; }
    .col-domain { grid-column: 1; grid-row: 1; }
    .domain-name { font-size: 14px; font-weight: 600; line-height: 1.3; }
    .domain-meta { font-size: 12px; margin-top: 3px; line-height: 1.35; }
    .col-status { grid-column: 2; grid-row: 1; align-self: start; justify-self: end; }
    .col-client {
      grid-column: 1 / -1;
      grid-row: 2;
      white-space: normal;
      font-size: 12.5px;
      color: var(--muted);
    }
    .client-name { color: var(--text); font-weight: 500; }
    .client-ip { display: inline; font-size: 12px; margin-left: 6px; }
    .col-action {
      grid-column: 1 / -1;
      grid-row: 3;
      padding-top: 8px;
      margin-top: 2px;
      border-top: 1px solid var(--border-subtle);
    }
    .col-action button.sm { min-height: 34px; font-size: 12.5px; }
  }
</style>

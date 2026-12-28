<!-- Copyright (c) 2026 Amnis Project | SPDX-License-Identifier: AGPL-3.0-only -->
<script lang="ts">
  import { onMount } from 'svelte';
  import { api, APIError, formatBytes } from '../lib/api';
  import { t } from '../lib/i18n.svelte';
  import { toast } from '../lib/ui.svelte';
  import HelpTip from '../components/HelpTip.svelte';
  import Icon from '../components/Icon.svelte';
  import type { DeviceInfo, DevicesResponse, StatusResponse } from '../lib/types';

  interface Props {
    onInspectDevice?: (clientIP: string) => void;
  }

  let { onInspectDevice }: Props = $props();

  type SortKey = 'name' | 'ip' | 'traffic' | 'policy';

  let devices = $state<DeviceInfo[]>([]);
  let backend = $state('');
  let tunnelCount = $state(1);
  let search = $state('');
  let onlyOnline = $state(true);
  let sortKey = $state<SortKey>('traffic');
  let sortDir = $state<'asc' | 'desc'>('desc');
  let loading = $state(true);
  let refreshing = $state(false);
  let savingMAC = $state('');

  const routeOptions = [1, 2, 3, 4, 5, 6, 7, 8];

  async function load(manual = false) {
    if (!manual && document.hidden && !loading) return;
    if (manual) refreshing = true;
    try {
      const [res, st] = await Promise.all([
        api.get<DevicesResponse>('/api/v1/devices'),
        api.get<StatusResponse>('/api/v1/status').catch(() => null),
      ]);
      devices = res.devices ?? [];
      backend = res.backend ?? '';
      if (st?.config?.connections) {
        tunnelCount = Math.max(1, st.config.connections.filter((c) => c.enabled).length);
      }
    } catch (err) {
      toast.err(err instanceof APIError ? err.message : 'Failed to load devices');
    } finally {
      loading = false;
      refreshing = false;
    }
  }

  async function updatePolicy(dev: DeviceInfo, mode: DeviceInfo['mode'], routeID: number) {
    savingMAC = dev.mac;
    try {
      await api.put(`/api/v1/devices/${encodeURIComponent(dev.mac)}`, {
        mode,
        route_id: routeID,
        name: dev.name,
      });
      toast.ok(`${dev.name || dev.mac} → ${mode === 'full_vpn' ? (tunnelCount > 1 ? `${t('modeFull')} #${routeID}` : t('modeFull')) : mode === 'direct' ? t('modeDirect') : t('modeSplit')}`);
      await load();
    } catch (err) {
      toast.err(err instanceof APIError ? err.message : 'Failed to update device policy');
    } finally {
      savingMAC = '';
    }
  }

  function toggleSort(key: SortKey) {
    if (sortKey === key) {
      sortDir = sortDir === 'asc' ? 'desc' : 'asc';
    } else {
      sortKey = key;
      sortDir = key === 'traffic' ? 'desc' : 'asc';
    }
  }

  function ipToNum(ip?: string): number {
    if (!ip) return 0;
    const parts = ip.split('.').map(Number);
    if (parts.length !== 4 || parts.some((n) => Number.isNaN(n))) return 0;
    return ((parts[0] << 24) >>> 0) + (parts[1] << 16) + (parts[2] << 8) + parts[3];
  }

  function policyRank(mode: DeviceInfo['mode']): number {
    if (mode === 'full_vpn') return 0;
    if (mode === 'direct') return 1;
    return 2;
  }

  const visible = $derived.by(() => {
    const q = search.trim().toLowerCase();
    const dir = sortDir === 'asc' ? 1 : -1;
    return [...devices]
      .filter((d) => {
        if (onlyOnline && !d.active) return false;
        if (!q) return true;
        return (
          (d.name ?? '').toLowerCase().includes(q) ||
          (d.ip ?? '').includes(q) ||
          d.mac.toLowerCase().includes(q)
        );
      })
      .sort((a, b) => {
        let cmp = 0;
        switch (sortKey) {
          case 'traffic':
            cmp = ((a.vpn_rx_bytes || 0) + (a.vpn_tx_bytes || 0)) - ((b.vpn_rx_bytes || 0) + (b.vpn_tx_bytes || 0));
            if (cmp === 0) {
              cmp = Number(a.active) - Number(b.active);
            }
            if (cmp === 0) {
              cmp = (a.rx_bytes + a.tx_bytes) - (b.rx_bytes + b.tx_bytes);
            }
            break;
          case 'ip':
            cmp = ipToNum(a.ip) - ipToNum(b.ip);
            break;
          case 'policy':
            cmp = policyRank(a.mode) - policyRank(b.mode);
            break;
          default:
            cmp = Number(b.active) - Number(a.active) || (a.name || a.mac).localeCompare(b.name || b.mac);
            return sortDir === 'asc' ? cmp : -cmp;
        }
        return cmp !== 0 ? cmp * dir : (a.name || a.mac).localeCompare(b.name || b.mac);
      });
  });

  const totals = $derived.by(() => {
    let rx = 0;
    let tx = 0;
    for (const d of visible) {
      rx += d.vpn_rx_bytes || 0;
      tx += d.vpn_tx_bytes || 0;
    }
    return { rx, tx };
  });

  function sortMark(key: SortKey): string {
    if (sortKey !== key) return '↕';
    return sortDir === 'asc' ? '▲' : '▼';
  }

  onMount(() => {
    void load();
    const id = window.setInterval(() => void load(), 15000);
    return () => window.clearInterval(id);
  });
</script>

<div class="stack">
  <div class="page-head">
    <div>
      <h1 class="field-label">
        <span>{t('devicesTitle')}</span>
        <HelpTip text={t('devicesPolicyTip')} label={t('devicesTitle')} />
      </h1>
      <p>{t('devicesSub')}</p>
    </div>
    <div class="row">
      {#if backend}<span class="badge accent mono">{backend}</span>{/if}
      <button class="sm" onclick={() => void load(true)} disabled={refreshing}>
        <Icon name="refresh" size={14} /> {refreshing ? t('loading') : t('refresh')}
      </button>
    </div>
  </div>

  <section class="card stack">
    <div class="between">
      <input
        aria-label={t('searchDevice')}
        style="flex: 1; min-width: 200px; max-width: 420px;"
        bind:value={search}
        placeholder={t('searchDevice')}
      />
      <div class="row" style="gap: 14px;">
        <span class="mono muted" style="font-size: 12.5px;" title={t('colVpnTrafficHint')}>
          {t('totalVpnTraffic')}:
          <strong style="color: var(--stream);">↓ {formatBytes(totals.rx)}</strong>
          <span> / </span>
          <strong style="color: var(--accent);">↑ {formatBytes(totals.tx)}</strong>
        </span>
        <label class="check">
          <input type="checkbox" bind:checked={onlyOnline} />
          <span>{t('onlyOnline')} ({devices.filter((d) => d.active).length}/{devices.length})</span>
        </label>
      </div>
    </div>

    <div class="mobile-sort">
      <span class="muted" style="font-size: 12.5px; font-weight: 600;">{t('sortBy')}:</span>
      <select
        aria-label={t('sortBy')}
        style="flex: 1; min-height: 36px; padding: 6px 10px;"
        value={sortKey}
        onchange={(e) => {
          const next = (e.currentTarget as HTMLSelectElement).value as SortKey;
          sortKey = next;
          sortDir = next === 'traffic' ? 'desc' : 'asc';
        }}
      >
        <option value="traffic">{t('colVpnTraffic')}</option>
        <option value="name">{t('colDevice')}</option>
        <option value="ip">{t('colNetwork')}</option>
        <option value="policy">{t('colPolicy')}</option>
      </select>
      <button
        type="button"
        class="sm mono"
        style="min-width: 44px;"
        aria-label="Toggle sort direction"
        onclick={() => { sortDir = sortDir === 'asc' ? 'desc' : 'asc'; }}
      >
        {sortDir === 'asc' ? '▲' : '▼'}
      </button>
    </div>

    {#if loading}
      <div class="stack" style="gap: 10px;">
        <div class="skeleton" style="height: 40px;"></div>
        <div class="skeleton" style="height: 40px;"></div>
        <div class="skeleton" style="height: 40px;"></div>
      </div>
    {:else if visible.length === 0}
      <div class="empty">{t('devicesEmpty')}</div>
    {:else}
      <div class="table-wrap mobile-cards">
        <table>
          <thead>
            <tr>
              <th>
                <button type="button" class="sort-btn" onclick={() => toggleSort('name')}>
                  {t('colDevice')} <span class="muted">{sortMark('name')}</span>
                </button>
              </th>
              <th>
                <button type="button" class="sort-btn" onclick={() => toggleSort('ip')}>
                  {t('colNetwork')} <span class="muted">{sortMark('ip')}</span>
                </button>
              </th>
              <th title={t('colVpnTrafficHint')}>
                <button type="button" class="sort-btn" onclick={() => toggleSort('traffic')}>
                  {t('colVpnTraffic')} <span class="muted">{sortMark('traffic')}</span>
                </button>
              </th>
              <th>
                <button type="button" class="sort-btn" onclick={() => toggleSort('policy')}>
                  {t('colPolicy')} <span class="muted">{sortMark('policy')}</span>
                </button>
              </th>
              <th></th>
            </tr>
          </thead>
          <tbody>
            {#each visible as dev (dev.mac)}
              <tr>
                <td data-label="">
                  <div class="row" style="gap: 8px; flex-wrap: nowrap;">
                    <span
                      class="dot"
                      style="color: {dev.active ? 'var(--ok)' : 'var(--muted)'};"
                      title={dev.active ? t('online') : t('offline')}
                    ></span>
                    <div>
                      <strong>{dev.name || dev.hostname || dev.mac}</strong>
                      <div class="muted" style="font-size: 11px;">{dev.active ? t('online') : t('offline')}</div>
                    </div>
                  </div>
                </td>
                <td data-label={t('colNetwork')} class="mono" style="font-size: 12.5px;">
                  <div>
                    <div>{dev.ip || '—'}</div>
                    <div class="muted" style="font-size: 11px;">{dev.mac}</div>
                  </div>
                </td>
                <td data-label={t('colVpnTraffic')} class="mono" style="font-size: 13px; white-space: nowrap;">
                  <div class="traffic-cell">
                    <div style="font-weight: 600;">
                      <span style="color: var(--stream);">↓ {formatBytes(dev.vpn_rx_bytes || 0)}</span>
                      <span class="muted"> / </span>
                      <span style="color: var(--accent);">↑ {formatBytes(dev.vpn_tx_bytes || 0)}</span>
                    </div>
                    {#if dev.rx_bytes > 0 || dev.tx_bytes > 0}
                      <div class="muted" style="font-size: 11.5px;">
                        {t('allTrafficShort')}: ↓ {formatBytes(dev.rx_bytes)} / ↑ {formatBytes(dev.tx_bytes)}
                      </div>
                    {/if}
                  </div>
                </td>
                <td data-label={t('colPolicy')} style="min-width: 170px;">
                  <div class="row" style="gap: 6px; flex-wrap: nowrap;">
                    <select
                      aria-label={`${t('colPolicy')} ${dev.name || dev.mac}`}
                      style="max-width: 185px;"
                      value={dev.mode}
                      disabled={savingMAC === dev.mac}
                      onchange={(e) =>
                        updatePolicy(
                          dev,
                          (e.currentTarget as HTMLSelectElement).value as DeviceInfo['mode'],
                          dev.route_id || 1,
                        )}
                    >
                      <option value="split">{t('modeSplit')}</option>
                      <option value="full_vpn">{t('modeFull')}</option>
                      <option value="direct">{t('modeDirect')}</option>
                    </select>
                    {#if dev.mode === 'full_vpn' && tunnelCount > 1}
                      <select
                        aria-label={`${t('colRoute')} ${dev.name || dev.mac}`}
                        style="width: 68px;"
                        value={String(dev.route_id || 1)}
                        disabled={savingMAC === dev.mac}
                        onchange={(e) =>
                          updatePolicy(dev, 'full_vpn', Number((e.currentTarget as HTMLSelectElement).value))}
                      >
                        {#each routeOptions as rid (rid)}
                          <option value={String(rid)}>#{rid}</option>
                        {/each}
                      </select>
                    {/if}
                  </div>
                </td>
                <td data-label="">
                  {#if dev.ip}
                    <button class="sm" onclick={() => onInspectDevice?.(dev.ip || '')}>
                      <Icon name="dns" size={14} /> {t('inspectDns')}
                    </button>
                  {/if}
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {/if}
  </section>
</div>

<style>
  .sort-btn {
    background: transparent;
    border: none;
    padding: 0;
    min-height: auto;
    font: inherit;
    font-weight: 600;
    color: inherit;
    cursor: pointer;
    display: inline-flex;
    align-items: center;
    gap: 4px;
  }
  .sort-btn:hover { color: var(--accent); background: transparent; border: none; }
  .mobile-sort { display: none; }
  @media (max-width: 720px) {
    .mobile-sort {
      display: flex;
      align-items: center;
      gap: 8px;
      padding: 8px 10px;
      background: var(--bg-inset);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-sm);
    }
    .traffic-cell { text-align: right; }
  }
</style>

<!-- Copyright (c) 2026 Amnis Project | SPDX-License-Identifier: AGPL-3.0-only -->
<script lang="ts">
  import { onMount } from 'svelte';
  import { api, APIError, formatBytes, formatDurationSec } from '../lib/api';
  import { t } from '../lib/i18n.svelte';
  import { confirmAction, globalState, toast } from '../lib/ui.svelte';
  import Icon from '../components/Icon.svelte';
  import SiteToSiteCard from '../components/SiteToSiteCard.svelte';
  import VpnFailoverCard from '../components/VpnFailoverCard.svelte';
  import type { TunnelLatencyReport, VPNCapabilities, VPNProfilesResponse, VPNProfileView } from '../lib/types';

  let profiles = $state<VPNProfileView[]>([]);
  let caps = $state<VPNCapabilities | null>(null);
  let selectedProfile = $state('');
  let selectedBackend = $state<'auto' | 'native' | 'userspace'>('auto');
  let relayEnabled = $state(false);
  let relayHost = $state('');
  let relayPort = $state(51820);
  let importName = $state('edge-awg.conf');
  let importRaw = $state('');
  let loading = $state(true);
  let busy = $state(false);
  let importing = $state(false);
  let pinging = $state(false);
  let pingReport = $state<TunnelLatencyReport | null>(null);
  let fileInput: HTMLInputElement | undefined = $state();

  async function load() {
    try {
      const res = await api.get<VPNProfilesResponse>('/api/v1/vpn/profiles');
      profiles = res.profiles ?? [];
      caps = res.capabilities ?? null;
      const cur = profiles.find((p) => p.name === selectedProfile) ?? profiles.find((p) => p.active) ?? profiles[0];
      if (cur) {
        selectProfileCard(cur);
      }
    } catch (err) {
      toast.err(err instanceof APIError ? err.message : 'Failed to load VPN profiles');
    } finally {
      loading = false;
    }
  }

  function selectProfileCard(p: VPNProfileView) {
    selectedProfile = p.name;
    selectedBackend = p.backend === 'native' || p.backend === 'userspace' ? p.backend : 'auto';
    relayEnabled = !!p.relay_enabled;
    relayHost = p.relay_host ?? '';
    relayPort = p.relay_port ?? 51820;
  }

  const selectedObj = $derived(profiles.find((p) => p.name === selectedProfile) ?? null);
  const activeObj = $derived(profiles.find((p) => p.active) ?? null);
  const obfsEntries = $derived(
    selectedObj?.details?.obfs_params ? Object.entries(selectedObj.details.obfs_params) : [],
  );

  const isDirty = $derived.by(() => {
    if (!selectedObj) return false;
    if (!activeObj || selectedObj.name !== activeObj.name) return true;
    const savedBackend = activeObj.backend === 'native' || activeObj.backend === 'userspace' ? activeObj.backend : 'auto';
    if (selectedObj.source === 'store' && selectedBackend !== savedBackend) return true;
    if (relayEnabled !== !!activeObj.relay_enabled) return true;
    if (relayEnabled) {
      if (relayHost.trim() !== (activeObj.relay_host ?? '')) return true;
      if (Number(relayPort) !== (activeObj.relay_port ?? 51820)) return true;
    }
    return false;
  });

  async function applyActive(e: SubmitEvent) {
    e.preventDefault();
    if (!selectedProfile) return;
    busy = true;
    try {
      const relay = relayEnabled ? { enabled: true, host: relayHost.trim(), port: Number(relayPort) } : null;
      const backend = selectedObj?.source === 'store' ? selectedBackend : 'auto';
      const res = await api.put<{ restart_required?: boolean }>('/api/v1/vpn/active', { profile: selectedProfile, route_id: 1, backend, relay });
      if (res.restart_required) {
        globalState.restartRequired = true;
        toast.info(t('restartBanner'));
      } else {
        toast.ok(t('saved'));
      }
      await load();
    } catch (err) {
      toast.err(err instanceof APIError ? err.message : 'Failed to apply VPN profile');
    } finally {
      busy = false;
    }
  }

  async function deleteProfile(p: VPNProfileView) {
    const ok = await confirmAction({
      title: t('vpnDeleteProfileTitle'),
      message: p.name,
      confirmLabel: t('delete'),
      danger: true,
    });
    if (!ok) return;
    try {
      await api.del(`/api/v1/vpn/profiles/${encodeURIComponent(p.name)}`);
      toast.ok(t('saved'));
      if (selectedProfile === p.name) selectedProfile = '';
      await load();
    } catch (err) {
      toast.err(err instanceof APIError ? err.message : 'Delete failed');
    }
  }

  async function importProfile(e: SubmitEvent) {
    e.preventDefault();
    if (!importRaw.trim()) return;
    importing = true;
    try {
      const res = await api.post<{ name: string; endpoint: string; relay_host?: string; relay_port?: number }>(
        '/api/v1/vpn/profiles',
        { name: importName.trim() || 'imported.conf', raw: importRaw.trim() },
      );
      importRaw = '';
      toast.ok(`${res.name} (${res.endpoint})`);
      await load();
      selectedProfile = res.name;
      if (res.relay_host && res.relay_port) {
        relayEnabled = true;
        relayHost = res.relay_host;
        relayPort = res.relay_port;
      }
    } catch (err) {
      toast.err(err instanceof APIError ? err.message : 'Import failed');
    } finally {
      importing = false;
    }
  }

  async function onFilePicked(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const file = input.files?.[0];
    if (!file) return;
    importName = file.name.endsWith('.conf') ? file.name : `${file.name}.conf`;
    importRaw = await file.text();
    input.value = '';
  }

  async function runVpnPing() {
    pinging = true;
    try {
      pingReport = await api.post<TunnelLatencyReport>('/api/v1/vpn/ping', {});
    } catch (err) {
      pingReport = null;
      toast.err(err instanceof APIError ? err.message : 'VPN ping failed');
    } finally {
      pinging = false;
    }
  }

  function pingBadgeClass(ok: boolean, ms: number): string {
    if (!ok) return 'danger';
    if (ms <= 100) return 'ok';
    if (ms <= 250) return 'warn';
    return 'danger';
  }

  onMount(() => {
    void load();
  });
</script>

<div class="stack">
  <div class="page-head">
    <div>
      <h1>{t('vpnTitle')}</h1>
      <p>{t('vpnSub')}</p>
    </div>
    {#if caps}
      <span class="badge {caps.native_supported ? 'stream' : 'accent'} mono">
        {caps.platform === 'openwrt'
          ? `OpenWrt ${caps.os_release || ''} · Userspace AWG 3.1+`.trim()
          : caps.native_supported
            ? `KeeneticOS ${caps.os_release} · Native AWG 3.1+`
            : `Userspace amneziawg-go · ${caps.os_release || 'Legacy'}`}
      </span>
    {/if}
  </div>

  <section class="card stack">
    <h2 style="margin: 0;">{t('activeProfile')}</h2>
    {#if loading}
      <div class="grid grid-2">
        <div class="skeleton" style="height: 76px;"></div>
        <div class="skeleton" style="height: 76px;"></div>
      </div>
    {:else if profiles.length === 0}
      <div class="empty">{t('noProfiles')}</div>
    {:else}
      <div class="grid grid-2">
        {#each profiles as p (p.name)}
          <div class="panel profile-card {selectedProfile === p.name ? 'selected' : ''}">
            <button
              type="button"
              class="profile-pick"
              onclick={() => selectProfileCard(p)}
            >
              <div class="between" style="width: 100%;">
                <strong class="mono">{p.name}</strong>
                <div class="row" style="gap: 5px;">
                  <span class="badge {p.source === 'system' ? 'accent' : ''}">{p.source}</span>
                  {#if p.active}<span class="badge stream">ACTIVE</span>{/if}
                </div>
              </div>
              <div class="mono muted truncate" style="font-size: 12px; width: 100%; text-align: left;">
                {p.endpoint || '—'}{#if p.relay_enabled && p.relay_host}{' · relay '}{p.relay_host}:{p.relay_port}{/if}
              </div>
            </button>
            {#if p.source === 'store' && !p.active}
              <button
                type="button"
                class="ghost sm danger del-btn"
                title={t('delete')}
                aria-label={`${t('delete')} ${p.name}`}
                onclick={() => void deleteProfile(p)}
              >
                <Icon name="trash" size={13} />
              </button>
            {/if}
          </div>
        {/each}
      </div>

      {#if selectedObj?.details}
        {const d = $derived(selectedObj.details)}
        <div class="panel stack" style="gap: 10px;">
          <div class="between">
            <h3 style="margin: 0;">{t('vpnInspectorTitle')}: <span class="mono">{selectedObj.name}</span></h3>
            <div class="row" style="gap: 6px; flex-wrap: wrap;">
              {#if d.iface}<span class="badge stream mono">{d.iface}</span>{/if}
              {#if d.table_id}<span class="badge mono">Table {d.table_id} · {d.fwmark}</span>{/if}
              {#if selectedObj.active && d.connected !== false}
                <button type="button" class="sm primary" disabled={pinging} onclick={() => void runVpnPing()}>
                  <Icon name="diag" size={13} /> {pinging ? t('vpnPinging') : t('vpnPingBtn')}
                </button>
              {/if}
            </div>
          </div>

          {#if selectedObj.active && pingReport}
            <div class="stack" style="gap: 6px; padding-top: 6px; border-top: 1px solid var(--border-subtle);">
              <div class="between" style="flex-wrap: wrap; gap: 6px;">
                <span class="muted" style="font-size: 11.5px; font-weight: 600;">
                  {t('vpnPingTitle')} ({pingReport.iface})
                </span>
                {#if pingReport.exit_ip}
                  <span class="mono muted" style="font-size: 11.5px;">
                    {t('vpnPingExit')}: <strong>{pingReport.exit_ip}</strong>{#if pingReport.location} · {pingReport.location}{/if}{#if pingReport.colo} ({pingReport.colo}){/if}
                  </span>
                {/if}
              </div>
              <div class="row" style="gap: 6px; flex-wrap: wrap;">
                {#each pingReport.targets as tgt (tgt.name)}
                  <span class="badge {pingBadgeClass(tgt.ok, tgt.latency_ms)} mono" title={tgt.error || tgt.host}>
                    {tgt.name}: {tgt.ok ? `${tgt.latency_ms} ms` : (tgt.error || 'err')}
                  </span>
                {/each}
              </div>
            </div>
          {/if}

          <div class="spec-grid mono">
            <div><span class="muted">Endpoint:</span> <strong>{selectedObj.endpoint || '—'}</strong></div>
            <div><span class="muted">Address:</span> <strong>{d.address || '—'}</strong></div>
            <div><span class="muted">MTU:</span> <strong>{d.mtu || 1340}</strong></div>
            {#if d.keepalive_range || d.keepalive}<div><span class="muted">Keepalive:</span> <strong>{d.keepalive_range || d.keepalive}s</strong></div>{/if}
            {#if d.public_key_short}<div><span class="muted">PublicKey:</span> <strong>{d.public_key_short}</strong></div>{/if}
            {#if d.handshake_age_sec}<div><span class="muted">Handshake:</span> <strong>{formatDurationSec(d.handshake_age_sec)}</strong></div>{/if}
            {#if d.rx_bytes || d.tx_bytes}
              <div>
                <span class="muted">Traffic:</span>
                <strong style="color: var(--stream);">↓ {formatBytes(d.rx_bytes ?? 0)}</strong>
                <span class="muted"> / </span>
                <strong style="color: var(--accent);">↑ {formatBytes(d.tx_bytes ?? 0)}</strong>
              </div>
            {/if}
          </div>

          {#if obfsEntries.length > 0 || d.header_protection || d.disable_cookies || d.cps_count}
            <div class="stack" style="gap: 6px; padding-top: 6px; border-top: 1px solid var(--border-subtle);">
              <span class="muted" style="font-size: 11.5px; font-weight: 600;">{t('vpnObfsTitle')}</span>
              <div class="row" style="gap: 6px; flex-wrap: wrap;">
                {#if d.header_protection}<span class="badge ok mono">HeaderProtection: ON</span>{/if}
                {#if d.disable_cookies}<span class="badge ok mono">DisableCookies: ON</span>{/if}
                {#if d.cps_count}<span class="badge accent mono">CPS: I1–I{d.cps_count}</span>{/if}
                {#each obfsEntries as [k, v] (k)}
                  <span class="badge mono">{k}={v}</span>
                {/each}
              </div>
            </div>
          {/if}
        </div>
      {/if}

      <form onsubmit={applyActive} class="stack">
        {#if selectedObj?.source === 'store'}
          <div class="panel stack" style="gap: 8px;">
            <h3 style="margin: 0;">{t('vpnBackendTitle')}</h3>
            {#if caps?.native_supported}
              <div class="segmented" role="radiogroup" aria-label={t('vpnBackendTitle')}>
                <button type="button" class={selectedBackend === 'auto' ? 'active' : ''} onclick={() => (selectedBackend = 'auto')}>
                  {t('vpnBackendAuto')}
                </button>
                <button type="button" class={selectedBackend === 'native' ? 'active' : ''} onclick={() => (selectedBackend = 'native')}>
                  {t('vpnBackendNative')}
                </button>
                <button type="button" class={selectedBackend === 'userspace' ? 'active' : ''} onclick={() => (selectedBackend = 'userspace')}>
                  {t('vpnBackendUserspace')}
                </button>
              </div>
            {:else}
              <div class="muted" style="font-size: 12.5px;">
                {caps?.platform === 'openwrt' ? t('vpnBackendOpenWrtOnly') : t('vpnBackendLegacyOnly')}
              </div>
            {/if}
          </div>
        {/if}

        <div class="panel stack" style="gap: 10px;">
          <h3 style="margin: 0;">{t('relayTitle')}</h3>
          <label class="check">
            <input type="checkbox" bind:checked={relayEnabled} />
            <span>{t('relayEnable')}</span>
          </label>
          {#if relayEnabled}
            <div class="grid grid-2">
              <label class="field">
                <span>{t('relayHost')}</span>
                <input class="mono" bind:value={relayHost} placeholder={t('relayHostPlaceholder')} required />
              </label>
              <label class="field">
                <span>{t('relayPort')}</span>
                <input class="mono" type="number" min="1" max="65535" bind:value={relayPort} required />
              </label>
            </div>
          {/if}
        </div>

        {#if isDirty}
          <div class="row" style="gap: 8px;">
            <button type="submit" class="primary" disabled={busy || !selectedProfile}>
              <Icon name="check" size={15} /> {busy ? t('saving') : t('applyVpn')}
            </button>
            {#if activeObj}
              <button type="button" class="sm" onclick={() => selectProfileCard(activeObj)} disabled={busy}>
                {t('cancel')}
              </button>
            {/if}
          </div>
        {/if}
      </form>
    {/if}
  </section>

  <section class="card stack">
    <div class="between">
      <div>
        <h2 style="margin: 0;">{t('importTitle')}</h2>
        <p class="muted" style="margin: 2px 0 0; font-size: 12.5px;">{t('importSub')}</p>
      </div>
      <div>
        <input bind:this={fileInput} type="file" accept=".conf,.txt" hidden onchange={onFilePicked} />
        <button type="button" class="sm" onclick={() => fileInput?.click()}>
          <Icon name="upload" size={14} /> {t('uploadFile')}
        </button>
      </div>
    </div>

    <form onsubmit={importProfile} class="stack">
      <label class="field">
        <span>{t('profileName')}</span>
        <input class="mono" bind:value={importName} placeholder="edge-awg.conf" required />
      </label>
      <label class="field">
        <span>{t('configContent')}</span>
        <textarea rows="5" class="mono" bind:value={importRaw} placeholder="[Interface] ... or vpn://..." required></textarea>
      </label>
      <div>
        <button type="submit" class="primary" disabled={importing || !importRaw.trim()}>
          <Icon name="shield" size={15} /> {importing ? t('importing') : t('importBtn')}
        </button>
      </div>
    </form>
  </section>

  <VpnFailoverCard {profiles} />
  <SiteToSiteCard />
</div>

<style>
  .profile-card { display: flex; align-items: center; gap: 6px; padding: 10px 12px; }
  .profile-card.selected {
    border-color: var(--accent);
    background: color-mix(in srgb, var(--accent-dim) 55%, var(--bg-inset));
  }
  .profile-pick {
    display: flex; flex-direction: column; align-items: flex-start; gap: 5px;
    flex: 1; min-width: 0; background: transparent; border: none; padding: 2px 0; text-align: left;
  }
  .profile-pick:hover { background: transparent; border: none; }
  .del-btn { flex: 0 0 auto; }
  .spec-grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(210px, 1fr));
    gap: 8px 14px;
    font-size: 12.5px;
  }
</style>

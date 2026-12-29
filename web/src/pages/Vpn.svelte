<!-- Copyright (c) 2026 Amnis Project | SPDX-License-Identifier: AGPL-3.0-only -->
<script lang="ts">
  import { onMount } from 'svelte';
  import { api, APIError, formatBytes, waitForReconnect } from '../lib/api';
  import { t } from '../lib/i18n.svelte';
  import { confirmAction, globalState, toast } from '../lib/ui.svelte';
  import HelpTip from '../components/HelpTip.svelte';
  import Icon from '../components/Icon.svelte';
  import SiteToSiteCard from '../components/SiteToSiteCard.svelte';
  import VpnFailoverCard from '../components/VpnFailoverCard.svelte';
  import VpnImportPanel from '../components/VpnImportPanel.svelte';
  import VpnProfileInspector from '../components/VpnProfileInspector.svelte';
  import type {
    FailoverConfig,
    TunnelLatencyReport,
    VPNCapabilities,
    VPNProfilesResponse,
    VPNProfileView,
  } from '../lib/types';

  let profiles = $state<VPNProfileView[]>([]);
  let caps = $state<VPNCapabilities | null>(null);
  let failoverCfg = $state<FailoverConfig | null>(null);
  let failoverRefreshKey = $state(0);

  let inspectedName = $state('');
  let showImport = $state(false);
  let selectedBackend = $state<'auto' | 'native' | 'userspace'>('auto');
  let relayEnabled = $state(false);
  let relayHost = $state('');
  let relayPort = $state(51820);

  let loading = $state(true);
  let busy = $state(false);
  let applyingNow = $state(false);
  let pinging = $state(false);
  let pingReport = $state<TunnelLatencyReport | null>(null);

  const activeObj = $derived(profiles.find((p) => p.active) ?? null);
  const inspectedObj = $derived(profiles.find((p) => p.name === inspectedName) ?? null);
  const backupName = $derived(
    failoverCfg?.enabled && (failoverCfg.mode === 'backup_profile' || failoverCfg.mode === 'both')
      ? (failoverCfg.backup_profile ?? '')
      : '',
  );

  function syncActiveForm(p: VPNProfileView | null) {
    if (!p) return;
    selectedBackend = p.backend === 'native' || p.backend === 'userspace' ? p.backend : 'auto';
    relayEnabled = !!p.relay_enabled;
    relayHost = p.relay_host ?? '';
    relayPort = p.relay_port ?? 51820;
  }

  async function load(forceSyncForm = false) {
    try {
      const wasDirty = !forceSyncForm && optionsDirty;
      const res = await api.get<VPNProfilesResponse>('/api/v1/vpn/profiles');
      profiles = res.profiles ?? [];
      caps = res.capabilities ?? null;
      if (profiles.length === 0) showImport = true;
      if (!wasDirty) {
        syncActiveForm(profiles.find((p) => p.active) ?? null);
      }
    } catch (err) {
      toast.err(err instanceof APIError ? err.message : 'Failed to load VPN profiles');
    } finally {
      loading = false;
    }
  }

  const optionsDirty = $derived.by(() => {
    if (!activeObj) return false;
    const savedBackend = activeObj.backend === 'native' || activeObj.backend === 'userspace' ? activeObj.backend : 'auto';
    if (activeObj.source === 'store' && selectedBackend !== savedBackend) return true;
    if (relayEnabled !== !!activeObj.relay_enabled) return true;
    if (relayEnabled) {
      if (relayHost.trim() !== (activeObj.relay_host ?? '')) return true;
      if (Number(relayPort) !== (activeObj.relay_port ?? 51820)) return true;
    }
    return false;
  });

  async function saveActiveOptions(restartNow: boolean) {
    if (!activeObj) return;
    if (relayEnabled) {
      const portNum = Number(relayPort);
      if (!relayHost.trim() || !Number.isInteger(portNum) || portNum < 1 || portNum > 65535) {
        toast.warn('Invalid relay host or port (1..65535)');
        return;
      }
    }
    busy = true;
    applyingNow = restartNow;
    try {
      const relay = relayEnabled ? { enabled: true, host: relayHost.trim(), port: Number(relayPort) } : null;
      const backend = activeObj.source === 'store' ? selectedBackend : 'auto';
      const res = await api.put<{ restart_required?: boolean }>('/api/v1/vpn/active', {
        profile: activeObj.name,
        route_id: activeObj.route_id || 1,
        backend,
        relay,
      });
      if (restartNow && res.restart_required) {
        await api.post('/api/v1/service/restart', {}).catch(() => null);
        await waitForReconnect();
        globalState.restartRequired = false;
        toast.ok(t('saved'));
      } else if (res.restart_required) {
        globalState.restartRequired = true;
        toast.info(t('restartBanner'));
      } else {
        toast.ok(t('saved'));
      }
      await load(true);
    } catch (err) {
      toast.err(err instanceof APIError ? err.message : 'Failed to update tunnel');
    } finally {
      busy = false;
      applyingNow = false;
    }
  }

  async function setPrimary(p: VPNProfileView) {
    const ok = await confirmAction({
      title: t('vpnConfirmPrimaryTitle'),
      message: `${p.name} — ${t('vpnConfirmPrimaryMsg')}`,
      confirmLabel: t('vpnSetPrimaryBtn'),
    });
    if (!ok) return;
    busy = true;
    try {
      const backend = p.source === 'store' ? selectedBackend : 'auto';
      const res = await api.put<{ restart_required?: boolean }>('/api/v1/vpn/active', {
        profile: p.name,
        route_id: 1,
        backend,
        relay: null,
      });
      if (res.restart_required) {
        await api.post('/api/v1/service/restart', {}).catch(() => null);
        await waitForReconnect();
        globalState.restartRequired = false;
      }
      toast.ok(`${t('vpnRolePrimary')}: ${p.name}`);
      await load(true);
      failoverRefreshKey++;
    } catch (err) {
      toast.err(err instanceof APIError ? err.message : 'Failed to switch primary profile');
    } finally {
      busy = false;
    }
  }

  async function setAsBackup(p: VPNProfileView) {
    busy = true;
    try {
      const nextMode = failoverCfg?.mode === 'both' ? 'both' : 'backup_profile';
      const res = await api.put<{ restart_required?: boolean }>('/api/v1/vpn/failover', {
        enabled: true,
        mode: nextMode,
        backup_profile: p.name,
        fail_threshold: failoverCfg?.fail_threshold || 3,
        cooldown_sec: failoverCfg?.cooldown_sec || 180,
        auto_failback: !!failoverCfg?.auto_failback,
        failback_interval_sec: failoverCfg?.failback_interval_sec || 600,
      });
      if (res.restart_required) globalState.restartRequired = true;
      toast.ok(`${t('vpnRoleBackup')}: ${p.name}`);
      failoverRefreshKey++;
    } catch (err) {
      toast.err(err instanceof APIError ? err.message : 'Failed to assign backup profile');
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
      if (inspectedName === p.name) inspectedName = '';
      await load();
    } catch (err) {
      toast.err(err instanceof APIError ? err.message : 'Delete failed');
    }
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
    if (!ok) return 'err';
    if (ms <= 100) return 'ok';
    if (ms <= 250) return 'warn';
    return 'err';
  }

  function roleOf(p: VPNProfileView): 'primary' | 'backup' | 'system' | 'standby' {
    if (p.active) return 'primary';
    if (backupName && p.name === backupName) return 'backup';
    if (p.source === 'system') return 'system';
    return 'standby';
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

  <!-- Zone 1: Active Tunnel Hero -->
  {#if activeObj}
    {const d = $derived(activeObj.details)}
    <section class="card stack hero-card" style="gap: 10px;">
      <div class="between">
        <div class="stack" style="gap: 4px; min-width: 0;">
          <div class="row" style="gap: 6px;">
            <span class="badge stream">
              <span class="dot {d?.connected !== false ? 'pulse' : ''}"></span>
              {t('vpnPrimarySection')}
            </span>
            {#if d?.iface}<span class="badge mono">{d.iface}</span>{/if}
            {#if activeObj.backend}<span class="badge accent mono">{activeObj.backend}</span>{/if}
          </div>
          <div class="row" style="gap: 10px;">
            <strong class="mono" style="font-size: 16px;">{activeObj.name}</strong>
            <span class="mono muted" style="font-size: 13px;">{activeObj.endpoint || '—'}</span>
            {#if d?.address}<span class="mono muted" style="font-size: 12.5px;">({d.address})</span>{/if}
          </div>
        </div>
        <div class="row" style="gap: 8px;">
          {#if d?.rx_bytes || d?.tx_bytes}
            <span class="mono" style="font-size: 12.5px;">
              <strong style="color: var(--stream);">↓ {formatBytes(d?.rx_bytes ?? 0)}</strong>
              <span class="muted"> / </span>
              <strong style="color: var(--accent);">↑ {formatBytes(d?.tx_bytes ?? 0)}</strong>
            </span>
          {/if}
          <button type="button" class="sm primary" disabled={pinging} onclick={() => void runVpnPing()}>
            <Icon name="diag" size={13} /> {pinging ? t('vpnPinging') : t('vpnPingBtn')}
          </button>
        </div>
      </div>

      <div class="between" style="font-size: 12px; padding-top: 6px; border-top: 1px solid var(--border-subtle);">
        <div class="row" style="gap: 8px;">
          <span class="muted">{t('foChainBackup')}:</span>
          {#if backupName}
            <span class="badge warn mono">→ {backupName}</span>
          {:else}
            <span class="muted">{t('vpnNoBackupLinked')}</span>
          {/if}
        </div>
        <button
          type="button"
          class="ghost sm"
          onclick={() => (inspectedName = inspectedName === activeObj.name ? '' : activeObj.name)}
        >
          {inspectedName === activeObj.name ? t('vpnHideInspectBtn') : t('vpnInspectBtn')}
        </button>
      </div>

      {#if pingReport}
        <div class="stack" style="gap: 6px; padding-top: 6px; border-top: 1px solid var(--border-subtle);">
          <div class="between">
            <span class="muted" style="font-size: 11.5px; font-weight: 600;">{t('vpnPingTitle')} ({pingReport.iface})</span>
            {#if pingReport.exit_ip}
              <span class="mono muted" style="font-size: 11.5px;">
                {t('vpnPingExit')}: <strong>{pingReport.exit_ip}</strong>{#if pingReport.location} · {pingReport.location}{/if}{#if pingReport.colo} ({pingReport.colo}){/if}
              </span>
            {/if}
          </div>
          <div class="row" style="gap: 6px;">
            {#each pingReport.targets as tgt (tgt.name)}
              <span class="badge {pingBadgeClass(tgt.ok, tgt.latency_ms)} mono" title={tgt.error || tgt.host}>
                {tgt.name}: {tgt.ok ? `${tgt.latency_ms} ms` : (tgt.error || 'err')}
              </span>
            {/each}
          </div>
        </div>
      {/if}
    </section>
  {/if}

  <!-- Zone 2: Profile Vault + Collapsible Import -->
  <section class="card stack">
    <div class="between">
      <div>
        <h2 style="margin: 0;">{t('vpnVaultTitle')} ({profiles.length})</h2>
        <p class="hint-block">{t('vpnVaultSub')}</p>
      </div>
      <button type="button" class="sm {showImport ? '' : 'primary'}" onclick={() => (showImport = !showImport)}>
        <Icon name={showImport ? 'x' : 'plus'} size={14} /> {showImport ? t('vpnCloseBtn') : t('vpnImportOpenBtn')}
      </button>
    </div>

    {#if showImport}
      <VpnImportPanel
        canClose={profiles.length > 0}
        onClose={() => (showImport = false)}
        onImported={(name) => {
          showImport = false;
          inspectedName = name;
          void load();
        }}
      />
    {/if}

    {#if loading}
      <div class="grid grid-2">
        <div class="skeleton" style="height: 82px;"></div>
        <div class="skeleton" style="height: 82px;"></div>
      </div>
    {:else if profiles.length === 0}
      <div class="empty">{t('noProfiles')}</div>
    {:else}
      <div class="grid grid-2">
        {#each profiles as p (p.name)}
          {const role = $derived(roleOf(p))}
          {const delBlocked = $derived(role === 'primary' || role === 'backup')}
          <div class="panel vault-card {role === 'primary' ? 'is-primary' : ''} {inspectedName === p.name ? 'is-inspected' : ''}">
            <div class="between" style="align-items: flex-start;">
              <div style="min-width: 0;">
                <div class="row" style="gap: 6px;">
                  <strong class="mono truncate">{p.name}</strong>
                  {#if role === 'primary'}
                    <span class="badge stream">{t('vpnRolePrimary')}</span>
                  {:else if role === 'backup'}
                    <span class="badge warn">{t('vpnRoleBackup')}</span>
                  {:else if role === 'system'}
                    <span class="badge accent">{t('vpnRoleSystem')}</span>
                  {:else}
                    <span class="badge">{t('vpnRoleStandby')}</span>
                  {/if}
                </div>
                <div class="mono muted truncate" style="font-size: 12px; margin-top: 3px;">
                  {p.endpoint || '—'}{#if p.details?.cps_count}{' · CPS I1–I'}{p.details.cps_count}{/if}
                </div>
              </div>
              {#if p.source === 'store'}
                <button
                  type="button"
                  class="ghost sm danger"
                  disabled={delBlocked || busy}
                  title={role === 'primary' ? t('vpnDeleteBlockedPrimary') : role === 'backup' ? t('vpnDeleteBlockedBackup') : t('delete')}
                  aria-label={`${t('delete')} ${p.name}`}
                  onclick={() => void deleteProfile(p)}
                >
                  <Icon name="trash" size={13} />
                </button>
              {/if}
            </div>

            <div class="row" style="gap: 6px; margin-top: 8px;">
              <button
                type="button"
                class="sm {inspectedName === p.name ? 'stream' : ''}"
                onclick={() => (inspectedName = inspectedName === p.name ? '' : p.name)}
              >
                {inspectedName === p.name ? t('vpnHideInspectBtn') : t('vpnInspectBtn')}
              </button>
              {#if !p.active}
                <button type="button" class="sm" disabled={busy} onclick={() => void setPrimary(p)}>
                  {t('vpnSetPrimaryBtn')}
                </button>
              {/if}
              {#if p.source === 'store' && !p.active && role !== 'backup'}
                <button type="button" class="sm" disabled={busy} onclick={() => void setAsBackup(p)}>
                  {t('vpnSetBackupBtn')}
                </button>
              {/if}
            </div>
          </div>
        {/each}
      </div>
    {/if}

    {#if inspectedObj}
      <VpnProfileInspector profile={inspectedObj} onClose={() => (inspectedName = '')} />
    {/if}
  </section>

  <!-- Zone 3: Active Tunnel Options, Failover & Site-to-Site -->
  {#if activeObj}
    <section class="card stack">
      <div>
        <h2 style="margin: 0;">{t('vpnActiveOptionsTitle')}</h2>
        <p class="hint-block">{t('vpnActiveOptionsSub')}</p>
      </div>

      <div class="grid grid-2">
        {#if activeObj.source === 'store'}
          <div class="panel stack" style="gap: 8px;">
            <span class="field-label" style="font-size: 12.5px; font-weight: 600;">
              <span>{t('vpnBackendTitle')}</span>
              <HelpTip text={t('vpnBackendHint')} label={t('vpnBackendTitle')} />
            </span>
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
              <span class="hint">{t('vpnBackendHint')}</span>
            {:else}
              <div class="hint">
                {caps?.platform === 'openwrt' ? t('vpnBackendOpenWrtOnly') : t('vpnBackendLegacyOnly')}
              </div>
            {/if}
          </div>
        {/if}

        <div class="panel stack" style="gap: 8px;">
          <span class="field-label" style="font-size: 12.5px; font-weight: 600;">
            <span>{t('relayTitle')}</span>
            <HelpTip text={t('vpnRelayHint')} label={t('relayTitle')} />
          </span>
          <label class="check">
            <input type="checkbox" bind:checked={relayEnabled} />
            <span>{t('relayEnable')}</span>
          </label>
          <span class="hint">{t('vpnRelayHint')}</span>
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
      </div>

      {#if optionsDirty}
        <div class="row" style="gap: 8px;">
          <button type="button" class="primary" disabled={busy} onclick={() => void saveActiveOptions(true)}>
            <Icon name="check" size={15} /> {applyingNow ? t('vpnApplying') : t('vpnApplyNowBtn')}
          </button>
          <button type="button" class="sm" disabled={busy} onclick={() => void saveActiveOptions(false)}>
            {busy && !applyingNow ? t('saving') : t('save')}
          </button>
          <button type="button" class="ghost sm" disabled={busy} onclick={() => syncActiveForm(activeObj)}>
            {t('cancel')}
          </button>
        </div>
      {/if}
    </section>
  {/if}

  <VpnFailoverCard
    {profiles}
    activeProfile={activeObj?.name ?? ''}
    refreshKey={failoverRefreshKey}
    onConfigChange={(cfg) => (failoverCfg = cfg)}
  />
  <SiteToSiteCard />
</div>

<style>
  .hero-card { border-color: color-mix(in srgb, var(--stream) 45%, var(--border)); }
  .vault-card { display: flex; flex-direction: column; justify-content: space-between; padding: 11px 12px; }
  .vault-card.is-primary { border-color: color-mix(in srgb, var(--stream) 55%, var(--border)); }
  .vault-card.is-inspected {
    border-color: var(--accent);
    background: color-mix(in srgb, var(--accent-dim) 35%, var(--bg-inset));
  }
</style>

<!-- Copyright (c) 2026 Amnis Project | SPDX-License-Identifier: AGPL-3.0-only -->
<script lang="ts">
  import { api, APIError, waitForReconnect } from '../lib/api';
  import { t } from '../lib/i18n.svelte';
  import { globalState, toast } from '../lib/ui.svelte';
  import HelpTip from './HelpTip.svelte';
  import Icon from './Icon.svelte';
  import type { FailoverConfig, FailoverResponse, FailoverState, VPNProfileView } from '../lib/types';

  interface Props {
    profiles: VPNProfileView[];
    activeProfile?: string;
    refreshKey?: number;
    onConfigChange?: (cfg: FailoverConfig | null) => void;
  }
  let { profiles, activeProfile = '', refreshKey = 0, onConfigChange }: Props = $props();

  let enabled = $state(false);
  let mode = $state('relay_fallback');
  let backupProfile = $state('');
  let threshold = $state(3);
  let cooldown = $state(180);
  let autoFailback = $state(false);
  let failbackMinutes = $state(10);
  let savedSnap = $state('');
  let liveState = $state<FailoverState | null>(null);
  let loading = $state(true);
  let busy = $state(false);
  let applyingNow = $state(false);
  let loadSeq = 0;

  const storeProfiles = $derived(profiles.filter((p) => p.source === 'store' && !p.active));
  const usesBackupProfile = $derived(mode === 'backup_profile' || mode === 'both');
  const backupDisabled = $derived(!usesBackupProfile || storeProfiles.length === 0);

  function snapshot(): string {
    return JSON.stringify({
      enabled,
      mode,
      backupProfile: usesBackupProfile ? backupProfile : '',
      threshold: Number(threshold) || 3,
      cooldown: Number(cooldown) || 180,
      autoFailback,
      failbackMinutes: Math.max(1, Number(failbackMinutes) || 10),
    });
  }

  const isDirty = $derived(!loading && savedSnap !== '' && snapshot() !== savedSnap);

  async function load() {
    const seq = ++loadSeq;
    try {
      const res = await api.get<FailoverResponse>('/api/v1/vpn/failover');
      if (seq !== loadSeq) return;
      const cfg = res.config;
      enabled = !!cfg.enabled;
      mode = cfg.mode || 'relay_fallback';
      backupProfile = cfg.backup_profile ?? '';
      threshold = cfg.fail_threshold || 3;
      cooldown = cfg.cooldown_sec || 180;
      autoFailback = !!cfg.auto_failback;
      failbackMinutes = Math.max(1, Math.round((cfg.failback_interval_sec || 600) / 60));
      liveState = res.state ?? null;
      savedSnap = snapshot();
      onConfigChange?.(cfg);
    } catch {
      // non-fatal on older daemons
    } finally {
      if (seq === loadSeq) loading = false;
    }
  }

  async function save(restartNow = false) {
    busy = true;
    applyingNow = restartNow;
    try {
      const intervalSec = Math.max(60, (Number(failbackMinutes) || 10) * 60);
      const res = await api.put<{ config?: FailoverConfig; restart_required?: boolean }>('/api/v1/vpn/failover', {
        enabled,
        mode,
        backup_profile: usesBackupProfile ? backupProfile : '',
        fail_threshold: Number(threshold) || 3,
        cooldown_sec: Number(cooldown) || 180,
        auto_failback: autoFailback,
        failback_interval_sec: intervalSec,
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
      await load();
    } catch (err) {
      toast.err(err instanceof APIError ? err.message : 'Save failed');
    } finally {
      busy = false;
      applyingNow = false;
    }
  }

  $effect(() => {
    void refreshKey;
    void load();
  });
</script>

<section class="card stack">
  <div class="between">
    <div>
      <h2 style="margin: 0;">{t('foTitle')}</h2>
      <p class="muted" style="margin: 2px 0 0; font-size: 12.5px;">{t('foSub')}</p>
    </div>
    <div class="row" style="gap: 6px;">
      {#if liveState?.failover_active}
        <span class="badge warn">{t('foActiveBadge')}: {liveState.active_kind} ({liveState.switch_count} {t('foSwitches')})</span>
      {/if}
      {#if activeProfile}
        <span class="chain-pill mono">
          <span class="dot" style="color: {liveState?.failover_active ? 'var(--warn)' : 'var(--ok)'};"></span>
          <span>{t('foChainPrimary')}: <strong>{activeProfile}</strong></span>
          {#if enabled && usesBackupProfile && backupProfile}
            <span class="muted">→</span>
            <span class="dot" style="color: {liveState?.failover_active ? 'var(--ok)' : 'var(--muted)'};"></span>
            <span>{t('foChainBackup')}: <strong>{backupProfile}</strong></span>
          {/if}
        </span>
      {/if}
    </div>
  </div>

  {#if !loading}
    <label class="check">
      <input type="checkbox" bind:checked={enabled} />
      <span>{t('foEnable')}</span>
    </label>

    {#if enabled}
      <div class="grid grid-2">
        <label class="field">
          <span class="field-label">
            <span>{t('foMode')}</span>
            <HelpTip text={t('foModeHint')} label={t('foMode')} />
          </span>
          <select bind:value={mode}>
            <option value="relay_fallback">{t('foModeRelay')}</option>
            <option value="backup_profile">{t('foModeBackup')}</option>
            <option value="both">{t('foModeBoth')}</option>
          </select>
          <span class="hint">{t('foModeHint')}</span>
        </label>

        <label class="field">
          <span>{t('foBackupProfile')}</span>
          <select class="mono" bind:value={backupProfile} disabled={backupDisabled}>
            <option value="">{t('foBackupNone')}</option>
            {#each storeProfiles as p (p.name)}
              <option value={p.name}>{p.name}</option>
            {/each}
          </select>
          <span class="hint">
            {#if !usesBackupProfile}
              {t('foBackupUnusedHint')}
            {:else if storeProfiles.length === 0}
              {t('foBackupNeedSecond')}
            {:else}
              {t('foChainBackup')}: {backupProfile || '—'}
            {/if}
          </span>
        </label>
      </div>

      <div class="grid grid-3">
        <label class="field">
          <span class="field-label">
            <span>{t('foThreshold')}</span>
            <HelpTip text={t('foThresholdHint')} label={t('foThreshold')} />
          </span>
          <input class="mono" type="number" min="1" max="20" bind:value={threshold} />
          <span class="hint">{t('foThresholdHint')}</span>
        </label>

        <label class="field">
          <span class="field-label">
            <span>{t('foCooldown')}</span>
            <HelpTip text={t('foCooldownHint')} label={t('foCooldown')} />
          </span>
          <input class="mono" type="number" min="10" max="3600" bind:value={cooldown} />
          <span class="hint">{t('foCooldownHint')}</span>
        </label>

        <label class="field">
          <span class="field-label">
            <span>{t('foFailbackIntervalMin')}</span>
            <HelpTip text={t('foFailbackHint')} label={t('foFailbackIntervalMin')} />
          </span>
          <input class="mono" type="number" min="1" max="1440" bind:value={failbackMinutes} disabled={!autoFailback} />
          <span class="hint">{t('foFailbackHint')}</span>
        </label>
      </div>

      <label class="check">
        <input type="checkbox" bind:checked={autoFailback} />
        <span>{t('foAutoFailback')}</span>
      </label>
    {/if}

    <div class="between" style="padding-top: 4px; border-top: 1px solid var(--border-subtle);">
      <div class="row" style="gap: 8px;">
        <button type="button" class="primary" onclick={() => void save(true)} disabled={busy || !isDirty}>
          <Icon name="check" size={15} /> {applyingNow ? t('vpnApplying') : t('vpnApplyNowBtn')}
        </button>
        <button type="button" class="sm" onclick={() => void save(false)} disabled={busy || !isDirty}>
          {busy && !applyingNow ? t('saving') : t('save')}
        </button>
      </div>
      {#if isDirty}
        <span class="badge accent">{t('foUnsavedHint')}</span>
      {/if}
    </div>
  {/if}
</section>

<style>
  .chain-pill {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    flex-wrap: wrap;
    padding: 4px 10px;
    border-radius: 999px;
    font-size: 12px;
    background: var(--bg-inset);
    border: 1px solid var(--border);
  }
</style>

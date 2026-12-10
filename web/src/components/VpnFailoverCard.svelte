<!-- Copyright (c) 2026 Amnis Project | SPDX-License-Identifier: AGPL-3.0-only -->
<script lang="ts">
  import { onMount } from 'svelte';
  import { api, APIError } from '../lib/api';
  import { t } from '../lib/i18n.svelte';
  import { globalState, toast } from '../lib/ui.svelte';
  import Icon from './Icon.svelte';
  import type { FailoverResponse, FailoverState, VPNProfileView } from '../lib/types';

  interface Props {
    profiles: VPNProfileView[];
  }
  let { profiles }: Props = $props();

  let enabled = $state(false);
  let mode = $state('relay_fallback');
  let backupProfile = $state('');
  let threshold = $state(3);
  let cooldown = $state(180);
  let autoFailback = $state(false);
  let failbackInterval = $state(600);
  let liveState = $state<FailoverState | null>(null);
  let loading = $state(true);
  let busy = $state(false);

  const storeProfiles = $derived(profiles.filter((p) => p.source === 'store' && !p.active));

  async function load() {
    try {
      const res = await api.get<FailoverResponse>('/api/v1/vpn/failover');
      const cfg = res.config;
      enabled = !!cfg.enabled;
      mode = cfg.mode || 'relay_fallback';
      backupProfile = cfg.backup_profile ?? '';
      threshold = cfg.fail_threshold || 3;
      cooldown = cfg.cooldown_sec || 180;
      autoFailback = !!cfg.auto_failback;
      failbackInterval = cfg.failback_interval_sec || 600;
      liveState = res.state ?? null;
    } catch {
      // non-fatal on older daemons
    } finally {
      loading = false;
    }
  }

  async function save() {
    busy = true;
    try {
      const res = await api.put<{ restart_required?: boolean }>('/api/v1/vpn/failover', {
        enabled,
        mode,
        backup_profile: backupProfile,
        fail_threshold: Number(threshold) || 3,
        cooldown_sec: Number(cooldown) || 180,
        auto_failback: autoFailback,
        failback_interval_sec: Number(failbackInterval) || 600,
      });
      if (res.restart_required) {
        globalState.restartRequired = true;
      }
      toast.ok(t('saved'));
      await load();
    } catch (err) {
      toast.err(err instanceof APIError ? err.message : 'Save failed');
    } finally {
      busy = false;
    }
  }

  onMount(() => {
    void load();
  });
</script>

<section class="card stack">
  <div class="between">
    <div>
      <h2 style="margin: 0;">{t('foTitle')}</h2>
      <p class="muted" style="margin: 2px 0 0; font-size: 12.5px;">{t('foSub')}</p>
    </div>
    {#if liveState?.failover_active}
      <span class="badge warn">{t('foActiveBadge')}: {liveState.active_kind} ({liveState.switch_count} {t('foSwitches')})</span>
    {/if}
  </div>

  {#if !loading}
    <label class="check">
      <input type="checkbox" bind:checked={enabled} />
      <span>{t('foEnable')}</span>
    </label>

    {#if enabled}
      <div class="grid grid-2">
        <label class="field">
          <span>{t('foMode')}</span>
          <select bind:value={mode}>
            <option value="relay_fallback">{t('foModeRelay')}</option>
            <option value="backup_profile">{t('foModeBackup')}</option>
            <option value="both">{t('foModeBoth')}</option>
          </select>
        </label>

        {#if mode === 'backup_profile' || mode === 'both'}
          <label class="field">
            <span>{t('foBackupProfile')}</span>
            <select class="mono" bind:value={backupProfile}>
              <option value="">{t('foBackupNone')}</option>
              {#each storeProfiles as p (p.name)}
                <option value={p.name}>{p.name}</option>
              {/each}
            </select>
          </label>
        {/if}

        <label class="field">
          <span>{t('foThreshold')}</span>
          <input class="mono" type="number" min="1" max="20" bind:value={threshold} />
        </label>
        <label class="field">
          <span>{t('foCooldown')}</span>
          <input class="mono" type="number" min="10" max="3600" bind:value={cooldown} />
        </label>
      </div>

      <label class="check">
        <input type="checkbox" bind:checked={autoFailback} />
        <span>{t('foAutoFailback')}</span>
      </label>
    {/if}

    <div>
      <button type="button" class="primary" onclick={save} disabled={busy}>
        <Icon name="check" size={15} /> {busy ? t('saving') : t('save')}
      </button>
    </div>
  {/if}
</section>

<!-- Copyright (c) 2026 Amnis Project | SPDX-License-Identifier: AGPL-3.0-only -->
<script lang="ts">
  import { formatBytes, formatDurationSec } from '../lib/api';
  import { t } from '../lib/i18n.svelte';
  import HelpTip from './HelpTip.svelte';
  import Icon from './Icon.svelte';
  import type { VPNProfileView } from '../lib/types';

  interface Props {
    profile: VPNProfileView;
    onClose?: () => void;
  }
  let { profile, onClose }: Props = $props();

  const d = $derived(profile.details);
  const obfsEntries = $derived(d?.obfs_params ? Object.entries(d.obfs_params) : []);
</script>

<div class="panel stack" style="gap: 10px;">
  <div class="between">
    <div class="row" style="gap: 8px;">
      <h3 style="margin: 0;">{t('vpnInspectorTitle')}: <span class="mono">{profile.name}</span></h3>
      {#if d?.iface}<span class="badge stream mono">{d.iface}</span>{/if}
      {#if d?.table_id}
        <span class="badge mono">
          Table {d.table_id} · {d.fwmark}
          <HelpTip text={t('vpnTableTip')} label="PBR Table" />
        </span>
      {/if}
    </div>
    {#if onClose}
      <button type="button" class="ghost sm" onclick={onClose} aria-label={t('vpnCloseBtn')}>
        <Icon name="x" size={14} /> {t('vpnHideInspectBtn')}
      </button>
    {/if}
  </div>

  {#if profile.source === 'system'}
    <div class="alert" style="padding: 8px 11px; font-size: 12.5px;">
      <span class="muted">{t('vpnSystemReadOnly')}</span>
    </div>
  {/if}

  {#if d}
    <div class="spec-grid mono">
      {#if d.description}<div><span class="muted">Label:</span> <strong>{d.description}</strong></div>{/if}
      <div><span class="muted">Endpoint:</span> <strong>{profile.endpoint || '—'}</strong></div>
      <div><span class="muted">Address:</span> <strong>{d.address || '—'}</strong></div>
      <div><span class="muted">MTU:</span> <strong>{d.mtu || 1340}</strong></div>
      {#if d.keepalive_range || d.keepalive}
        <div><span class="muted">Keepalive:</span> <strong>{d.keepalive_range || d.keepalive}s</strong></div>
      {/if}
      {#if d.public_key_short}
        <div><span class="muted">PublicKey:</span> <strong>{d.public_key_short}</strong></div>
      {/if}
      {#if d.handshake_age_sec}
        <div><span class="muted">Handshake:</span> <strong>{formatDurationSec(d.handshake_age_sec)}</strong></div>
      {/if}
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
        <span class="field-label muted" style="font-size: 11.5px; font-weight: 600;">
          <span>{t('vpnObfsTitle')}</span>
          <HelpTip text={t('vpnObfsTip')} label={t('vpnObfsTitle')} />
        </span>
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
  {/if}
</div>

<style>
  .spec-grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(210px, 1fr));
    gap: 8px 14px;
    font-size: 12.5px;
  }
</style>

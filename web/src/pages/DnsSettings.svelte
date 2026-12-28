<!-- Copyright (c) 2026 Amnis Project | SPDX-License-Identifier: AGPL-3.0-only -->
<script lang="ts">
  import { onMount } from 'svelte';
  import { api, APIError } from '../lib/api';
  import { t } from '../lib/i18n.svelte';
  import { toast } from '../lib/ui.svelte';
  import HelpTip from '../components/HelpTip.svelte';
  import Icon from '../components/Icon.svelte';
  import type { DNSConfigResponse, DoHServer, SplitDNSZone } from '../lib/types';

  let disableIPv6 = $state(true);
  let blockQuic = $state(false);
  let forceDoH = $state(true);
  let builtInDoH = $state(false);
  let allowFallback = $state(false);
  let localUpstream = $state('');
  let listenPort = $state(9753);
  let upstreams = $state<DoHServer[]>([]);
  let splitZones = $state<SplitDNSZone[]>([]);
  let defaults = $state<DoHServer[]>([]);
  let newName = $state('');
  let newURL = $state('');
  let newZoneDomain = $state('');
  let newZoneUpstream = $state('');
  let loading = $state(true);
  let busy = $state(false);

  async function load() {
    try {
      const cfg = await api.get<DNSConfigResponse>('/api/v1/dns/config');
      disableIPv6 = cfg.disable_ipv6;
      blockQuic = !!cfg.block_quic;
      forceDoH = cfg.force_doh;
      builtInDoH = !!cfg.builtin_doh;
      allowFallback = cfg.allow_plaintext_fallback;
      localUpstream = cfg.local_upstream ?? '';
      listenPort = cfg.listen_port || 9753;
      upstreams = cfg.upstreams ?? [];
      splitZones = cfg.split_zones ?? [];
      defaults = cfg.default_upstreams ?? [];
    } catch (err) {
      toast.err(err instanceof APIError ? err.message : 'Failed to load DNS config');
    } finally {
      loading = false;
    }
  }

  function addUpstream() {
    const raw = newURL.trim();
    if (!raw) return;
    try {
      const parsed = new URL(raw);
      if (parsed.protocol !== 'https:' || !parsed.hostname) {
        toast.warn(t('dnsInvalidUrl'));
        return;
      }
      if (upstreams.some((u) => u.url === raw)) {
        newURL = '';
        return;
      }
      upstreams = [...upstreams, { name: newName.trim() || parsed.hostname, url: raw }];
      newName = '';
      newURL = '';
    } catch {
      toast.warn(t('dnsInvalidUrl'));
    }
  }

  function onAddKeydown(e: KeyboardEvent) {
    if (e.key === 'Enter') {
      e.preventDefault();
      addUpstream();
    }
  }

  function removeUpstream(idx: number) {
    upstreams = upstreams.filter((_, i) => i !== idx);
  }

  function restoreDefaults() {
    upstreams = defaults.map((d) => ({ ...d }));
  }

  function addSplitZone() {
    const dom = newZoneDomain.trim().toLowerCase().replace(/^\.+|\.+$/g, '');
    const up = newZoneUpstream.trim();
    if (!dom || !up) return;
    splitZones = [...splitZones.filter((z) => z.domain !== dom), { domain: dom, upstream: up }];
    newZoneDomain = '';
    newZoneUpstream = '';
  }

  function removeSplitZone(idx: number) {
    splitZones = splitZones.filter((_, i) => i !== idx);
  }

  async function save() {
    busy = true;
    try {
      await api.put('/api/v1/dns/config', {
        disable_ipv6: disableIPv6,
        block_quic: blockQuic,
        force_doh: forceDoH,
        builtin_doh: builtInDoH,
        allow_plaintext_fallback: allowFallback,
        local_upstream: localUpstream.trim(),
        upstreams,
        split_zones: splitZones,
      });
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

{#if loading}
  <div class="stack" style="gap: 10px;">
    <div class="skeleton" style="height: 28px; width: 220px;"></div>
    <div class="skeleton" style="height: 44px;"></div>
    <div class="skeleton" style="height: 44px;"></div>
  </div>
{:else}
  <div class="stack">
    <div class="row">
      <span class="badge accent mono">
        Micro-Proxy 127.0.0.1:{listenPort}
        <HelpTip text={t('dnsProxyTip')} label="DNS Micro-Proxy" />
      </span>
    </div>

    <div class="panel stack" style="gap: 10px;">
      <div>
        <label class="check">
          <input type="checkbox" bind:checked={disableIPv6} />
          <span>{t('dnsDisableIPv6')}</span>
        </label>
        <div class="hint" style="margin-left: 24px;">{t('dnsIPv6Hint')}</div>
      </div>
      <div>
        <label class="check">
          <input type="checkbox" bind:checked={blockQuic} />
          <span>{t('dnsBlockQuic')}</span>
        </label>
        <div class="hint" style="margin-left: 24px;">{t('dnsQuicHint')}</div>
      </div>
      <div>
        <label class="check">
          <input type="checkbox" bind:checked={forceDoH} />
          <span>{t('dnsForceDoH')}</span>
        </label>
        <div class="hint" style="margin-left: 24px;">{t('dnsForceDoHHint')}</div>
      </div>
      <div>
        <label class="check">
          <input type="checkbox" bind:checked={builtInDoH} />
          <span>{t('dnsBuiltInDoH')}</span>
        </label>
        <div class="hint" style="margin-left: 24px;">{t('dnsBuiltInDoHHint')}</div>
      </div>
      <div>
        <label class="check">
          <input type="checkbox" bind:checked={allowFallback} />
          <span>{t('dnsPlainFallback')}</span>
        </label>
        <div class="hint" style="margin-left: 24px;">{t('dnsPlainFallbackHint')}</div>
      </div>
    </div>

    <label class="field">
      <span class="field-label">
        <span>{t('dnsLocalLabel')}</span>
        <HelpTip text={t('dnsLocalHint')} label={t('dnsLocalLabel')} />
      </span>
      <input class="mono" bind:value={localUpstream} placeholder={t('dnsLocalPlaceholder')} />
      <span class="hint">{t('dnsLocalHint')}</span>
    </label>

    <div class="stack" style="gap: 10px;">
      <div class="between">
        <h2 style="margin: 0;">{t('dnsUpstreamsTitle')} ({upstreams.length})</h2>
        <button type="button" class="sm" onclick={restoreDefaults}>{t('dnsResetDefaults')}</button>
      </div>

      {#each upstreams as u, i (`${u.url}-${i}`)}
        <div class="panel between">
          <div style="min-width: 0;">
            <strong>{u.name}</strong>
            <div class="mono muted truncate" style="font-size: 12px;">{u.url}</div>
          </div>
          <button
            type="button"
            class="sm danger"
            aria-label={`${t('delete')} ${u.name}`}
            onclick={() => removeUpstream(i)}
          >
            <Icon name="x" size={14} />
          </button>
        </div>
      {/each}

      <div class="row">
        <input
          aria-label={t('dnsNamePlaceholder')}
          style="flex: 0 1 180px; min-width: 140px;"
          bind:value={newName}
          placeholder={t('dnsNamePlaceholder')}
          onkeydown={onAddKeydown}
        />
        <input
          aria-label={t('dnsUrlPlaceholder')}
          class="mono"
          style="flex: 1; min-width: 200px;"
          bind:value={newURL}
          placeholder={t('dnsUrlPlaceholder')}
          onkeydown={onAddKeydown}
        />
        <button type="button" class="sm" onclick={addUpstream}>
          <Icon name="plus" size={14} /> {t('dnsAddUpstream')}
        </button>
      </div>
    </div>

    <div class="stack" style="gap: 8px;">
      <div>
        <h2 style="margin: 0;">{t('dnsSplitZonesTitle')} ({splitZones.length})</h2>
        <p class="muted" style="margin: 2px 0 0; font-size: 12.5px;">{t('dnsSplitZonesSub')}</p>
      </div>
      {#each splitZones as z, i (`${z.domain}-${i}`)}
        <div class="panel between">
          <div class="mono" style="font-size: 13px;">*.{z.domain} → <span class="muted">{z.upstream}</span></div>
          <button type="button" class="sm danger" aria-label={`${t('delete')} ${z.domain}`} onclick={() => removeSplitZone(i)}>
            <Icon name="x" size={14} />
          </button>
        </div>
      {/each}
      <div class="row">
        <input class="mono" style="flex: 1; min-width: 150px;" bind:value={newZoneDomain} placeholder={t('dnsZoneDomainPh')} />
        <input class="mono" style="flex: 1; min-width: 150px;" bind:value={newZoneUpstream} placeholder={t('dnsZoneUpstreamPh')} />
        <button type="button" class="sm" onclick={addSplitZone}>
          <Icon name="plus" size={14} /> {t('dnsZoneAdd')}
        </button>
      </div>
    </div>

    <div>
      <button type="button" class="primary" onclick={save} disabled={busy}>
        <Icon name="check" size={15} /> {busy ? t('saving') : t('save')}
      </button>
    </div>
  </div>
{/if}

<!-- Copyright (c) 2026 Amnis Project | SPDX-License-Identifier: AGPL-3.0-only -->
<script lang="ts">
  import { onMount } from 'svelte';
  import { api, APIError } from '../lib/api';
  import { t } from '../lib/i18n.svelte';
  import { toast } from '../lib/ui.svelte';
  import HelpTip from './HelpTip.svelte';
  import Icon from './Icon.svelte';
  import type { SubnetRoute, SubnetsResponse } from '../lib/types';

  let subnets = $state<SubnetRoute[]>([]);
  let localLan = $state<string[]>([]);
  let newCidr = $state('');
  let newRouteId = $state(1);
  let newComment = $state('');
  let newAllowInbound = $state(true);
  let newAllowRouterInput = $state(false);
  let loading = $state(true);
  let busy = $state(false);

  async function load() {
    try {
      const res = await api.get<SubnetsResponse>('/api/v1/network/subnets');
      subnets = res.subnets ?? [];
      localLan = res.local_lan_cidrs ?? [];
    } catch {
      // non-fatal on older daemons
    } finally {
      loading = false;
    }
  }

  function addSubnet() {
    const cidr = newCidr.trim();
    if (!cidr) return;
    const rid = Math.max(1, Math.min(16, Number(newRouteId) || 1));
    if (subnets.some((s) => s.cidr === cidr)) {
      newCidr = '';
      return;
    }
    subnets = [
      ...subnets,
      {
        cidr,
        route_id: rid,
        comment: newComment.trim() || undefined,
        allow_inbound: newAllowInbound,
        allow_router_input: newAllowRouterInput || undefined,
      },
    ];
    newCidr = '';
    newComment = '';
    newAllowInbound = true;
    newAllowRouterInput = false;
  }

  function toggleInbound(idx: number) {
    subnets = subnets.map((s, i) => (i === idx ? { ...s, allow_inbound: s.allow_inbound === false } : s));
  }

  function toggleRouterInput(idx: number) {
    subnets = subnets.map((s, i) => (i === idx ? { ...s, allow_router_input: !s.allow_router_input } : s));
  }

  function removeSubnet(idx: number) {
    subnets = subnets.filter((_, i) => i !== idx);
  }

  async function save() {
    busy = true;
    try {
      const res = await api.put<{ subnets: SubnetRoute[]; hot_applied?: boolean }>('/api/v1/network/subnets', { subnets });
      subnets = res.subnets ?? [];
      if (res.hot_applied === false) {
        toast.info(t('restartBanner'));
      } else {
        toast.ok(t('saved'));
      }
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
  <div>
    <h2 class="field-label" style="margin: 0;">
      <span>{t('s2sTitle')}</span>
      <HelpTip text={t('s2sHint')} label={t('s2sTitle')} />
    </h2>
    <p class="hint-block">{t('s2sSub')}</p>
  </div>

  {#if localLan.length > 0}
    <div class="muted" style="font-size: 12px;">
      {t('s2sProtectedLan')} <span class="mono">{localLan.join(', ')}</span>
    </div>
  {/if}

  {#if !loading}
    {#if subnets.length === 0}
      <div class="muted" style="font-size: 12.5px;">{t('s2sEmpty')}</div>
    {:else}
      {#each subnets as s, i (`${s.cidr}-${i}`)}
        {const inbound = $derived(s.allow_inbound !== false)}
        {const routerIn = $derived(!!s.allow_router_input)}
        <div class="panel between">
          <div style="min-width: 0;">
            <span class="mono"><strong>{s.cidr}</strong></span>
            <span class="badge" style="margin-left: 6px;">R{s.route_id}</span>
            <button
              type="button"
              class="badge"
              style="margin-left: 6px; cursor: pointer; border: 1px solid var(--border); background: {inbound ? 'var(--ok-bg, rgba(16,185,129,0.12))' : 'transparent'};"
              title={t('s2sAllowInbound')}
              onclick={() => toggleInbound(i)}
            >
              {inbound ? t('s2sInboundBadge') : t('s2sOutboundBadge')}
            </button>
            <button
              type="button"
              class="badge"
              style="margin-left: 6px; cursor: pointer; border: 1px solid var(--border); background: {routerIn ? 'var(--accent-dim)' : 'transparent'};"
              title={t('s2sAllowRouterInput')}
              onclick={() => toggleRouterInput(i)}
            >
              {routerIn ? t('s2sRouterInputBadge') : t('s2sRouterInputOffBadge')}
            </button>
            {#if s.comment}
              <span class="muted" style="margin-left: 6px; font-size: 12px;">{s.comment}</span>
            {/if}
          </div>
          <button type="button" class="sm danger" aria-label={`${t('delete')} ${s.cidr}`} onclick={() => removeSubnet(i)}>
            <Icon name="x" size={14} />
          </button>
        </div>
      {/each}
    {/if}

    <div class="row" style="flex-wrap: wrap; gap: 8px;">
      <input class="mono" style="flex: 1; min-width: 150px;" bind:value={newCidr} placeholder={t('s2sCidrPh')} />
      <input
        class="mono"
        type="number"
        min="1"
        max="16"
        style="width: 82px;"
        aria-label={t('s2sRouteId')}
        bind:value={newRouteId}
      />
      <input style="flex: 1; min-width: 130px;" bind:value={newComment} placeholder={t('s2sCommentPh')} />
      <label class="row" style="gap: 6px; font-size: 12.5px; white-space: nowrap; cursor: pointer;">
        <input type="checkbox" bind:checked={newAllowInbound} />
        <span>{t('s2sAllowInbound')}</span>
      </label>
      <label class="row" style="gap: 6px; font-size: 12.5px; white-space: nowrap; cursor: pointer;">
        <input type="checkbox" bind:checked={newAllowRouterInput} />
        <span>{t('s2sAllowRouterInput')}</span>
      </label>
      <button type="button" class="sm" onclick={addSubnet}>
        <Icon name="plus" size={14} /> {t('s2sAdd')}
      </button>
    </div>

    <div>
      <button type="button" class="primary" onclick={save} disabled={busy}>
        <Icon name="check" size={15} /> {busy ? t('saving') : t('save')}
      </button>
    </div>
  {/if}
</section>

<!-- Copyright (c) 2026 Amnis Project | SPDX-License-Identifier: AGPL-3.0-only -->
<script lang="ts">
  import { onMount } from 'svelte';
  import { api, APIError } from '../lib/api';
  import { t } from '../lib/i18n.svelte';
  import { toast } from '../lib/ui.svelte';
  import Icon from './Icon.svelte';
  import type { SubnetRoute, SubnetsResponse } from '../lib/types';

  let subnets = $state<SubnetRoute[]>([]);
  let localLan = $state<string[]>([]);
  let newCidr = $state('');
  let newRouteId = $state(1);
  let newComment = $state('');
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
    subnets = [...subnets, { cidr, route_id: rid, comment: newComment.trim() || undefined }];
    newCidr = '';
    newComment = '';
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
    <h2 style="margin: 0;">{t('s2sTitle')}</h2>
    <p class="muted" style="margin: 2px 0 0; font-size: 12.5px;">{t('s2sSub')}</p>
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
        <div class="panel between">
          <div style="min-width: 0;">
            <span class="mono"><strong>{s.cidr}</strong></span>
            <span class="badge" style="margin-left: 6px;">R{s.route_id}</span>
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

<!-- Copyright (c) 2026 Amnis Project | SPDX-License-Identifier: AGPL-3.0-only -->
<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
  import { api, APIError } from '../lib/api';
  import { t } from '../lib/i18n.svelte';
  import { confirmAction, toast } from '../lib/ui.svelte';
  import HelpTip from '../components/HelpTip.svelte';
  import Icon from '../components/Icon.svelte';
  import ListEditorCard from '../components/ListEditorCard.svelte';
  import type { CatalogEntry, CatalogResponse, ProbeTraceResult, ProviderConfig } from '../lib/types';

  let catalog = $state<CatalogEntry[]>([]);
  let activeProviders = $state<ProviderConfig[]>([]);
  let userLists = $state<ProviderConfig[]>([]);
  let entryCounts = $state<Record<string, number>>({});
  let enabled = $state<Record<string, boolean>>({});
  let customUnlock = $state<string[]>([]);
  let customBypass = $state<string[]>([]);
  let search = $state('');
  let activeCat = $state('ALL');
  let customFilter = $state('');
  let unlockExpanded = $state(false);
  let bypassExpanded = $state(false);
  let newEntry = $state('');
  let newAction = $state<'unlock' | 'bypass'>('unlock');
  let probeDomain = $state('');
  let probeRes = $state<ProbeTraceResult | null>(null);
  let tracing = $state(false);
  let loading = $state(true);
  let busy = $state(false);
  let dirty = $state(false);
  let syncing = $state(false);
  let saveTimer: number | null = null;
  let saveSeq = 0;

  let showEditor = $state(false);
  let editingList = $state<{ provider: ProviderConfig; content: string } | null>(null);

  async function load() {
    try {
      const res = await api.get<CatalogResponse>('/api/v1/ulm/catalog');
      catalog = res.catalog ?? [];
      activeProviders = res.active ?? [];
      userLists = res.user_lists ?? [];
      entryCounts = res.provider_entries ?? {};
      const map: Record<string, boolean> = {};
      for (const p of activeProviders) map[p.id] = true;
      enabled = map;
      dirty = false;
      customUnlock = res.custom_unlock ?? [];
      customBypass = res.custom_bypass ?? [];
    } catch (err) {
      toast.err(err instanceof APIError ? err.message : 'Failed to load catalog');
    } finally {
      loading = false;
    }
  }

  function buildProvidersPayload(): ProviderConfig[] {
    const providers: ProviderConfig[] = catalog
      .filter((e) => enabled[e.id])
      .map((e) => ({ id: e.id, name: e.name, url: '', route_id: e.route_id }));
    for (const p of activeProviders) {
      if ((p.id === 'custom-local' || p.id === 'custom-bypass' || p.id.startsWith('user-') || p.id.startsWith('ext-')) && !providers.some((x) => x.id === p.id)) {
        providers.push(p);
      }
    }
    return providers;
  }

  async function saveCatalog(fromAuto = false) {
    if (saveTimer !== null) {
      window.clearTimeout(saveTimer);
      saveTimer = null;
    }
    const seq = ++saveSeq;
    const providers = buildProvidersPayload();
    busy = true;
    try {
      await api.put('/api/v1/ulm/providers', { providers });
      if (seq === saveSeq) {
        dirty = false;
        if (!fromAuto) {
          toast.ok(t('saved'));
          await load();
        } else {
          toast.ok(t('saved'));
          const res = await api.get<CatalogResponse>('/api/v1/ulm/catalog').catch(() => null);
          if (res && seq === saveSeq) {
            activeProviders = res.active ?? [];
            entryCounts = res.provider_entries ?? {};
          }
        }
      }
    } catch (err) {
      toast.err(err instanceof APIError ? err.message : 'Failed to save lists');
    } finally {
      if (seq === saveSeq) busy = false;
    }
  }

  function toggleCatalogItem(id: string, checked: boolean) {
    enabled[id] = checked;
    dirty = true;
    if (saveTimer !== null) window.clearTimeout(saveTimer);
    saveTimer = window.setTimeout(() => {
      saveTimer = null;
      void saveCatalog(true);
    }, 450);
  }

  onDestroy(() => {
    if (saveTimer !== null) {
      window.clearTimeout(saveTimer);
      saveTimer = null;
    }
    if (dirty && !busy && catalog.length > 0) {
      const providers = buildProvidersPayload();
      dirty = false;
      void api.put('/api/v1/ulm/providers', { providers }).catch(() => {});
    }
  });

  async function forceSync() {
    syncing = true;
    try {
      await api.post('/api/v1/ulm/update');
      toast.ok(t('saved'));
      await load();
    } catch (err) {
      toast.err(err instanceof APIError ? err.message : 'Refresh failed');
    } finally {
      syncing = false;
    }
  }

  async function openEditList(p: ProviderConfig) {
    try {
      const res = await api.get<{ provider: ProviderConfig; content: string }>(`/api/v1/ulm/lists/${encodeURIComponent(p.id)}`);
      editingList = res;
      showEditor = true;
    } catch (err) {
      toast.err(err instanceof APIError ? err.message : 'Failed to open list');
    }
  }

  async function deleteUserList(p: ProviderConfig) {
    const ok = await confirmAction({
      title: t('confirmDeleteListTitle'),
      message: p.name,
      confirmLabel: t('delete'),
      danger: true,
    });
    if (!ok) return;
    try {
      await api.del(`/api/v1/ulm/lists/${encodeURIComponent(p.id)}`);
      toast.ok(t('saved'));
      await load();
    } catch (err) {
      toast.err(err instanceof APIError ? err.message : 'Delete failed');
    }
  }

  async function addCustom(e: SubmitEvent) {
    e.preventDefault();
    const val = newEntry.trim();
    if (!val) return;
    try {
      await api.post('/api/v1/ulm/custom', {
        entry: val,
        action: newAction,
        route_id: newAction === 'unlock' ? 1 : 0,
      });
      newEntry = '';
      toast.ok(`${val} → ${newAction === 'unlock' ? t('statusHit') : t('statusBypass')}`);
      await load();
    } catch (err) {
      toast.err(err instanceof APIError ? err.message : 'Add failed');
    }
  }

  async function removeCustom(entry: string, action: 'unlock' | 'bypass') {
    const ok = await confirmAction({
      title: t('confirmRemoveCustomTitle'),
      message: entry,
      confirmLabel: t('delete'),
      danger: true,
    });
    if (!ok) return;
    try {
      await api.del('/api/v1/ulm/custom', { entry, action });
      toast.ok(t('saved'));
      await load();
    } catch (err) {
      toast.err(err instanceof APIError ? err.message : 'Remove failed');
    }
  }

  async function runProbe(e: SubmitEvent) {
    e.preventDefault();
    const d = probeDomain.trim();
    if (!d) return;
    tracing = true;
    probeRes = null;
    try {
      probeRes = await api.post<ProbeTraceResult>('/api/v1/diagnostics/probe', { domain: d });
    } catch (err) {
      toast.err(err instanceof APIError ? err.message : 'Probe failed');
    } finally {
      tracing = false;
    }
  }

  const categories = $derived(['ALL', ...Array.from(new Set(catalog.map((c) => c.category).filter(Boolean)))]);

  function formatCat(cat: string): string {
    if (cat === 'ALL') return t('allCategories');
    if (cat.toLowerCase() === 'ai') return 'AI';
    return cat.charAt(0).toUpperCase() + cat.slice(1);
  }

  const filteredCatalog = $derived.by(() => {
    const q = search.trim().toLowerCase();
    return catalog.filter((item) => {
      if (activeCat !== 'ALL' && item.category !== activeCat) return false;
      if (!q) return true;
      return (
        (item.name ?? '').toLowerCase().includes(q) ||
        (item.id ?? '').toLowerCase().includes(q) ||
        (item.description ?? '').toLowerCase().includes(q)
      );
    });
  });

  const filteredUnlock = $derived.by(() => {
    const q = customFilter.trim().toLowerCase();
    return q ? customUnlock.filter((x) => x.toLowerCase().includes(q)) : customUnlock;
  });

  const filteredBypass = $derived.by(() => {
    const q = customFilter.trim().toLowerCase();
    return q ? customBypass.filter((x) => x.toLowerCase().includes(q)) : customBypass;
  });

  onMount(() => {
    void load();
  });
</script>

<div class="stack">
  <div class="page-head">
    <div>
      <h1 class="field-label">
        <span>{t('listsTitle')}</span>
        <HelpTip text={t('listsSyncTip')} label={t('listsTitle')} />
      </h1>
      <p>{t('listsSub')}</p>
    </div>
    <div class="row">
      <button class="sm" onclick={forceSync} disabled={syncing}>
        <Icon name="refresh" size={14} /> {syncing ? t('syncing') : t('syncLists')}
      </button>
      <button class="primary sm" onclick={() => void saveCatalog(false)} disabled={busy || loading || !dirty}>
        <Icon name="check" size={14} /> {busy ? t('saving') : t('saveLists')}
      </button>
    </div>
  </div>

  <section class="card stack">
    <h2 style="margin: 0;">{t('probeTitle')}</h2>
    <form onsubmit={runProbe} class="row">
      <input
        aria-label={t('probePlaceholder')}
        class="mono"
        style="flex: 1; min-width: 200px;"
        bind:value={probeDomain}
        placeholder={t('probePlaceholder')}
      />
      <button type="submit" class="primary" disabled={tracing || !probeDomain.trim()}>
        <Icon name="search" size={15} /> {tracing ? t('tracing') : t('traceBtn')}
      </button>
    </form>
    {#if probeRes}
      {const act = $derived(probeRes.ulm_action.toLowerCase())}
      <div class="panel stack" style="gap: 6px; font-size: 13px;">
        <div class="between">
          <div class="row" style="gap: 8px;">
            <strong class="mono">{probeRes.domain}</strong>
            {#if probeRes.list_name}
              <span class="badge accent">{t('listSource')}: {probeRes.list_name}</span>
            {/if}
          </div>
          <span class="badge {act === 'tunnel' || act === 'unlock' ? 'stream' : act === 'bypass' ? 'warn' : ''}">
            {act === 'tunnel' || act === 'unlock' ? t('statusHit') : act === 'bypass' ? t('statusBypass') : t('statusPass')}
            {probeRes.route_id > 1 ? ` · #${probeRes.route_id}` : ''}
          </span>
        </div>
        <div class="mono muted">
          DNS ({probeRes.latency_ms} ms): A=[{(probeRes.resolved_ips ?? []).join(', ') || '—'}] · AAAA={probeRes.aaaa_count}
          {#if probeRes.ipset_name}
            · IPSet {probeRes.ipset_name}: {(probeRes.ipset_hits ?? []).length}/{(probeRes.resolved_ips ?? []).length}
          {/if}
        </div>
        {#if probeRes.dns_error}<div style="color: var(--err);">{probeRes.dns_error}</div>{/if}
      </div>
    {/if}
  </section>

  <section class="card stack">
    <div class="between">
      <h2 class="field-label" style="margin: 0;">
        <span>{t('userListsTitle')} ({userLists.length})</span>
        <HelpTip text={t('listsRouteTip')} label="Route ID" />
      </h2>
      <button class="primary sm" onclick={() => { editingList = null; showEditor = !showEditor; }}>
        <Icon name="plus" size={14} /> {t('createListBtn')}
      </button>
    </div>

    {#if showEditor}
      <ListEditorCard
        editing={editingList}
        categories={categories}
        onSaved={() => { showEditor = false; editingList = null; void load(); }}
        onCancel={() => { showEditor = false; editingList = null; }}
      />
    {/if}

    {#if userLists.length === 0 && !showEditor}
      <div class="muted" style="font-size: 12.5px;">{t('userListsEmpty')}</div>
    {:else if userLists.length > 0}
      <div class="grid grid-2">
        {#each userLists as p (p.id)}
          <div class="panel stack user-list-card" style="gap: 6px;">
            <div class="list-head">
              <strong class="list-title truncate">{p.name}</strong>
              <div class="list-badges">
                {#if p.tags?.length}
                  {#each p.tags as tag (tag)}
                    <span class="badge">{formatCat(tag)}</span>
                  {/each}
                {/if}
                <span class="badge {p.route_id === 0 ? 'warn' : 'stream'}">
                  {p.route_id === 0 ? t('statusBypass') : t('statusHit')}
                </span>
                {#if entryCounts[p.id]}
                  <span class="badge mono">{entryCounts[p.id]}</span>
                {/if}
              </div>
            </div>
            <div class="mono muted truncate" style="font-size: 11.5px;" title={p.url}>
              {p.id.startsWith('ext-') ? p.url : `${t('listKindLocal')} · ${p.id}`}
            </div>
            <div class="row" style="gap: 6px; margin-top: 2px;">
              <button class="sm" onclick={() => void openEditList(p)}>{t('editBtn')}</button>
              <button class="sm danger" onclick={() => void deleteUserList(p)}>
                <Icon name="trash" size={13} /> {t('delete')}
              </button>
            </div>
          </div>
        {/each}
      </div>
    {/if}
  </section>

  <section class="card stack">
    <div class="catalog-toolbar">
      <input
        aria-label={t('searchLists')}
        class="catalog-search"
        bind:value={search}
        placeholder={t('searchLists')}
      />
      <div class="cat-strip" role="group" aria-label="List categories">
        {#each categories as cat (cat)}
          <button class="sm cat-pill {activeCat === cat ? 'primary' : ''}" onclick={() => (activeCat = cat)}>
            {formatCat(cat)}
          </button>
        {/each}
      </div>
    </div>

    {#if loading}
      <div class="grid grid-2">
        <div class="skeleton" style="height: 68px;"></div>
        <div class="skeleton" style="height: 68px;"></div>
      </div>
    {:else}
      <div class="grid grid-2">
        {#each filteredCatalog as item (item.id)}
          <label class="panel list-item {enabled[item.id] ? 'checked' : ''}">
            <input
              type="checkbox"
              checked={!!enabled[item.id]}
              onchange={(e) => toggleCatalogItem(item.id, (e.currentTarget as HTMLInputElement).checked)}
            />
            <div class="list-body">
              <div class="list-head">
                <strong class="list-title truncate">{item.name}</strong>
                <div class="list-badges">
                  {#if entryCounts[item.id]}
                    <span class="badge mono">{entryCounts[item.id]}</span>
                  {/if}
                  <span class="badge {item.route_id === 0 ? 'warn' : ''}">{item.route_id === 0 ? 'bypass' : formatCat(item.category)}</span>
                </div>
              </div>
              <div class="muted list-desc">{item.description}</div>
            </div>
          </label>
        {/each}
      </div>
    {/if}
  </section>

  <section class="card stack">
    <div class="between">
      <h2 class="field-label" style="margin: 0;">
        <span>{t('customTitle')}</span>
        <HelpTip text={t('listsCustomTip')} label={t('customTitle')} />
      </h2>
      {#if customUnlock.length + customBypass.length > 6}
        <input
          aria-label={t('filterEntries')}
          style="flex: 0 1 240px; min-width: 160px;"
          bind:value={customFilter}
          placeholder={t('filterEntries')}
        />
      {/if}
    </div>
    <form onsubmit={addCustom} class="row">
      <input
        aria-label={t('customPlaceholder')}
        class="mono"
        style="flex: 1; min-width: 200px;"
        bind:value={newEntry}
        placeholder={t('customPlaceholder')}
      />
      <select aria-label="Action" style="width: auto; min-width: 150px;" bind:value={newAction}>
        <option value="unlock">{t('addUnlock')}</option>
        <option value="bypass">{t('addBypass')}</option>
      </select>
      <button type="submit" class="primary" disabled={!newEntry.trim()}>
        <Icon name="plus" size={15} /> {t('dnsAddUpstream')}
      </button>
    </form>

    <div class="grid grid-2">
      <div class="panel stack" style="gap: 8px;">
        <div class="between">
          <h3 style="margin: 0;">{t('customUnlockTitle')} ({filteredUnlock.length})</h3>
          {#if filteredUnlock.length > 10}
            <button type="button" class="ghost sm" onclick={() => (unlockExpanded = !unlockExpanded)}>
              {unlockExpanded ? t('collapseBtn') : t('expandBtn')}
            </button>
          {/if}
        </div>
        {#if filteredUnlock.length === 0}
          <div class="muted" style="font-size: 12.5px;">{t('noCustom')}</div>
        {:else}
          <div class="entries-box {unlockExpanded ? 'expanded' : ''}">
            {#each filteredUnlock as d (d)}
              <button class="sm mono" aria-label={`${t('delete')} ${d}`} onclick={() => removeCustom(d, 'unlock')}>
                {d} <Icon name="x" size={12} />
              </button>
            {/each}
          </div>
        {/if}
      </div>

      <div class="panel stack" style="gap: 8px;">
        <div class="between">
          <h3 style="margin: 0;">{t('customBypassTitle')} ({filteredBypass.length})</h3>
          {#if filteredBypass.length > 10}
            <button type="button" class="ghost sm" onclick={() => (bypassExpanded = !bypassExpanded)}>
              {bypassExpanded ? t('collapseBtn') : t('expandBtn')}
            </button>
          {/if}
        </div>
        {#if filteredBypass.length === 0}
          <div class="muted" style="font-size: 12.5px;">{t('noCustom')}</div>
        {:else}
          <div class="entries-box {bypassExpanded ? 'expanded' : ''}">
            {#each filteredBypass as d (d)}
              <button class="sm mono" aria-label={`${t('delete')} ${d}`} onclick={() => removeCustom(d, 'bypass')}>
                {d} <Icon name="x" size={12} />
              </button>
            {/each}
          </div>
        {/if}
      </div>
    </div>
  </section>
</div>

<style>
  .catalog-toolbar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    flex-wrap: wrap;
  }
  .catalog-search {
    flex: 0 0 260px;
    width: 260px;
    max-width: 100%;
  }
  .cat-strip {
    display: flex;
    align-items: center;
    gap: 5px;
    flex-wrap: wrap;
    min-width: 0;
  }
  .cat-pill { flex: 0 0 auto; white-space: nowrap; }
  .user-list-card { width: 100%; min-width: 0; }
  .list-item {
    display: flex;
    align-items: flex-start;
    gap: 10px;
    width: 100%;
    min-width: 0;
    cursor: pointer;
    transition: border-color 0.15s;
  }
  .list-item.checked { border-color: color-mix(in srgb, var(--accent) 55%, var(--border)); }
  .list-body { flex: 1 1 auto; min-width: 0; }
  .list-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    min-width: 0;
  }
  .list-title { flex: 1 1 auto; min-width: 0; }
  .list-badges { display: flex; align-items: center; gap: 4px; flex: 0 0 auto; }
  .list-desc { font-size: 12.5px; margin-top: 3px; overflow-wrap: anywhere; }
  .entries-box {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    max-height: 190px;
    overflow-y: auto;
    padding-right: 4px;
    align-content: flex-start;
  }
  .entries-box.expanded { max-height: 520px; }
  @media (max-width: 720px) {
    .catalog-search { flex: 1 1 100%; width: 100%; }
    .cat-strip {
      width: 100%;
      flex-wrap: nowrap;
      overflow-x: auto;
      scrollbar-width: none;
      -webkit-overflow-scrolling: touch;
      padding-bottom: 2px;
    }
    .cat-strip::-webkit-scrollbar { display: none; }
    .cat-pill { min-height: 32px; padding: 4px 10px; font-size: 12px; }
  }
</style>

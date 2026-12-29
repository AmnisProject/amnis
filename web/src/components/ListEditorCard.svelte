<!-- Copyright (c) 2026 Amnis Project | SPDX-License-Identifier: AGPL-3.0-only -->
<script lang="ts">
  import { api, APIError } from '../lib/api';
  import { t } from '../lib/i18n.svelte';
  import { toast } from '../lib/ui.svelte';
  import Icon from './Icon.svelte';
  import type { ListPreviewResponse, ProviderConfig } from '../lib/types';

  interface Props {
    editing?: { provider: ProviderConfig; content: string } | null;
    categories?: string[];
    onSaved: () => void;
    onCancel: () => void;
  }

  let { editing = null, categories = [], onSaved, onCancel }: Props = $props();

  let kind = $state<'local' | 'url'>('local');
  let name = $state('');
  let url = $state('');
  let content = $state('');
  let bypass = $state(false);
  let category = $state('');
  let preview = $state<ListPreviewResponse | null>(null);
  let previewing = $state(false);
  let saving = $state(false);
  let previewSeq = 0;

  const tagOptions = $derived.by(() => {
    const base = ['general', 'ai', 'social', 'media', 'gaming', 'dev', 'work'];
    const merged = new Set<string>(categories.filter((c) => c && c !== 'ALL'));
    for (const b of base) merged.add(b);
    if (category) merged.add(category);
    return Array.from(merged);
  });

  function formatTag(cat: string): string {
    if (cat.toLowerCase() === 'ai') return 'AI';
    return cat.charAt(0).toUpperCase() + cat.slice(1);
  }

  $effect(() => {
    if (editing) {
      kind = editing.provider.id.startsWith('ext-') ? 'url' : 'local';
      name = editing.provider.name;
      url = kind === 'url' ? editing.provider.url : '';
      content = editing.content ?? '';
      bypass = editing.provider.route_id === 0;
      category = editing.provider.tags?.[0] ?? '';
      preview = null;
    } else {
      kind = 'local';
      name = '';
      url = '';
      content = '';
      bypass = false;
      category = '';
      preview = null;
    }
  });

  async function runPreview() {
    const seq = ++previewSeq;
    const reqKind = kind;
    previewing = true;
    preview = null;
    try {
      const payload = reqKind === 'url' ? { url: url.trim() } : { content };
      const res = await api.post<ListPreviewResponse>('/api/v1/ulm/lists/preview', payload);
      if (seq !== previewSeq) return;
      preview = res;
      if (reqKind === 'url' && res.resolved_url) {
        url = res.resolved_url;
      }
    } catch (err) {
      if (seq === previewSeq) toast.err(err instanceof APIError ? err.message : 'Preview failed');
    } finally {
      if (seq === previewSeq) previewing = false;
    }
  }

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    if (!name.trim()) return;
    saving = true;
    try {
      const tags = category ? [category] : [];
      if (editing) {
        await api.put(`/api/v1/ulm/lists/${encodeURIComponent(editing.provider.id)}`, {
          name: name.trim(),
          url: kind === 'url' ? url.trim() : '',
          content: kind === 'local' ? content : '',
          bypass,
          category,
          tags,
        });
      } else {
        await api.post('/api/v1/ulm/lists', {
          name: name.trim(),
          kind,
          url: kind === 'url' ? url.trim() : '',
          content: kind === 'local' ? content : '',
          route_id: bypass ? 0 : 1,
          bypass,
          category,
          tags,
        });
      }
      toast.ok(t('saved'));
      onSaved();
    } catch (err) {
      toast.err(err instanceof APIError ? err.message : 'Save failed');
    } finally {
      saving = false;
    }
  }
</script>

<form onsubmit={submit} class="panel stack" style="gap: 12px;">
  <div class="between">
    <strong style="font-size: 14px;">{editing ? `${t('editBtn')}: ${editing.provider.name}` : t('createListBtn')}</strong>
    {#if !editing}
      <div class="segmented" role="tablist">
        <button type="button" class={kind === 'local' ? 'active' : ''} onclick={() => { kind = 'local'; preview = null; }}>
          {t('listKindLocal')}
        </button>
        <button type="button" class={kind === 'url' ? 'active' : ''} onclick={() => { kind = 'url'; preview = null; }}>
          {t('listKindUrl')}
        </button>
      </div>
    {/if}
  </div>

  <div class="grid grid-3">
    <label class="field">
      <span>{t('listNameLabel')}</span>
      <input bind:value={name} placeholder={t('listNamePlaceholder')} required />
    </label>
    <label class="field">
      <span>{t('listModeLabel')}</span>
      <select value={bypass ? 'bypass' : 'unlock'} onchange={(e) => { bypass = (e.currentTarget as HTMLSelectElement).value === 'bypass'; }}>
        <option value="unlock">{t('addUnlock')}</option>
        <option value="bypass">{t('addBypass')}</option>
      </select>
    </label>
    <label class="field">
      <span>{t('listTagLabel')}</span>
      <select bind:value={category}>
        <option value="">{t('listTagNone')}</option>
        {#each tagOptions as tag (tag)}
          <option value={tag}>{formatTag(tag)}</option>
        {/each}
      </select>
    </label>
  </div>

  {#if kind === 'url'}
    <label class="field">
      <span>{t('listUrlLabel')}</span>
      <input class="mono" bind:value={url} placeholder={t('listUrlPlaceholder')} required />
    </label>
  {:else}
    <label class="field">
      <span>{t('listContentLabel')}</span>
      <textarea rows="6" class="mono" bind:value={content} placeholder={t('listContentPlaceholder')}></textarea>
    </label>
  {/if}

  {#if preview}
    <div class="alert ok" role="status" style="flex-direction: column; align-items: flex-start; gap: 4px;">
      <div>
        <strong>{t('previewResult')}:</strong>
        <span class="mono">{preview.domains} domains · {preview.cidrs} CIDRs ({preview.total} total)</span>
      </div>
      {#if preview.sample?.length}
        <div class="mono muted" style="font-size: 11.5px; overflow-wrap: anywhere;">
          {preview.sample.slice(0, 8).join(', ')}{preview.total > 8 ? ' …' : ''}
        </div>
      {/if}
    </div>
  {/if}

  <div class="between">
    <button type="button" class="sm" onclick={runPreview} disabled={previewing || (kind === 'url' ? !url.trim() : !content.trim())}>
      <Icon name="search" size={14} /> {previewing ? t('previewing') : t('previewBtn')}
    </button>
    <div class="row" style="gap: 8px;">
      <button type="button" class="sm" onclick={onCancel}>{t('cancel')}</button>
      <button type="submit" class="primary sm" disabled={saving || !name.trim() || (kind === 'url' && !url.trim())}>
        <Icon name="check" size={14} /> {saving ? t('saving') : t('save')}
      </button>
    </div>
  </div>
</form>

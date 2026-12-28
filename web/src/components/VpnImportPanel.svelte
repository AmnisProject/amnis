<!-- Copyright (c) 2026 Amnis Project | SPDX-License-Identifier: AGPL-3.0-only -->
<script lang="ts">
  import { api, APIError } from '../lib/api';
  import { t } from '../lib/i18n.svelte';
  import { toast } from '../lib/ui.svelte';
  import Icon from './Icon.svelte';

  interface Props {
    onImported: (name: string) => void;
    onClose?: () => void;
    canClose?: boolean;
  }
  let { onImported, onClose, canClose = true }: Props = $props();

  let importName = $state('edge-awg.conf');
  let importRaw = $state('');
  let importing = $state(false);
  let fileInput: HTMLInputElement | undefined = $state();

  async function importProfile(e: SubmitEvent) {
    e.preventDefault();
    if (!importRaw.trim()) return;
    importing = true;
    try {
      const res = await api.post<{ name: string; endpoint: string }>('/api/v1/vpn/profiles', {
        name: importName.trim() || 'imported.conf',
        raw: importRaw.trim(),
      });
      importRaw = '';
      toast.ok(`${res.name} (${res.endpoint})`);
      onImported(res.name);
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
</script>

<div class="panel stack" style="gap: 10px;">
  <div class="between">
    <div>
      <h3 style="margin: 0;">{t('importTitle')}</h3>
      <p class="hint-block">{t('importSub')}</p>
    </div>
    <div class="row" style="gap: 6px;">
      <input bind:this={fileInput} type="file" accept=".conf,.txt" hidden onchange={onFilePicked} />
      <button type="button" class="sm" onclick={() => fileInput?.click()}>
        <Icon name="upload" size={14} /> {t('uploadFile')}
      </button>
      {#if canClose && onClose}
        <button type="button" class="ghost sm" onclick={onClose} aria-label={t('vpnCloseBtn')}>
          <Icon name="x" size={14} />
        </button>
      {/if}
    </div>
  </div>

  <form onsubmit={importProfile} class="stack" style="gap: 10px;">
    <label class="field">
      <span>{t('profileName')}</span>
      <input class="mono" bind:value={importName} placeholder="edge-awg.conf" required />
    </label>
    <label class="field">
      <span>{t('configContent')}</span>
      <textarea rows="4" class="mono" bind:value={importRaw} placeholder="[Interface] ... or vpn://..." required></textarea>
    </label>
    <div>
      <button type="submit" class="primary sm" disabled={importing || !importRaw.trim()}>
        <Icon name="shield" size={14} /> {importing ? t('importing') : t('importBtn')}
      </button>
    </div>
  </form>
</div>

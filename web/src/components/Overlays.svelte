<!-- Copyright (c) 2026 Amnis Project | SPDX-License-Identifier: AGPL-3.0-only -->
<script lang="ts">
  import { getToasts, dismissToast, getConfirm, resolveConfirm } from '../lib/ui.svelte';
  import { t } from '../lib/i18n.svelte';
  import Icon from './Icon.svelte';

  function onKeydown(e: KeyboardEvent) {
    if (e.key === 'Escape' && getConfirm()) {
      resolveConfirm(false);
    }
  }
</script>

<svelte:window onkeydown={onKeydown} />

{#if getToasts().length > 0}
  <div class="toast-stack" aria-live="polite" role="status">
    {#each getToasts() as item (item.id)}
      <div class="toast {item.kind}">
        <span>{item.text}</span>
        <button class="ghost sm" onclick={() => dismissToast(item.id)} aria-label="Dismiss">
          <Icon name="x" size={14} />
        </button>
      </div>
    {/each}
  </div>
{/if}

{#if getConfirm()}
  {@const modal = getConfirm()!}
  <!-- svelte-ignore a11y_click_events_have_key_events a11y_no_static_element_interactions -->
  <div class="backdrop" onclick={() => resolveConfirm(false)}>
    <div class="modal card" role="dialog" aria-modal="true" aria-labelledby="amnis-modal-title" tabindex="-1" onclick={(e) => e.stopPropagation()}>
      <h2 id="amnis-modal-title">{modal.title}</h2>
      <p class="muted" style="margin: 0 0 16px;">{modal.message}</p>
      <div class="row modal-actions" style="justify-content: flex-end;">
        <button type="button" onclick={() => resolveConfirm(false)}>{t('cancel')}</button>
        <button
          type="button"
          class={modal.danger ? 'danger' : 'primary'}
          onclick={() => resolveConfirm(true)}
        >
          {modal.confirmLabel ?? t('confirm')}
        </button>
      </div>
    </div>
  </div>
{/if}

<style>
  .toast-stack {
    position: fixed;
    right: 16px;
    bottom: 16px;
    z-index: 90;
    display: flex;
    flex-direction: column;
    gap: 8px;
    max-width: min(380px, calc(100vw - 32px));
  }
  .toast {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 10px 12px 10px 14px;
    border-radius: var(--radius-sm);
    background: var(--bg-card);
    border: 1px solid var(--border);
    box-shadow: var(--shadow);
    font-size: 13px;
  }
  .toast.ok { border-color: var(--ok); }
  .toast.err { border-color: var(--err-border); color: var(--err); }
  .toast.warn { border-color: var(--warn); color: var(--warn); }
  .backdrop {
    position: fixed;
    inset: 0;
    z-index: 100;
    background: rgba(8, 9, 12, 0.65);
    backdrop-filter: blur(4px);
    display: grid;
    place-items: center;
    padding: 16px;
  }
  .modal { width: 100%; max-width: 420px; box-shadow: var(--shadow); }

  @media (max-width: 860px) {
    .toast-stack {
      left: max(12px, env(safe-area-inset-left, 0px));
      right: max(12px, env(safe-area-inset-right, 0px));
      bottom: calc(64px + max(6px, env(safe-area-inset-bottom, 0px)));
      max-width: none;
    }
  }
  @media (max-width: 720px) {
    .backdrop {
      align-items: end;
      padding: 0;
    }
    .modal {
      position: relative;
      max-width: none;
      border-radius: 18px 18px 0 0;
      border-bottom: 0;
      padding: 18px max(16px, env(safe-area-inset-right, 0px)) max(20px, env(safe-area-inset-bottom, 0px)) max(16px, env(safe-area-inset-left, 0px));
      animation: amnis-sheet-up 0.18s ease-out;
    }
    .modal::after {
      content: '';
      position: absolute;
      left: 0;
      right: 0;
      top: 100%;
      height: 120px;
      background: var(--bg-card);
      pointer-events: none;
    }
    .modal-actions {
      display: grid;
      grid-template-columns: 1fr 1fr;
      gap: 10px;
    }
  }
  @keyframes amnis-sheet-up {
    from { transform: translateY(24px); opacity: 0.7; }
    to { transform: translateY(0); opacity: 1; }
  }
</style>

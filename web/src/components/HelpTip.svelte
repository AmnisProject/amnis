<!-- Copyright (c) 2026 Amnis Project | SPDX-License-Identifier: AGPL-3.0-only -->
<script lang="ts">
  interface Props {
    text: string;
    label?: string;
  }
  let { text, label = 'Help' }: Props = $props();
  let open = $state(false);
  let root: HTMLSpanElement | undefined = $state();

  function toggle(e: MouseEvent) {
    e.preventDefault();
    e.stopPropagation();
    open = !open;
  }

  function onWindowClick(e: MouseEvent) {
    if (open && root && !root.contains(e.target as Node)) {
      open = false;
    }
  }

  function onKeydown(e: KeyboardEvent) {
    if (e.key === 'Escape' && open) open = false;
  }
</script>

<svelte:window onclick={onWindowClick} onkeydown={onKeydown} />

<span class="helptip" bind:this={root}>
  <button
    type="button"
    class="helptip-btn"
    aria-label={label}
    aria-expanded={open}
    title={text}
    onclick={toggle}
  >?</button>
  {#if open}
    <span class="helptip-pop" role="tooltip">{text}</span>
  {/if}
</span>

<style>
  .helptip {
    position: relative;
    display: inline-flex;
    align-items: center;
    vertical-align: middle;
  }
  .helptip-btn {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 17px;
    height: 17px;
    min-height: 17px;
    padding: 0;
    border-radius: 50%;
    font-size: 11px;
    font-weight: 700;
    line-height: 1;
    color: var(--muted);
    background: var(--bg-elev);
    border: 1px solid var(--border);
  }
  .helptip-btn:hover,
  .helptip-btn[aria-expanded='true'] {
    color: var(--text);
    border-color: var(--accent);
  }
  .helptip-pop {
    position: absolute;
    z-index: 40;
    left: 50%;
    bottom: calc(100% + 7px);
    transform: translateX(-50%);
    width: max-content;
    max-width: min(280px, 78vw);
    padding: 8px 10px;
    border-radius: var(--radius-sm);
    background: var(--bg-card);
    border: 1px solid var(--border);
    box-shadow: var(--shadow);
    color: var(--text);
    font-size: 12px;
    font-weight: 400;
    line-height: 1.42;
    text-transform: none;
    letter-spacing: normal;
    white-space: normal;
  }
</style>

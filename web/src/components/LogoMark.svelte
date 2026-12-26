<!-- Copyright (c) 2026 Amnis Project | SPDX-License-Identifier: AGPL-3.0-only -->
<script lang="ts">
  interface Props {
    size?: number;
  }
  let { size = 30 }: Props = $props();
</script>

{#if size < 48}
  <svg
    width={size}
    height={size}
    viewBox="0 0 32 32"
    fill="none"
    role="img"
    aria-label="Amnis"
    class="amnis-logo-mark"
  >
    <rect width="32" height="32" rx="8" fill="#090a0e" />
    <rect x="0.75" y="0.75" width="30.5" height="30.5" rx="7.25" stroke="#2c3340" stroke-width="1.4" />
    <path d="M5.5 23.5 L12.5 18" stroke="#cbd5e1" stroke-width="3.2" stroke-linecap="round" />
    <path d="M17.5 14 L25.5 8.5" stroke="#2dd4bf" stroke-width="3.6" stroke-linecap="round" />
    <path d="M17.5 18.5 L25.5 23.5" stroke="#f59e0b" stroke-width="3.2" stroke-linecap="round" />
    <polygon
      points="15,10 20.5,13.1 20.5,19.3 15,22.4 9.5,19.3 9.5,13.1"
      fill="#131820"
      stroke="#e2e8f0"
      stroke-width="2.1"
      stroke-linejoin="round"
    />
    <circle cx="15" cy="16.2" r="2.2" fill="#2dd4bf" />
  </svg>
{:else}
  <img
    src="/icon-192.png"
    alt="Amnis"
    width={size}
    height={size}
    decoding="async"
    class={size >= 88 ? 'amnis-logo-mark hero' : 'amnis-logo-mark'}
  />
{/if}

<style>
  .amnis-logo-mark {
    display: block;
    flex: 0 0 auto;
    border-radius: 22%;
    object-fit: cover;
    box-shadow: 0 0 0 1px var(--border);
  }
  .amnis-logo-mark.hero {
    box-shadow: 0 12px 32px rgba(0, 0, 0, 0.35), 0 0 0 1px var(--border);
  }
</style>

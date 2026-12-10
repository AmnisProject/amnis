<!-- Copyright (c) 2026 Amnis Project | SPDX-License-Identifier: AGPL-3.0-only -->
<script lang="ts">
  interface Props {
    size?: number;
  }
  let { size = 28 }: Props = $props();
</script>

<svg
  width={size}
  height={size}
  viewBox="0 0 64 64"
  fill="none"
  role="img"
  aria-label="Amnis"
  style="flex: 0 0 auto;"
>
  <defs>
    <linearGradient id="amnis-flow" x1="12" y1="44" x2="54" y2="20" gradientUnits="userSpaceOnUse">
      <stop offset="0%" stop-color="#f59e0b" />
      <stop offset="52%" stop-color="#fbb26a" />
      <stop offset="100%" stop-color="#2dd4bf" />
    </linearGradient>
  </defs>
  <rect x="2" y="2" width="60" height="60" rx="16" fill="var(--bg-inset)" stroke="var(--border)" stroke-width="2" />
  <path d="M 14 42 H 26 C 32 42 36 45 43 45 H 50" stroke="var(--muted)" stroke-opacity="0.55" stroke-width="3.8" stroke-linecap="round" />
  <path d="M 14 42 H 22 C 31 42 33 20 43 20 H 50" stroke="url(#amnis-flow)" stroke-width="5" stroke-linecap="round" />
  <circle cx="14" cy="42" r="3.6" fill="var(--text)" />
  <circle cx="50" cy="45" r="2.8" fill="var(--muted)" fill-opacity="0.7" />
  <circle cx="50" cy="20" r="8" fill="#2dd4bf" fill-opacity="0.2" />
  <circle cx="50" cy="20" r="4.2" fill="#2dd4bf" />
</svg>

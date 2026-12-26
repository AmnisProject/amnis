<!-- Copyright (c) 2026 Amnis Project | SPDX-License-Identifier: AGPL-3.0-only -->
<script lang="ts">
  interface Props {
    size?: number;
  }
  let { size = 30 }: Props = $props();
</script>

<img
  src="/icon-192.png"
  alt="Amnis"
  width={size}
  height={size}
  decoding="async"
  class="amnis-logo-mark"
/>

<style>
  .amnis-logo-mark {
    display: block;
    flex: 0 0 auto;
    border-radius: 22%;
    object-fit: cover;
    box-shadow: 0 0 0 1px var(--border);
  }
</style>

<!-- Copyright (c) 2026 Amnis Project | SPDX-License-Identifier: AGPL-3.0-only -->
<script lang="ts">
  interface Props {
    values: number[];
    color?: string;
    height?: number;
    zeroFloor?: boolean;
    formatValue?: (v: number) => string;
  }

  let {
    values,
    color = 'var(--stream)',
    height = 56,
    zeroFloor = false,
    formatValue = (v: number) => `${Math.round(v)}`,
  }: Props = $props();

  const width = 260;
  const padY = 5;
  let hoverIdx = $state<number | null>(null);
  const gradId = `sp-${Math.random().toString(36).slice(2, 8)}`;

  const stats = $derived.by(() => {
    if (!values.length) return { min: 0, max: 1, coords: [] as { x: number; y: number; v: number }[] };
    const rawMin = Math.min(...values);
    const rawMax = Math.max(...values);
    const min = zeroFloor ? Math.min(rawMin, 0) : rawMin;
    const span = rawMax - min || (rawMax === 0 ? 1 : rawMax * 0.1);
    const step = values.length > 1 ? width / (values.length - 1) : width;
    const coords = values.map((v, i) => ({
      x: values.length === 1 ? width : i * step,
      y: padY + (height - padY * 2) - ((v - min) / span) * (height - padY * 2),
      v,
    }));
    return { min: rawMin, max: rawMax, coords };
  });

  const linePath = $derived(
    stats.coords.map((p, i) => `${i === 0 ? 'M' : 'L'} ${p.x.toFixed(1)} ${p.y.toFixed(1)}`).join(' ')
  );

  const areaPath = $derived.by(() => {
    if (stats.coords.length < 2) return '';
    const last = stats.coords[stats.coords.length - 1];
    const first = stats.coords[0];
    return `${linePath} L ${last.x.toFixed(1)} ${height} L ${first.x.toFixed(1)} ${height} Z`;
  });

  const activePoint = $derived(
    hoverIdx !== null && stats.coords[hoverIdx] ? stats.coords[hoverIdx] : stats.coords[stats.coords.length - 1]
  );

  function onMove(e: MouseEvent) {
    if (!stats.coords.length) return;
    const svg = e.currentTarget as SVGSVGElement;
    const rect = svg.getBoundingClientRect();
    const rel = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width));
    hoverIdx = Math.round(rel * (stats.coords.length - 1));
  }
</script>

<div class="spark-wrap">
  {#if stats.coords.length > 1}
    <!-- svelte-ignore a11y_no_static_element_interactions -->
    <svg
      viewBox="0 0 {width} {height}"
      preserveAspectRatio="none"
      style="height: {height}px;"
      onmousemove={onMove}
      onmouseleave={() => (hoverIdx = null)}
      aria-hidden="true"
    >
      <defs>
        <linearGradient id={gradId} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stop-color={color} stop-opacity="0.28" />
          <stop offset="100%" stop-color={color} stop-opacity="0" />
        </linearGradient>
      </defs>
      <path d={areaPath} fill="url(#{gradId})" />
      <path d={linePath} fill="none" stroke={color} stroke-width="2" vector-effect="non-scaling-stroke" />
      {#if activePoint}
        <circle cx={activePoint.x} cy={activePoint.y} r="3.5" fill={color} />
      {/if}
    </svg>
    <div class="spark-meta mono muted">
      <span>{hoverIdx !== null && activePoint ? formatValue(activePoint.v) : `min ${formatValue(stats.min)}`}</span>
      <span>max {formatValue(stats.max)}</span>
    </div>
  {:else}
    <div class="spark-empty muted">…</div>
  {/if}
</div>

<style>
  .spark-wrap { width: 100%; margin-top: 8px; }
  svg { width: 100%; display: block; overflow: visible; }
  .spark-meta { display: flex; justify-content: space-between; font-size: 11px; margin-top: 4px; }
  .spark-empty { height: 56px; display: grid; place-items: center; font-size: 12px; }
</style>

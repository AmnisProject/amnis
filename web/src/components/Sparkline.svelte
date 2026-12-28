<!-- Copyright (c) 2026 Amnis Project | SPDX-License-Identifier: AGPL-3.0-only -->
<script lang="ts">
  interface Props {
    values: (number | null)[];
    color?: string;
    height?: number;
    zeroFloor?: boolean;
    windowLabel?: string;
    emptyText?: string;
    formatValue?: (v: number) => string;
  }

  let {
    values,
    color = 'var(--stream)',
    height = 56,
    zeroFloor = false,
    windowLabel = '',
    emptyText = '…',
    formatValue = (v: number) => `${Math.round(v)}`,
  }: Props = $props();

  const width = 260;
  const padY = 6;
  let hoverIdx = $state<number | null>(null);
  const gradId = `sp-${Math.random().toString(36).slice(2, 8)}`;

  interface Point {
    x: number;
    y: number;
    v: number;
    slot: number;
  }

  const stats = $derived.by(() => {
    const activeVals: number[] = [];
    for (const v of values) {
      if (typeof v === 'number' && Number.isFinite(v)) activeVals.push(v);
    }
    if (activeVals.length === 0) {
      return {
        min: 0,
        max: 1,
        points: [] as Point[],
        segments: [] as Point[][],
        bridges: [] as [Point, Point][],
      };
    }

    const rawMin = Math.min(...activeVals);
    const rawMax = Math.max(...activeVals);
    const minVal = zeroFloor ? Math.min(rawMin, 0) : rawMin;
    const span = rawMax - minVal || (rawMax === 0 ? 1 : rawMax * 0.15);
    const step = values.length > 1 ? width / (values.length - 1) : width;

    const points: Point[] = [];
    const segments: Point[][] = [];
    const bridges: [Point, Point][] = [];
    let cur: Point[] = [];
    let lastBeforeGap: Point | null = null;

    for (let i = 0; i < values.length; i++) {
      const v = values[i];
      if (typeof v !== 'number' || !Number.isFinite(v)) {
        if (cur.length > 0) {
          lastBeforeGap = cur[cur.length - 1];
          segments.push(cur);
          cur = [];
        }
        continue;
      }
      const pt: Point = {
        x: values.length === 1 ? width / 2 : i * step,
        y: padY + (height - padY * 2) - ((v - minVal) / span) * (height - padY * 2),
        v,
        slot: i,
      };
      if (cur.length === 0 && lastBeforeGap !== null) {
        bridges.push([lastBeforeGap, pt]);
        lastBeforeGap = null;
      }
      points.push(pt);
      cur.push(pt);
    }
    if (cur.length > 0) segments.push(cur);

    return { min: rawMin, max: rawMax, points, segments, bridges };
  });

  const segmentPaths = $derived(
    stats.segments.map((seg) => {
      const line = seg.map((p, i) => `${i === 0 ? 'M' : 'L'} ${p.x.toFixed(1)} ${p.y.toFixed(1)}`).join(' ');
      const area =
        seg.length > 1
          ? `${line} L ${seg[seg.length - 1].x.toFixed(1)} ${height} L ${seg[0].x.toFixed(1)} ${height} Z`
          : '';
      return { line, area, single: seg.length === 1 ? seg[0] : null };
    }),
  );

  const activePoint = $derived(
    hoverIdx !== null && stats.points[hoverIdx] ? stats.points[hoverIdx] : stats.points[stats.points.length - 1],
  );

  function scrubAtClientX(svg: SVGSVGElement, clientX: number) {
    if (!stats.points.length) return;
    const rect = svg.getBoundingClientRect();
    if (rect.width <= 0) return;
    const targetX = Math.max(0, Math.min(width, ((clientX - rect.left) / rect.width) * width));
    let bestIdx = 0;
    let bestDist = Infinity;
    for (let i = 0; i < stats.points.length; i++) {
      const d = Math.abs(stats.points[i].x - targetX);
      if (d < bestDist) {
        bestDist = d;
        bestIdx = i;
      }
    }
    hoverIdx = bestIdx;
  }

  function onPointer(e: PointerEvent) {
    scrubAtClientX(e.currentTarget as SVGSVGElement, e.clientX);
  }
</script>

<div class="spark-wrap">
  {#if stats.points.length > 0}
    <!-- svelte-ignore a11y_no_static_element_interactions -->
    <svg
      viewBox="0 0 {width} {height}"
      preserveAspectRatio="none"
      style="height: {height}px;"
      onpointerdown={onPointer}
      onpointermove={onPointer}
      onpointerleave={() => (hoverIdx = null)}
      onpointercancel={() => (hoverIdx = null)}
      aria-hidden="true"
    >
      <defs>
        <linearGradient id={gradId} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stop-color={color} stop-opacity="0.28" />
          <stop offset="100%" stop-color={color} stop-opacity="0" />
        </linearGradient>
      </defs>
      <line
        x1="0"
        y1={(height / 2).toFixed(1)}
        x2={width}
        y2={(height / 2).toFixed(1)}
        stroke="var(--border-subtle)"
        stroke-width="1"
        stroke-dasharray="2 3"
        vector-effect="non-scaling-stroke"
      />
      <line
        x1="0"
        y1={(height - 0.5).toFixed(1)}
        x2={width}
        y2={(height - 0.5).toFixed(1)}
        stroke="var(--border-subtle)"
        stroke-width="1"
        vector-effect="non-scaling-stroke"
      />
      {#each stats.bridges as [a, b], bi (bi)}
        <line
          x1={a.x.toFixed(1)}
          y1={a.y.toFixed(1)}
          x2={b.x.toFixed(1)}
          y2={b.y.toFixed(1)}
          stroke={color}
          stroke-width="1.4"
          stroke-dasharray="3 3"
          stroke-opacity="0.45"
          vector-effect="non-scaling-stroke"
        />
      {/each}
      {#each segmentPaths as seg, si (si)}
        {#if seg.area}
          <path d={seg.area} fill="url(#{gradId})" />
        {/if}
        {#if seg.single}
          <circle cx={seg.single.x} cy={seg.single.y} r="3" fill={color} opacity="0.85" />
        {:else}
          <path d={seg.line} fill="none" stroke={color} stroke-width="2" vector-effect="non-scaling-stroke" />
        {/if}
      {/each}
      {#if activePoint}
        {#if hoverIdx !== null}
          <line
            x1={activePoint.x.toFixed(1)}
            y1="0"
            x2={activePoint.x.toFixed(1)}
            y2={height}
            stroke={color}
            stroke-width="1"
            stroke-opacity="0.4"
            vector-effect="non-scaling-stroke"
          />
        {/if}
        <circle cx={activePoint.x} cy={activePoint.y} r="3.5" fill={color} />
      {/if}
    </svg>
    <div class="spark-meta mono muted">
      <span>{hoverIdx !== null && activePoint ? formatValue(activePoint.v) : `min ${formatValue(stats.min)}`}</span>
      {#if windowLabel}
        <span class="spark-win">{windowLabel}</span>
      {/if}
      <span>max {formatValue(stats.max)}</span>
    </div>
  {:else}
    <div class="spark-empty muted" style="height: {height}px;">{emptyText}</div>
  {/if}
</div>

<style>
  .spark-wrap { width: 100%; margin-top: 8px; }
  svg { width: 100%; display: block; overflow: visible; touch-action: pan-y; cursor: crosshair; }
  .spark-meta { display: flex; justify-content: space-between; align-items: center; gap: 6px; font-size: 11px; margin-top: 4px; }
  .spark-win { opacity: 0.78; }
  .spark-empty { display: grid; place-items: center; font-size: 12px; border: 1px dashed var(--border-subtle); border-radius: var(--radius-sm); }
</style>

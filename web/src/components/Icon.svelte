<!-- Copyright (c) 2026 Amnis Project | SPDX-License-Identifier: AGPL-3.0-only -->
<script lang="ts">
  export type IconName =
    | 'dashboard' | 'dns' | 'devices' | 'lists' | 'vpn' | 'diag'
    | 'sun' | 'moon' | 'auto' | 'logout' | 'refresh' | 'play' | 'pause'
    | 'restart' | 'upload' | 'shield' | 'search' | 'check' | 'x'
    | 'copy' | 'lock' | 'eye' | 'eyeOff' | 'globe' | 'trash' | 'plus';

  interface Props {
    name: IconName;
    size?: number;
  }

  let { name, size = 16 }: Props = $props();

  const paths: Record<IconName, string> = {
    dashboard: 'M3 13h8V3H3v10zm10 8h8V11h-8v10zM3 21h8v-6H3v6zm10-18v6h8V3h-8z',
    dns: 'M4 6h16M4 12h16M4 18h10M18 16l2 2 4-4',
    devices: 'M4 6h16a1 1 0 0 1 1 1v9a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1zm4 14h8m-4-3v3',
    lists: 'M8 6h13M8 12h13M8 18h13M3 6h.01M3 12h.01M3 18h.01',
    vpn: 'M12 3l7 4v5c0 4.5-3 8.2-7 9-4-.8-7-4.5-7-9V7l7-4zm-2 9l1.5 1.5L15 10',
    diag: 'M3 12h4l3-7 4 14 3-7h4',
    sun: 'M12 4V2m0 20v-2m8-8h2M2 12h2m13.66-5.66 1.41-1.41M4.93 19.07l1.41-1.41m0-11.32L4.93 4.93m14.14 14.14-1.41-1.41M16 12a4 4 0 1 1-8 0 4 4 0 0 1 8 0z',
    moon: 'M21 12.8A9 9 0 1 1 11.2 3a7 7 0 0 0 9.8 9.8z',
    auto: 'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zm0 2v14a7 7 0 0 1 0-14z',
    logout: 'M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4m7 14 5-5-5-5m5 5H9',
    refresh: 'M21 12a9 9 0 1 1-2.64-6.36L21 8m0-5v5h-5',
    play: 'M6 4l14 8-14 8V4z',
    pause: 'M7 4h3v16H7V4zm7 0h3v16h-3V4z',
    restart: 'M3 12a9 9 0 1 0 3-6.7L3 8m0-5v5h5',
    upload: 'M12 16V4m0 0-4 4m4-4 4 4M4 17v2a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1v-2',
    shield: 'M12 3l8 3v6c0 5-3.4 8.7-8 9.8-4.6-1.1-8-4.8-8-9.8V6l8-3z',
    search: 'M21 21l-4.35-4.35M17 10a7 7 0 1 1-14 0 7 7 0 0 1 14 0z',
    check: 'M5 13l4 4L19 7',
    x: 'M6 6l12 12M18 6 6 18',
    copy: 'M8 8h11a1 1 0 0 1 1 1v11a1 1 0 0 1-1 1H8a1 1 0 0 1-1-1V9a1 1 0 0 1 1-1zm-4 8V5a1 1 0 0 1 1-1h11',
    lock: 'M7 11V7a5 5 0 0 1 10 0v4m-11 0h12a1 1 0 0 1 1 1v8a1 1 0 0 1-1 1H6a1 1 0 0 1-1-1v-8a1 1 0 0 1 1-1z',
    eye: 'M2 12s3.5-6 10-6 10 6 10 6-3.5 6-10 6-10-6-10-6zm10 3a3 3 0 1 0 0-6 3 3 0 0 0 0 6z',
    eyeOff: 'M3 3l18 18M10.6 10.6a2 2 0 0 0 2.8 2.8M6.5 6.5C4 8.2 2 12 2 12s3.5 6 10 6c1.9 0 3.6-.5 5-1.3M9.9 4.2A10.7 10.7 0 0 1 12 4c6.5 0 10 8 10 8a17 17 0 0 1-2.6 3.5',
    globe: 'M12 2a10 10 0 1 0 0 20 10 10 0 0 0 0-20zm0 0c2.7 2.8 4 6.2 4 10s-1.3 7.2-4 10m0-20c-2.7 2.8-4 6.2-4 10s1.3 7.2 4 10M2.5 9h19M2.5 15h19',
    trash: 'M4 7h16m-10 4v6m4-6v6M6 7l1 13a1 1 0 0 0 1 1h8a1 1 0 0 0 1-1l1-13M9 7V4a1 1 0 0 1 1-1h4a1 1 0 0 1 1 1v3',
    plus: 'M12 5v14M5 12h14',
  };
</script>

<svg
  width={size}
  height={size}
  viewBox="0 0 24 24"
  fill="none"
  stroke="currentColor"
  stroke-width="1.85"
  stroke-linecap="round"
  stroke-linejoin="round"
  aria-hidden="true"
  style="flex: 0 0 auto;"
>
  <path d={paths[name]} />
</svg>

<!-- Copyright (c) 2026 Amnis Project | SPDX-License-Identifier: AGPL-3.0-only -->
<script lang="ts">
  import { onMount } from 'svelte';
  import { api, APIError, setUnauthorizedHandler } from './lib/api';
  import { getLang, setLang, t } from './lib/i18n.svelte';
  import {
    applyUpdate,
    checkForUpdates,
    cycleTheme,
    getTheme,
    globalState,
    isDarkEffective,
    toast,
    updateState,
  } from './lib/ui.svelte';
  import type { AuthMeResponse, StatusResponse } from './lib/types';
  import Icon, { type IconName } from './components/Icon.svelte';
  import LogoMark from './components/LogoMark.svelte';
  import Overlays from './components/Overlays.svelte';
  import Login from './pages/Login.svelte';
  import SetupWizard from './pages/SetupWizard.svelte';
  import Dashboard from './pages/Dashboard.svelte';
  import DnsInspector from './pages/DnsInspector.svelte';
  import Devices from './pages/Devices.svelte';
  import Lists from './pages/Lists.svelte';
  import Vpn from './pages/Vpn.svelte';
  import Diagnostics from './pages/Diagnostics.svelte';

  type Tab = 'dashboard' | 'dns' | 'devices' | 'lists' | 'vpn' | 'diag';
  const validTabs: Tab[] = ['dashboard', 'dns', 'devices', 'lists', 'vpn', 'diag'];

  let auth = $state<AuthMeResponse | null>(null);
  let activeTab = $state<Tab>('dashboard');
  let setupToken = $state('');
  let dnsDeviceFilter = $state('');
  let dnsSubTab = $state<'live' | 'settings'>('live');
  let restarting = $state(false);

  function parseHash(): void {
    const raw = window.location.hash.replace(/^#\/?/, '');
    const [pathPart, queryPart] = raw.split('?');
    const [seg, sub] = (pathPart || 'dashboard').split('/');
    if (validTabs.includes(seg as Tab)) {
      activeTab = seg as Tab;
    } else {
      activeTab = 'dashboard';
    }
    dnsSubTab = seg === 'dns' && sub === 'settings' ? 'settings' : 'live';
    if (queryPart) {
      const p = new URLSearchParams(queryPart);
      dnsDeviceFilter = p.get('device') ?? '';
    } else if (seg !== 'dns') {
      dnsDeviceFilter = '';
    }
  }

  function navigate(tab: Tab, opts?: { sub?: 'live' | 'settings'; device?: string }): void {
    let hash = `#${tab}`;
    if (tab === 'dns' && opts?.sub === 'settings') hash += '/settings';
    if (tab === 'dns' && opts?.device) hash += `?device=${encodeURIComponent(opts.device)}`;
    if (window.location.hash !== hash) {
      window.location.hash = hash;
    } else {
      parseHash();
    }
  }

  async function refreshGlobalStatus(): Promise<void> {
    try {
      const st = await api.get<StatusResponse>('/api/v1/status');
      globalState.paused = st.paused;
      if (st.snapshot) {
        globalState.vpnActive = st.snapshot.network.vpn_active;
        globalState.vpnIface = st.snapshot.network.vpn_iface ?? '';
        globalState.vpnLoaded = true;
      }
    } catch {
      // handled silently in header
    }
  }

  async function checkAuth(): Promise<void> {
    try {
      auth = await api.get<AuthMeResponse>('/api/v1/auth/me');
      if (auth.mode === 'authenticated') {
        void refreshGlobalStatus();
        void checkForUpdates(false);
      }
    } catch {
      auth = { mode: 'unauthenticated', is_setup: false, has_password: true, setup_active: false, version: '' };
    }
  }

  function triggerBannerUpdate(): void {
    const latest = updateState.info?.latest ?? '';
    void applyUpdate({
      title: `${t('updateConfirmTitle')} ${latest}`.trim(),
      message: t('updateConfirmMsg'),
      confirmLabel: `${t('updateInstallBtn')} ${latest}`.trim(),
    }, latest);
  }

  async function logout(): Promise<void> {
    try {
      await api.post('/api/v1/auth/logout');
    } catch {
      // ignore
    }
    await checkAuth();
  }

  async function waitForReconnect(): Promise<void> {
    for (let i = 0; i < 14; i++) {
      await new Promise((r) => window.setTimeout(r, 900));
      try {
        const res = await fetch('/api/v1/auth/me', { credentials: 'same-origin' });
        if (res.ok) return;
      } catch {
        // daemon still restarting
      }
    }
  }

  async function quickRestart(): Promise<void> {
    restarting = true;
    try {
      await api.post('/api/v1/service/restart').catch(() => null);
      await waitForReconnect();
      globalState.restartRequired = false;
      toast.ok(t('saved'));
      await checkAuth();
    } catch (err) {
      toast.err(err instanceof APIError ? err.message : 'Restart failed');
    } finally {
      restarting = false;
    }
  }

  function toggleLang(): void {
    setLang(getLang() === 'en' ? 'ru' : 'en');
  }

  const themeIcon = $derived<IconName>(isDarkEffective() ? 'sun' : 'moon');
  const themeLabel = $derived(
    getTheme() === 'dark' ? t('themeLight') : getTheme() === 'light' ? t('themeDark') : isDarkEffective() ? t('themeLight') : t('themeDark')
  );

  const navItems: { id: Tab; icon: IconName; label: () => string; shortLabel: () => string }[] = [
    { id: 'dashboard', icon: 'dashboard', label: () => t('navDashboard'), shortLabel: () => t('navDashboardShort') },
    { id: 'dns', icon: 'dns', label: () => t('navDns'), shortLabel: () => t('navDns') },
    { id: 'devices', icon: 'devices', label: () => t('navDevices'), shortLabel: () => t('navDevicesShort') },
    { id: 'lists', icon: 'lists', label: () => t('navLists'), shortLabel: () => t('navLists') },
    { id: 'vpn', icon: 'vpn', label: () => t('navVpn'), shortLabel: () => t('navVpn') },
    { id: 'diag', icon: 'diag', label: () => t('navDiag'), shortLabel: () => t('navDiag') },
  ];

  const activeNavLabel = $derived(navItems.find((n) => n.id === activeTab)?.label() ?? 'AMNIS');

  $effect(() => {
    if (!auth) {
      document.title = 'Amnis';
    } else if (auth.mode === 'setup_required' || auth.mode === 'setup_session' || (setupToken && auth.setup_active)) {
      document.title = `${t('wizTitle')} · Amnis`;
    } else if (auth.mode !== 'authenticated') {
      document.title = `${t('loginTitle')} · Amnis`;
    } else {
      const cur = navItems.find((n) => n.id === activeTab);
      document.title = cur ? `${cur.label()} · Amnis` : 'Amnis';
    }
  });

  onMount(() => {
    const params = new URLSearchParams(window.location.search);
    setupToken = params.get('setup') ?? '';
    parseHash();
    const onHash = () => parseHash();
    window.addEventListener('hashchange', onHash);
    setUnauthorizedHandler(() => {
      toast.warn(t('sessionExpired'));
      auth = { mode: 'unauthenticated', is_setup: false, has_password: true, setup_active: false, version: auth?.version ?? '' };
    });
    void checkAuth();
    return () => {
      window.removeEventListener('hashchange', onHash);
      setUnauthorizedHandler(null);
    };
  });
</script>

<Overlays />

{#if !auth}
  <main class="loading muted">
    <div class="stack" style="align-items: center; gap: 12px;">
      <LogoMark size={72} />
      <span>{t('loading')}</span>
    </div>
  </main>
{:else if auth.mode === 'setup_required' || auth.mode === 'setup_session' || (setupToken && auth.setup_active)}
  <SetupWizard
    initialToken={setupToken}
    alreadyClaimed={auth.mode === 'setup_session'}
    onComplete={(redirectPort) => {
      setupToken = '';
      if (redirectPort && String(redirectPort) !== window.location.port) {
        const proto = window.location.protocol;
        const host = window.location.hostname;
        window.setTimeout(() => {
          window.location.href = `${proto}//${host}:${redirectPort}/#dashboard`;
        }, 1200);
        return;
      }
      window.history.replaceState({}, '', '/#dashboard');
      void checkAuth();
    }}
  />
{:else if auth.mode !== 'authenticated'}
  <Login version={auth.version} onSuccess={() => void checkAuth()} />
{:else}
  <div class="shell">
    <header class="topbar">
      <div class="topbar-inner">
        <a class="brand-link" href="#dashboard" onclick={(e) => { e.preventDefault(); navigate('dashboard'); }}>
          <LogoMark size={30} />
          <span class="brand-text">
            <strong>AMNIS</strong>
            {#if auth.version}<span class="ver mono">{auth.version}</span>{/if}
          </span>
          {#if activeTab !== 'dashboard'}
            <span class="mobile-section-sep" aria-hidden="true">/</span>
            <span class="mobile-section-title truncate">{activeNavLabel}</span>
          {/if}
        </a>

        <nav aria-label="Main navigation" class="nav-strip">
          {#each navItems as item (item.id)}
            <button
              class="nav-btn {activeTab === item.id ? 'active' : ''}"
              aria-current={activeTab === item.id ? 'page' : undefined}
              onclick={() => navigate(item.id)}
            >
              <Icon name={item.icon} size={15} />
              <span>{item.label()}</span>
            </button>
          {/each}
        </nav>

        <div class="controls">
          {#if globalState.vpnLoaded}
            <span class="badge {globalState.paused ? 'warn' : globalState.vpnActive ? 'stream' : 'err'} hide-sm">
              <span class="dot {!globalState.paused && globalState.vpnActive ? 'pulse' : ''}"></span>
              {globalState.paused ? t('statusPaused') : globalState.vpnActive ? t('statusRunning') : t('vpnDown')}
            </span>
            <span
              class="mobile-status-dot {globalState.paused ? 'warn' : globalState.vpnActive ? 'stream' : 'err'}"
              title={globalState.paused ? t('statusPaused') : globalState.vpnActive ? t('statusRunning') : t('vpnDown')}
              aria-label={globalState.paused ? t('statusPaused') : globalState.vpnActive ? t('statusRunning') : t('vpnDown')}
            >
              <span class="dot {!globalState.paused && globalState.vpnActive ? 'pulse' : ''}"></span>
            </span>
          {/if}
          <button class="ghost sm" onclick={cycleTheme} aria-label="Switch color theme" title={themeLabel}>
            <Icon name={themeIcon} size={15} />
          </button>
          <button class="ghost sm mono" onclick={toggleLang} aria-label="Switch language">
            {getLang().toUpperCase()}
          </button>
          <button class="ghost sm" onclick={logout} aria-label={t('logout')} title={t('logout')}>
            <Icon name="logout" size={15} />
          </button>
        </div>
      </div>
    </header>

    <main class="content stack">
      {#if updateState.restarting}
        <div class="alert warn" role="status">
          <span>{t('updateRestarting')}</span>
        </div>
      {:else if updateState.info?.available && !updateState.dismissed}
        <div class="alert ok" role="status">
          <span>
            {t('updateBanner')}:
            <strong class="mono">{updateState.info.current || auth.version} → {updateState.info.latest}</strong>
          </span>
          <div class="row" style="gap: 6px;">
            <button
              class="primary sm"
              onclick={triggerBannerUpdate}
              disabled={updateState.applying}
            >
              <Icon name="upload" size={14} />
              {updateState.applying ? t('updateInstalling') : `${t('updateInstallBtn')} ${updateState.info.latest}`}
            </button>
            <button
              class="ghost sm"
              onclick={() => { updateState.dismissed = true; }}
              aria-label={t('close')}
              title={t('close')}
            >
              <Icon name="x" size={14} />
            </button>
          </div>
        </div>
      {/if}
      {#if globalState.restartRequired}
        <div class="alert warn" role="status">
          <span>{t('restartBanner')}</span>
          <button class="primary sm" onclick={quickRestart} disabled={restarting}>
            <Icon name="restart" size={14} />
            {restarting ? t('saving') : t('restartNow')}
          </button>
        </div>
      {/if}
      {#if globalState.paused && activeTab !== 'dashboard'}
        <div class="alert warn" role="status">
          <span>{t('pausedBanner')}</span>
          <button class="sm" onclick={() => navigate('dashboard')}>{t('navDashboard')}</button>
        </div>
      {:else if globalState.vpnLoaded && !globalState.vpnActive && activeTab !== 'dashboard' && activeTab !== 'vpn'}
        <div class="alert err" role="alert">
          <span>{t('vpnDownBanner')}</span>
          <button class="sm" onclick={() => navigate('vpn')}>{t('navVpn')}</button>
        </div>
      {/if}

      {#if activeTab === 'dashboard'}
        <Dashboard onNavigate={(tab, sub, device) => navigate(tab as Tab, sub || device ? { sub, device } : undefined)} />
      {:else if activeTab === 'dns'}
        <DnsInspector
          initialDevice={dnsDeviceFilter}
          subTab={dnsSubTab}
          onSubTabChange={(sub) => navigate('dns', { sub, device: sub === 'live' ? dnsDeviceFilter : '' })}
          onClearInitialDevice={() => navigate('dns', { sub: 'live' })}
        />
      {:else if activeTab === 'devices'}
        <Devices onInspectDevice={(ip) => navigate('dns', { sub: 'live', device: ip })} />
      {:else if activeTab === 'lists'}
        <Lists />
      {:else if activeTab === 'vpn'}
        <Vpn />
      {:else}
        <Diagnostics version={auth.version} onLogout={() => void logout()} />
      {/if}
    </main>

    <footer class="app-footer mono">
      <span>Amnis {auth.version}</span>
      <span>·</span>
      <span>GNU AGPL-3.0-only</span>
      <span>·</span>
      <a href="https://github.com/AmnisProject/amnis" target="_blank" rel="noopener noreferrer">Source Code</a>
    </footer>

    <nav aria-label="Mobile navigation" class="mobile-tabbar">
      {#each navItems as item (item.id)}
        <button
          class="tabbar-btn {activeTab === item.id ? 'active' : ''}"
          aria-current={activeTab === item.id ? 'page' : undefined}
          onclick={() => navigate(item.id)}
        >
          <span class="tabbar-ico">
            <Icon name={item.icon} size={19} />
          </span>
          <span class="tabbar-lbl">{item.shortLabel()}</span>
        </button>
      {/each}
    </nav>
  </div>
{/if}

<style>
  .loading { min-height: 100dvh; display: grid; place-items: center; }
  .shell { min-height: 100dvh; display: flex; flex-direction: column; }
  @media (display-mode: standalone), (display-mode: fullscreen) {
    .loading, .shell { min-height: 100vh; }
  }
  :global(html.pwa-standalone) .loading,
  :global(html.pwa-standalone) .shell { min-height: 100vh; }
  .topbar {
    position: sticky; top: 0; z-index: 40;
    padding-top: env(safe-area-inset-top, 0px);
    background: color-mix(in srgb, var(--bg-card) 92%, transparent);
    backdrop-filter: blur(12px) saturate(1.2);
    -webkit-backdrop-filter: blur(12px) saturate(1.2);
    border-bottom: 1px solid var(--border);
  }
  .topbar-inner {
    max-width: 1200px; margin: 0 auto; padding: 9px 16px;
    display: flex; align-items: center; justify-content: space-between; gap: 8px;
  }
  .brand-link { display: inline-flex; align-items: center; gap: 8px; text-decoration: none; color: var(--text); flex: 0 1 auto; min-width: 0; }
  .brand-text { display: flex; align-items: baseline; gap: 6px; flex: 0 0 auto; }
  .brand-text strong { letter-spacing: 0.14em; font-size: 14.5px; color: var(--accent); }
  .ver { font-size: 11px; color: var(--muted); }
  .mobile-section-sep, .mobile-section-title, .mobile-status-dot, .mobile-tabbar { display: none; }
  .nav-strip { display: flex; align-items: center; justify-content: flex-start; gap: 2px; overflow-x: auto; scrollbar-width: none; min-width: 0; }
  .nav-strip::-webkit-scrollbar { display: none; }
  .nav-btn {
    background: transparent; border-color: transparent; color: var(--muted);
    padding: 6px 9px; min-height: 34px; font-size: 13px; white-space: nowrap; flex: 0 0 auto;
  }
  .nav-btn:hover { color: var(--text); background: var(--bg-elev); border-color: transparent; }
  .nav-btn.active { background: var(--accent-dim); color: var(--accent); border-color: color-mix(in srgb, var(--accent) 45%, transparent); font-weight: 600; }
  .controls { display: flex; align-items: center; gap: 4px; flex: 0 0 auto; }
  .content { width: 100%; max-width: 1200px; margin: 0 auto; padding: 14px 16px 14px; flex: 1 0 auto; }
  .app-footer {
    width: 100%; max-width: 1200px; margin: 0 auto; padding: 7px 16px 9px;
    display: flex; flex-wrap: wrap; align-items: center; justify-content: center; gap: 6px;
    font-size: 11px; color: var(--muted); border-top: 1px solid var(--border-subtle);
  }
  .app-footer a { color: var(--muted); text-decoration: underline; }
  .app-footer a:hover { color: var(--text); }

  @media (max-width: 1020px) {
    .ver { display: none; }
  }
  @media (max-width: 860px) {
    .topbar {
      position: fixed;
      top: 0;
      left: 0;
      right: 0;
      z-index: 45;
      background: var(--bg-card);
      backdrop-filter: none;
      -webkit-backdrop-filter: none;
    }
    .topbar::before {
      content: '';
      position: absolute;
      left: 0;
      right: 0;
      bottom: 100%;
      height: 120px;
      background: var(--bg-card);
      pointer-events: none;
    }
    .topbar-inner {
      flex-wrap: nowrap;
      min-height: 50px;
      padding: 8px max(12px, env(safe-area-inset-right, 0px)) 8px max(12px, env(safe-area-inset-left, 0px));
      gap: 8px;
    }
    :global(html.pwa-standalone) .topbar {
      padding-top: calc(env(safe-area-inset-top, 0px) + 4px);
    }
    .nav-strip { display: none; }
    .mobile-section-sep { display: inline; color: var(--border); font-weight: 500; font-size: 15px; flex: 0 0 auto; }
    .mobile-section-title { display: inline; font-size: 14px; font-weight: 600; color: var(--text); }
    .mobile-status-dot {
      display: inline-flex; align-items: center; justify-content: center;
      width: 24px; height: 24px; border-radius: 999px;
      background: var(--bg-elev);
    }
    .mobile-status-dot.stream { background: var(--stream-dim); color: var(--stream); }
    .mobile-status-dot.warn { background: var(--warn-dim); color: var(--warn); }
    .mobile-status-dot.err { background: var(--err-dim); color: var(--err); }
    .controls { gap: 2px; }
    .controls :global(button.sm) { min-width: 36px; min-height: 36px; padding: 6px 8px; }
    .content {
      padding: calc(64px + env(safe-area-inset-top, 0px)) max(12px, env(safe-area-inset-right, 0px)) 16px max(12px, env(safe-area-inset-left, 0px));
    }
    .app-footer {
      padding: 10px 12px calc(68px + max(6px, env(safe-area-inset-bottom, 0px)));
      font-size: 10.5px;
      opacity: 0.8;
    }
    .mobile-tabbar {
      position: fixed;
      left: 0;
      right: 0;
      bottom: 0;
      z-index: 45;
      display: grid;
      grid-template-columns: repeat(6, minmax(0, 1fr));
      gap: 2px;
      padding: 6px max(4px, env(safe-area-inset-right, 0px)) max(6px, env(safe-area-inset-bottom, 0px)) max(4px, env(safe-area-inset-left, 0px));
      background: var(--bg-card);
      border-top: 1px solid var(--border);
    }
    .mobile-tabbar::after {
      content: '';
      position: absolute;
      left: 0;
      right: 0;
      top: 100%;
      height: 120px;
      background: var(--bg-card);
      pointer-events: none;
    }
    .tabbar-btn {
      display: flex;
      flex-direction: column;
      align-items: center;
      justify-content: center;
      gap: 2px;
      min-height: 46px;
      padding: 2px;
      border: 0;
      border-radius: 10px;
      background: transparent;
      color: var(--muted);
      font-weight: 500;
      min-width: 0;
    }
    .tabbar-btn:hover { background: transparent; border-color: transparent; color: var(--text); }
    .tabbar-ico {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      width: 38px;
      height: 24px;
      border-radius: 999px;
      transition: background 0.16s ease, color 0.16s ease;
    }
    .tabbar-lbl {
      font-size: 10px;
      line-height: 1.15;
      letter-spacing: -0.015em;
      max-width: 100%;
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
    }
    .tabbar-btn.active { color: var(--accent); font-weight: 600; }
    .tabbar-btn.active .tabbar-ico {
      background: var(--accent-dim);
      color: var(--accent);
    }
  }
</style>

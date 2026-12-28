<!-- Copyright (c) 2026 Amnis Project | SPDX-License-Identifier: AGPL-3.0-only -->
<script lang="ts">
  import { onMount } from 'svelte';
  import { api, APIError } from '../lib/api';
  import { getLang, setLang, t } from '../lib/i18n.svelte';
  import { cycleTheme, isDarkEffective, toast } from '../lib/ui.svelte';
  import Icon, { type IconName } from '../components/Icon.svelte';
  import LogoMark from '../components/LogoMark.svelte';
  import type { CatalogEntry, SetupAuditResponse, SetupSegmentView, VPNProfileView } from '../lib/types';

  interface Props {
    initialToken: string;
    alreadyClaimed: boolean;
    onComplete: (redirectPort?: number) => void;
  }

  let { initialToken, alreadyClaimed, onComplete }: Props = $props();

  const SPLIT_WIFI_VALUE = '__split_wifi__';

  let claimed = $state(false);
  let step = $state<1 | 2 | 3 | 4>(1);
  let token = $state('');
  let hasExistingPassword = $state(false);
  let password = $state('');
  let passwordConfirm = $state('');
  let showPwd = $state(false);

  let supportsSplitWiFi = $state(true);
  let defaultBridge = $state('br0');
  let segments = $state<SetupSegmentView[]>([{ id: 'Bridge0', bridge: 'br0', description: 'Main Home LAN' }]);
  let segmentChoice = $state('br0');
  let splitSsid = $state('Keenetic-Amnis');
  let splitPwd = $state('');
  let showSplitPwd = $state(false);
  let splitCidr = $state('192.168.22.1/24');

  let existingProfiles = $state<VPNProfileView[]>([]);
  let vpnMode = $state<'existing' | 'import'>('import');
  let selectedProfile = $state('');
  let vpnName = $state('amnis-awg.conf');
  let vpnRaw = $state('');
  let relay = $state('');

  let disableIPv6 = $state(true);
  let forceDoH = $state(true);
  let localDNS = $state('');
  let catalog = $state<CatalogEntry[]>([]);
  let selectedULM = $state<Record<string, boolean>>({});
  let vpnCheck = $state<{ valid: boolean; endpoint?: string; error?: string } | null>(null);
  let auditLoading = $state(false);
  let validating = $state(false);
  let errorMsg = $state('');
  let busy = $state(false);
  let fileInput: HTMLInputElement | undefined = $state();

  const themeIcon = $derived<IconName>(isDarkEffective() ? 'sun' : 'moon');
  const selectedCount = $derived(Object.values(selectedULM).filter(Boolean).length);
  const needsPwdConfirm = $derived(!showPwd && (!hasExistingPassword || password.length > 0));
  const isSplitWiFi = $derived(segmentChoice === SPLIT_WIFI_VALUE);
  const step2Ready = $derived(
    vpnMode === 'existing' ? selectedProfile.trim().length > 0 : vpnRaw.trim().length > 0,
  );
  const activeSummaryProfile = $derived(
    vpnMode === 'existing' ? selectedProfile : vpnName.trim() || 'amnis-awg.conf',
  );
  const activeSummarySegment = $derived(() => {
    if (isSplitWiFi) return `Split Wi-Fi (${splitSsid.trim() || 'Keenetic-Amnis'} · ${splitCidr.trim()})`;
    const seg = segments.find((s) => s.bridge === segmentChoice);
    return seg ? `${seg.description} (${seg.bridge})` : segmentChoice;
  });

  onMount(async () => {
    claimed = alreadyClaimed;
    token = initialToken;
    if (claimed) {
      await loadAudit();
    } else if (token) {
      await claimToken();
    }
  });

  async function claimToken(e?: SubmitEvent) {
    e?.preventDefault();
    if (!token.trim()) return;
    errorMsg = '';
    busy = true;
    try {
      await api.post('/api/v1/setup/claim', { token: token.trim() });
      claimed = true;
      token = '';
      if (window.location.search) {
        window.history.replaceState({}, '', window.location.pathname + '#setup');
      }
      await loadAudit();
    } catch (err) {
      errorMsg = err instanceof APIError ? err.message : 'Invalid setup token';
    } finally {
      busy = false;
    }
  }

  async function loadAudit() {
    auditLoading = true;
    try {
      const data = await api.get<SetupAuditResponse>('/api/v1/setup/audit');
      hasExistingPassword = !!data.has_password;
      if (typeof data.supports_split_wifi === 'boolean') {
        supportsSplitWiFi = data.supports_split_wifi;
      } else if (data.platform === 'openwrt') {
        supportsSplitWiFi = false;
      }
      if (data.default_bridge) {
        defaultBridge = data.default_bridge;
      }

      const discoveredSegs = data.segments ?? [];
      if (discoveredSegs.length > 0) {
        segments = discoveredSegs;
      }
      const preferredBridge =
        data.current_bridge ||
        (data.audit?.selected_bridge ? data.audit.selected_bridge.replace(/^Bridge/i, 'br') : '') ||
        segments[0]?.bridge ||
        defaultBridge;
      if (segments.some((s) => s.bridge === preferredBridge)) {
        segmentChoice = preferredBridge;
      } else {
        segmentChoice = segments[0]?.bridge || defaultBridge;
      }

      const discoveredProfiles = data.profiles ?? [];
      existingProfiles = discoveredProfiles;
      if (discoveredProfiles.length > 0) {
        vpnMode = 'existing';
        const act = discoveredProfiles.find((p) => p.active) ?? discoveredProfiles[0];
        selectedProfile = act.name;
        if (act.relay_enabled && act.relay_host && act.relay_port) {
          relay = `${act.relay_host}:${act.relay_port}`;
        }
      } else {
        vpnMode = 'import';
      }
      if (!relay && data.current_relay) {
        relay = data.current_relay;
      }

      if (data.current_dns) {
        disableIPv6 = data.current_dns.disable_ipv6 ?? true;
        forceDoH = data.current_dns.force_doh ?? true;
        localDNS = data.current_dns.local_upstream ?? '';
      }

      catalog = data.catalog ?? [];
      selectedULM = { ...(data.default_ulm_ids ?? {}) };
    } catch (err) {
      errorMsg = err instanceof APIError ? err.message : 'Failed to load router audit';
    } finally {
      auditLoading = false;
    }
  }

  function selectExistingCard(p: VPNProfileView) {
    selectedProfile = p.name;
    vpnMode = 'existing';
    if (p.relay_enabled && p.relay_host && p.relay_port) {
      relay = `${p.relay_host}:${p.relay_port}`;
    } else {
      relay = '';
    }
  }

  async function validateVPN() {
    if (!vpnRaw.trim()) return;
    errorMsg = '';
    vpnCheck = null;
    validating = true;
    try {
      const res = await api.post<{
        valid: boolean;
        endpoint?: string;
        relay_host?: string;
        relay_port?: number;
        error?: string;
      }>('/api/v1/setup/validate-vpn', { raw: vpnRaw.trim() });
      vpnCheck = res;
      if (res.valid && res.relay_host && res.relay_port && !relay) {
        relay = `${res.relay_host}:${res.relay_port}`;
      }
    } catch (err) {
      errorMsg = err instanceof APIError ? err.message : 'Validation failed';
    } finally {
      validating = false;
    }
  }

  async function onFilePicked(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const file = input.files?.[0];
    if (!file) return;
    vpnName = file.name.endsWith('.conf') ? file.name : `${file.name}.conf`;
    vpnRaw = await file.text();
    input.value = '';
    await validateVPN();
  }

  function nextStep() {
    errorMsg = '';
    if (step === 1) {
      const pwdRequired = !hasExistingPassword || password.length > 0;
      if (pwdRequired && password.length < 8) {
        errorMsg = t('pwdTooShort');
        return;
      }
      if (pwdRequired && !showPwd && password !== passwordConfirm) {
        errorMsg = t('wizPwdMismatch');
        return;
      }
      if (isSplitWiFi) {
        const ssid = splitSsid.trim();
        const cidrOk = /^\d{1,3}(\.\d{1,3}){3}\/\d{1,2}$/.test(splitCidr.trim());
        if (ssid.length < 1 || ssid.length > 32 || splitPwd.length < 8 || splitPwd.length > 63 || !cidrOk) {
          errorMsg = t('wizWifiInvalid');
          return;
        }
      }
      step = 2;
    } else if (step === 2) {
      if (!step2Ready) {
        errorMsg = t('wizSelectOrImport');
        return;
      }
      step = 3;
    } else if (step === 3) {
      step = 4;
    }
  }

  async function activate() {
    errorMsg = '';
    busy = true;
    try {
      const ulm_providers = Object.entries(selectedULM)
        .filter(([, on]) => on)
        .map(([id]) => id);
      const res = await api.post<{ status: string; redirect_port?: number }>('/api/v1/setup/apply', {
        password,
        bridge: isSplitWiFi ? 'br2' : segmentChoice || defaultBridge,
        split_wifi: isSplitWiFi
          ? {
              enabled: true,
              ssid: splitSsid.trim(),
              password: splitPwd,
              subnet_cidr: splitCidr.trim() || '192.168.22.1/24',
            }
          : null,
        vpn_profile: vpnMode === 'existing' ? selectedProfile : vpnName.trim() || 'amnis-awg.conf',
        vpn_raw: vpnMode === 'import' ? vpnRaw.trim() : '',
        relay: relay.trim(),
        ulm_providers,
        disable_ipv6: disableIPv6,
        force_doh: forceDoH,
        local_dns_upstream: localDNS.trim(),
      });
      toast.ok(t('saved'));
      onComplete(res.redirect_port);
    } catch (err) {
      errorMsg = err instanceof APIError ? err.message : 'Activation failed';
    } finally {
      busy = false;
    }
  }

  const steps: { id: 1 | 2 | 3 | 4; label: () => string }[] = [
    { id: 1, label: () => t('wizStep1') },
    { id: 2, label: () => t('wizStep2') },
    { id: 3, label: () => t('wizStep3') },
    { id: 4, label: () => t('wizStep4') },
  ];
</script>

<main class="setup-wrap">
  <div class="setup-shell">
    <div class="wiz-hero" aria-hidden="true">
      <LogoMark size={74} />
    </div>
    <section class="card setup-card stack">
      <header class="wiz-head">
        <div class="wiz-titles">
          <h1>{t('wizTitle')}</h1>
          <div class="muted truncate" style="font-size: 12px;">{t('brandSub')}</div>
        </div>
        <div class="wiz-actions">
          <button type="button" class="ghost sm" onclick={cycleTheme} aria-label="Switch theme">
            <Icon name={themeIcon} size={15} />
          </button>
          <button type="button" class="ghost sm mono" onclick={() => setLang(getLang() === 'en' ? 'ru' : 'en')}>
            {getLang().toUpperCase()}
          </button>
        </div>
      </header>

    {#if errorMsg}
      <div class="alert err" role="alert">{errorMsg}</div>
    {/if}

    {#if !claimed}
      <form onsubmit={claimToken} class="stack">
        <div>
          <h2>{t('wizTokenTitle')}</h2>
          <p class="muted" style="margin: 0; font-size: 13px;">{t('wizTokenSub')}</p>
        </div>
        <label class="field">
          <span>Token</span>
          <input class="mono" bind:value={token} placeholder="setup token" required />
        </label>
        <button type="submit" class="primary" disabled={busy || !token.trim()}>
          <Icon name="lock" size={15} /> {busy ? t('loading') : t('wizUnlockBtn')}
        </button>
      </form>
    {:else}
      <ol class="stepper" aria-label="Setup steps">
        {#each steps as s (s.id)}
          <li class="{step === s.id ? 'active' : step > s.id ? 'done' : ''}">
            <span class="num">{s.id}</span>
            <span class="truncate">{s.label()}</span>
          </li>
        {/each}
      </ol>

      {#if step === 1}
        <div class="stack">
          <div class={needsPwdConfirm ? 'grid grid-2' : ''}>
            <label class="field">
              <span>{t('wizCreatePwd')}</span>
              <div class="pwd-box">
                <input
                  type={showPwd ? 'text' : 'password'}
                  bind:value={password}
                  placeholder={hasExistingPassword ? t('wizKeepPwdHint') : '••••••••'}
                  minlength={hasExistingPassword ? undefined : 8}
                  autocomplete="new-password"
                  required={!hasExistingPassword}
                />
                <button
                  type="button"
                  class="ghost sm pwd-toggle"
                  onclick={() => (showPwd = !showPwd)}
                  aria-label="Show password"
                >
                  <Icon name={showPwd ? 'eyeOff' : 'eye'} size={15} />
                </button>
              </div>
            </label>
            {#if needsPwdConfirm}
              <label class="field">
                <span>{t('wizConfirmPwd')}</span>
                <input
                  type="password"
                  bind:value={passwordConfirm}
                  placeholder="••••••••"
                  minlength="8"
                  autocomplete="new-password"
                  required
                />
              </label>
            {/if}
          </div>

          <label class="field">
            <span>{t('wizSegment')}</span>
            <select bind:value={segmentChoice}>
              {#each segments as seg (seg.bridge)}
                <option value={seg.bridge}>
                  {seg.bridge === defaultBridge ? t('wizSegmentMain') : seg.description} ({seg.bridge}{seg.address ? ` · ${seg.address}` : ''})
                </option>
              {/each}
              {#if supportsSplitWiFi}
                <option value={SPLIT_WIFI_VALUE}>{t('wizSegmentSplit')}</option>
              {/if}
            </select>
          </label>

          {#if isSplitWiFi}
            <div class="panel stack" style="gap: 12px;">
              <div class="grid grid-2">
                <label class="field">
                  <span>{t('wizWifiSsid')}</span>
                  <input bind:value={splitSsid} placeholder="Keenetic-Amnis" maxlength="32" required />
                </label>
                <label class="field">
                  <span>{t('wizWifiPwd')}</span>
                  <div class="pwd-box">
                    <input
                      type={showSplitPwd ? 'text' : 'password'}
                      bind:value={splitPwd}
                      placeholder={t('wizWifiPwdPlaceholder')}
                      minlength="8"
                      maxlength="63"
                      autocomplete="off"
                      required
                    />
                    <button
                      type="button"
                      class="ghost sm pwd-toggle"
                      onclick={() => (showSplitPwd = !showSplitPwd)}
                      aria-label="Show Wi-Fi password"
                    >
                      <Icon name={showSplitPwd ? 'eyeOff' : 'eye'} size={15} />
                    </button>
                  </div>
                </label>
              </div>
              <label class="field">
                <span>{t('wizWifiCidr')}</span>
                <input class="mono" bind:value={splitCidr} placeholder="192.168.22.1/24" required />
              </label>
            </div>
          {/if}
        </div>
      {:else if step === 2}
        <div class="stack">
          {#if existingProfiles.length > 0}
            <div class="between">
              <span class="muted" style="font-size: 13px;">{t('wizExistingProfiles')}</span>
              <div class="segmented" role="tablist">
                <button
                  type="button"
                  role="tab"
                  aria-selected={vpnMode === 'existing'}
                  class={vpnMode === 'existing' ? 'active' : ''}
                  onclick={() => (vpnMode = 'existing')}
                >
                  {t('wizUseExisting')} ({existingProfiles.length})
                </button>
                <button
                  type="button"
                  role="tab"
                  aria-selected={vpnMode === 'import'}
                  class={vpnMode === 'import' ? 'active' : ''}
                  onclick={() => (vpnMode = 'import')}
                >
                  {t('wizImportNew')}
                </button>
              </div>
            </div>
          {/if}

          {#if vpnMode === 'existing' && existingProfiles.length > 0}
            <div class="grid grid-2">
              {#each existingProfiles as p (p.name)}
                <button
                  type="button"
                  class="panel profile-card {selectedProfile === p.name ? 'selected' : ''}"
                  onclick={() => selectExistingCard(p)}
                >
                  <div class="between" style="width: 100%;">
                    <strong class="mono">{p.name}</strong>
                    <div class="row" style="gap: 5px;">
                      <span class="badge {p.source === 'system' ? 'accent' : ''}">{p.source}</span>
                      {#if p.active}<span class="badge stream">ACTIVE</span>{/if}
                    </div>
                  </div>
                  <div class="mono muted truncate" style="font-size: 12px; width: 100%; text-align: left;">
                    {p.endpoint || '—'}{#if p.relay_enabled && p.relay_host}{' · relay '}{p.relay_host}:{p.relay_port}{/if}
                  </div>
                </button>
              {/each}
            </div>
            <label class="field">
              <span>{t('relayTitle')}</span>
              <input class="mono" bind:value={relay} placeholder={t('relayEndpointPlaceholder')} />
            </label>
          {:else}
            <div class="between">
              <span class="muted" style="font-size: 13px;">{t('importSub')}</span>
              <div class="row">
                <input bind:this={fileInput} type="file" accept=".conf,.txt" hidden onchange={onFilePicked} />
                <button type="button" class="sm" onclick={() => fileInput?.click()}>
                  <Icon name="upload" size={14} /> {t('uploadFile')}
                </button>
                <button type="button" class="sm" onclick={validateVPN} disabled={validating || !vpnRaw.trim()}>
                  {validating ? t('importing') : t('wizValidateBtn')}
                </button>
              </div>
            </div>
            <label class="field">
              <span>{t('configContent')}</span>
              <textarea rows="5" class="mono" bind:value={vpnRaw} placeholder="[Interface] ... or vpn://..."></textarea>
            </label>
            {#if vpnCheck}
              <div class="alert {vpnCheck.valid ? 'ok' : 'err'}" role={vpnCheck.valid ? 'status' : 'alert'}>
                {vpnCheck.valid ? `AWG 3.1+ Mode A OK (${vpnCheck.endpoint})` : vpnCheck.error}
              </div>
            {/if}
            <div class="grid grid-2">
              <label class="field">
                <span>{t('profileName')}</span>
                <input class="mono" bind:value={vpnName} placeholder="amnis-awg.conf" />
              </label>
              <label class="field">
                <span>{t('relayTitle')}</span>
                <input class="mono" bind:value={relay} placeholder={t('relayEndpointPlaceholder')} />
              </label>
            </div>
          {/if}
        </div>
      {:else if step === 3}
        <div class="stack">
          <div class="between">
            <h2 style="margin: 0;">{t('listsTitle')} ({selectedCount})</h2>
          </div>
          {#if auditLoading}
            <div class="skeleton" style="height: 120px;"></div>
          {:else}
            <div class="ulm-grid">
              {#each catalog as item (item.id)}
                <label class="check" style="font-size: 13px;">
                  <input
                    type="checkbox"
                    checked={!!selectedULM[item.id]}
                    onchange={(e) => { selectedULM[item.id] = (e.currentTarget as HTMLInputElement).checked; }}
                  />
                  <span>{item.name}</span>
                </label>
              {/each}
            </div>
          {/if}
          <div class="panel stack" style="gap: 8px;">
            <label class="check"><input type="checkbox" bind:checked={disableIPv6} /> {t('dnsDisableIPv6')}</label>
            <label class="check"><input type="checkbox" bind:checked={forceDoH} /> {t('dnsForceDoH')}</label>
          </div>
          <label class="field">
            <span>{t('dnsLocalLabel')}</span>
            <input class="mono" bind:value={localDNS} placeholder={t('dnsLocalPlaceholder')} />
          </label>
        </div>
      {:else}
        <div class="panel stack" style="gap: 8px; font-size: 13.5px;">
          <div class="between"><span class="muted">{t('wizSegment')}</span><strong class="mono">{activeSummarySegment()}</strong></div>
          <div class="between"><span class="muted">{t('profileName')}</span><strong class="mono">{activeSummaryProfile}</strong></div>
          {#if relay.trim()}<div class="between"><span class="muted">{t('relayTitle')}</span><strong class="mono">{relay.trim()}</strong></div>{/if}
          <div class="between"><span class="muted">{t('listsActive')}</span><strong class="mono">{selectedCount}</strong></div>
          <div class="between"><span class="muted">IPv6 / DoH</span><strong class="mono">{disableIPv6 ? 'ON' : 'OFF'} / {forceDoH ? 'ON' : 'OFF'}</strong></div>
        </div>
      {/if}

      <div class="between" style="padding-top: 4px;">
        <button type="button" onclick={() => { if (step > 1) step = (step - 1) as 1 | 2 | 3 | 4; }} disabled={step === 1 || busy}>
          {t('wizBack')}
        </button>
        {#if step < 4}
          <button type="button" class="primary" disabled={step === 2 && !step2Ready} onclick={nextStep}>{t('wizNext')}</button>
        {:else}
          <button type="button" class="primary" onclick={activate} disabled={busy}>
            <Icon name="check" size={15} /> {busy ? t('wizApplying') : t('wizFinish')}
          </button>
        {/if}
      </div>
    {/if}
    </section>
  </div>
</main>

<style>
  .setup-wrap {
    min-height: 100dvh;
    display: grid;
    place-items: center;
    padding: calc(20px + env(safe-area-inset-top, 0px)) max(16px, env(safe-area-inset-right, 0px)) calc(20px + env(safe-area-inset-bottom, 0px)) max(16px, env(safe-area-inset-left, 0px));
  }
  @media (display-mode: standalone), (display-mode: fullscreen) {
    .setup-wrap { min-height: 100vh; }
  }
  .setup-shell { display: flex; flex-direction: column; align-items: center; gap: 16px; width: 100%; max-width: 700px; }
  .wiz-hero { display: flex; justify-content: center; filter: drop-shadow(0 8px 24px rgba(251, 178, 106, 0.16)); }
  .setup-card { width: 100%; box-shadow: var(--shadow); }
  .wiz-head {
    display: flex; align-items: center; justify-content: space-between;
    gap: 10px; flex-wrap: nowrap;
  }
  .wiz-titles { min-width: 0; flex: 1 1 auto; }
  .wiz-titles h1 { font-size: 17px; line-height: 1.25; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .wiz-actions { display: flex; align-items: center; gap: 4px; flex: 0 0 auto; }
  .stepper {
    list-style: none; margin: 0; padding: 0;
    display: grid; grid-template-columns: repeat(4, 1fr); gap: 6px;
  }
  .stepper li {
    display: flex; align-items: center; gap: 7px; padding: 7px 10px; min-width: 0;
    border-radius: var(--radius-sm); background: var(--bg-inset);
    border: 1px solid var(--border-subtle); font-size: 12.5px; color: var(--muted);
  }
  .stepper li.active { border-color: var(--accent); color: var(--text); font-weight: 600; }
  .stepper li.done { border-color: var(--stream); color: var(--stream); }
  .stepper .num {
    width: 20px; height: 20px; border-radius: 50%; display: grid; place-items: center;
    background: var(--bg-elev); font-size: 11px; font-weight: 700; flex: 0 0 auto;
  }
  .stepper li.active .num { background: var(--accent); color: var(--accent-fg); }
  .stepper li.done .num { background: var(--stream-dim); color: var(--stream); }
  .pwd-box { position: relative; display: flex; align-items: center; }
  .pwd-box input { padding-right: 42px; }
  .pwd-toggle { position: absolute; right: 4px; min-height: 30px; padding: 4px 8px; }
  .profile-card {
    display: flex; flex-direction: column; align-items: flex-start; gap: 6px;
    width: 100%; padding: 13px 14px; text-align: left;
  }
  .profile-card.selected {
    border-color: var(--accent);
    background: color-mix(in srgb, var(--accent-dim) 55%, var(--bg-inset));
  }
  .ulm-grid {
    display: grid; grid-template-columns: repeat(auto-fill, minmax(210px, 1fr));
    gap: 8px; padding: 12px; border: 1px solid var(--border-subtle);
    border-radius: var(--radius-sm); background: var(--bg-inset); max-height: 210px; overflow-y: auto;
  }
  @media (max-width: 600px) {
    .setup-wrap {
      padding: calc(12px + env(safe-area-inset-top, 0px)) max(10px, env(safe-area-inset-right, 0px)) calc(16px + env(safe-area-inset-bottom, 0px)) max(10px, env(safe-area-inset-left, 0px));
    }
    .stepper { grid-template-columns: repeat(2, 1fr); }
    .wiz-titles h1 { font-size: 16px; }
  }
</style>

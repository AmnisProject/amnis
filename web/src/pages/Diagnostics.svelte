<!-- Copyright (c) 2026 Amnis Project | SPDX-License-Identifier: AGPL-3.0-only -->
<script lang="ts">
  import { onMount } from 'svelte';
  import { api, APIError, formatDurationSec, safeExternalUrl } from '../lib/api';
  import { t } from '../lib/i18n.svelte';
  import { applyUpdate, checkForUpdates, toast, updateState } from '../lib/ui.svelte';
  import Icon from '../components/Icon.svelte';
  import type { DoctorReport, StatusResponse, SystemInfoResponse, SystemLogsResponse } from '../lib/types';

  interface Props {
    version?: string;
    onLogout?: () => void;
  }

  let { version = '', onLogout }: Props = $props();

  let sysInfo = $state<SystemInfoResponse | null>(null);
  let status = $state<StatusResponse | null>(null);
  let diagTab = $state<'doctor' | 'logs'>('doctor');
  let report = $state<DoctorReport | null>(null);
  let busy = $state(false);

  let logLines = $state<string[]>([]);
  let logLevel = $state<'all' | 'warn' | 'error'>('all');
  let logsLoading = $state(false);
  let logsSeq = 0;

  let currentPassword = $state('');
  let newPassword = $state('');
  let confirmPassword = $state('');
  let showPwd = $state(false);
  let pwdBusy = $state(false);

  async function loadSystem() {
    try {
      const [info, st] = await Promise.all([
        api.get<SystemInfoResponse>('/api/v1/system/info'),
        api.get<StatusResponse>('/api/v1/status'),
      ]);
      sysInfo = info;
      status = st;
    } catch {
      // ignore transient errors
    }
  }

  async function loadLogs() {
    const seq = ++logsSeq;
    logsLoading = true;
    try {
      const res = await api.get<SystemLogsResponse>(`/api/v1/system/logs?lines=150&level=${logLevel}`);
      if (seq !== logsSeq) return;
      logLines = res.lines ?? [];
    } catch (err) {
      if (seq === logsSeq) toast.err(err instanceof APIError ? err.message : 'Failed to load logs');
    } finally {
      if (seq === logsSeq) logsLoading = false;
    }
  }

  async function manualCheckUpdate() {
    const res = await checkForUpdates(true);
    if (res && !res.error) {
      if (res.available) {
        toast.info(`${t('updateAvailable')}: ${res.latest}`);
      } else {
        toast.ok(`${t('updateUpToDate')} (${res.latest || res.current || version})`);
      }
    }
  }

  function installUpdate() {
    const latest = updateState.info?.latest ?? '';
    void applyUpdate({
      title: `${t('updateConfirmTitle')} ${latest}`.trim(),
      message: t('updateConfirmMsg'),
      confirmLabel: `${t('updateInstallBtn')} ${latest}`.trim(),
    }, latest);
  }

  async function runDoctor() {
    busy = true;
    try {
      report = await api.get<DoctorReport>('/api/v1/diagnostics/doctor');
    } catch (err) {
      toast.err(err instanceof APIError ? err.message : 'Doctor failed');
    } finally {
      busy = false;
    }
  }

  async function copyReport() {
    if (!report) return;
    const text = report.checks.map((c, i) => `[${i + 1}/${report!.checks.length}] ${c.name}: ${c.status.toUpperCase()} - ${c.summary}`).join('\n');
    try {
      await navigator.clipboard.writeText(text);
      toast.ok(t('copied'));
    } catch {
      toast.err('Clipboard unavailable');
    }
  }

  async function updatePassword(e: SubmitEvent) {
    e.preventDefault();
    if (newPassword.length < 8) {
      toast.warn(t('pwdTooShort'));
      return;
    }
    if (!showPwd && newPassword !== confirmPassword) {
      toast.warn(t('pwdMismatch'));
      return;
    }
    pwdBusy = true;
    try {
      await api.post('/api/v1/auth/password', {
        current_password: currentPassword,
        new_password: newPassword,
      });
      currentPassword = '';
      newPassword = '';
      confirmPassword = '';
      toast.ok(t('saved'));
    } catch (err) {
      toast.err(err instanceof APIError ? err.message : 'Password update failed');
    } finally {
      pwdBusy = false;
    }
  }

  function statusBadge(st: string): string {
    if (st === 'ok') return 'ok';
    if (st === 'warn') return 'warn';
    return 'err';
  }

  const snap = $derived(status?.snapshot);
  const workersList = $derived(snap?.services.workers ? Object.entries(snap.services.workers) : []);

  onMount(() => {
    void loadSystem();
  });
</script>

<div class="stack">
  <div class="page-head">
    <div>
      <h1>{t('diagTitle')}</h1>
      <p>{t('diagSub')}</p>
    </div>
    <button class="sm" onclick={() => void loadSystem()}>
      <Icon name="refresh" size={14} /> {t('refresh')}
    </button>
  </div>

  <div class="grid grid-2">
    <section class="card stack" style="gap: 10px;">
      <div class="between">
        <h2 style="margin: 0;">{t('sysOverviewTitle')}</h2>
        {#if sysInfo?.awg_mode}
          <span class="badge {sysInfo.native_supported ? 'stream' : 'accent'} mono">{sysInfo.awg_mode}</span>
        {/if}
      </div>

      <div class="node-grid mono">
        <div><span class="muted">Model:</span> <strong>{sysInfo?.model || (sysInfo?.platform === 'openwrt' ? 'OpenWrt' : 'Keenetic')}</strong></div>
        <div><span class="muted">{sysInfo?.platform === 'openwrt' ? 'OpenWrt:' : 'KeeneticOS:'}</span> <strong>{sysInfo?.os_release || '—'}</strong></div>
        <div><span class="muted">Amnis:</span> <strong>{sysInfo?.version || version || '—'} ({sysInfo?.arch || '—'})</strong></div>
        <div><span class="muted">License:</span> <strong>{sysInfo?.license || 'AGPL-3.0-only'}</strong> · <a href={safeExternalUrl(sysInfo?.source_url)} target="_blank" rel="noopener noreferrer" style="color: var(--accent);">Source</a></div>
        <div><span class="muted">PID / Uptime:</span> <strong>{sysInfo?.pid || '—'} · {snap ? formatDurationSec(snap.system.uptime / 1e9) : '—'}</strong></div>
        <div><span class="muted">Segment / MAC:</span> <strong>{sysInfo?.segment || '—'} · {sysInfo?.xt_mac_backend || 'auto'}</strong></div>
        <div><span class="muted">VmRSS / Heap:</span> <strong>{snap ? `${(snap.system.proc_rss_kb / 1024).toFixed(1)} MB / ${(snap.system.go_heap_kb / 1024).toFixed(2)} MB (${snap.system.goroutines} gr)` : '—'}</strong></div>
      </div>

      {#if workersList.length > 0}
        <div class="row" style="gap: 6px; padding-top: 6px; border-top: 1px solid var(--border-subtle);">
          {#each workersList as [name, st] (name)}
            <span class="badge {st === 'running' || st === 'ok' ? 'ok' : st === 'degraded' ? 'warn' : 'err'} mono">
              <span class="dot"></span>{name}: {st}
            </span>
          {/each}
        </div>
      {/if}
    </section>

    <section class="card stack" style="justify-content: space-between;">
      <div class="stack" style="gap: 8px;">
        <div class="between">
          <div>
            <h2 style="margin: 0;">{t('updateTitle')}</h2>
            <p class="muted" style="margin: 2px 0 0; font-size: 12.5px;">{t('updateSub')}</p>
          </div>
          {#if updateState.restarting}
            <span class="badge warn">{t('updateRestarting')}</span>
          {:else if updateState.info?.error}
            <span class="badge err">{t('updateCheckFailed')}</span>
          {:else if updateState.info?.available}
            <span class="badge accent">{t('updateAvailable')} {updateState.info.latest}</span>
          {:else if updateState.info}
            <span class="badge ok">{t('updateUpToDate')}</span>
          {/if}
        </div>

        <div class="panel between" style="font-size: 13px;">
          <span><span class="muted">{t('updateCurrent')}:</span> <strong class="mono">{updateState.info?.current || version || '—'}</strong></span>
          {#if updateState.info?.latest}
            <span><span class="muted">{t('updateLatest')}:</span> <strong class="mono">{updateState.info.latest}</strong></span>
          {/if}
        </div>
      </div>

      <div class="row" style="gap: 8px;">
        <button onclick={manualCheckUpdate} disabled={updateState.checking || updateState.applying || updateState.restarting}>
          <Icon name="refresh" size={14} />
          {updateState.checking ? t('updateChecking') : t('updateCheckBtn')}
        </button>
        {#if updateState.info?.available}
          <button
            class="primary"
            onclick={installUpdate}
            disabled={updateState.applying || updateState.restarting}
          >
            <Icon name="upload" size={14} />
            {updateState.applying ? t('updateInstalling') : `${t('updateInstallBtn')} ${updateState.info.latest}`}
          </button>
        {/if}
      </div>
    </section>
  </div>

  <section class="card stack">
    <div class="between">
      <div class="segmented" role="tablist">
        <button role="tab" aria-selected={diagTab === 'doctor'} class={diagTab === 'doctor' ? 'active' : ''} onclick={() => (diagTab = 'doctor')}>
          {t('runDoctor')}
        </button>
        <button
          role="tab"
          aria-selected={diagTab === 'logs'}
          class={diagTab === 'logs' ? 'active' : ''}
          onclick={() => { diagTab = 'logs'; void loadLogs(); }}
        >
          {t('sysLogsTitle')}
        </button>
      </div>

      {#if diagTab === 'doctor'}
        <div class="row" style="gap: 8px;">
          <button class="primary sm" onclick={runDoctor} disabled={busy}>
            <Icon name="diag" size={14} /> {busy ? t('runningDoctor') : t('runDoctor')}
          </button>
          <a class="btn sm" href="/api/v1/diagnostics/collect" download="amnis-diag-dump.tar.gz">
            <Icon name="upload" size={14} /> {t('downloadCollect')}
          </a>
          {#if report}
            <button class="sm" onclick={copyReport}>
              <Icon name="copy" size={14} /> {t('copyReport')}
            </button>
          {/if}
        </div>
      {:else}
        <div class="row" style="gap: 6px;">
          {#each (['all', 'warn', 'error'] as const) as lvl (lvl)}
            <button class="sm {logLevel === lvl ? 'primary' : ''}" onclick={() => { logLevel = lvl; void loadLogs(); }}>
              {lvl.toUpperCase()}
            </button>
          {/each}
          <button class="sm" onclick={() => void loadLogs()} disabled={logsLoading}>
            <Icon name="refresh" size={14} />
          </button>
        </div>
      {/if}
    </div>

    {#if diagTab === 'doctor'}
      <div class="muted" style="font-size: 12.5px;">{t('collectNote')}</div>
      {#if report}
        <div class="alert {report.healthy ? 'ok' : 'err'}" role="status">
          <span>{report.healthy ? t('healthyMsg') : `${t('unhealthyMsg')} (${report.failures})`}</span>
        </div>
        <div class="stack" style="gap: 8px;">
          {#each report.checks as chk (chk.id)}
            <div class="panel between">
              <div>
                <strong>{chk.name}</strong>
                <div class="mono muted" style="font-size: 12px; margin-top: 2px;">{chk.summary}</div>
              </div>
              <span class="badge {statusBadge(chk.status)}">{chk.status}</span>
            </div>
          {/each}
        </div>
      {/if}
    {:else}
      {#if logsLoading}
        <div class="skeleton" style="height: 220px;"></div>
      {:else if logLines.length === 0}
        <div class="empty">{t('sysLogsEmpty')}</div>
      {:else}
        <div class="log-viewer mono">
          {#each logLines as line, idx (`${idx}-${line.slice(0, 24)}`)}
            <div class="log-line {line.includes('level=ERROR') ? 'err' : line.includes('level=WARN') ? 'warn' : ''}">{line}</div>
          {/each}
        </div>
      {/if}
    {/if}
  </section>

  <section class="card stack">
    <div class="between">
      <div>
        <h2 style="margin: 0;">{t('sysAccessTitle')}</h2>
        {#if sysInfo?.webui_addr}
          <div class="mono muted" style="font-size: 12px; margin-top: 2px;">LAN-only WebUI · http://{sysInfo.webui_addr}/</div>
        {/if}
      </div>
      {#if onLogout}
        <button class="sm" onclick={onLogout}>
          <Icon name="logout" size={14} /> {t('logout')}
        </button>
      {/if}
    </div>

    <form onsubmit={updatePassword} class="grid {showPwd ? 'grid-2' : 'grid-3'}" style="align-items: end;">
      <label class="field">
        <span>{t('currentPwd')}</span>
        <input type={showPwd ? 'text' : 'password'} bind:value={currentPassword} autocomplete="current-password" required />
      </label>
      <label class="field">
        <span>{t('newPwd')}</span>
        <div class="pwd-wrap">
          <input type={showPwd ? 'text' : 'password'} bind:value={newPassword} autocomplete="new-password" minlength="8" required />
          <button type="button" class="ghost sm eye-btn" aria-label="Toggle password visibility" onclick={() => (showPwd = !showPwd)}>
            <Icon name={showPwd ? 'eyeOff' : 'eye'} size={15} />
          </button>
        </div>
      </label>
      {#if !showPwd}
        <label class="field">
          <span>{t('confirmPwd')}</span>
          <input type="password" bind:value={confirmPassword} autocomplete="new-password" minlength="8" required />
        </label>
      {/if}
      <div>
        <button type="submit" class="primary" disabled={pwdBusy || !currentPassword || newPassword.length < 8 || (!showPwd && !confirmPassword)}>
          <Icon name="lock" size={15} /> {pwdBusy ? t('saving') : t('updatePwdBtn')}
        </button>
      </div>
    </form>
  </section>
</div>

<style>
  .node-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: 8px 14px; font-size: 12.5px; }
  .log-viewer {
    max-height: 360px; overflow-y: auto; padding: 10px 12px; border-radius: var(--radius-sm);
    background: var(--bg-inset); border: 1px solid var(--border-subtle); font-size: 11.5px; line-height: 1.5;
  }
  .log-line { white-space: pre-wrap; word-break: break-all; padding: 1px 0; }
  .log-line.warn { color: var(--warn); }
  .log-line.err { color: var(--err); }
  .pwd-wrap { position: relative; display: flex; align-items: center; }
  .pwd-wrap input { padding-right: 38px; width: 100%; }
  .eye-btn { position: absolute; right: 4px; padding: 4px; min-height: 28px; }
</style>

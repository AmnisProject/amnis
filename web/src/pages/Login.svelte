<!-- Copyright (c) 2026 Amnis Project | SPDX-License-Identifier: AGPL-3.0-only -->
<script lang="ts">
  import { api, APIError } from '../lib/api';
  import { getLang, setLang, t } from '../lib/i18n.svelte';
  import { cycleTheme, isDarkEffective } from '../lib/ui.svelte';
  import Icon, { type IconName } from '../components/Icon.svelte';
  import LogoMark from '../components/LogoMark.svelte';

  interface Props {
    version?: string;
    onSuccess: () => void;
  }

  let { version = '', onSuccess }: Props = $props();
  let password = $state('');
  let showPwd = $state(false);
  let busy = $state(false);
  let errorMsg = $state('');

  const themeIcon = $derived<IconName>(isDarkEffective() ? 'sun' : 'moon');

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    errorMsg = '';
    busy = true;
    try {
      await api.post('/api/v1/auth/login', { password });
      password = '';
      onSuccess();
    } catch (err) {
      errorMsg = err instanceof APIError ? err.message : 'Login failed';
    } finally {
      busy = false;
    }
  }
</script>

<main class="login-wrap">
  <div class="top-actions row">
    <button class="ghost sm" onclick={cycleTheme} aria-label="Switch theme">
      <Icon name={themeIcon} size={15} />
    </button>
    <button class="ghost sm mono" onclick={() => setLang(getLang() === 'en' ? 'ru' : 'en')}>
      {getLang().toUpperCase()}
    </button>
  </div>

  <div class="login-stack">
    <header class="login-hero">
      <LogoMark size={112} />
      <div class="row" style="gap: 8px; justify-content: center;">
        <h1>{t('loginTitle')}</h1>
        {#if version}<span class="badge accent mono">{version}</span>{/if}
      </div>
      <p class="muted login-sub">{t('loginSub')}</p>
    </header>

    <section class="card login-card stack">
      {#if errorMsg}
        <div class="alert err" role="alert">{errorMsg}</div>
      {/if}

    <form onsubmit={submit} class="stack" style="gap: 14px;">
      <label class="field">
        <span>{t('passwordPlaceholder')}</span>
        <div class="pwd-box">
          <!-- svelte-ignore a11y_autofocus -->
          <input
            type={showPwd ? 'text' : 'password'}
            bind:value={password}
            autocomplete="current-password"
            placeholder="••••••••"
            autofocus
            required
            minlength="8"
          />
          <button
            type="button"
            class="ghost sm pwd-toggle"
            aria-label="Toggle password visibility"
            onclick={() => (showPwd = !showPwd)}
          >
            <Icon name={showPwd ? 'eyeOff' : 'eye'} size={15} />
          </button>
        </div>
      </label>

      <button type="submit" class="primary" disabled={busy || password.length < 8}>
        <Icon name="lock" size={15} /> {busy ? t('signingIn') : t('loginBtn')}
      </button>
    </form>

    <div class="muted mono" style="font-size: 11.5px; text-align: center;">
      {t('loginResetHint')}
    </div>
      <div class="muted mono" style="font-size: 11px; text-align: center; opacity: 0.85;">
        GNU AGPL-3.0-only ·
        <a href="https://github.com/AmnisProject/amnis" target="_blank" rel="noopener noreferrer" style="color: inherit; text-decoration: underline;">Source Code</a>
      </div>
    </section>
  </div>
</main>

<style>
  .login-wrap {
    min-height: 100dvh;
    display: grid;
    place-items: center;
    padding: calc(24px + env(safe-area-inset-top, 0px)) max(16px, env(safe-area-inset-right, 0px)) calc(24px + env(safe-area-inset-bottom, 0px)) max(16px, env(safe-area-inset-left, 0px));
    position: relative;
  }
  @media (display-mode: standalone), (display-mode: fullscreen) {
    .login-wrap { min-height: 100vh; }
  }
  :global(html.pwa-standalone) .login-wrap { min-height: 100vh; }
  .top-actions { position: absolute; top: calc(14px + env(safe-area-inset-top, 0px)); right: max(16px, env(safe-area-inset-right, 0px)); }
  .login-stack {
    width: 100%;
    max-width: 400px;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 20px;
  }
  @media (max-width: 480px) {
    .login-stack { gap: 14px; }
    .login-hero { gap: 8px; }
  }
  .login-hero {
    display: flex;
    flex-direction: column;
    align-items: center;
    text-align: center;
    gap: 10px;
  }
  .login-hero h1 { margin: 0; font-size: 22px; letter-spacing: -0.01em; }
  .login-sub { margin: -4px 0 0; font-size: 13px; }
  .login-card { width: 100%; box-shadow: var(--shadow); }
  .pwd-box { position: relative; display: flex; align-items: center; }
  .pwd-box input { padding-right: 42px; }
  .pwd-toggle { position: absolute; right: 4px; min-height: 30px; padding: 4px 8px; }
</style>

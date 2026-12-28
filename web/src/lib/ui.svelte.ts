// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

import { api, APIError } from './api';
import type { UpdateCheckResponse } from './types';

export type ThemeMode = 'auto' | 'dark' | 'light';

export interface ToastItem {
  id: number;
  kind: 'ok' | 'err' | 'warn' | 'info';
  text: string;
}

export interface ConfirmRequest {
  title: string;
  message: string;
  confirmLabel?: string;
  danger?: boolean;
}

function readTheme(): ThemeMode {
  try {
    const v = localStorage.getItem('amnis_theme');
    if (v === 'dark' || v === 'light' || v === 'auto') return v;
  } catch {
    // ignore storage errors
  }
  return 'auto';
}

function syncThemeColorMeta(mode: ThemeMode): void {
  if (typeof document === 'undefined' || typeof window === 'undefined') return;
  const isLight =
    mode === 'light' ||
    (mode === 'auto' && window.matchMedia('(prefers-color-scheme: light)').matches);
  // Match --bg-card so iOS standalone status bar tint aligns seamlessly with the solid fixed header.
  const color = isLight ? '#ffffff' : '#16181d';
  document.querySelectorAll('meta[name="theme-color"]').forEach((el) => {
    el.setAttribute('content', color);
  });
}

function applyTheme(mode: ThemeMode, persist = true): void {
  if (typeof document !== 'undefined') {
    if (mode === 'auto') {
      delete document.documentElement.dataset.theme;
    } else {
      document.documentElement.dataset.theme = mode;
    }
  }
  syncThemeColorMeta(mode);
  if (!persist) return;
  try {
    localStorage.setItem('amnis_theme', mode);
  } catch {
    // ignore storage errors
  }
}

const initialTheme = readTheme();
let themeMode = $state<ThemeMode>(initialTheme);
if (typeof document !== 'undefined') {
  applyTheme(initialTheme, false);
  window.matchMedia?.('(prefers-color-scheme: light)').addEventListener?.('change', () => {
    if (themeMode === 'auto') syncThemeColorMeta('auto');
  });
}
let toasts = $state<ToastItem[]>([]);
let nextToastID = 1;

let activeConfirm = $state<(ConfirmRequest & { resolve: (v: boolean) => void }) | null>(null);

export const globalState = $state({
  paused: false,
  vpnActive: true,
  vpnLoaded: false,
  vpnIface: '',
  restartRequired: false,
});

export const updateState = $state<{
  checking: boolean;
  applying: boolean;
  restarting: boolean;
  dismissed: boolean;
  info: UpdateCheckResponse | null;
}>({
  checking: false,
  applying: false,
  restarting: false,
  dismissed: false,
  info: null,
});

export async function checkForUpdates(force = false): Promise<UpdateCheckResponse | null> {
  if (updateState.checking) return updateState.info;
  updateState.checking = true;
  if (force) updateState.dismissed = false;
  try {
    const res = await api.get<UpdateCheckResponse>(`/api/v1/update/check${force ? '?force=1' : ''}`);
    updateState.info = res;
    if (force && res.error) {
      toast.err(res.error);
    }
    return res;
  } catch (err) {
    if (force) {
      toast.err(err instanceof APIError ? err.message : 'Update check failed');
    }
    return null;
  } finally {
    updateState.checking = false;
  }
}

export async function applyUpdate(confirmReq: ConfirmRequest, targetVersion?: string): Promise<void> {
  if (updateState.applying || updateState.restarting) return;
  const ok = await confirmAction(confirmReq);
  if (!ok) return;

  updateState.applying = true;
  try {
    await api.post<{ status: string; version: string }>('/api/v1/update/apply', {
      version: targetVersion || updateState.info?.latest || '',
    });
    updateState.applying = false;
    updateState.restarting = true;
    waitForReconnectAndReload();
  } catch (err) {
    updateState.applying = false;
    toast.err(err instanceof APIError ? err.message : 'Update failed');
  }
}

function waitForReconnectAndReload(): void {
  const deadline = Date.now() + 45000;
  const poll = async () => {
    try {
      const res = await fetch('/api/v1/auth/me', { credentials: 'same-origin', cache: 'no-store' });
      if (res.ok) {
        window.location.reload();
        return;
      }
    } catch {
      // daemon restarting
    }
    if (Date.now() < deadline) {
      window.setTimeout(() => void poll(), 1800);
    } else {
      updateState.restarting = false;
      toast.warn('Reconnect timed out — please reload the page manually.');
    }
  };
  window.setTimeout(() => void poll(), 2200);
}

export function getTheme(): ThemeMode {
  return themeMode;
}

export function isDarkEffective(): boolean {
  if (themeMode === 'dark') return true;
  if (themeMode === 'light') return false;
  return !window.matchMedia('(prefers-color-scheme: light)').matches;
}

export function cycleTheme(): void {
  const next: ThemeMode = isDarkEffective() ? 'light' : 'dark';
  themeMode = next;
  applyTheme(next);
}

export function getToasts(): ToastItem[] {
  return toasts;
}

export function dismissToast(id: number): void {
  toasts = toasts.filter((t) => t.id !== id);
}

function pushToast(kind: ToastItem['kind'], text: string, ttlMs = 3600): void {
  const id = nextToastID++;
  toasts = [...toasts.slice(-3), { id, kind, text }];
  window.setTimeout(() => dismissToast(id), ttlMs);
}

export const toast = {
  ok: (text: string) => pushToast('ok', text),
  err: (text: string) => pushToast('err', text, 5200),
  warn: (text: string) => pushToast('warn', text, 4400),
  info: (text: string) => pushToast('info', text),
};

export function getConfirm(): (ConfirmRequest & { resolve: (v: boolean) => void }) | null {
  return activeConfirm;
}

export function confirmAction(req: ConfirmRequest): Promise<boolean> {
  return new Promise((resolve) => {
    activeConfirm = { ...req, resolve };
  });
}

export function resolveConfirm(accepted: boolean): void {
  if (!activeConfirm) return;
  const res = activeConfirm.resolve;
  activeConfirm = null;
  res(accepted);
}

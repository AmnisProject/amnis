// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

export class APIError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

type UnauthorizedHandler = () => void;
let onUnauthorized: UnauthorizedHandler | null = null;

export function setUnauthorizedHandler(fn: UnauthorizedHandler | null): void {
  onUnauthorized = fn;
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = {};
  if (method !== 'GET' && method !== 'HEAD') {
    headers['X-Amnis-CSRF'] = '1';
  }
  if (body !== undefined) {
    headers['Content-Type'] = 'application/json';
  }

  const res = await fetch(path, {
    method,
    credentials: 'same-origin',
    headers,
    body: body !== undefined ? JSON.stringify(body) : undefined,
  });

  if (!res.ok) {
    let msg = `HTTP ${res.status}`;
    try {
      const data = (await res.json()) as { error?: string };
      if (data.error) msg = data.error;
    } catch {
      // keep fallback HTTP status message
    }
    if (res.status === 401 && !path.startsWith('/api/v1/auth/') && onUnauthorized) {
      onUnauthorized();
    }
    throw new APIError(res.status, msg);
  }

  return (await res.json()) as T;
}

export const api = {
  get: <T>(path: string) => request<T>('GET', path),
  post: <T>(path: string, body?: unknown) => request<T>('POST', path, body),
  put: <T>(path: string, body?: unknown) => request<T>('PUT', path, body),
  del: <T>(path: string, body?: unknown) => request<T>('DELETE', path, body),
};

export function formatBytes(n: number): string {
  if (!n || n < 0) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let idx = 0;
  let val = n;
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024;
    idx++;
  }
  return `${val.toFixed(val >= 100 || idx === 0 ? 0 : 1)} ${units[idx]}`;
}

export function formatRate(bytesPerSec: number): string {
  if (!bytesPerSec || bytesPerSec <= 0) return '0 B/s';
  return `${formatBytes(bytesPerSec)}/s`;
}

export function formatDurationSec(sec: number): string {
  if (!sec || sec < 0) return '0s';
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  const s = Math.floor(sec % 60);
  if (d > 0) return `${d}d ${h}h`;
  if (h > 0) return `${h}h ${m}m`;
  if (m > 0) return `${m}m ${s}s`;
  return `${s}s`;
}

export function extractRootDomain(fqdn: string): string {
  const clean = fqdn.trim().toLowerCase().replace(/\.$/, '');
  const parts = clean.split('.').filter(Boolean);
  if (parts.length <= 2) return clean;
  const last2 = `${parts[parts.length - 2]}.${parts[parts.length - 1]}`;
  const multiTLD = new Set(['co.uk', 'com.au', 'co.jp', 'com.br', 'com.tr', 'org.uk', 'net.au', 'co.kr']);
  if (multiTLD.has(last2) && parts.length >= 3) {
    return parts.slice(-3).join('.');
  }
  return last2;
}

export async function waitForReconnect(attempts = 16, delayMs = 900): Promise<boolean> {
  for (let i = 0; i < attempts; i++) {
    await new Promise((r) => window.setTimeout(r, delayMs));
    try {
      const probe = await fetch('/api/v1/auth/me', { credentials: 'same-origin' });
      if (probe.ok) return true;
    } catch {
      // waiting for daemon restart
    }
  }
  return false;
}

export function safeExternalUrl(raw?: string, fallback = 'https://github.com/AmnisProject/amnis'): string {
  const trimmed = (raw ?? '').trim();
  if (!trimmed) return fallback;
  try {
    const u = new URL(trimmed);
    if (u.protocol === 'https:' || u.protocol === 'http:') return u.toString();
  } catch {
    // invalid URL -> fallback
  }
  return fallback;
}

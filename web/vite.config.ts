// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

import { defineConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import { readdirSync, readFileSync, statSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { gzipSync } from 'node:zlib';

const MAX_GZIP_BUDGET_BYTES = 150 * 1024;

function precompressAndBudget() {
  return {
    name: 'amnis-precompress-and-budget',
    closeBundle() {
      const distDir = join(process.cwd(), 'dist');
      let totalGzip = 0;

      const walk = (dir: string) => {
        for (const entry of readdirSync(dir)) {
          const full = join(dir, entry);
          const st = statSync(full);
          if (st.isDirectory()) {
            walk(full);
            continue;
          }
          if (!/\.(html|js|css|svg|webmanifest)$/.test(entry)) continue;
          const gz = gzipSync(readFileSync(full), { level: 9 });
          writeFileSync(`${full}.gz`, gz);
          totalGzip += gz.length;
        }
      };

      walk(distDir);
      const kb = (totalGzip / 1024).toFixed(1);
      console.log(`[amnis-webui] total gzipped bundle: ${kb} KB (budget: 150.0 KB)`);
      if (totalGzip > MAX_GZIP_BUDGET_BYTES) {
        throw new Error(`WebUI gzipped bundle (${kb} KB) exceeds 150 KB router budget`);
      }
    },
  };
}

export default defineConfig({
  plugins: [svelte(), precompressAndBudget()],
  build: {
    target: 'es2022',
    outDir: 'dist',
    emptyOutDir: true,
    sourcemap: false,
    cssCodeSplit: false,
    assetsInlineLimit: 4096,
  },
  server: {
    proxy: {
      '/api': 'http://127.0.0.1:9780',
    },
  },
});

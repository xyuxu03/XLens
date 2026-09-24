import fs from 'node:fs';
import path from 'node:path';
import type { Plugin, ResolvedConfig } from 'vite';
import { getIcons } from '@iconify/utils';
import type { IconifyJSON } from '@iconify/types';

/**
 * Offline Iconify bundler.
 *
 * The console renders menu/theme icons through `@iconify/vue`'s `<Icon>`, which
 * by default fetches each collection from the Iconify CDN at runtime. The
 * backend ships a strict CSP (`connect-src 'self'`, audit P2-1) that blocks
 * those requests, and a security scanner is often air-gapped anyway.
 *
 * This plugin scans the source for `prefix:name` icon references, extracts
 * only the used glyphs from `@iconify/json` at build time, and exposes them
 * via the `virtual:xlens-icons` module. The app imports that module once and
 * calls `addCollection`, so `<Icon>` resolves offline — no CDN, no CSP
 * relaxation, and only the icons actually used ship in the bundle.
 */

const VIRTUAL_ID = 'virtual:xlens-icons';
const RESOLVED_ID = '\0' + VIRTUAL_ID;

// Collections we bundle. Keep the list short — each one is read from
// @iconify/json at build time. Add a prefix here when a new collection is used.
const COLLECTIONS = ['mdi', 'line-md', 'material-symbols', 'majesticons', 'ph', 'ant-design', 'heroicons'] as const;

// Match `prefix:name` where prefix is a known collection. The leading class
// avoids matching inside URLs and similar.
const ICON_RE = new RegExp(
  `(?:^|["'\\\`\\s,:(=])(${COLLECTIONS.join('|')}):([a-z0-9-]+)\\b`,
  'g'
);

function scanDir(dir: string, used: Map<string, Set<string>>) {
  if (!fs.existsSync(dir)) return;
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (entry.name === 'node_modules' || entry.name === 'dist') continue;
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      scanDir(full, used);
    } else if (/\.(vue|ts|tsx|js)$/.test(entry.name)) {
      const text = fs.readFileSync(full, 'utf8');
      let m: RegExpExecArray | null;
      ICON_RE.lastIndex = 0;
      while ((m = ICON_RE.exec(text)) !== null) {
        const [, prefix, name] = m;
        if (!used.has(prefix)) used.set(prefix, new Set());
        used.get(prefix)!.add(name);
      }
    }
  }
}

function loadCollection(prefix: string): IconifyJSON | null {
  try {
    // eslint-disable-next-line @typescript-eslint/no-require-imports
    return require(`@iconify/json/json/${prefix}.json`) as IconifyJSON;
  } catch {
    return null;
  }
}

export function iconifyOfflinePlugin(): Plugin {
  let config: ResolvedConfig;

  return {
    name: 'xlens:iconify-offline',
    enforce: 'pre',
    configResolved(c) {
      config = c;
    },
    resolveId(id) {
      if (id === VIRTUAL_ID) return RESOLVED_ID;
    },
    load(id) {
      if (id !== RESOLVED_ID) return;
      const root = config.root;
      const used = new Map<string, Set<string>>();
      scanDir(path.join(root, 'src'), used);
      scanDir(path.join(root, 'build'), used);

      // The default menu icon comes from an env var (VITE_MENU_ICON), not a
      // source literal, so the scanner misses it. Fold it in explicitly so any
      // icon-less route/breadcrumb fallback stays offline too.
      const env = config.env as Record<string, string | undefined>;
      const menuIcon = env.VITE_MENU_ICON;
      if (menuIcon) {
        const [p, n] = menuIcon.split(':');
        if (p && n && COLLECTIONS.includes(p as (typeof COLLECTIONS)[number])) {
          if (!used.has(p)) used.set(p, new Set());
          used.get(p)!.add(n);
        }
      }

      const subsets: IconifyJSON[] = [];
      const missing: string[] = [];
      for (const prefix of COLLECTIONS) {
        const names = used.get(prefix);
        if (!names || names.size === 0) continue;
        const full = loadCollection(prefix);
        if (!full) {
          missing.push(prefix);
          continue;
        }
        const subset = getIcons(full, [...names]);
        if (subset) subsets.push(subset);
      }
      if (missing.length) {
        console.warn(`[xlens:iconify] missing @iconify/json collections: ${missing.join(', ')}`);
      }

      const total = subsets.reduce((n, s) => n + Object.keys(s.icons || {}).length, 0);
      console.log(`[xlens:iconify] bundled ${total} icons across ${subsets.length} collections`);

      // Serialize once; the app does `addCollection` for each entry.
      const payload = JSON.stringify(subsets);
      return `export default ${payload}`;
    }
  };
}

import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';

import config from '../../vite.config.js';

describe('vite dev server', () => {
  it('injects the panel version from internal/config', () => {
    const version = readFileSync(resolve(process.cwd(), '../internal/config/version'), 'utf8');
    const plugin = config.plugins?.find(
      (p) => !!p && 'name' in p && p.name === 'xui-inject-base-path',
    ) as unknown as { transformIndexHtml: (html: string) => string };

    expect(plugin.transformIndexHtml('<head></head>')).toContain(
      `window.X_UI_CUR_VER="${version.trim()}"`,
    );
  });

  it.each(['/auth/oidc/config', '/secret/auth/oidc/login', '/me', '/secret/me/data'])(
    'proxies %s to the backend',
    (url) => {
      const patterns = Object.keys(config.server?.proxy ?? {});

      expect(patterns.filter((p) => new RegExp(p).test(url))).not.toEqual([]);
    },
  );
});

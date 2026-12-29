import { describe, expect, it } from 'vitest';

import { XraySettingsValueSchema } from '@/schemas/xray';

describe('XraySettingsValueSchema keys it does not know', () => {
  it('keeps them on rules, balancers and DNS objects', () => {
    const template = {
      routing: {
        rules: [
          {
            type: 'field',
            inboundTag: ['in-443-tcp'],
            source: ['10.0.0.0/8'],
            domains: ['example.com'],
            outboundTag: 'blocked',
            webhook: { url: 'https://hook.example', extra: 1 },
          },
        ],
        balancers: [
          {
            tag: 'b',
            selector: ['a'],
            extra: 1,
            strategy: {
              type: 'leastLoad',
              extra: 2,
              settings: { extra: 3, costs: [{ regexp: false, match: 'a', value: 1, extra: 4 }] },
            },
          },
        ],
      },
      dns: {
        extra: 1,
        queryStrategy: 'UseIP',
        disableCache: false,
        disableFallback: false,
        disableFallbackIfMatch: false,
        enableParallelQuery: false,
        useSystemHosts: false,
        serveStale: false,
        serveExpiredTTL: 0,
        servers: [{ address: '1.1.1.1', port: 53, timeoutMs: 4000, extra: 2 }],
      },
    };

    expect(XraySettingsValueSchema.parse(template)).toEqual(template);
  });

  it('still renames the legacy expectIPs instead of keeping both spellings', () => {
    const parsed = XraySettingsValueSchema.parse({
      dns: { servers: [{ address: '1.1.1.1', expectIPs: ['geoip:cn'] }] },
    });

    expect(parsed.dns?.servers?.[0]).toEqual({
      address: '1.1.1.1',
      port: 53,
      timeoutMs: 4000,
      expectedIPs: ['geoip:cn'],
    });
  });
});

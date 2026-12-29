import { describe, expect, it } from 'vitest';

import { inboundFromDb } from '@/lib/xray/inbound-from-db';
import { genAllLinks, genInboundLinks, getInboundClients } from '@/lib/xray/inbound-link';
import { canEnableTlsFlow } from '@/lib/xray/protocol-capabilities';

const FALLBACK_HOST = 'panel.example.test';

const BASE_DB_FIELDS = {
  port: 12345,
  listen: '',
  tag: '',
  remark: 'unit',
  enable: true,
  expiryTime: 0,
  up: 0,
  down: 0,
  total: 0,
  sniffing: '',
};

describe('inboundFromDb', () => {
  it('coerces JSON-string settings into a parsed object', () => {
    const raw = {
      ...BASE_DB_FIELDS,
      protocol: 'vless',
      settings: JSON.stringify({
        clients: [{ id: 'abc', email: 'a@test', flow: '' }],
        decryption: 'none',
      }),
      streamSettings: JSON.stringify({ network: 'tcp', security: 'none' }),
    };
    const inbound = inboundFromDb(raw);
    expect(inbound.protocol).toBe('vless');
    expect(inbound.port).toBe(12345);
    expect((inbound.settings as { decryption?: string }).decryption).toBe('none');
    expect((inbound.streamSettings as { network?: string })?.network).toBe('tcp');
  });

  it('fills schema defaults onto partial object settings', () => {
    const settings = { clients: [], decryption: 'none' };
    const raw = {
      ...BASE_DB_FIELDS,
      protocol: 'vless',
      settings,
      streamSettings: { network: 'ws', security: 'tls' },
    };
    const inbound = inboundFromDb(raw);
    // encryption/fallbacks defaulted by schema, original settings ref not preserved
    expect(inbound.settings).not.toBe(settings);
    expect((inbound.settings as { encryption?: string }).encryption).toBe('none');
    expect((inbound.streamSettings as { security?: string })?.security).toBe('tls');
  });

  it('returns schema-default settings for missing/empty fields without throwing', () => {
    const raw = {
      ...BASE_DB_FIELDS,
      protocol: 'vless',
      settings: '',
      streamSettings: '',
      sniffing: '',
    };
    const inbound = inboundFromDb(raw);
    expect(inbound.settings).toEqual(expect.objectContaining({ clients: [] }));
    expect(inbound.streamSettings).toEqual({});
    expect(inbound.sniffing).toEqual({});
  });

  it('feeds genInboundLinks for vless without throwing', () => {
    const raw = {
      ...BASE_DB_FIELDS,
      protocol: 'vless',
      settings: {
        clients: [{ id: '8c14d6f7-2e3b-4a91-9d24-3f7a6b8c1e02', email: 'alice@test', flow: '' }],
        decryption: 'none',
      },
      streamSettings: { network: 'tcp', security: 'none' },
    };
    const inbound = inboundFromDb(raw);
    const links = genInboundLinks({
      inbound,
      remark: 'unit',
      fallbackHostname: FALLBACK_HOST,
    });
    expect(links).toContain('vless://');
    expect(links).toContain('encryption=none');
  });

  it('feeds genAllLinks per client', () => {
    const raw = {
      ...BASE_DB_FIELDS,
      protocol: 'vless',
      settings: {
        clients: [
          { id: '8c14d6f7-2e3b-4a91-9d24-3f7a6b8c1e02', email: 'one@test' },
          { id: '1f2e3d4c-5b6a-4879-8a9b-0c1d2e3f4a5b', email: 'two@test' },
        ],
        decryption: 'none',
      },
      streamSettings: {
        network: 'tcp',
        security: 'tls',
        tlsSettings: { serverName: 'example.test' },
      },
    };
    const inbound = inboundFromDb(raw);
    const entries = genAllLinks({
      inbound,
      remark: 'vless',
      client: { id: '8c14d6f7-2e3b-4a91-9d24-3f7a6b8c1e02', email: 'one@test' },
      fallbackHostname: FALLBACK_HOST,
    });
    expect(entries.length).toBeGreaterThan(0);
    expect(entries[0].link).toContain('vless://8c14d6f7-2e3b-4a91-9d24-3f7a6b8c1e02@');
  });
});

describe('protocol-capability helpers with raw coerced shapes', () => {
  it('canEnableTlsFlow gates on vless + tcp + tls/reality', () => {
    expect(
      canEnableTlsFlow({
        protocol: 'vless',
        streamSettings: { network: 'tcp', security: 'tls' },
      }),
    ).toBe(true);
    expect(
      canEnableTlsFlow({
        protocol: 'vless',
        streamSettings: { network: 'ws', security: 'tls' },
      }),
    ).toBe(false);
  });

  it('canEnableTlsFlow allows vless + xhttp when vlessenc encryption is set', () => {
    const enc = 'mlkem768x25519plus.native.0rtt.G3cdPSd1-NnlpTbWNSM5vHsT5VNzWfFzYSKwbUMnV1Y';
    const dec = 'mlkem768x25519plus.native.600s.mMFxPe7lz5xoq2qBk22cQYefu5fpc_2dGR8lMOKem0E';
    // XHTTP + a real (generated) encryption value → Vision flow allowed.
    expect(
      canEnableTlsFlow({
        protocol: 'vless',
        settings: { encryption: enc },
        streamSettings: { network: 'xhttp', security: 'none' },
      }),
    ).toBe(true);
    // decryption alone (server-side value) is enough on XHTTP.
    expect(
      canEnableTlsFlow({
        protocol: 'vless',
        settings: { decryption: dec, encryption: 'none' },
        streamSettings: { network: 'xhttp', security: 'none' },
      }),
    ).toBe(true);
    // No encryption → stays gated off.
    expect(
      canEnableTlsFlow({
        protocol: 'vless',
        settings: { encryption: 'none' },
        streamSettings: { network: 'xhttp', security: 'none' },
      }),
    ).toBe(false);
    // xray-core runs Vision inside VLESS encryption on any transport, RAW and WS included,
    // but XDRIVE, which refuses a flow since 26.10.17 (#7182).
    for (const network of ['tcp', 'ws', 'grpc']) {
      expect(
        canEnableTlsFlow({
          protocol: 'vless',
          settings: { decryption: dec, encryption: enc },
          streamSettings: { network, security: 'none' },
        }),
      ).toBe(true);
    }
    expect(
      canEnableTlsFlow({
        protocol: 'vless',
        settings: { decryption: dec, encryption: enc },
        streamSettings: { network: 'xdrive', security: 'none' },
      }),
    ).toBe(false);
    expect(
      canEnableTlsFlow({
        protocol: 'vless',
        settings: { encryption: 'none' },
        streamSettings: { network: 'ws', security: 'tls' },
      }),
    ).toBe(false);
  });
});

describe('getInboundClients with schema-shaped inbound', () => {
  it('returns the clients array for vless', () => {
    const inbound = inboundFromDb({
      ...BASE_DB_FIELDS,
      protocol: 'vless',
      settings: { clients: [{ id: 'x', email: 'e@test' }], decryption: 'none' },
      streamSettings: { network: 'tcp', security: 'none' },
    });
    expect(getInboundClients(inbound)).toHaveLength(1);
  });
});

// Links are built from this result: one odd field must not replace the whole block.
describe('inboundFromDb with out-of-schema stream fields', () => {
  const load = (streamSettings: Record<string, unknown>) =>
    inboundFromDb({
      port: 443,
      listen: '',
      protocol: 'vless',
      settings: { clients: [] },
      streamSettings,
      sniffing: {},
    }).streamSettings as unknown as Record<string, Record<string, unknown>>;

  it('accepts numbers for the xhttp range fields', () => {
    const { xhttpSettings } = load({
      network: 'xhttp',
      security: 'none',
      xhttpSettings: {
        path: '/secret',
        scMaxEachPostBytes: 2000000,
        scMinPostsIntervalMs: 50,
        xPaddingBytes: 500,
        sessionIDLength: 8,
        scStreamUpServerSecs: 40,
        xmux: { maxConcurrency: 4, hMaxRequestTimes: 700, hMaxReusableSecs: 900 },
      },
    });

    expect(xhttpSettings).toMatchObject({
      path: '/secret',
      scMaxEachPostBytes: '2000000',
      scMinPostsIntervalMs: '50',
      xPaddingBytes: '500',
      sessionIDLength: '8',
      scStreamUpServerSecs: '40',
      xmux: { maxConcurrency: '4', hMaxRequestTimes: '700', hMaxReusableSecs: '900' },
    });
  });

  it('keeps the stored transport values when another field is invalid', () => {
    const { xhttpSettings } = load({
      network: 'xhttp',
      security: 'none',
      xhttpSettings: {
        path: '/secret',
        host: null,
        noSSEHeader: 'yes',
        scMaxEachPostBytes: 2000000,
        sessionKey: 'sid',
      },
    });

    expect(xhttpSettings).toMatchObject({
      path: '/secret',
      host: '',
      scMaxEachPostBytes: '2000000',
      sessionIDKey: 'sid',
    });
  });

  it('keeps the stored security values when another field is invalid', () => {
    const { realitySettings } = load({
      network: 'tcp',
      security: 'reality',
      tcpSettings: {},
      realitySettings: {
        xver: 'x',
        dest: 'example.com:443',
        serverNames: 'example.com',
        shortIds: ['abcd'],
        settings: { publicKey: 'pub' },
      },
    });

    expect(realitySettings).toMatchObject({
      target: 'example.com:443',
      serverNames: [],
      shortIds: ['abcd'],
      settings: { publicKey: 'pub', fingerprint: 'chrome', spiderX: '/' },
    });
  });
});

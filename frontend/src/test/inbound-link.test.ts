/// <reference types="vite/client" />
import { describe, expect, it } from 'vitest';

import {
  genAllLinks,
  genInboundLinks,
  applyVlessRoute,
  genVlessLink,
  isPostQuantumLink,
  resolveAddr,
} from '@/lib/xray/inbound-link';
import { type DbInboundLike, inboundFromDb } from '@/lib/xray/inbound-from-db';
import { InboundSchema } from '@/schemas/api/inbound';
import type { FinalMaskStreamSettings } from '@/schemas/protocols/stream/finalmask';

// Snapshot baseline for the share-link generators. Snapshots were locked
// at the close of the legacy class migration — at that point each
// generator was verified byte-equal to the corresponding legacy Inbound
// class method. Future drift past this baseline is a regression.

const fullFixtures = import.meta.glob<unknown>('./golden/fixtures/inbound-full/*.json', {
  eager: true,
  import: 'default',
});

function fixtureName(path: string): string {
  const file = path.split('/').pop() ?? path;
  return file.replace(/\.json$/, '');
}

function fixturesForProtocol(protocol: string): Array<[string, Record<string, unknown>]> {
  return Object.entries(fullFixtures)
    .filter(([, raw]) => (raw as { protocol?: string }).protocol === protocol)
    .map(([path, raw]): [string, Record<string, unknown>] => [
      fixtureName(path),
      raw as Record<string, unknown>,
    ])
    .sort(([a], [b]) => a.localeCompare(b));
}

describe('genVlessLink', () => {
  const fixtures = fixturesForProtocol('vless');
  expect(fixtures.length, 'need at least one vless full-inbound fixture').toBeGreaterThan(0);

  it('enables X25519MLKEM768 in REALITY share links', () => {
    const entry = fixtures.find(([name]) => name === 'vless-tcp-reality');
    expect(entry, 'need a VLESS REALITY fixture').toBeDefined();
    const [, raw] = entry!;
    const typed = InboundSchema.parse(raw);
    const client = (raw as { settings: { clients: Array<{ id: string }> } }).settings.clients[0];

    const link = genVlessLink({
      inbound: typed,
      address: 'example.test',
      clientId: client.id,
    });

    expect(new URL(link).searchParams.get('support-x25519mlkem768')).toBe('true');
  });

  for (const [name, raw] of fixtures) {
    it(`${name}: byte-stable`, () => {
      const typed = InboundSchema.parse(raw);
      const settings = (raw as { settings: { clients: Array<{ id: string; flow?: string }> } })
        .settings;
      const client = settings.clients[0];

      const link = genVlessLink({
        inbound: typed,
        address: 'example.test',
        port: typed.port,
        forceTls: 'same',
        remark: 'parity-test',
        clientId: client.id,
        flow: client.flow as never,
        externalProxy: null,
      });
      expect(link).toMatchSnapshot();
    });
  }
});

describe('XDRIVE share links', () => {
  // No client reads an xdrive link, and one carrying the storage secrets would print
  // them into every QR code; mirrors the Go generator, which emits none either.
  it('emits no link for an XDRIVE stream', () => {
    const [, raw] = fixturesForProtocol('vless').find(([name]) => name === 'vless-ws-tls')!;
    const inbound = InboundSchema.parse({
      ...raw,
      streamSettings: {
        network: 'xdrive',
        security: 'none',
        xdriveSettings: { service: 'local', remoteFolder: '/srv/xdrive' },
      },
    });
    const client = (raw as { settings: { clients: Array<{ id: string; email: string }> } }).settings
      .clients[0];

    const entries = genAllLinks({ inbound, client, fallbackHostname: 'panel.example.test' });

    expect(entries.map((e) => e.link)).toEqual(['']);
  });
});

describe('applyVlessRoute', () => {
  const id = '11111111-2222-4333-8444-555555555555';
  it('encodes a single value into the 3rd group and no-ops on invalid input', () => {
    expect(applyVlessRoute(id, '443')).toBe('11111111-2222-01bb-8444-555555555555');
    expect(applyVlessRoute(id, '53')).toBe('11111111-2222-0035-8444-555555555555');
    expect(applyVlessRoute(id, '0')).toBe('11111111-2222-0000-8444-555555555555');
    expect(applyVlessRoute(id, '65535')).toBe('11111111-2222-ffff-8444-555555555555');
    expect(applyVlessRoute(id, '')).toBe(id);
    expect(applyVlessRoute(id, undefined)).toBe(id);
    expect(applyVlessRoute(id, '70000')).toBe(id);
    expect(applyVlessRoute(id, '53,443')).toBe(id);
    expect(applyVlessRoute(id, 'abc')).toBe(id);
    expect(applyVlessRoute('short', '443')).toBe('short');
  });
});

describe('genVlessLink vlessRoute', () => {
  const [, raw] = fixturesForProtocol('vless')[0];
  const typed = InboundSchema.parse(raw);

  it('bakes a host route value into the link UUID 3rd group', () => {
    const link = genVlessLink({
      inbound: typed,
      address: 'example.test',
      port: typed.port,
      forceTls: 'same',
      remark: 'r',
      clientId: '11111111-2222-4333-8444-555555555555',
      flow: '' as never,
      externalProxy: {
        forceTls: 'same',
        dest: 'example.test',
        port: typed.port,
        remark: '',
        vlessRoute: '443',
      },
    });
    expect(link).toContain('vless://11111111-2222-01bb-8444-555555555555@');
  });

  it('leaves the UUID unchanged when no route is set', () => {
    const link = genVlessLink({
      inbound: typed,
      address: 'example.test',
      port: typed.port,
      forceTls: 'same',
      remark: 'r',
      clientId: '11111111-2222-4333-8444-555555555555',
      flow: '' as never,
      externalProxy: null,
    });
    expect(link).toContain('vless://11111111-2222-4333-8444-555555555555@');
  });
});

describe('genVlessLink TCP fragment finalmask compatibility', () => {
  const [, raw] = fixturesForProtocol('vless')[0];
  const baseInbound = InboundSchema.parse(raw);
  const clientId = (raw as { settings: { clients: Array<{ id: string }> } }).settings.clients[0].id;

  function linkFor(finalmask: FinalMaskStreamSettings): string {
    if (!baseInbound.streamSettings) throw new Error('fixture needs stream settings');
    baseInbound.streamSettings.finalmask = finalmask;

    return genVlessLink({
      inbound: baseInbound,
      address: 'example.test',
      port: baseInbound.port,
      clientId,
    });
  }

  function finalmaskFrom(link: string): Record<string, unknown> {
    const encoded = new URL(link).searchParams.get('fm');
    if (!encoded) throw new Error('link needs an fm parameter');
    return JSON.parse(encoded) as Record<string, unknown>;
  }

  it('emits the final configured length and delay for legacy clients', () => {
    const finalmask: FinalMaskStreamSettings = {
      tcp: [
        {
          type: 'fragment',
          settings: {
            packets: 'tlshello',
            lengths: ['5-10', '10-15', '15-20', '20-25', '25-30'],
            delays: ['10-20', '5-20', '5-25', '15-25', '10-30'],
            maxSplit: '10-15',
          },
        },
      ],
      udp: [],
    };
    const tcpMasks = finalmask.tcp;
    const fragmentSettings = finalmask.tcp[0].settings;
    const lengths = fragmentSettings?.lengths;
    const delays = fragmentSettings?.delays;
    const before = structuredClone(finalmask);

    const exported = finalmaskFrom(linkFor(finalmask));
    const fragment = (exported.tcp as Array<{ settings: Record<string, unknown> }>)[0].settings;

    expect(fragment).toEqual({
      packets: 'tlshello',
      lengths: ['5-10', '10-15', '15-20', '20-25', '25-30'],
      delays: ['10-20', '5-20', '5-25', '15-25', '10-30'],
      maxSplit: '10-15',
      length: '25-30',
      delay: '10-30',
    });
    expect(finalmask).toEqual(before);
    expect(finalmask.tcp).toBe(tcpMasks);
    expect(finalmask.tcp[0].settings).toBe(fragmentSettings);
    expect(fragmentSettings?.lengths).toBe(lengths);
    expect(fragmentSettings?.delays).toBe(delays);
  });

  it('preserves explicit legacy fields and does not add them to other masks', () => {
    const finalmask: FinalMaskStreamSettings = {
      tcp: [
        {
          type: 'fragment',
          settings: {
            length: '40-50',
            delay: '3-4',
            lengths: ['5-10', '25-30'],
            delays: ['10-20', '10-30'],
          },
        },
        { type: 'sudoku', settings: { lengths: ['5-10'], delays: ['10-20'] } },
      ],
      udp: [{ type: 'noise', settings: { lengths: ['5-10'], delays: ['10-20'] } }],
    };

    const exported = finalmaskFrom(linkFor(finalmask));

    expect(exported).toEqual(finalmask);
  });

  // xray-core 26.10.21's filter screens the listener's own source IPs; a client core older than
  // it refuses the unknown type, and the lists would hand clients the server's IP policy.
  it('leaves the inbound-only filter mask out of the link', () => {
    const exported = finalmaskFrom(
      linkFor({
        tcp: [{ type: 'filter', settings: { allowedSourceIPs: ['10.0.0.0/8'] } }],
        udp: [
          { type: 'filter', settings: { blockedSourceIPs: ['geoip:cn'] } },
          { type: 'salamander', settings: { password: 'p' } },
        ],
      }),
    );

    expect(exported).toEqual({ udp: [{ type: 'salamander', settings: { password: 'p' } }] });
  });

  it('exports a stored UDP-only finalmask whose empty tcp list was dropped on save', () => {
    const udpOnly = { udp: [{ type: 'salamander', settings: { password: 'p' } }] };
    const inbound = inboundFromDb({
      ...(raw as unknown as DbInboundLike),
      streamSettings: { ...(raw.streamSettings as Record<string, unknown>), finalmask: udpOnly },
    });

    const link = genVlessLink({ inbound, address: 'example.test', port: inbound.port, clientId });

    expect(finalmaskFrom(link)).toEqual(udpOnly);
  });

  it('does not create empty legacy values or search before a mixed-type last entry', () => {
    const finalmask: FinalMaskStreamSettings = {
      tcp: [
        { type: 'fragment', settings: { packets: 'tlshello', lengths: [], delays: [] } },
        {
          type: 'fragment',
          settings: { packets: 'tlshello', lengths: ['5-10', 25], delays: ['10-20', null] },
        },
        { type: 'fragment', settings: { lengths: [' '], delays: ['\t'] } },
      ],
      udp: [],
    };

    const exported = finalmaskFrom(linkFor(finalmask));
    const [emptyRanges, mixedRanges, blankRanges] = exported.tcp as Array<{
      settings: Record<string, unknown>;
    }>;

    expect(emptyRanges.settings).not.toHaveProperty('length');
    expect(emptyRanges.settings).not.toHaveProperty('delay');
    expect(mixedRanges.settings).not.toHaveProperty('length');
    expect(mixedRanges.settings).not.toHaveProperty('delay');
    expect(blankRanges.settings).not.toHaveProperty('length');
    expect(blankRanges.settings).not.toHaveProperty('delay');
  });
});

describe('resolveAddr precedence', () => {
  const baseInbound = {
    listen: '',
    port: 443,
    protocol: 'vless' as const,
  };

  it('prefers hostOverride over listen and fallback', () => {
    expect(
      resolveAddr(
        { ...baseInbound, listen: '10.0.0.1' } as never,
        'cdn.example.test',
        'fallback.test',
      ),
    ).toBe('cdn.example.test');
  });

  it('uses listen when override is empty and listen is explicit', () => {
    expect(resolveAddr({ ...baseInbound, listen: '10.0.0.1' } as never, '', 'fallback.test')).toBe(
      '10.0.0.1',
    );
  });

  it('skips listen when it is 0.0.0.0 and falls through to fallbackHostname', () => {
    expect(resolveAddr({ ...baseInbound, listen: '0.0.0.0' } as never, '', 'fallback.test')).toBe(
      'fallback.test',
    );
  });

  it('skips a unix socket path listen and falls through to fallbackHostname', () => {
    expect(
      resolveAddr({ ...baseInbound, listen: '/run/xray/in.sock' } as never, '', 'fallback.test'),
    ).toBe('fallback.test');
    expect(
      resolveAddr({ ...baseInbound, listen: '@xray-abstract' } as never, '', 'fallback.test'),
    ).toBe('fallback.test');
  });

  it('falls through to fallbackHostname when listen is empty', () => {
    expect(resolveAddr(baseInbound as never, '', 'fallback.test')).toBe('fallback.test');
  });

  it('uses listen strategy with a shareable IPv6 listen before node override', () => {
    expect(
      resolveAddr(
        {
          ...baseInbound,
          listen: '[2001:db8::1]',
          shareAddrStrategy: 'listen',
          shareAddr: '',
        } as never,
        'node.example.test',
        'fallback.test',
      ),
    ).toBe('[2001:db8::1]');
  });

  it('uses listen strategy to prefer listen and fall back to node override', () => {
    expect(
      resolveAddr(
        { ...baseInbound, listen: '10.0.0.1', shareAddrStrategy: 'listen', shareAddr: '' } as never,
        'node.example.test',
        'fallback.test',
      ),
    ).toBe('10.0.0.1');
    expect(
      resolveAddr(
        { ...baseInbound, listen: '0.0.0.0', shareAddrStrategy: 'listen', shareAddr: '' } as never,
        'node.example.test',
        'fallback.test',
      ),
    ).toBe('node.example.test');
    expect(
      resolveAddr(
        {
          ...baseInbound,
          listen: 'localhost',
          shareAddrStrategy: 'listen',
          shareAddr: '',
        } as never,
        'node.example.test',
        'fallback.test',
      ),
    ).toBe('node.example.test');
  });

  it('uses custom strategy address before node override', () => {
    expect(
      resolveAddr(
        {
          ...baseInbound,
          listen: '10.0.0.1',
          shareAddrStrategy: 'custom',
          shareAddr: 'edge.example.test',
        } as never,
        'node.example.test',
        'fallback.test',
      ),
    ).toBe('edge.example.test');
  });

  it('normalizes a bare IPv6 custom strategy address', () => {
    expect(
      resolveAddr(
        {
          ...baseInbound,
          listen: '10.0.0.1',
          shareAddrStrategy: 'custom',
          shareAddr: '2001:db8::2',
        } as never,
        'node.example.test',
        'fallback.test',
      ),
    ).toBe('[2001:db8::2]');
  });

  it('ignores invalid custom strategy addresses and falls back to node override', () => {
    for (const shareAddr of [
      'https://edge.example.test',
      'edge.example.test:8443',
      '[2001:db8::2]:8443',
      'bad host',
    ]) {
      expect(
        resolveAddr(
          { ...baseInbound, listen: '10.0.0.1', shareAddrStrategy: 'custom', shareAddr } as never,
          'node.example.test',
          'fallback.test',
        ),
      ).toBe('node.example.test');
    }
  });
});

describe('genInboundLinks orchestrator', () => {
  // Every full-inbound fixture should produce the same \r\n-joined link
  // block at this baseline.
  const fixtures = Object.entries(fullFixtures)
    .map(([path, raw]): [string, Record<string, unknown>] => [
      fixtureName(path),
      raw as Record<string, unknown>,
    ])
    .sort(([a], [b]) => a.localeCompare(b));

  for (const [name, raw] of fixtures) {
    it(`${name}: byte-stable`, () => {
      const typed = InboundSchema.parse(raw);
      const block = genInboundLinks({
        inbound: typed,
        remark: 'parity-test',
        hostOverride: 'override.test',
        fallbackHostname: 'fallback.test',
      });
      expect(block).toMatchSnapshot();
    });
  }
});

describe('IPv6 bracket wrapping in share-link authority', () => {
  it('genVlessLink brackets a bare IPv6 address', () => {
    const [, raw] = fixturesForProtocol('vless')[0];
    const typed = InboundSchema.parse(raw);
    const clientId = (raw as { settings: { clients: Array<{ id: string }> } }).settings.clients[0]
      .id;

    const link = genVlessLink({
      inbound: typed,
      address: '2001:db8::1',
      port: 443,
      clientId,
    });
    expect(new URL(link).host).toBe('[2001:db8::1]:443');
  });

  it('does not bracket IPv4 addresses or hostnames', () => {
    const [, raw] = fixturesForProtocol('vless')[0];
    const typed = InboundSchema.parse(raw);
    const clientId = (raw as { settings: { clients: Array<{ id: string }> } }).settings.clients[0]
      .id;

    const v4 = genVlessLink({ inbound: typed, address: '203.0.113.7', port: 443, clientId });
    expect(new URL(v4).host).toBe('203.0.113.7:443');

    const host = genVlessLink({ inbound: typed, address: 'example.test', port: 443, clientId });
    expect(new URL(host).host).toBe('example.test:443');
  });
});

describe('external proxy pinned cert (pcs)', () => {
  const [, raw] = fixturesForProtocol('vless').find(([name]) => name === 'vless-ws-tls')!;
  const typed = InboundSchema.parse(raw);
  const clientId = (raw as { settings: { clients: Array<{ id: string }> } }).settings.clients[0].id;

  it('emits the external proxy pin list as pcs when forcing TLS', () => {
    const link = genVlessLink({
      inbound: typed,
      address: 'edge.example.com',
      port: 8443,
      forceTls: 'tls',
      remark: 'ep-pin',
      clientId,
      externalProxy: {
        forceTls: 'tls',
        dest: 'edge.example.com',
        port: 8443,
        remark: 'ep-pin',
        pinnedPeerCertSha256: ['aa11', 'bb22'],
      },
    });

    expect(new URL(link).searchParams.get('pcs')).toBe('aa11,bb22');
  });

  it('omits pcs when the external proxy forces security off', () => {
    const link = genVlessLink({
      inbound: typed,
      address: 'edge.example.com',
      port: 8080,
      forceTls: 'none',
      remark: 'ep-none',
      clientId,
      externalProxy: {
        forceTls: 'none',
        dest: 'edge.example.com',
        port: 8080,
        remark: 'ep-none',
        pinnedPeerCertSha256: ['aa11'],
      },
    });

    expect(new URL(link).searchParams.has('pcs')).toBe(false);
  });
});

// #5322: the panel copy-link must carry XTLS Vision `flow` for VLESS+XHTTP
// when VLESS encryption (vlessenc) is on, matching the form's flow display
// and the backend subscription. Gating is via canEnableTlsFlow.
describe('genVlessLink flow gating (#5322)', () => {
  function vlessXhttp(encryption: string) {
    return InboundSchema.parse({
      id: 1,
      up: 0,
      down: 0,
      total: 0,
      remark: 'vlessenc',
      enable: true,
      expiryTime: 0,
      listen: '',
      port: 443,
      tag: 'inbound-vless-xhttp',
      sniffing: {
        enabled: false,
        destOverride: [],
        metadataOnly: false,
        routeOnly: false,
        ipsExcluded: [],
        domainsExcluded: [],
      },
      protocol: 'vless',
      settings: {
        clients: [
          {
            id: '11111111-2222-3333-4444-555555555555',
            email: 'a@example.test',
            flow: 'xtls-rprx-vision',
            limitIp: 0,
            totalGB: 0,
            expiryTime: 0,
            enable: true,
            tgId: 0,
            subId: 's1',
            comment: '',
            reset: 0,
          },
        ],
        decryption: 'none',
        encryption,
        fallbacks: [],
      },
      streamSettings: {
        network: 'xhttp',
        xhttpSettings: {},
        security: 'none',
      },
    });
  }

  const clientId = '11111111-2222-3333-4444-555555555555';

  it('emits flow for VLESS+XHTTP when vless encryption is enabled', () => {
    const link = genVlessLink({
      inbound: vlessXhttp('mlkem768x25519plus.native.0rtt.SGVsbG8'),
      address: 'example.test',
      port: 443,
      clientId,
      flow: 'xtls-rprx-vision',
    });
    expect(new URL(link).searchParams.get('flow')).toBe('xtls-rprx-vision');
  });

  it('omits flow for VLESS+XHTTP without vless encryption', () => {
    const link = genVlessLink({
      inbound: vlessXhttp('none'),
      address: 'example.test',
      port: 443,
      clientId,
      flow: 'xtls-rprx-vision',
    });
    expect(new URL(link).searchParams.has('flow')).toBe(false);
  });

  it('still emits flow for classic TCP+REALITY Vision', () => {
    const [, raw] = fixturesForProtocol('vless').find(([name]) => name === 'vless-tcp-reality')!;
    const typed = InboundSchema.parse(raw);
    const link = genVlessLink({
      inbound: typed,
      address: 'example.test',
      port: 443,
      clientId: (raw as { settings: { clients: Array<{ id: string }> } }).settings.clients[0].id,
      flow: 'xtls-rprx-vision',
    });
    expect(new URL(link).searchParams.get('flow')).toBe('xtls-rprx-vision');
  });
});

describe('genVlessLink XHTTP extra compatibility', () => {
  it('emits both sessionID and legacy session keys in XHTTP extra', () => {
    const typed = InboundSchema.parse({
      id: 1,
      up: 0,
      down: 0,
      total: 0,
      remark: 'xhttp-session',
      enable: true,
      expiryTime: 0,
      listen: '',
      port: 443,
      tag: 'inbound-vless-xhttp',
      sniffing: {
        enabled: false,
        destOverride: [],
        metadataOnly: false,
        routeOnly: false,
        ipsExcluded: [],
        domainsExcluded: [],
      },
      protocol: 'vless',
      settings: {
        clients: [
          {
            id: '11111111-2222-3333-4444-555555555555',
            email: 'a@example.test',
            flow: '',
            limitIp: 0,
            totalGB: 0,
            expiryTime: 0,
            enable: true,
            tgId: 0,
            subId: 's1',
            comment: '',
            reset: 0,
          },
        ],
        decryption: 'none',
        encryption: 'none',
        fallbacks: [],
      },
      streamSettings: {
        network: 'xhttp',
        security: 'none',
        xhttpSettings: {
          path: '/sp',
          host: 'edge.example.test',
          mode: 'auto',
          sessionIDPlacement: 'header',
          sessionIDKey: 'X-Session',
        },
      },
    });

    const link = genVlessLink({
      inbound: typed,
      address: 'example.test',
      port: 443,
      clientId: '11111111-2222-3333-4444-555555555555',
    });
    const extra = JSON.parse(new URL(link).searchParams.get('extra') ?? '{}') as Record<
      string,
      unknown
    >;

    expect(extra.sessionIDPlacement).toBe('header');
    expect(extra.sessionIDKey).toBe('X-Session');
    expect(extra.sessionPlacement).toBe('header');
    expect(extra.sessionKey).toBe('X-Session');
  });
});

describe('isPostQuantumLink', () => {
  type RealityFixture = {
    settings: { clients: Array<{ id: string }>; encryption?: string };
    streamSettings: { realitySettings: { settings: { mldsa65Verify?: string } } };
  };
  const [, raw] = fixturesForProtocol('vless').find(([name]) => name === 'vless-tcp-reality')!;
  const clientId = (raw as RealityFixture).settings.clients[0].id;
  const x25519Key = 'G3cdPSd1-NnlpTbWNSM5vHsT5VNzWfFzYSKwbUMnV1Y';
  const mlkem768Key = 'A'.repeat(1579);

  function realityLink(edit: (inbound: RealityFixture) => void = () => {}): string {
    const copy = structuredClone(raw) as RealityFixture;
    edit(copy);
    return genVlessLink({ inbound: InboundSchema.parse(copy), address: 'example.test', clientId });
  }

  // #6730: the REALITY ML-KEM support hint is a short flag, not a large PQ payload.
  it('keeps the QR for a plain REALITY link', () => {
    expect(isPostQuantumLink(realityLink())).toBe(false);
  });

  it('keeps the QR for VLESS encryption authenticated by an X25519 key', () => {
    const link = realityLink((ib) => {
      ib.settings.encryption = `mlkem768x25519plus.native.0rtt.${x25519Key}`;
    });
    expect(isPostQuantumLink(link)).toBe(false);
  });

  it('hides the QR for VLESS encryption authenticated by an ML-KEM-768 key', () => {
    const link = realityLink((ib) => {
      ib.settings.encryption = `mlkem768x25519plus.native.0rtt.${mlkem768Key}`;
    });
    expect(isPostQuantumLink(link)).toBe(true);
  });

  it('hides the QR for a REALITY link carrying an ML-DSA-65 verify key', () => {
    const link = realityLink((ib) => {
      ib.streamSettings.realitySettings.settings.mldsa65Verify = 'B'.repeat(2603);
    });
    expect(isPostQuantumLink(link)).toBe(true);
  });

  it('exports cipherSuites as cs query parameter on VLESS TLS links', () => {
    const [, rawFixture] = fixturesForProtocol('vless')[0];
    const stream = rawFixture.streamSettings as Record<string, unknown> | undefined;
    const tls = stream?.tlsSettings as Record<string, unknown> | undefined;
    const typed = InboundSchema.parse({
      ...rawFixture,
      streamSettings: {
        ...stream,
        security: 'tls',
        tlsSettings: {
          ...tls,
          cipherSuites: 'TLS_AES_128_GCM_SHA256:TLS_CHACHA20_POLY1305_SHA256',
        },
      },
    });

    const link = genVlessLink({
      inbound: typed,
      address: 'example.test',
      port: 443,
      clientId: '11111111-2222-3333-4444-555555555555',
    });
    expect(new URL(link).searchParams.get('cs')).toBe(
      'TLS_AES_128_GCM_SHA256:TLS_CHACHA20_POLY1305_SHA256',
    );
  });

  // Xray reads an empty fingerprint as chrome, whose uTLS hello drops cipherSuites,
  // so a link carrying cs with no fingerprint must ask for unsafe.
  describe('cipherSuites pin fp=unsafe when no fingerprint is set', () => {
    function tlsInbound(fingerprint: string, cipherSuites = 'TLS_AES_128_GCM_SHA256') {
      const [, rawFixture] = fixturesForProtocol('vless')[0];
      const stream = rawFixture.streamSettings as Record<string, unknown> | undefined;
      const tls = (stream?.tlsSettings ?? {}) as Record<string, unknown>;
      return InboundSchema.parse({
        ...rawFixture,
        streamSettings: {
          ...stream,
          security: 'tls',
          tlsSettings: {
            ...tls,
            cipherSuites,
            settings: { ...(tls.settings as Record<string, unknown>), fingerprint },
          },
        },
      });
    }

    it('VLESS link gets fp=unsafe', () => {
      const link = genVlessLink({
        inbound: tlsInbound(''),
        address: 'example.test',
        clientId: '11111111-2222-3333-4444-555555555555',
      });
      expect(new URL(link).searchParams.get('fp')).toBe('unsafe');
    });

    it('VLESS link keeps an explicit fingerprint', () => {
      const link = genVlessLink({
        inbound: tlsInbound('firefox'),
        address: 'example.test',
        clientId: '11111111-2222-3333-4444-555555555555',
      });
      expect(new URL(link).searchParams.get('fp')).toBe('firefox');
    });

    it('VLESS link gets fp=unsafe from an external proxy cipherSuites', () => {
      const link = genVlessLink({
        inbound: tlsInbound('', ''),
        address: 'example.test',
        clientId: '11111111-2222-3333-4444-555555555555',
        externalProxy: {
          forceTls: 'same',
          dest: 'cdn.example.test',
          port: 443,
          remark: '',
          cipherSuites: 'TLS_AES_256_GCM_SHA384',
        },
      });
      expect(new URL(link).searchParams.get('fp')).toBe('unsafe');
    });
  });
});

// The row export must carry what the server's buildXhttpExtra puts into 'Export all'.
describe('per-inbound export XHTTP extra', () => {
  const xmux = { maxConnections: 4 };
  const downloadSettings = { address: 'down.example.test', port: 443, network: 'xhttp' };

  function extraOf(xhttpSettings: Record<string, unknown>) {
    const inbound = inboundFromDb({
      protocol: 'vless',
      port: 443,
      listen: '',
      sniffing: {},
      settings: {
        clients: [{ id: '11111111-2222-3333-4444-555555555555', email: 'a@example.test' }],
        decryption: 'none',
        encryption: 'none',
      },
      streamSettings: { network: 'xhttp', security: 'none', xhttpSettings },
    });
    const link = genInboundLinks({ inbound, fallbackHostname: 'example.test' });
    return JSON.parse(new URL(link).searchParams.get('extra') ?? '{}');
  }

  it('includes XMUX as stored and the other client-side settings', () => {
    const settings = {
      scMinPostsIntervalMs: '50',
      uplinkChunkSize: 4096,
      noGRPCHeader: true,
      xmux,
      downloadSettings,
    };
    expect(extraOf(settings)).toMatchObject(settings);
    expect(extraOf(settings).xmux).toEqual(xmux);
  });

  it('leaves out the core default upload interval and unset settings', () => {
    const extra = extraOf({ scMinPostsIntervalMs: '30', xmux: {} });
    for (const key of ['scMinPostsIntervalMs', 'uplinkChunkSize', 'noGRPCHeader', 'xmux']) {
      expect(extra).not.toHaveProperty(key);
    }
  });
});

// The server's externalProxySNI overrides the SNI only with an explicit one.
describe('external proxy without an SNI', () => {
  it('keeps the SNI from the TLS settings', () => {
    const inbound = inboundFromDb({
      protocol: 'vless',
      port: 443,
      listen: '',
      sniffing: {},
      settings: { clients: [], decryption: 'none', encryption: 'none' },
      streamSettings: {
        network: 'tcp',
        security: 'tls',
        tlsSettings: { serverName: 'vpn.example.test' },
      },
    });

    const link = genVlessLink({
      inbound,
      address: '203.0.113.7',
      clientId: '11111111-2222-3333-4444-555555555555',
      externalProxy: { forceTls: 'same', dest: '203.0.113.7', port: 443, remark: '' },
    });

    expect(new URL(link).searchParams.get('sni')).toBe('vpn.example.test');
  });
});

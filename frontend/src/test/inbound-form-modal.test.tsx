import { describe, it, expect, onTestFinished, vi } from 'vitest';
import { screen, act, render, cleanup, fireEvent, waitFor } from '@testing-library/react';

import InboundFormModal from '@/pages/inbounds/form/InboundFormModal';
import { DBInbound } from '@/models/dbinbound';
import { ThemeProvider } from '@/hooks/useTheme';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders, fieldLabels, chooseSelectOption } from './test-utils';

const { messageError } = vi.hoisted(() => ({ messageError: vi.fn() }));

vi.mock('antd', async (importOriginal) => {
  const actual = await importOriginal<typeof import('antd')>();
  return {
    ...actual,
    message: {
      ...actual.message,
      useMessage: () => [{ error: messageError }, null],
    },
  };
});

function renderModal() {
  return renderWithProviders(
    <InboundFormModal
      open
      mode="add"
      dbInbound={null}
      dbInbounds={[]}
      onClose={() => {}}
      onSaved={() => {}}
    />,
  );
}

function primaryButton(): HTMLElement {
  const button = document.querySelector('.ant-modal-footer .ant-btn-primary');
  if (!button) throw new Error('Primary modal button not found');
  return button as HTMLElement;
}

function cloneLikeVlessInbound(target: string) {
  return new DBInbound({
    id: 42,
    port: 41234,
    listen: '',
    protocol: 'vless',
    remark: 'source clone',
    enable: false,
    settings: {
      clients: [],
      decryption: 'none',
      encryption: 'none',
      fallbacks: [],
    },
    streamSettings: {
      network: 'tcp',
      security: 'reality',
      tcpSettings: { header: { type: 'none' } },
      realitySettings: {
        target,
        serverNames: ['example.com'],
        privateKey: 'test-private-key',
        shortIds: ['abcd'],
        settings: {
          publicKey: 'test-public-key',
          fingerprint: 'chrome',
          spiderX: '/',
        },
      },
    },
    sniffing: { enabled: false },
    shareAddrStrategy: 'listen',
    shareAddr: '',
  });
}

function renderCloneLikeEdit(dbInbound: DBInbound) {
  renderWithProviders(
    <InboundFormModal
      open
      mode="edit"
      dbInbound={dbInbound}
      dbInbounds={[dbInbound]}
      onClose={() => {}}
      onSaved={() => {}}
    />,
  );
}

function chooseTransmission(name: string) {
  const transmission = Array.from(document.querySelectorAll('.ant-form-item')).find(
    (el) => el.querySelector('.ant-form-item-label label')?.textContent?.trim() === 'Transmission',
  );
  const select = transmission?.querySelector('.ant-select') as HTMLElement;
  fireEvent.mouseDown(select.querySelector('.ant-select-selector') ?? select);
  const option = Array.from(document.querySelectorAll('.ant-select-item-option')).find(
    (o) => (o.getAttribute('title') ?? o.textContent ?? '').trim() === name,
  ) as HTMLElement;
  fireEvent.click(option);
}

describe('InboundFormModal', () => {
  it('renders add mode without crashing', () => {
    renderModal();
    expect(document.querySelector('.ant-modal')).toBeTruthy();
    expect(fieldLabels().length).toBeGreaterThan(0);
  });

  it('preserves custom share address strategy when editing a local inbound', async () => {
    renderWithProviders(
      <InboundFormModal
        open
        mode="edit"
        dbInbound={
          new DBInbound({
            id: 1,
            port: 12345,
            listen: '',
            protocol: 'shadowsocks',
            remark: 'edge',
            enable: true,
            settings: {
              method: '2022-blake3-aes-128-gcm',
              password: 'server-password',
              network: 'tcp,udp',
              clients: [],
            },
            streamSettings: { network: 'tcp', security: 'none', tcpSettings: {} },
            sniffing: { enabled: false },
            shareAddrStrategy: 'custom',
            shareAddr: 'edge.example.test',
          })
        }
        dbInbounds={[]}
        onClose={() => {}}
        onSaved={() => {}}
      />,
    );

    const shareAddrInput = await screen.findByDisplayValue('edge.example.test');
    expect((shareAddrInput as HTMLInputElement).value).toBe('edge.example.test');
  });

  it('resolves a stored node share strategy to the listen address', async () => {
    const inbound = new DBInbound({
      id: 1,
      port: 23456,
      listen: '',
      protocol: 'vless',
      remark: 'legacy',
      enable: true,
      settings: { clients: [] },
      streamSettings: { network: 'tcp', security: 'none', tcpSettings: {} },
      sniffing: { enabled: false },
      shareAddrStrategy: 'node',
    });
    render(
      <ThemeProvider>
        <InboundFormModal
          open
          mode="edit"
          dbInbound={inbound}
          dbInbounds={[]}
          onClose={() => {}}
          onSaved={() => {}}
        />
      </ThemeProvider>,
    );
    await act(async () => {
      await new Promise((r) => setTimeout(r, 0));
    });
    expect(document.querySelector('.ant-select-content[title="Inbound listen"]')).toBeTruthy();
  });

  it('surfaces a Reality validation error and switches to its tab', async () => {
    const post = vi.mocked(HttpUtil.post);
    post.mockClear();
    messageError.mockClear();
    renderCloneLikeEdit(cloneLikeVlessInbound('example.com'));

    fireEvent.click(primaryButton());

    await waitFor(() => {
      const securityTab = screen.getByRole('tab', { name: 'Security' });
      expect(securityTab.getAttribute('aria-selected')).toBe('true');
    });
    expect(messageError).toHaveBeenCalledWith(
      expect.stringContaining('REALITY target must include a port'),
    );
    expect(post).not.toHaveBeenCalled();
  });

  it('blocks adding TLS without a certificate and directs the user to Security', async () => {
    const post = vi.mocked(HttpUtil.post);
    post.mockClear();
    messageError.mockClear();
    const consoleError = vi.spyOn(console, 'error').mockImplementation(() => {});
    onTestFinished(() => consoleError.mockRestore());
    renderModal();

    fireEvent.click(screen.getByRole('tab', { name: 'Security' }));
    fireEvent.click(screen.getByRole('radio', { name: 'TLS' }));
    fireEvent.click(screen.getByRole('tab', { name: 'Basics' }));
    fireEvent.click(primaryButton());

    await waitFor(() => {
      expect(screen.getByRole('tab', { name: 'Security' }).getAttribute('aria-selected')).toBe(
        'true',
      );
      expect(messageError).toHaveBeenCalledWith(
        expect.stringContaining('TLS certificate 1: Import a TLS certificate'),
      );
    });
    expect(consoleError).toHaveBeenCalledWith('[InboundFormModal] schema validation failed:', [
      'TLS certificate 1: Import a TLS certificate or enter its file path before saving',
      'TLS certificate 1: Import the TLS private key or enter its file path before saving',
    ]);
    expect(post).not.toHaveBeenCalled();
  });

  it('submits a valid clone-like Reality inbound', async () => {
    const post = vi.mocked(HttpUtil.post);
    post.mockClear();
    renderCloneLikeEdit(cloneLikeVlessInbound('example.com:443'));

    fireEvent.click(primaryButton());

    await waitFor(() => {
      expect(post).toHaveBeenCalledWith(
        '/panel/api/inbounds/update/42',
        expect.objectContaining({ enable: false, port: 41234, protocol: 'vless' }),
      );
    });
  });

  it.each([
    ['reality', 'WebSocket'],
    ['reality', 'HTTPUpgrade'],
    ['reality', 'mKCP'],
    ['tls', 'mKCP'],
  ])('drops %s security when the transport becomes %s', async (security, transport) => {
    const post = vi.mocked(HttpUtil.post);
    post.mockClear();
    const reality = cloneLikeVlessInbound('example.com:443');
    const stored =
      security === 'reality'
        ? reality
        : new DBInbound({
            ...reality,
            streamSettings: {
              network: 'tcp',
              security: 'tls',
              tcpSettings: {},
              tlsSettings: { certificates: [{ certificateFile: '/c', keyFile: '/k' }] },
            },
          });
    renderCloneLikeEdit(stored);

    fireEvent.click(screen.getByRole('tab', { name: 'Stream' }));
    chooseTransmission(transport);
    fireEvent.click(primaryButton());

    await waitFor(() => expect(post).toHaveBeenCalled());
    const payload = post.mock.calls[0][1] as { streamSettings: string };
    const stream = JSON.parse(payload.streamSettings) as Record<string, unknown>;
    expect(stream.security).toBe('none');
    expect(stream).not.toHaveProperty(`${security}Settings`);
  });

  // The core reads an XDRIVE inbound's TLS/REALITY as the storage API's client TLS, so
  // switching a REALITY inbound to XDRIVE must store security none with its secrets.
  it('switches a REALITY inbound to an XDRIVE stream with security none', async () => {
    const post = vi.mocked(HttpUtil.post);
    post.mockClear();
    renderCloneLikeEdit(cloneLikeVlessInbound('example.com:443'));

    fireEvent.click(screen.getByRole('tab', { name: 'Stream' }));
    chooseTransmission('XDRIVE');
    for (const [label, value] of [
      ['Remote folder', 'xray-tunnel'],
      ['Client ID', 'id.apps.googleusercontent.com'],
      ['Client secret', 'client-secret'],
      ['Refresh token', 'refresh-token'],
    ]) {
      fireEvent.change(await screen.findByLabelText(label), { target: { value } });
    }
    fireEvent.click(primaryButton());

    const isUpdate = ([url]: unknown[]) => url === '/panel/api/inbounds/update/42';
    await waitFor(() => expect(post.mock.calls.some(isUpdate)).toBe(true));
    const payload = post.mock.calls.find(isUpdate)![1] as { streamSettings: string };
    const stream = JSON.parse(payload.streamSettings) as Record<string, unknown>;
    expect(stream).toMatchObject({
      network: 'xdrive',
      security: 'none',
      xdriveSettings: {
        service: 'google-drive',
        remoteFolder: 'xray-tunnel',
        secrets: ['id.apps.googleusercontent.com', 'client-secret', 'refresh-token'],
      },
    });
    expect(stream.realitySettings).toBeUndefined();
  });

  // xray-core refuses a udphop mask on a listener ("client only"), so an inbound keeps its
  // advertised hop range in quicParams.udpHop: the client-side lift must not run here.
  it('keeps an inbound hop range in quicParams.udpHop on save', async () => {
    const post = vi.mocked(HttpUtil.post);
    post.mockClear();
    const inbound = new DBInbound({
      id: 43,
      port: 443,
      listen: '',
      protocol: 'vless',
      remark: 'xh',
      enable: true,
      settings: { clients: [], decryption: 'none', encryption: 'none', fallbacks: [] },
      streamSettings: {
        network: 'xhttp',
        security: 'none',
        xhttpSettings: {},
        finalmask: { quicParams: { udpHop: { ports: '20000-30000', interval: '5-10' } } },
      },
      sniffing: { enabled: false },
      shareAddrStrategy: 'listen',
      shareAddr: '',
    });
    renderCloneLikeEdit(inbound);
    // Form watches flush in a macrotask; save only once the hop fields have emitted.
    await screen.findByDisplayValue('20000-30000');
    await act(async () => {
      await new Promise((r) => setTimeout(r, 0));
    });

    fireEvent.click(primaryButton());

    const isUpdate = ([url]: unknown[]) => url === '/panel/api/inbounds/update/43';
    await waitFor(() => expect(post.mock.calls.some(isUpdate)).toBe(true));
    const payload = post.mock.calls.find(isUpdate)![1] as { streamSettings: string };
    const finalmask = JSON.parse(payload.streamSettings).finalmask as Record<string, unknown>;
    expect(finalmask.quicParams).toMatchObject({
      udpHop: { ports: '20000-30000', interval: '5-10' },
    });
    expect(JSON.stringify(finalmask.udp ?? [])).not.toContain('udphop');
  });

  // xray-core 26.10.21 (#7206) screens a listener's source IPs with the "filter" mask.
  it('saves an inbound filter mask with both source lists', async () => {
    const post = vi.mocked(HttpUtil.post);
    post.mockClear();
    const filter = {
      type: 'filter',
      settings: { allowedSourceIPs: ['10.0.0.0/8'], blockedSourceIPs: ['geoip:cn'] },
    };
    const inbound = new DBInbound({
      id: 45,
      port: 443,
      listen: '',
      protocol: 'vless',
      remark: 'kcp',
      enable: true,
      settings: { clients: [], decryption: 'none', encryption: 'none', fallbacks: [] },
      streamSettings: {
        network: 'kcp',
        security: 'none',
        kcpSettings: {},
        finalmask: { udp: [filter] },
      },
      sniffing: { enabled: false },
      shareAddrStrategy: 'listen',
      shareAddr: '',
    });
    renderCloneLikeEdit(inbound);
    await screen.findByText('geoip:cn');
    await act(async () => {
      await new Promise((r) => setTimeout(r, 0));
    });

    fireEvent.click(primaryButton());

    const isUpdate = ([url]: unknown[]) => url === '/panel/api/inbounds/update/45';
    await waitFor(() => expect(post.mock.calls.some(isUpdate)).toBe(true));
    const payload = post.mock.calls.find(isUpdate)![1] as { streamSettings: string };
    expect(JSON.parse(payload.streamSettings).finalmask.udp).toEqual([filter]);
  });

  // Clients and enable change through their own endpoints; the server keeps the
  // stored ones, so the edit form must neither send nor validate its stale copy.
  it('edit save neither sends nor validates the clients it loaded', async () => {
    const post = vi.mocked(HttpUtil.post);
    post.mockClear();
    const dbInbound = cloneLikeVlessInbound('example.com:443');
    const legacy = new DBInbound({
      ...dbInbound,
      settings: {
        ...(dbInbound.settings as Record<string, unknown>),
        clients: [{ email: 'legacy', id: '' }],
      },
    });
    renderCloneLikeEdit(legacy);

    fireEvent.click(primaryButton());

    await waitFor(() => expect(post).toHaveBeenCalled());
    const payload = post.mock.calls[0][1] as { settings: string };
    expect(JSON.parse(payload.settings)).not.toHaveProperty('clients');
  });

  it('keeps a custom tag through an edit', async () => {
    const post = vi.mocked(HttpUtil.post);
    post.mockClear();
    const tagged = new DBInbound({ ...cloneLikeVlessInbound('example.com:443'), tag: 'my-tag' });
    renderCloneLikeEdit(tagged);

    fireEvent.click(primaryButton());

    await waitFor(() => expect(post).toHaveBeenCalled());
    expect((post.mock.calls[0][1] as { tag: string }).tag).toBe('my-tag');
  });

  it('starts a newly enabled sockopt and ECH sockopt with bbr', async () => {
    const post = vi.mocked(HttpUtil.post);
    post.mockClear();
    renderCloneLikeEdit(
      new DBInbound({
        ...cloneLikeVlessInbound('example.com:443'),
        streamSettings: {
          network: 'tcp',
          security: 'tls',
          tcpSettings: {},
          tlsSettings: { certificates: [{ certificateFile: '/c', keyFile: '/k' }] },
        },
      }),
    );

    fireEvent.click(screen.getByRole('tab', { name: 'Security' }));
    fireEvent.click(screen.getByRole('switch', { name: 'ECH Sockopt' }));
    fireEvent.click(screen.getByRole('tab', { name: 'Stream' }));
    fireEvent.click(screen.getByRole('switch', { name: 'Sockopt' }));
    fireEvent.click(primaryButton());

    await waitFor(() => expect(post).toHaveBeenCalled());
    const payload = post.mock.calls[0][1] as { streamSettings: string };
    const stream = JSON.parse(payload.streamSettings);
    expect(stream.sockopt.tcpcongestion).toBe('bbr');
    expect(stream.tlsSettings.echSockopt.tcpcongestion).toBe('bbr');
  });

  // xDNS packets do not fit the mKCP default MTU.
  it('lowers the mKCP MTU when the xDNS mask is chosen', async () => {
    const post = vi.mocked(HttpUtil.post);
    post.mockClear();
    renderCloneLikeEdit(
      new DBInbound({
        ...cloneLikeVlessInbound('example.com:443'),
        streamSettings: {
          network: 'kcp',
          security: 'none',
          kcpSettings: { mtu: 1350 },
          finalmask: { udp: [{ type: 'mkcp-legacy', settings: { header: '', value: '' } }] },
        },
      }),
    );
    fireEvent.click(screen.getByRole('tab', { name: 'Stream' }));
    chooseSelectOption('finalmask_udp_0_type', 'xDNS');
    await act(async () => {
      await new Promise((r) => setTimeout(r, 0));
    });
    fireEvent.click(primaryButton());

    await waitFor(() => expect(post).toHaveBeenCalled());
    const payload = post.mock.calls[0][1] as { streamSettings: string };
    expect(JSON.parse(payload.streamSettings).kcpSettings.mtu).toBe(900);
  });

  // xray-core runs the UDP masks on an HTTP/3 XHTTP listener too.
  it('keeps the UDP masks of an XHTTP inbound through a save', async () => {
    const post = vi.mocked(HttpUtil.post);
    post.mockClear();
    const udp = [{ type: 'salamander', settings: { password: 'long-enough' } }];
    renderCloneLikeEdit(
      new DBInbound({
        ...cloneLikeVlessInbound('example.com:443'),
        streamSettings: {
          network: 'xhttp',
          security: 'none',
          xhttpSettings: {},
          finalmask: { udp },
        },
      }),
    );
    await act(async () => {
      await new Promise((r) => setTimeout(r, 0));
    });
    fireEvent.click(primaryButton());

    await waitFor(() => expect(post).toHaveBeenCalled());
    const payload = post.mock.calls[0][1] as { streamSettings: string };
    expect(JSON.parse(payload.streamSettings).finalmask?.udp).toEqual(udp);
  });

  describe('fallback rules', () => {
    const RULE = { childId: 0, name: '', alpn: '', path: '', dest: '80', xver: 0 };
    const isFallbackPost = ([url]: unknown[]) => url === '/panel/api/inbounds/42/fallbacks';

    function renderMaster(fetched: Msg, onClose = () => {}) {
      vi.mocked(HttpUtil.post).mockClear();
      const get = vi.mocked(HttpUtil.get);
      const real = get.getMockImplementation()!;
      get.mockImplementation(async (url, ...rest) =>
        url.endsWith('/fallbacks') ? fetched : real(url, ...rest),
      );
      onTestFinished(() => void get.mockImplementation(real));
      const master = cloneLikeVlessInbound('example.com:443');
      renderWithProviders(
        <InboundFormModal
          open
          mode="edit"
          dbInbound={master}
          dbInbounds={[master]}
          onClose={onClose}
          onSaved={() => {}}
        />,
      );
    }

    const save = async () => {
      await act(async () => {
        await new Promise((r) => setTimeout(r, 0));
      });
      fireEvent.click(primaryButton());
      await act(async () => {
        await new Promise((r) => setTimeout(r, 20));
      });
    };

    // An empty list posted after a failed fetch deletes every stored rule.
    it('are neither posted nor editable when they could not be loaded', async () => {
      renderMaster(new Msg(false, 'timeout', null));
      await save();

      const post = vi.mocked(HttpUtil.post);
      expect(post.mock.calls.map(([url]) => url)).toEqual(['/panel/api/inbounds/update/42']);
      fireEvent.click(screen.getByRole('tab', { name: 'Protocol' }));
      const add = screen.getByRole('button', { name: /add fallback/i }) as HTMLButtonElement;
      expect(add.disabled).toBe(true);
    });

    it('are saved back when they were loaded', async () => {
      const onClose = vi.fn();
      renderMaster(new Msg(true, '', [RULE]), onClose);
      await save();

      const call = vi.mocked(HttpUtil.post).mock.calls.find(isFallbackPost);
      expect((call![1] as { fallbacks: unknown[] }).fallbacks).toMatchObject([{ dest: '80' }]);
      expect(onClose).toHaveBeenCalled();
    });

    it('keep the modal open when saving them fails', async () => {
      const onClose = vi.fn();
      const post = vi.mocked(HttpUtil.post);
      const real = post.getMockImplementation()!;
      post.mockImplementation(async (url, ...rest) =>
        url.endsWith('/fallbacks') ? new Msg(false, 'boom', null) : real(url, ...rest),
      );
      onTestFinished(() => void post.mockImplementation(real));
      renderMaster(new Msg(true, '', [RULE]), onClose);
      await save();

      expect(post.mock.calls.some(isFallbackPost)).toBe(true);
      expect(onClose).not.toHaveBeenCalled();
    });
  });

  it.each([
    ['keeps a custom MTU', ['mkcp-legacy'], 1200, 0, 'Noise', 1200],
    ['keeps 900 while another mask is xDNS', ['xdns', 'mkcp-legacy'], 900, 1, 'Noise', 900],
    ['restores 1350 when the xDNS mask is replaced', ['xdns'], 900, 0, 'mKCP Legacy', 1350],
  ])('on a UDP mask change %s', async (_name, types, mtu, index, choice, want) => {
    const post = vi.mocked(HttpUtil.post);
    post.mockClear();
    renderCloneLikeEdit(
      new DBInbound({
        ...cloneLikeVlessInbound('example.com:443'),
        streamSettings: {
          network: 'kcp',
          security: 'none',
          kcpSettings: { mtu },
          finalmask: { udp: types.map((type) => ({ type, settings: {} })) },
        },
      }),
    );
    fireEvent.click(screen.getByRole('tab', { name: 'Stream' }));
    chooseSelectOption(`finalmask_udp_${index}_type`, choice);
    await act(async () => {
      await new Promise((r) => setTimeout(r, 0));
    });
    fireEvent.click(primaryButton());

    await waitFor(() => expect(post).toHaveBeenCalled());
    const payload = post.mock.calls[0][1] as { streamSettings: string };
    expect(JSON.parse(payload.streamSettings).kcpSettings.mtu).toBe(want);
  });

  it('offers the enable switch when adding an inbound but not when editing one', () => {
    renderModal();
    expect(document.getElementById('inbound-enable')).not.toBeNull();
    cleanup();
    renderCloneLikeEdit(cloneLikeVlessInbound('example.com:443'));
    expect(document.getElementById('inbound-enable')).toBeNull();
  });
});

import { act, fireEvent, screen, within } from '@testing-library/react';
import i18next from 'i18next';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import ConnectionsTab from '@/pages/settings/ConnectionsTab';
import { connectionTestMessage } from '@/pages/settings/connectionModel';
import { HttpUtil, Msg } from '@/utils';
import { chooseSelectOption, renderWithProviders } from './test-utils';

const base = {
  enabled: true,
  certMode: '',
  certFile: '',
  keyFile: '',
  publicKeySha256: '',
};
const cdn = {
  ...base,
  id: 1,
  sortOrder: 1,
  name: 'Cloudflare',
  slug: 'cloudflare',
  type: 'ws-cdn',
  inboundId: 7,
  address: 'vpn.example.com',
  port: 443,
  listenPort: 10000,
};
const udp = {
  ...base,
  id: 2,
  sortOrder: 2,
  name: 'Direct UDP',
  slug: 'udp',
  type: 'hysteria2',
  inboundId: 9,
  address: 'udp.example.com',
  port: 8443,
  listenPort: 9443,
  certMode: 'files',
  certFile: '/etc/c.pem',
  keyFile: '/etc/k.pem',
};

const post = vi.mocked(HttpUtil.post);

beforeEach(() => {
  post.mockClear();
  vi.mocked(HttpUtil.get).mockImplementation(async (url: string) =>
    url.endsWith('/connections/list')
      ? new Msg(true, '', [cdn, udp])
      : new Msg(true, '', [
          { id: 7, remark: 'ws-in', protocol: 'vless', port: 10000, network: 'ws' },
        ]),
  );
});

async function renderTab() {
  renderWithProviders(<ConnectionsTab />);
  await screen.findByText('Direct UDP');
}

function row(name: string) {
  return within(screen.getByText(name).closest('tr')!);
}

async function click(element: HTMLElement) {
  await act(async () => {
    fireEvent.click(element);
  });
}

const json = { headers: { 'Content-Type': 'application/json' } };

describe('ConnectionsTab', () => {
  it('saves the new order when a row is moved down from the keyboard', async () => {
    await renderTab();

    await click(screen.getByRole('button', { name: 'Move Cloudflare down' }));

    expect(post.mock.calls).toEqual([['/panel/api/connections/reorder', { ids: [2, 1] }, json]]);
  });

  it('switches a connection off without changing its other settings', async () => {
    await renderTab();

    await click(row('Direct UDP').getByRole('switch'));

    expect(post.mock.calls).toEqual([
      [
        '/panel/api/connections/update/2',
        {
          name: 'Direct UDP',
          enabled: false,
          slug: 'udp',
          type: 'hysteria2',
          inboundId: 9,
          address: 'udp.example.com',
          port: 8443,
          listenPort: 9443,
          certMode: 'files',
          certFile: '/etc/c.pem',
          keyFile: '/etc/k.pem',
        },
        json,
      ],
    ]);
  });

  it('offers only the inbound picker to a CDN WebSocket connection', async () => {
    await renderTab();

    await click(row('Cloudflare').getByRole('button', { name: 'Edit' }));

    expect(screen.queryByLabelText('VLESS WebSocket inbound')).not.toBeNull();
    expect(screen.queryByLabelText('Server port (UDP)')).toBeNull();
    expect(screen.queryByLabelText('Certificate')).toBeNull();
    expect(screen.queryByText(/public address\.$/)).toBeNull();
  });

  it('offers UDP ports and a certificate to a Hysteria2 connection', async () => {
    await renderTab();

    await click(row('Direct UDP').getByRole('button', { name: 'Edit' }));

    expect(screen.queryByLabelText('VLESS WebSocket inbound')).toBeNull();
    expect(screen.getByLabelText<HTMLInputElement>('Public port (UDP)').value).toBe('8443');
    expect(screen.getByLabelText<HTMLInputElement>('Server port (UDP)').value).toBe('9443');
    expect(screen.getByLabelText<HTMLInputElement>('Certificate file').value).toBe('/etc/c.pem');
    expect(screen.queryByText(/Forward this UDP port/)).not.toBeNull();
    expect(screen.queryByText(/server’s public address\.$/)).not.toBeNull();
  });

  it('warns that a direct WebSocket connection reveals the server address', async () => {
    await renderTab();
    await click(screen.getByRole('button', { name: /Add connection/ }));
    expect(screen.queryByText(/server’s public address\.$/)).toBeNull();

    chooseSelectOption('connection-type', 'WebSocket + TLS, direct');

    expect(screen.queryByText(/server’s public address\.$/)).not.toBeNull();
  });

  it('warns about installed profiles once the slug is changed', async () => {
    await renderTab();
    await click(row('Cloudflare').getByRole('button', { name: 'Edit' }));
    const warning = 'Installed profile URLs that use /cloudflare/ stop working.';
    expect(screen.queryByText(warning)).toBeNull();

    fireEvent.change(screen.getByLabelText('Slug in the URL'), { target: { value: 'cf' } });

    expect(screen.queryByText(warning)).not.toBeNull();
  });

  it('adds a Hysteria2 connection whose server port follows the public one', async () => {
    await renderTab();
    await click(screen.getByRole('button', { name: /Add connection/ }));
    chooseSelectOption('connection-type', 'Hysteria2, direct');
    const fill = (label: string, value: string) =>
      fireEvent.change(screen.getByLabelText(label), { target: { value } });
    fill('Name users see', 'Fast');
    fill('Slug in the URL', 'fast');
    fill('Public address', 'fast.example.com');

    await click(screen.getByRole('button', { name: 'Save' }));

    expect(post.mock.calls).toEqual([
      [
        '/panel/api/connections/add',
        {
          name: 'Fast',
          enabled: true,
          slug: 'fast',
          type: 'hysteria2',
          inboundId: 0,
          address: 'fast.example.com',
          port: 443,
          listenPort: 0,
          certMode: 'self-signed',
          certFile: '',
          keyFile: '',
        },
        json,
      ],
    ]);
  });

  it('asks before deleting and names the URL that stops working', async () => {
    await renderTab();

    await click(row('Cloudflare').getByRole('button', { name: 'Delete' }));

    const dialog = await screen.findByRole('dialog');
    expect(dialog.textContent).toContain(
      'Installed profile URLs that use /cloudflare/ stop working.',
    );
    expect(post).not.toHaveBeenCalled();
    await click(within(dialog).getByRole('button', { name: 'Delete' }));
    expect(post.mock.calls).toEqual([['/panel/api/connections/del/1']]);
  });

  it('says that a passing Hysteria2 test did not check UDP from outside', async () => {
    post.mockResolvedValueOnce(
      new Msg(true, '', {
        ok: true,
        status: 'port open and certificate valid; reachability from outside not tested',
      }),
    );
    await renderTab();

    await click(row('Direct UDP').getByRole('button', { name: 'Test' }));

    expect(post.mock.calls).toEqual([['/panel/api/connections/test/2']]);
    expect(screen.getByRole('alert').textContent).toContain(
      'Not checked: whether UDP reaches the server from outside.',
    );
  });
});

describe('connectionTestMessage', () => {
  // Every status ConnectionService.Test can return.
  it.each([
    ['ok', 'The server reached the public address over TLS and WebSocket.'],
    ['the inbound is not a TLS WebSocket endpoint', 'The inbound is not a TLS WebSocket endpoint.'],
    ['TLS certificate rejected', 'The TLS certificate was rejected.'],
    ['HTTP 502', 'The public address answered with HTTP 502.'],
    ['timed out', 'The connection timed out.'],
    ['could not connect', 'The server could not connect to the public address.'],
    ['the inbound is disabled', 'The connection or its inbound is switched off.'],
    ['Xray is not running', 'Xray is not running.'],
    ['Xray does not have the UDP port open', 'Xray does not have the UDP port open.'],
    ['certificate does not load', 'The certificate does not load.'],
    ['certificate has expired', 'The certificate has expired.'],
    ['certificate is not valid yet', 'The certificate is not valid yet.'],
    [
      'port open and certificate valid; reachability from outside not tested',
      'Xray has the UDP port open and the certificate is valid. Not checked: whether UDP reaches the server from outside.',
    ],
    ['a status added later', 'a status added later'],
  ])('puts %s in words', (status, words) => {
    expect(connectionTestMessage(i18next.t, status)).toBe(words);
  });
});

import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import ConnectedDevicesCard from '@/pages/index/ConnectedDevicesCard';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

const socket = vi.hoisted(() => ({ handlers: {} as Record<string, (payload: unknown) => void> }));
vi.mock('@/hooks/useWebSocket', () => ({
  useWebSocket: (handlers: Record<string, (payload: unknown) => void>) => {
    Object.assign(socket.handlers, handlers);
  },
}));

function device(email: string, ownerEmail: string, deviceName: string) {
  return {
    email,
    ownerEmail,
    deviceName,
    ips: ['203.0.113.24', '198.51.100.7'],
    connectedSince: Date.now() - (2 * 3600 + 14 * 60) * 1000,
    up: 9_000_000,
    down: 9_000_000,
  };
}

const LAPTOP = device('sari@example.com~k3f9', 'sari@example.com', 'MacBook');
const LEGACY = device('old@example.com', '', '');

function mockPanel(connected: () => Promise<Msg<unknown>>) {
  const get = vi.spyOn(HttpUtil, 'get').mockImplementation(async (url: string) => {
    if (url.includes('/clients/connected')) return connected();
    if (url.includes('/clients/list/paged'))
      return new Msg(true, '', { items: [], total: 6, filtered: 6, page: 1, pageSize: 1 });
    if (url.includes('/clients/get/'))
      return new Msg(true, '', {
        client: { email: LAPTOP.email, subId: 's1', uuid: 'u1', enable: true },
        inboundIds: [1],
      });
    return new Msg(true, '', null);
  });
  const post = vi.spyOn(HttpUtil, 'post').mockResolvedValue(new Msg(true, '', {}));
  return { get, post };
}

const ok = (list: unknown[]) => async () => new Msg(true, '', list);

function rowOf(text: string): HTMLElement {
  return screen.getByText(text).closest('tr') as HTMLElement;
}

afterEach(() => vi.restoreAllMocks());

describe('Connected devices on the Overview', () => {
  it('lists person, device, duration and source IPs, with the total beside the count', async () => {
    mockPanel(ok([LEGACY, LAPTOP]));
    renderWithProviders(<ConnectedDevicesCard />);

    await screen.findByText('Devices connected: 2 of 6');
    const cells = Array.from(rowOf('MacBook').querySelectorAll('td')).map((td) => td.textContent);
    expect(cells.slice(0, 5)).toEqual([
      'sari@example.com',
      'MacBook',
      '2h 14m',
      '—',
      '203.0.113.24, 198.51.100.7',
    ]);
    expect(rowOf('old@example.com').querySelector('td')?.textContent).toBe('old@example.com');
  });

  it('takes the speed from the traffic push, not from the lifetime counters', async () => {
    mockPanel(ok([LAPTOP]));
    renderWithProviders(<ConnectedDevicesCard />);
    await screen.findByText('MacBook');

    act(() =>
      socket.handlers.traffic({
        clientTraffics: [{ email: LAPTOP.email, up: 5 * 1024, down: 10 * 1024 }],
      }),
    );

    expect(rowOf('MacBook').querySelectorAll('td')[3].textContent).toBe(
      '↑ 1.00 KB/s / ↓ 2.00 KB/s',
    );
  });

  it('refetches on a traffic push so a new device appears', async () => {
    let list: unknown[] = [];
    mockPanel(async () => new Msg(true, '', list));
    renderWithProviders(<ConnectedDevicesCard />);
    await screen.findByText('No device is connected');

    list = [LAPTOP];
    act(() => socket.handlers.traffic({ clientTraffics: [] }));

    await screen.findByText('MacBook');
  });

  it('disables the client only after a confirmation naming person and device', async () => {
    const { post } = mockPanel(ok([LAPTOP]));
    renderWithProviders(<ConnectedDevicesCard />);
    await screen.findByText('MacBook');

    fireEvent.click(within(rowOf('MacBook')).getByRole('button', { name: 'Turn off' }));
    const dialog = await screen.findByRole('dialog');
    expect(dialog.textContent).toContain('Turn off MacBook of sari@example.com?');
    expect(dialog.textContent).toContain('until an administrator turns it on again');
    const updates = () => post.mock.calls.filter((c) => String(c[0]).includes('/clients/update/'));
    expect(updates()).toEqual([]);

    fireEvent.click(within(dialog).getByRole('button', { name: 'Turn off' }));

    await waitFor(() => expect(updates()).toHaveLength(1));
    expect(updates()[0][0]).toBe('/panel/api/clients/update/sari%40example.com~k3f9');
    expect(updates()[0][1]).toMatchObject({ email: LAPTOP.email, id: 'u1', enable: false });
  });

  it('keeps loading, failed and empty apart', async () => {
    let finish: (msg: Msg<unknown>) => void = () => {};
    mockPanel(() => new Promise((resolve) => (finish = resolve)));
    renderWithProviders(<ConnectedDevicesCard />);

    expect(screen.queryByText('No device is connected')).toBeNull();
    expect(document.querySelector('.ant-spin')).toBeTruthy();

    await act(async () => finish(new Msg(false, 'database is locked', null)));

    await screen.findByText('database is locked');
    expect(screen.queryByText('No device is connected')).toBeNull();
  });
});

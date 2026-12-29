import { act, fireEvent, screen, within } from '@testing-library/react';
import { MemoryRouter, useLocation } from 'react-router';
import { beforeEach, expect, it, vi } from 'vitest';

import InboundsPage from '@/pages/inbounds/InboundsPage';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

const { row } = vi.hoisted(() => ({
  row: (id: number, protocol: string, network: string) => ({
    id,
    enable: true,
    remark: `row-${id}`,
    subSortIndex: 1,
    port: 10000 + id,
    protocol,
    up: 0,
    down: 0,
    total: 0,
    expiryTime: 0,
    _expiryTime: null,
    settings: { clients: [] },
    streamSettings: { network, security: 'tls' },
  }),
}));

vi.mock('@/hooks/useWebSocket', () => ({ useWebSocket: () => {} }));
vi.mock('@/pages/inbounds/useInbounds', () => {
  const inbounds = {
    fetched: true,
    fetchError: '',
    dbInbounds: [row(1, 'hysteria', 'hysteria'), row(2, 'vless', 'ws')],
    clientCount: {},
    onlineClients: [],
    lastOnlineMap: {},
    inboundSpeed: {},
    totals: { up: 0, down: 0 },
    expireDiff: 0,
    trafficDiff: 0,
    ipLimitEnable: false,
    refresh: vi.fn(),
    hydrateInbound: vi.fn(),
    applyTrafficEvent: vi.fn(),
    applyClientStatsEvent: vi.fn(),
  };
  return { useInbounds: () => inbounds };
});

beforeEach(() => {
  vi.mocked(HttpUtil.get).mockImplementation(async (url: string) =>
    url.endsWith('/connections/list')
      ? new Msg(true, '', [
          { id: 1, type: 'hysteria2', inboundId: 1 },
          { id: 2, type: 'ws-cdn', inboundId: 2 },
        ])
      : new Msg(true, '', []),
  );
});

function Location() {
  const { pathname, hash } = useLocation();
  return <output data-testid="location">{pathname + hash}</output>;
}

// The server refuses to edit or toggle the inbound a Hysteria2 connection owns.
it('sends a Hysteria2 connection row to Settings instead of offering edit or toggle', async () => {
  renderWithProviders(
    <MemoryRouter initialEntries={['/inbounds']}>
      <InboundsPage />
      <Location />
    </MemoryRouter>,
  );
  const manage = await screen.findByRole('button', { name: 'Edit in Settings › Connections' });

  const cells = (name: string) => within(screen.getByText(name).closest('tr')!);
  expect(cells('row-1').getByRole<HTMLButtonElement>('switch').disabled).toBe(true);
  expect(cells('row-1').queryByRole('button', { name: 'Edit' })).toBeNull();
  // A WebSocket connection only points at its inbound, which stays editable.
  expect(cells('row-2').getByRole<HTMLButtonElement>('switch').disabled).toBe(false);
  expect(cells('row-2').getByRole<HTMLButtonElement>('button', { name: 'Edit' }).disabled).toBe(
    false,
  );

  await act(async () => {
    fireEvent.click(manage);
  });

  expect(screen.getByTestId('location').textContent).toBe('/settings#connections');
});

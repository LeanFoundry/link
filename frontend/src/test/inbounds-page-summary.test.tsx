import { act } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { expect, it, vi } from 'vitest';

import InboundsPage from '@/pages/inbounds/InboundsPage';
import { renderWithProviders } from './test-utils';

vi.mock('@/hooks/useWebSocket', () => ({ useWebSocket: () => {} }));
vi.mock('@/pages/inbounds/useInbounds', () => ({
  useInbounds: () => ({
    fetched: true,
    fetchError: '',
    dbInbounds: [],
    clientCount: {},
    onlineClients: [],
    lastOnlineMap: {},
    inboundSpeed: {},
    totals: { up: 1, down: 2 },
    expireDiff: 0,
    trafficDiff: 0,
    ipLimitEnable: false,
    refresh: vi.fn(),
    hydrateInbound: vi.fn(),
    applyTrafficEvent: vi.fn(),
    applyClientStatsEvent: vi.fn(),
  }),
}));

it('summarises Inbounds with the total usage only', async () => {
  renderWithProviders(
    <MemoryRouter initialEntries={['/inbounds']}>
      <InboundsPage />
    </MemoryRouter>,
  );
  await act(async () => {});
  const titles = Array.from(document.querySelectorAll('.ant-statistic-title')).map(
    (el) => el.textContent,
  );
  expect(titles).toEqual(['Total Usage']);
});

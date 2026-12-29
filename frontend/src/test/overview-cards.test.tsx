import { fireEvent, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { expect, test, vi } from 'vitest';

import { Status } from '@/models/status';
import ConnectionsCard from '@/pages/index/ConnectionsCard';
import ServerCard from '@/pages/index/ServerCard';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

// jsdom has no canvas for the chart library to draw on.
vi.mock('@/components/viz', () => ({ Sparkline: () => null }));

function connection(id: number, name: string, type: string, enabled: boolean) {
  return {
    id,
    sortOrder: id,
    name,
    type,
    enabled,
    slug: `c${id}`,
    inboundId: 1,
    address: `c${id}.example.com`,
    port: 443,
    listenPort: 443,
    certMode: '',
    certFile: '',
    keyFile: '',
    publicKeySha256: '',
  };
}

// A connection that is switched off was once missing from view, which read as "it does not exist".
test('lists switched-off connections beside the ones in use', async () => {
  vi.mocked(HttpUtil.get).mockResolvedValue(
    new Msg(true, '', [
      connection(1, 'Cloudflare', 'ws-cdn', true),
      connection(2, 'Direct UDP', 'hysteria2', false),
    ]),
  );
  renderWithProviders(
    <MemoryRouter>
      <ConnectionsCard />
    </MemoryRouter>,
  );
  await screen.findByText('Direct UDP');
  const rows = screen.getAllByRole('listitem').map((row) => row.textContent);
  expect(rows).toEqual([
    'CloudflareOnWebSocket + TLS, via CDNc1.example.com:443',
    'Direct UDPOffHysteria2, directc2.example.com:443',
  ]);
});

test.each(['Unknown', ''])('still opens the version dialog when Xray reports "%s"', (version) => {
  const onOpenVersionSwitch = vi.fn();
  renderWithProviders(
    <ServerCard
      status={new Status({ xray: { state: 'error', version, errorMsg: '', color: '' } })}
      series={{ cpu: [], mem: [], diskUsage: [], netUp: [], netDown: [] }}
      onStopXray={vi.fn()}
      onRestartXray={vi.fn()}
      onOpenVersionSwitch={onOpenVersionSwitch}
    />,
  );

  fireEvent.click(screen.getByRole('button', { name: 'Version' }));

  expect(onOpenVersionSwitch).toHaveBeenCalledTimes(1);
});

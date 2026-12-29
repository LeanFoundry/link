import { act, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { expect, it, vi } from 'vitest';

import XrayPage from '@/pages/xray/XrayPage';
import { renderWithProviders } from './test-utils';

const state: { outbounds: unknown[] } = { outbounds: [] };

vi.mock('@/hooks/useXraySetting', () => ({
  useXraySetting: () => ({
    fetched: true,
    spinning: false,
    saveDisabled: true,
    fetchError: '',
    xraySetting: '{}',
    setXraySetting: vi.fn(),
    templateSettings: { outbounds: state.outbounds },
    setTemplateSettings: vi.fn(),
    inboundTags: [],
    clientReverseTags: [],
    fetchAll: vi.fn(),
    saveAll: vi.fn(),
    resetToDefault: vi.fn(),
  }),
}));

async function renderAdvanced(outbounds: unknown[]) {
  state.outbounds = outbounds;
  renderWithProviders(
    <MemoryRouter initialEntries={['/xray#advanced']}>
      <XrayPage />
    </MemoryRouter>,
  );
  await act(async () => {});
}

const chained = (protocol: string, tag: string) => ({
  protocol,
  tag,
  streamSettings: { sockopt: { dialerProxy: 'warp' } },
});

it('says which private-range rules of the raw config are ignored', async () => {
  await renderAdvanced([{ protocol: 'freedom', tag: 'direct' }]);

  expect(
    screen.queryByText(
      'Settings › VPN routing decides which private ranges users reach. A rule here that allows private IPs to a direct (freedom) outbound with no other condition is ignored.',
    ),
  ).not.toBeNull();
  expect(screen.queryByText(/dialerProxy/)).toBeNull();
});

// Xray applies a freedom outbound's finalRules only when it dials the target itself.
it('names the direct outbounds whose dialerProxy switches their rules off', async () => {
  await renderAdvanced([
    chained('freedom', 'first'),
    chained('Direct', 'second'),
    chained('vless', 'other'),
    { protocol: 'freedom', tag: 'plain', streamSettings: { sockopt: {} } },
  ]);

  expect(screen.getByText(/dialerProxy/).textContent).toBe(
    'Xray skips the private-range rules of a direct (freedom) outbound that uses dialerProxy, so its traffic can get past Settings › VPN routing: first, second',
  );
});

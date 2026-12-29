import { act, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { expect, it, vi } from 'vitest';

import XrayPage from '@/pages/xray/XrayPage';
import { renderWithProviders } from './test-utils';

const state = { saveDisabled: true };

vi.mock('@/hooks/useXraySetting', () => ({
  useXraySetting: () => ({
    fetched: true,
    spinning: false,
    saveDisabled: state.saveDisabled,
    fetchError: '',
    xraySetting: '{}',
    setXraySetting: vi.fn(),
    templateSettings: {},
    setTemplateSettings: vi.fn(),
    inboundTags: [],
    clientReverseTags: [],
    fetchAll: vi.fn(),
    saveAll: vi.fn(),
    resetToDefault: vi.fn(),
  }),
}));
vi.mock('@/pages/xray/basics', () => ({ BasicsTab: () => null }));
vi.mock('@/pages/xray/routing', () => ({ RoutingTab: () => null }));
vi.mock('@/pages/xray/dns', () => ({ DnsTab: () => null }));

async function renderPage(hash = '#basic') {
  renderWithProviders(
    <MemoryRouter initialEntries={[`/xray${hash}`]}>
      <XrayPage />
    </MemoryRouter>,
  );
  await act(async () => {});
}

it('opens on the first section in the menu', async () => {
  await renderPage('');
  expect(screen.getByRole('heading', { level: 2 }).textContent).toBe('Basic Routing');
});

it('titles the header bar with the section name and offers no restart button', async () => {
  await renderPage();
  expect(screen.getByRole('heading', { name: 'Basics' })).toBeTruthy();
  expect(screen.queryByRole('button', { name: /restart/i })).toBeNull();
});

it('names Xray in the banner only while there are unsaved changes', async () => {
  state.saveDisabled = true;
  await renderPage();
  expect(screen.queryByText(/Xray restarts/)).toBeNull();
});

it('warns that saving restarts Xray, not the panel, when the form is dirty', async () => {
  state.saveDisabled = false;
  await renderPage();
  expect(screen.getByText(/Xray restarts/)).toBeTruthy();
  expect(screen.queryByText(/restart the panel/)).toBeNull();
});

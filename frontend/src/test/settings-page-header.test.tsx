import { act, cleanup, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { expect, it, vi } from 'vitest';

import { AllSetting } from '@/models/setting';
import SettingsPage from '@/pages/settings/SettingsPage';
import { renderWithProviders } from './test-utils';

const state = { saveDisabled: false };

vi.mock('@/api/queries/useAllSettings', () => ({
  useAllSettings: () => ({
    allSetting: new AllSetting(),
    updateSetting: vi.fn(),
    fetched: true,
    spinning: false,
    setSpinning: vi.fn(),
    saveDisabled: state.saveDisabled,
    saveAll: vi.fn(),
    savePayload: vi.fn(),
  }),
}));

async function renderAt(hash: string) {
  state.saveDisabled = false;
  renderWithProviders(
    <MemoryRouter initialEntries={[`/settings${hash}`]}>
      <SettingsPage />
    </MemoryRouter>,
  );
  await act(async () => {});
}

it('shows the page-level Save on the panel section', async () => {
  await renderAt('#panel');
  expect(screen.getByRole('button', { name: 'Save' })).toBeTruthy();
});

// Credentials, 2FA and SSO each submit on their own, so a page-level Save would be dead weight.
it('hides the page-level Save on the security section', async () => {
  await renderAt('#security');
  expect(screen.queryByRole('button', { name: 'Save' })).toBeNull();
});

// Every section once carried the same title, and a restart button that only General needs.
it.each([
  ['', 'General', true],
  ['#connections', 'Connections', false],
  ['#security', 'Authentication', false],
])(
  'titles %s as the menu does and offers a restart only on General',
  async (hash, title, restart) => {
    await renderAt(hash);
    expect(screen.getByRole('heading', { level: 2 }).textContent).toBe(title);
    expect(screen.queryAllByRole('button', { name: 'Restart Panel' })).toHaveLength(
      restart ? 1 : 0,
    );
  },
);

it('shows the restart banner only while the form has unsaved changes', async () => {
  await renderAt('#panel');
  expect(screen.getByText(/Please restart the panel to apply changes/)).toBeTruthy();
  cleanup();
  state.saveDisabled = true;
  renderWithProviders(
    <MemoryRouter initialEntries={['/settings#panel']}>
      <SettingsPage />
    </MemoryRouter>,
  );
  await act(async () => {});
  expect(screen.queryByText(/Please restart the panel to apply changes/)).toBeNull();
});

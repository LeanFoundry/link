import { act, fireEvent, screen } from '@testing-library/react';
import { expect, it, vi } from 'vitest';

import { AllSetting } from '@/models/setting';
import SecurityTab from '@/pages/settings/SecurityTab';
import { HttpUtil } from '@/utils';
import { renderWithProviders } from './test-utils';

// Logging out reloads the page, so a warning about the rename must be acknowledged first.
it('shows the rename warning before logging out', async () => {
  const post = vi.spyOn(HttpUtil, 'post').mockImplementation(async (url: string) => ({
    success: true,
    msg: '',
    obj: url.endsWith('/updateUser') ? 'SSO still uses the old name' : null,
  }));
  renderWithProviders(
    <SecurityTab allSetting={new AllSetting()} updateSetting={vi.fn()} saveSetting={vi.fn()} />,
  );
  await act(async () => {});

  await act(async () => {
    fireEvent.click(screen.getByRole('button', { name: 'Confirm' }));
  });

  expect((await screen.findByRole('dialog')).textContent).toContain('SSO still uses the old name');
  expect(post.mock.calls.map((call) => call[0])).toEqual(['/panel/api/setting/updateUser']);
});

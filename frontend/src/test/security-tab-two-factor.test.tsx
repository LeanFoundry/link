import { act, fireEvent, screen, within } from '@testing-library/react';
import * as OTPAuth from 'otpauth';
import { expect, it, vi } from 'vitest';

import { AllSetting } from '@/models/setting';
import SecurityTab from '@/pages/settings/SecurityTab';
import { renderWithProviders } from './test-utils';

// The Security page has no page-level Save, so enabling 2FA has to persist the secret itself.
it('saves the new 2FA secret from the modal without the page-level Save', async () => {
  const saveSetting = vi.fn().mockResolvedValue({ success: true });
  const updateSetting = vi.fn();
  renderWithProviders(
    <SecurityTab
      allSetting={new AllSetting({ twoFactorEnable: false })}
      updateSetting={updateSetting}
      saveSetting={saveSetting}
    />,
  );
  await act(async () => {});

  fireEvent.click(screen.getByRole('tab', { name: 'Two-factor authentication' }));
  fireEvent.click(screen.getByRole('switch'));
  const dialog = await screen.findByRole('dialog');
  const token = dialog.querySelector('.qr-token')?.textContent ?? '';
  const code = new OTPAuth.TOTP({
    algorithm: 'SHA1',
    digits: 6,
    period: 30,
    secret: token,
  }).generate();
  fireEvent.change(within(dialog).getByLabelText('Code'), { target: { value: code } });
  await act(async () => {
    fireEvent.click(within(dialog).getByRole('button', { name: 'Confirm' }));
  });

  expect(saveSetting).toHaveBeenCalledWith(
    expect.objectContaining({ twoFactorEnable: true, twoFactorToken: token }),
  );
});

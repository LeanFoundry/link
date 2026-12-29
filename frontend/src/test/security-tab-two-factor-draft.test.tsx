import { useEffect, type ReactNode } from 'react';
import { act, fireEvent, screen, within } from '@testing-library/react';
import * as OTPAuth from 'otpauth';
import { expect, it, vi } from 'vitest';

import { useAllSettings } from '@/api/queries/useAllSettings';
import SecurityTab from '@/pages/settings/SecurityTab';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

let settings: ReturnType<typeof useAllSettings>;

function Harness(): ReactNode {
  const current = useAllSettings();
  useEffect(() => {
    settings = current;
  });
  if (!current.fetched) return null;
  return (
    <SecurityTab
      allSetting={current.allSetting}
      updateSetting={current.updateSetting}
      saveSetting={current.savePayload}
    />
  );
}

it('enables 2FA without saving unsaved General edits, and keeps them pending', async () => {
  let stored = { webPort: 2053, twoFactorEnable: false };
  const updates: Record<string, unknown>[] = [];
  vi.mocked(HttpUtil.post).mockImplementation(async (url: string, body?: unknown) => {
    if (url.endsWith('/setting/all')) return new Msg(true, '', stored);
    if (url.endsWith('/setting/update')) {
      updates.push(body as Record<string, unknown>);
      stored = body as typeof stored;
    }
    return new Msg(true, '', {});
  });
  renderWithProviders(<Harness />);
  await act(async () => {});
  act(() => settings.updateSetting({ webPort: 3000 }));

  fireEvent.click(screen.getByRole('tab', { name: 'Two-factor authentication' }));
  fireEvent.click(screen.getByRole('switch'));
  const dialog = await screen.findByRole('dialog');
  const secret = dialog.querySelector('.qr-token')?.textContent ?? '';
  const code = new OTPAuth.TOTP({ algorithm: 'SHA1', digits: 6, period: 30, secret }).generate();
  fireEvent.change(within(dialog).getByLabelText('Code'), { target: { value: code } });
  await act(async () => {
    fireEvent.click(within(dialog).getByRole('button', { name: 'Confirm' }));
  });
  await act(async () => {});

  expect(updates).toHaveLength(1);
  expect(updates[0]).toMatchObject({ webPort: 2053, twoFactorEnable: true });
  expect(settings.allSetting.webPort).toBe(3000);
  expect(settings.saveDisabled).toBe(false);
});

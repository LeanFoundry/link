import { act, fireEvent, screen } from '@testing-library/react';
import { expect, it, vi } from 'vitest';

import { AllSetting } from '@/models/setting';
import SecurityTab from '@/pages/settings/SecurityTab';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

it('offers a retry instead of a saveable default form when the SSO config fails to load', async () => {
  let fail = true;
  vi.mocked(HttpUtil.get).mockImplementation(async (url: string) => {
    if (!url.includes('oidcConfig')) return new Msg(true, '', []);
    return fail
      ? new Msg(false, 'connection lost')
      : new Msg(true, '', { issuerUrl: 'https://idp.example.com/' });
  });
  renderWithProviders(
    <SecurityTab allSetting={new AllSetting()} updateSetting={vi.fn()} saveSetting={vi.fn()} />,
  );
  await act(async () => {});
  fireEvent.click(screen.getByRole('tab', { name: /SSO Config/ }));
  await act(async () => {});

  expect(screen.queryByRole('button', { name: /Save SSO Settings/ })).toBeNull();
  expect(screen.getByRole('alert').textContent).toContain('connection lost');

  fail = false;
  await act(async () => {
    fireEvent.click(screen.getByRole('button', { name: 'Refresh' }));
  });

  expect(screen.getByDisplayValue('https://idp.example.com/')).toBeTruthy();
  expect(screen.getByRole('button', { name: /Save SSO Settings/ })).toBeTruthy();
});

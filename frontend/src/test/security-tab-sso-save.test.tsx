import { act, fireEvent, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { AllSetting } from '@/models/setting';
import SecurityTab from '@/pages/settings/SecurityTab';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

describe('SecurityTab SSO settings', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('sends the saved configuration as JSON', async () => {
    // setup.components.ts mocks HttpUtil; the real post decides how the body is encoded.
    vi.mocked(HttpUtil.post).mockRestore();
    vi.mocked(HttpUtil.get).mockImplementation(async (url: string) =>
      url.includes('oidcConfig')
        ? new Msg(true, '', { enabled: true, issuerUrl: 'https://idp.example.com/' })
        : new Msg(true, '', []),
    );
    const saves: RequestInit[] = [];
    vi.stubGlobal('fetch', async (input: RequestInfo | URL, init: RequestInit = {}) => {
      if (String(input).includes('oidcConfig')) saves.push(init);
      return Response.json({ success: true, obj: 'token' });
    });
    renderWithProviders(
      <SecurityTab allSetting={new AllSetting()} updateSetting={vi.fn()} saveSetting={vi.fn()} />,
    );
    await act(async () => {});
    fireEvent.click(screen.getByRole('tab', { name: /SSO Config/ }));
    await act(async () => {});

    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: /Save SSO Settings/ }));
    });

    await vi.waitFor(() => expect(saves).toHaveLength(1));
    expect(new Headers(saves[0].headers).get('Content-Type')).toContain('application/json');
    expect(JSON.parse(String(saves[0].body))).toMatchObject({
      enabled: true,
      issuerUrl: 'https://idp.example.com/',
    });
  });
});

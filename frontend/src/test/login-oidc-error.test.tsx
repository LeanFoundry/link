import { act, fireEvent, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import LoginPage from '@/pages/login/LoginPage';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

async function alertFor(query: string) {
  window.history.replaceState(null, '', query);
  renderWithProviders(<LoginPage />);
  await act(async () => {});
  return document.querySelector('.ant-alert')?.textContent ?? '';
}

describe('LoginPage SSO error', () => {
  afterEach(() => window.history.replaceState(null, '', '/'));

  it('never shows text taken from the URL', async () => {
    const shown = await alertFor('/?oidc_error=Account+locked%2C+contact+support');

    expect(shown).toBe('Single sign-on failed');
  });

  it('translates a known error code', async () => {
    expect(await alertFor('/?oidc_error=sessionExpired')).toBe(
      'Login session expired; please try again',
    );
  });
});

describe('LoginPage sign-in choices', () => {
  it('leads with single sign-on and opens the password form on request', async () => {
    vi.mocked(HttpUtil.get).mockResolvedValueOnce(
      new Msg(true, '', { enabled: true, providerName: 'SSO', loginUrl: '/auth/oidc/login' }),
    );
    renderWithProviders(<LoginPage />);
    const sso = await screen.findByRole('link', { name: 'Continue with SSO' });
    expect(sso.getAttribute('href')).toBe('/auth/oidc/login');
    expect(screen.queryByLabelText('Username')).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: 'Use a password' }));
    expect(screen.getByLabelText('Username')).toBeTruthy();
  });
});

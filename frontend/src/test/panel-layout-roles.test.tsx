import { act, screen } from '@testing-library/react';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { afterEach, expect, test, vi } from 'vitest';

import PanelLayout from '@/layouts/PanelLayout';
import AppSidebar from '@/layouts/AppSidebar';
import { renderWithProviders } from './test-utils';

const bridge = vi.hoisted(() => ({ opened: 0 }));
vi.mock('@/api/websocketBridge', () => ({
  useWebSocketBridge: () => {
    bridge.opened += 1;
  },
}));

afterEach(() => {
  delete window.X_UI_IS_ADMIN;
  bridge.opened = 0;
});

async function open(path: string) {
  const router = createMemoryRouter(
    [
      {
        path: '/',
        element: <PanelLayout />,
        children: [
          { path: 'my-vpn', element: <AppSidebar /> },
          { path: 'clients', element: <AppSidebar /> },
        ],
      },
    ],
    { initialEntries: [path] },
  );
  renderWithProviders(<RouterProvider router={router} />);
  await act(async () => {});
  return router;
}

function menuTexts() {
  return screen.getAllByRole('menuitem').map((item) => item.textContent);
}

test('keeps a normal user on My VPN, without the pages and live feed of administrators', async () => {
  window.X_UI_IS_ADMIN = false;
  const router = await open('/clients');
  expect(router.state.location.pathname).toBe('/my-vpn');
  expect(menuTexts()).toEqual(['My VPN', 'Log Out']);
  expect(document.querySelector('.sidebar-command-trigger')).toBeNull();
  expect(bridge.opened).toBe(0);
});

test('lists My VPN beside the administration pages for an administrator', async () => {
  window.X_UI_IS_ADMIN = true;
  const router = await open('/clients');
  expect(router.state.location.pathname).toBe('/clients');
  expect(menuTexts()).toEqual([
    'Overview',
    'My VPN',
    'Clients',
    'Inbounds',
    'Xray Configs',
    'Panel Settings',
    'Log Out',
  ]);
});

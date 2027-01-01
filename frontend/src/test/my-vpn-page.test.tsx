import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import MyVpnPage from '@/pages/my-vpn/MyVpnPage';
import { ClipboardManager, HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

function setupFor(token: string, slug: string) {
  const at = (file: string) => ({
    url: `https://vpn.example.com/p/${token}/${slug}/${file}.json`,
    importUrl: `sing-box://import-remote-profile?url=${token}-${slug}-${file}`,
  });
  return {
    split: at('split'),
    full: at('full'),
    vlessLink: `vless://${token}@${slug}`,
  };
}

const laptop = {
  id: 1,
  name: 'Laptop',
  status: 'active',
  online: true,
  lastSeen: 0,
  up: 1024,
  down: 2048,
  total: 0,
  expiryTime: 0,
  canRemove: true,
  removeBlocked: '',
  setup: {
    cloudflare: setupFor('lap', 'cloudflare'),
    direct: setupFor('lap', 'direct'),
  },
};
const phone = {
  ...laptop,
  id: 2,
  name: 'Phone',
  online: false,
  status: 'disabled',
  setup: {},
};
const profile = {
  email: 'sari@example.com',
  displayName: 'Sari',
  isAdmin: false,
  deviceLimit: 5,
  addBlocked: '',
  ranges: ['192.168.10.0/24', '192.168.20.0/24'],
  dnsServer: '1.1.1.1',
  connections: [
    { name: 'Cloudflare', slug: 'cloudflare', type: 'ws-cdn' },
    { name: 'Direct', slug: 'direct', type: 'ws-direct' },
  ],
  devices: [laptop, phone],
};

const get = vi.mocked(HttpUtil.get);
const post = vi.mocked(HttpUtil.post);

async function renderPage(view: unknown) {
  get.mockImplementation(async () => new Msg(true, '', view));
  renderWithProviders(
    <MemoryRouter>
      <MyVpnPage />
    </MemoryRouter>,
  );
  await screen.findByText('Your devices');
}

async function click(element: HTMLElement) {
  await act(async () => {
    fireEvent.click(element);
  });
}

function shownUrl() {
  return document.querySelector('.my-vpn-url')?.textContent;
}

beforeEach(() => {
  get.mockReset();
  post.mockReset();
});

describe('My VPN', () => {
  it('offers the first connection with private-only routing, then follows both choices', async () => {
    await renderPage(profile);
    expect(shownUrl()).toBe('https://vpn.example.com/p/lap/cloudflare/split.json');
    screen.getByText(
      'Only 192.168.10.0/24 and 192.168.20.0/24 and DNS (1.1.1.1, 76.76.2.11) use the VPN. Websites and apps use your normal connection.',
    );

    await click(screen.getByText('Direct'));
    await click(screen.getByText('All traffic'));

    expect(shownUrl()).toBe('https://vpn.example.com/p/lap/direct/full.json');
    expect(screen.getByRole('link', { name: 'Open in sing-box' }).getAttribute('href')).toBe(
      'sing-box://import-remote-profile?url=lap-direct-full',
    );
    expect(screen.getByAltText(/^QR code/).getAttribute('src')).toBe(
      '/me/api/qr?device=1&connection=direct&mode=full',
    );
  });

  it('names the device whose profile URL it shows', async () => {
    const tablet = { ...laptop, id: 9, name: 'Big Tab' };
    await renderPage({ ...profile, devices: [laptop, tablet] });
    expect(screen.queryByText('Profile URL for Laptop')?.tagName).toBe('H4');

    await click(screen.getByRole('button', { name: /Big Tab/ }));
    expect(screen.queryByText('Profile URL for Big Tab')?.tagName).toBe('H4');
    expect(screen.queryByText('Profile URL for Laptop')?.tagName).toBeUndefined();
  });

  it('gives no profile URL for a device that is turned off', async () => {
    await renderPage(profile);
    await click(screen.getByRole('button', { name: /Phone/ }));
    screen.getByText('This device cannot connect now. Ask an administrator.');
    expect(shownUrl()).toBeUndefined();
  });

  it('says when copying failed', async () => {
    const copyText = vi.spyOn(ClipboardManager, 'copyText').mockResolvedValue(false);
    await renderPage(profile);
    await click(screen.getByRole('button', { name: 'Copy URL' }));
    await screen.findByText('Copying failed. Select the text and copy it by hand.');
    expect(copyText).toHaveBeenCalledWith('https://vpn.example.com/p/lap/cloudflare/split.json');
    copyText.mockRestore();
  });

  it('selects the device it just added', async () => {
    await renderPage(profile);
    const tablet = {
      ...laptop,
      id: 3,
      name: 'Tablet',
      setup: { cloudflare: setupFor('tab', 'cloudflare') },
    };
    post.mockResolvedValue(new Msg(true, '', { id: 3 }));
    get.mockImplementation(
      async () => new Msg(true, '', { ...profile, devices: [laptop, phone, tablet] }),
    );

    await click(screen.getByRole('button', { name: 'Add device' }));
    fireEvent.change(screen.getByLabelText('Device name'), {
      target: { value: 'Tablet' },
    });
    await click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Add' }));

    await waitFor(() =>
      expect(shownUrl()).toBe('https://vpn.example.com/p/tab/cloudflare/split.json'),
    );
  });

  // Reading the profile again would create the next device before the person has read the notice.
  it('does not read the profile again after the last device is removed', async () => {
    await renderPage({
      ...profile,
      addBlocked: 'Limit reached.',
      devices: [laptop],
    });
    post.mockResolvedValue(new Msg(true, '', { remaining: 0, newOnNextVisit: true }));
    const reads = get.mock.calls.length;

    await click(screen.getByRole('button', { name: 'Remove device' }));
    await click(await screen.findByRole('button', { name: 'Remove' }));

    await screen.findByText(
      'Laptop was removed. It was your last device. Reload this page to get a new one with a new URL.',
    );
    screen.getByText('You have no devices.');
    expect(screen.getByRole('button', { name: 'Add device' }).hasAttribute('disabled')).toBe(false);
    expect(get.mock.calls.length).toBe(reads);
  });
});

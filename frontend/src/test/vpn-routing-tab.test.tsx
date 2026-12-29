import { act, fireEvent, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { AllSetting } from '@/models/setting';
import SettingsPage from '@/pages/settings/SettingsPage';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

const post = vi.mocked(HttpUtil.post);

let stored: Partial<AllSetting>;
let updateReply: Msg<unknown>;

beforeEach(() => {
  stored = { vpnRangeMode: 'custom', vpnPrivateRanges: '["192.168.10.0/24","192.168.20.0/24"]' };
  updateReply = new Msg(true, '', null);
  post.mockClear();
  post.mockImplementation(async (url: string) =>
    url.endsWith('/setting/all') ? new Msg(true, '', { ...new AllSetting(stored) }) : updateReply,
  );
});

async function renderTab() {
  renderWithProviders(
    <MemoryRouter initialEntries={['/settings#vpn-routing']}>
      <SettingsPage />
    </MemoryRouter>,
  );
  await screen.findByText('Private networks users can reach');
}

const ranges = () => screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Allowed ranges' });
const emptyNote = 'No range listed: users cannot reach any private network.';

async function save() {
  await act(async () => {
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  });
}

function savedBody() {
  return post.mock.calls.find((call) => call[0] === '/panel/api/setting/update')?.[1];
}

describe('VPN routing tab', () => {
  it('shows the stored ranges one per line and saves the typed lines as a JSON list', async () => {
    await renderTab();
    expect(ranges().value).toBe('192.168.10.0/24\n192.168.20.0/24');

    fireEvent.change(ranges(), { target: { value: ' 10.1.0.0/16 \n\n' } });
    expect(ranges().value).toBe(' 10.1.0.0/16 \n\n');
    await save();

    expect(savedBody()).toMatchObject({ vpnPrivateRanges: '["10.1.0.0/16"]' });
  });

  it('switches to all private ranges and keeps the custom list', async () => {
    await renderTab();

    fireEvent.click(screen.getByRole('radio', { name: /All private ranges/ }));
    expect(ranges().disabled).toBe(true);
    await save();

    expect(savedBody()).toMatchObject({
      vpnRangeMode: 'all',
      vpnPrivateRanges: '["192.168.10.0/24","192.168.20.0/24"]',
    });
  });

  it('says that an empty custom list reaches no private network', async () => {
    await renderTab();
    expect(screen.queryByText(emptyNote)).toBeNull();

    fireEvent.change(ranges(), { target: { value: '' } });

    expect(screen.queryByText(emptyNote)).not.toBeNull();
  });

  it.each([
    ['Allowed ranges', '10.0.0.1/8', 'private range "10.0.0.1/8" has host bits set'],
    ['DNS server, always through the VPN', '127.0.0.1', 'VPN DNS server must be an IPv4 address'],
  ])('shows the refusal next to "%s" and keeps what was typed', async (name, typed, reason) => {
    updateReply = new Msg(false, `Modify Settings (${reason})`, null);
    await renderTab();
    const field = screen.getByRole<HTMLInputElement>('textbox', { name });
    fireEvent.change(field, { target: { value: typed } });

    await save();

    const item = field.closest('.ant-form-item')!;
    expect(item.querySelector('.ant-form-item-explain-error')?.textContent).toBe(
      `Modify Settings (${reason})`,
    );
    expect(field.value).toBe(typed);
    expect(document.querySelectorAll('.ant-form-item-explain-error')).toHaveLength(1);
  });

  it('says beside Save which changes reconnect everyone', async () => {
    await renderTab();

    expect(
      screen.queryByText(
        'Saving a new mode, range in use or DNS server reconnects everyone briefly. Devices pick it up at their next profile update.',
      ),
    ).not.toBeNull();
  });
});

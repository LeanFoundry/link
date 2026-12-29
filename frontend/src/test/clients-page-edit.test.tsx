import { act, fireEvent, screen, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import ClientsPage from '@/pages/clients/ClientsPage';
import { HttpUtil, Msg } from '@/utils';
import { makeTestQueryClient, renderWithProviders } from './test-utils';

vi.mock('@/hooks/useWebSocket', () => ({ useWebSocket: () => {} }));

const EMAIL = 'user@example.test';
const ROW = {
  id: 1,
  email: EMAIL,
  enable: true,
  totalGB: 0,
  expiryTime: 0,
  inboundIds: [1],
  traffic: { up: 0, down: 0 },
};
const INBOUNDS = [
  { id: 1, tag: 'in-ws', protocol: 'vless', port: 1001, enable: true, tlsFlowCapable: false },
  { id: 2, tag: 'in-reality', protocol: 'vless', port: 1002, enable: true, tlsFlowCapable: true },
];

function page(filtered: number) {
  return new Msg(true, '', {
    items: [ROW],
    total: filtered,
    filtered,
    page: 1,
    pageSize: 25,
    summary: {
      total: filtered,
      active: filtered,
      onlineCount: 0,
      depletedCount: 0,
      expiringCount: 0,
      deactiveCount: 0,
      online: [],
      depleted: [],
      expiring: [],
      deactive: [],
    },
  });
}

async function flush() {
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 20));
  });
}

async function renderPage() {
  renderWithProviders(
    <MemoryRouter initialEntries={['/clients']}>
      <ClientsPage />
    </MemoryRouter>,
  );
  await flush();
  await screen.findByText(EMAIL);
}

async function clickEdit() {
  const row = document.querySelector('.ant-table-tbody tr[data-row-key]') as HTMLElement;
  fireEvent.click(within(row).getByRole('button', { name: 'Edit' }));
  await flush();
}

function mockPanel(hydrate: Msg<unknown>) {
  vi.spyOn(HttpUtil, 'get').mockImplementation(async (url: string) => {
    if (url.includes('/clients/list/paged')) return page(1);
    if (url.includes('/clients/get/')) return hydrate;
    if (url.includes('/inbounds/options')) return new Msg(true, '', INBOUNDS);
    return new Msg(true, '', null);
  });
  return vi.spyOn(HttpUtil, 'post').mockImplementation(async (url: string) => {
    if (url.includes('/setting/defaultSettings')) return new Msg(true, '', {});
    if (url.includes('/clients/onlines')) return new Msg(true, '', []);
    return new Msg(true, '', null);
  });
}

beforeEach(() => localStorage.clear());
afterEach(() => vi.restoreAllMocks());

describe('Clients page edit', () => {
  // The update strips or writes flow only on inbounds already attached when it runs.
  it('attaches a new inbound before the update that carries its flow', async () => {
    const post = mockPanel(
      new Msg(true, '', { client: { ...ROW, uuid: 'u', subId: 's' }, inboundIds: [1] }),
    );
    await renderPage();
    await clickEdit();
    const dialog = await screen.findByRole('dialog');

    fireEvent.click(within(dialog).getByRole('button', { name: /select all/i }));
    fireEvent.click(within(dialog).getByRole('tab', { name: 'Credentials' }));
    const flow = within(dialog).getByRole('combobox', { name: 'Flow' });
    fireEvent.mouseDown(flow.closest('.ant-select') as HTMLElement);
    fireEvent.click(await screen.findByTitle('xtls-rprx-vision'));
    fireEvent.click(within(dialog).getByRole('button', { name: /save/i }));
    await flush();

    const writes = post.mock.calls.filter(([url]) => /\/(attach|update\/)/.test(url));
    expect(writes.map(([url]) => url.replace(/^.*\/clients\//, ''))).toEqual([
      `${encodeURIComponent(EMAIL)}/attach`,
      `update/${encodeURIComponent(EMAIL)}`,
    ]);
    expect((writes[1][1] as { flow: string }).flow).toBe('xtls-rprx-vision');
  });

  // A failed save must not leave the client on the inbounds it had just been given.
  it('detaches the new inbound when the update fails', async () => {
    const post = mockPanel(
      new Msg(true, '', { client: { ...ROW, uuid: 'u', subId: 's' }, inboundIds: [1] }),
    );
    post.mockImplementation(async (url: string) => {
      if (url.includes('/clients/update/')) return new Msg(false, 'boom', null);
      if (url.includes('/setting/defaultSettings')) return new Msg(true, '', {});
      return new Msg(true, '', url.includes('/clients/onlines') ? [] : null);
    });
    await renderPage();
    await clickEdit();
    const dialog = await screen.findByRole('dialog');

    fireEvent.click(within(dialog).getByRole('button', { name: /select all/i }));
    fireEvent.click(within(dialog).getByRole('button', { name: /save/i }));
    await flush();

    const detaches = post.mock.calls.filter(([url]) => url.endsWith('/detach'));
    expect(detaches.map(([, body]) => body)).toEqual([{ inboundIds: [2] }]);
  });
});

describe('Clients page failed fetch', () => {
  // The table row lacks flow, reverse tag and reset cycle: saving from it wipes them.
  it('does not open the edit form when the client cannot be fetched', async () => {
    mockPanel(new Msg(false, 'boom', null));
    await renderPage();
    await clickEdit();
    await act(() => import('@/pages/clients/ClientFormModal'));
    await flush();

    expect(document.querySelectorAll('[role="dialog"]').length).toBe(0);
  });
});

describe('Clients page pagination', () => {
  it('returns to the last page when the open page no longer exists', async () => {
    let filtered = 26;
    mockPanel(new Msg(true, '', null));
    vi.mocked(HttpUtil.get).mockImplementation(async (url: string) => {
      if (url.includes('/inbounds/options')) return new Msg(true, '', []);
      const asked = Number(new URL(url, 'http://panel.test').searchParams.get('page'));
      const msg = page(filtered);
      const email = asked === 1 ? 'first@example.test' : 'last@example.test';
      (msg.obj as { items: unknown[] }).items =
        (asked - 1) * 25 < filtered ? [{ ...ROW, email }] : [];
      return msg;
    });
    const queryClient = makeTestQueryClient();
    renderWithProviders(
      <MemoryRouter initialEntries={['/clients']}>
        <ClientsPage />
      </MemoryRouter>,
      { queryClient },
    );
    await flush();
    fireEvent.click(await screen.findByTitle('2'));
    await screen.findByText('last@example.test');

    filtered = 25;
    await act(() => queryClient.invalidateQueries());
    await flush();

    expect(screen.queryByText('first@example.test')).not.toBeNull();
  });
});

describe('Clients page status', () => {
  // Nothing records subscription fetches since the subscription server was removed.
  it('shows no subscription fetch date in the status tooltip or the client info', async () => {
    mockPanel(new Msg(true, '', { client: ROW, inboundIds: [1] }));
    await renderPage();
    const row = document.querySelector('.ant-table-tbody tr[data-row-key]') as HTMLElement;

    fireEvent.mouseEnter(within(row).getByText('Offline'));
    const tooltip = await screen.findByRole('tooltip');
    expect(tooltip.textContent).toBe('Last Online: -');

    fireEvent.click(within(row).getByRole('button', { name: 'More' }));
    fireEvent.click(await screen.findByRole('menuitem', { name: /client information/i }));
    await act(() => import('@/pages/clients/ClientInfoModal'));
    const dialog = await screen.findByRole('dialog');
    expect(dialog.textContent).toContain('Last Online');
    expect(dialog.textContent).not.toContain('Last Subscription Fetch');
  });
});

describe('Clients page selection', () => {
  const OTHER = { ...ROW, id: 2, email: 'other@example.test' };

  function mockTwoPages() {
    mockPanel(new Msg(true, '', null));
    vi.spyOn(HttpUtil, 'get').mockImplementation(async (url: string) => {
      if (url.includes('/inbounds/options')) return new Msg(true, '', INBOUNDS);
      if (!url.includes('/clients/list/paged')) return new Msg(true, '', null);
      const second = url.includes('page=2');
      return new Msg(true, '', { ...(page(30).obj as object), items: [second ? OTHER : ROW] });
    });
  }

  const tickRow = (email: string) => {
    const row = document.querySelector(`tr[data-row-key="${email}"]`) as HTMLElement;
    fireEvent.click(within(row).getByRole('checkbox'));
  };

  it('keeps the rows ticked on another page', async () => {
    mockTwoPages();
    await renderPage();
    tickRow(EMAIL);
    fireEvent.click(screen.getByTitle('2'));
    await screen.findByText(OTHER.email);
    tickRow(OTHER.email);
    await flush();
    expect(screen.getByText('2 selected')).toBeTruthy();
  });

  // A bulk action must never reach a row the current filter hides.
  it('clears the selection when the search changes', async () => {
    mockTwoPages();
    await renderPage();
    tickRow(EMAIL);
    expect(screen.getByText('1 selected')).toBeTruthy();
    fireEvent.change(screen.getByPlaceholderText(/search/i), { target: { value: 'zzz' } });
    await act(() => new Promise((resolve) => setTimeout(resolve, 350)));
    expect(screen.queryByText('1 selected')).toBeNull();
  });

  it('selects all cards of one page without dropping the other pages', async () => {
    const real = window.matchMedia;
    vi.spyOn(window, 'matchMedia').mockImplementation((query) => ({
      ...real(query),
      matches: query.startsWith('(max-width'),
      addEventListener: () => {},
      removeEventListener: () => {},
    }));
    mockTwoPages();
    renderWithProviders(
      <MemoryRouter initialEntries={['/clients']}>
        <ClientsPage />
      </MemoryRouter>,
    );
    await screen.findByText(EMAIL);
    fireEvent.click(screen.getByRole('checkbox', { name: /select all/i }));
    fireEvent.click(screen.getByTitle('2'));
    await screen.findByText(OTHER.email);
    fireEvent.click(screen.getByRole('checkbox', { name: /select all/i }));
    await flush();
    expect(screen.getByText('2 selected')).toBeTruthy();
  });
});

describe('Clients page selection after a change', () => {
  const OTHER = { ...ROW, id: 2, email: 'other@example.test' };

  // Ticks both rows, then returns the emails the next bulk delete posts.
  async function tickBoth() {
    const post = mockPanel(new Msg(true, '', { client: ROW, inboundIds: [1] }));
    vi.spyOn(HttpUtil, 'get').mockImplementation(async (url: string) => {
      if (url.includes('/inbounds/options')) return new Msg(true, '', INBOUNDS);
      if (url.includes('/clients/get/'))
        return new Msg(true, '', { client: { ...ROW, uuid: 'u', subId: 's' }, inboundIds: [1] });
      if (!url.includes('/clients/list/paged')) return new Msg(true, '', null);
      return new Msg(true, '', { ...(page(2).obj as object), items: [ROW, OTHER] });
    });
    await renderPage();
    for (const email of [EMAIL, OTHER.email]) {
      const row = document.querySelector(`tr[data-row-key="${email}"]`) as HTMLElement;
      fireEvent.click(within(row).getByRole('checkbox'));
    }
    return post;
  }

  // Closed dialogs can linger in jsdom, so act on the newest one.
  async function confirmDelete() {
    await flush();
    const dialog = screen.getAllByRole('dialog').at(-1) as HTMLElement;
    fireEvent.click(within(dialog).getByRole('button', { name: 'Delete' }));
  }

  async function bulkDeletedEmails(post: Awaited<ReturnType<typeof tickBoth>>) {
    fireEvent.click(screen.getByRole('button', { name: /^delete/i }));
    await confirmDelete();
    await flush();
    const call = post.mock.calls.find(([url]) => url.endsWith('/bulkDel'));
    return (call?.[1] as { emails: string[] } | undefined)?.emails;
  }

  const rowButton = (email: string, name: string) =>
    within(document.querySelector(`tr[data-row-key="${email}"]`) as HTMLElement).getByRole(
      'button',
      { name },
    );

  it('drops a deleted client from the selection', async () => {
    const post = await tickBoth();
    fireEvent.click(rowButton(EMAIL, 'More'));
    fireEvent.click(await screen.findByRole('menuitem', { name: /delete/i }));
    await confirmDelete();
    await flush();

    expect(await bulkDeletedEmails(post)).toEqual([OTHER.email]);
  });

  it('follows a renamed client in the selection', async () => {
    const post = await tickBoth();
    fireEvent.click(rowButton(EMAIL, 'Edit'));
    await flush();
    const dialog = await screen.findByRole('dialog');
    fireEvent.change(within(dialog).getByDisplayValue(EMAIL), {
      target: { value: 'renamed@example.test' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: /save/i }));
    await flush();

    expect(await bulkDeletedEmails(post)).toEqual(['renamed@example.test', OTHER.email]);
  });
});

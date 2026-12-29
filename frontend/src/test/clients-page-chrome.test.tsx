import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import ClientsPage from '@/pages/clients/ClientsPage';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

vi.mock('@/hooks/useWebSocket', () => ({ useWebSocket: () => {} }));

function summaryFor(total: number) {
  return {
    total,
    active: total,
    onlineCount: 0,
    depletedCount: 0,
    expiringCount: 0,
    deactiveCount: 0,
    online: [],
    depleted: [],
    expiring: [],
    deactive: [],
  };
}

function mockPanel(count: number) {
  const items = Array.from({ length: count }, (_, i) => ({
    id: i + 1,
    email: `user${i + 1}@example.test`,
    enable: true,
    totalGB: 0,
    expiryTime: 0,
    inboundIds: [],
    traffic: { up: 1, down: 2 },
  }));
  vi.spyOn(HttpUtil, 'get').mockImplementation(async (url: string) => {
    if (url.includes('/clients/list/paged'))
      return new Msg(true, '', {
        items,
        total: count,
        filtered: count,
        page: 1,
        pageSize: 25,
        summary: summaryFor(count),
      });
    if (url.includes('/inbounds/options')) return new Msg(true, '', []);
    return new Msg(true, '', null);
  });
  vi.spyOn(HttpUtil, 'post').mockImplementation(async (url: string) => {
    if (url.includes('/setting/defaultSettings')) return new Msg(true, '', {});
    if (url.includes('/clients/onlines')) return new Msg(true, '', []);
    return new Msg(true, '', null);
  });
}

async function renderPage(count: number) {
  mockPanel(count);
  const view = renderWithProviders(
    <MemoryRouter initialEntries={['/clients']}>
      <ClientsPage />
    </MemoryRouter>,
  );
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 20));
  });
  await screen.findByText('user1@example.test');
  return view;
}

beforeEach(() => localStorage.clear());
afterEach(() => vi.restoreAllMocks());

describe('Clients page chrome', () => {
  it('labels the add button and the enable column with the shared wording', async () => {
    await renderPage(2);
    expect(screen.getByRole('button', { name: 'Add person' })).toBeTruthy();
    expect(screen.getByRole('columnheader', { name: 'Enabled' })).toBeTruthy();
  });

  it('opens with an Actions column holding Edit and a more menu', async () => {
    await renderPage(2);
    const headers = Array.from(document.querySelectorAll('.ant-table-thead th'));
    expect(headers[1].textContent).toBe('Actions');
    const row = document.querySelector('.ant-table-tbody tr[data-row-key]') as HTMLElement;
    expect(within(row).getByRole('button', { name: 'Edit' })).toBeTruthy();
    expect(within(row).queryByRole('button', { name: 'QR Code' })).toBeNull();
    fireEvent.click(within(row).getByRole('button', { name: /more/i }));
    const dropdown = (await waitFor(() => {
      const el = document.querySelector('.ant-dropdown');
      if (!el) throw new Error('menu not open');
      return el;
    })) as HTMLElement;
    const items = within(dropdown)
      .getAllByRole('menuitem')
      .map((el) => el.textContent);
    expect(items).toEqual(['QR Code', 'Client Information', 'Reset Traffic', 'Delete']);
  });

  it('right-aligns the numeric columns and leaves text columns left', async () => {
    await renderPage(2);
    const align = (title: string) =>
      (
        Array.from(document.querySelectorAll('.ant-table-thead th')).find(
          (th) => th.textContent?.trim() === title,
        ) as HTMLElement
      ).style.textAlign;
    for (const title of ['Person / device', 'Enabled'])
      expect(align(title)).not.toMatch(/center|right/);
    expect(['Traffic', 'Speed', 'Remaining', 'Duration'].map(align)).toEqual([
      'right',
      'right',
      'right',
      'right',
    ]);
  });

  it('offers a grey More button next to the primary Add button', async () => {
    await renderPage(2);
    const toolbar = within(document.querySelector('.ant-card-head') as HTMLElement);
    const add = toolbar.getByRole('button', { name: 'Add person' });
    const more = toolbar.getByRole('button', { name: 'More' });
    expect(add.className).toContain('ant-btn-primary');
    expect(more.className).toContain('ant-btn-default');
    expect(add.compareDocumentPosition(more) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it('puts search in the toolbar and offers Filter and sort only above 10 clients', async () => {
    const { unmount } = await renderPage(10);
    const head = () => within(document.querySelector('.ant-card-head') as HTMLElement);
    expect(head().getByRole('textbox', { name: 'Search' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Filter' })).toBeNull();
    expect(screen.queryByRole('combobox', { name: 'Sort' })).toBeNull();
    unmount();
    await renderPage(11);
    expect(head().getByRole('button', { name: 'Filter' })).toBeTruthy();
    expect(head().getByRole('combobox', { name: 'Sort' })).toBeTruthy();
  });

  it('summarises Clients as Total, Online and Disabled', async () => {
    await renderPage(2);
    const titles = Array.from(document.querySelectorAll('.ant-statistic-title')).map(
      (el) => el.textContent,
    );
    expect(titles).toEqual(['Clients', 'Online', 'Disabled']);
  });
});

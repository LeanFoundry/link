import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import ClientsPage from '@/pages/clients/ClientsPage';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

vi.mock('@/hooks/useWebSocket', () => ({ useWebSocket: () => {} }));

function client(email: string, ownerEmail?: string, deviceName?: string) {
  return { email, ownerEmail, deviceName, enable: true, totalGB: 0, expiryTime: 0, inboundIds: [] };
}

const SARI = [
  client('sari@example.com', 'sari@example.com', 'MacBook'),
  client('sari@example.com~k3f9', 'sari@example.com', 'iPhone'),
];
const LONE = client('lone@example.com');

// Serves the list the way the server does: in order, cut into pages.
function mockPanel(all: ReturnType<typeof client>[], online: string[] = []) {
  const urls: URLSearchParams[] = [];
  vi.spyOn(HttpUtil, 'get').mockImplementation(async (url: string) => {
    if (url.includes('/clients/list/paged')) {
      const query = new URLSearchParams(url.split('?')[1]);
      urls.push(query);
      const page = Number(query.get('page'));
      const pageSize = Number(query.get('pageSize'));
      return new Msg(true, '', {
        items: all.slice((page - 1) * pageSize, page * pageSize),
        total: all.length,
        filtered: all.length,
        page,
        pageSize,
      });
    }
    if (url.includes('/inbounds/options')) return new Msg(true, '', []);
    return new Msg(true, '', null);
  });
  vi.spyOn(HttpUtil, 'post').mockImplementation(async (url: string) => {
    if (url.includes('/clients/onlines')) return new Msg(true, '', online);
    return new Msg(true, '', {});
  });
  return urls;
}

async function renderPage() {
  renderWithProviders(
    <MemoryRouter initialEntries={['/clients']}>
      <ClientsPage />
    </MemoryRouter>,
  );
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 20));
  });
  await waitFor(() => expect(bodyRows().length).toBeGreaterThan(0));
}

function bodyRows(): HTMLElement[] {
  return Array.from(document.querySelectorAll<HTMLElement>('.ant-table-tbody tr[data-row-key]'));
}

const rowKeys = () => bodyRows().map((row) => row.getAttribute('data-row-key'));
const headerText = (person: string) =>
  document.querySelector(`tr[data-row-key="person:${person}"] .person-row`)?.textContent;

function others(n: number) {
  return Array.from({ length: n }, (_, i) => client(`a${i}@example.com`));
}

beforeEach(() => localStorage.clear());
afterEach(() => vi.restoreAllMocks());

describe('Clients grouped by person', () => {
  it('asks for owner order and puts one line per device under the person', async () => {
    const urls = mockPanel([LONE, ...SARI], ['sari@example.com']);
    await renderPage();

    expect(urls[0].get('sort')).toBe('owner');
    await waitFor(() =>
      expect(headerText('sari@example.com')).toBe('sari@example.com1 of 2 connected'),
    );
    expect(rowKeys()).toEqual([
      'lone@example.com',
      'person:sari@example.com',
      'sari@example.com',
      'sari@example.com~k3f9',
    ]);
    expect(screen.getByText('iPhone')).toBeTruthy();
    expect(screen.queryByText('sari@example.com~k3f9')).toBeNull();
  });

  it('says on both pages that a person continues, without loading every client', async () => {
    localStorage.setItem('clientsFilterState', JSON.stringify({ pageSize: 10 }));
    const urls = mockPanel([...others(9), ...SARI]);
    await renderPage();

    await waitFor(() =>
      expect(headerText('sari@example.com')).toBe('sari@example.comContinues on next page'),
    );
    fireEvent.click(screen.getByTitle('2'));
    await waitFor(() =>
      expect(headerText('sari@example.com')).toBe('sari@example.comContinued from previous page'),
    );
    expect(rowKeys()).toEqual(['person:sari@example.com', 'sari@example.com~k3f9']);
    expect(Math.max(...urls.map((q) => Number(q.get('pageSize'))))).toBe(10);
  });

  it('keeps every device of a full page although person lines add rows', async () => {
    localStorage.setItem('clientsFilterState', JSON.stringify({ pageSize: 10 }));
    mockPanel([...others(8), ...SARI, client('z@example.com')]);
    await renderPage();

    expect(rowKeys()).toContain('sari@example.com~k3f9');
    expect(rowKeys()).toHaveLength(11);
  });

  it('selects devices only, never the person lines', async () => {
    mockPanel([LONE, ...SARI]);
    await renderPage();

    fireEvent.click(document.querySelector('.ant-table-thead input[type="checkbox"]') as Element);

    expect(await screen.findByText('3 selected')).toBeTruthy();
    expect(
      document.querySelector('tr[data-row-key="person:sari@example.com"] input[type="checkbox"]'),
    ).toBeNull();
  });

  it('shows a flat list with a person column when sorted by another column', async () => {
    localStorage.setItem('clientsFilterState', JSON.stringify({ sortBy: 'email:ascend' }));
    const urls = mockPanel([LONE, ...SARI]);
    await renderPage();

    expect(urls[0].get('sort')).toBe('email');
    expect(rowKeys()).toEqual(['lone@example.com', 'sari@example.com', 'sari@example.com~k3f9']);
    expect(screen.getByRole('columnheader', { name: 'Person' })).toBeTruthy();
    const cells = bodyRows()[2].textContent;
    expect(cells).toContain('sari@example.com');
    expect(cells).toContain('iPhone');
    expect(cells).not.toContain('~k3f9');
  });

  it('filters to online clients with Connected only', async () => {
    const urls = mockPanel([LONE, ...SARI]);
    await renderPage();

    const toggle = screen.getByRole('button', { name: 'Connected only' });
    fireEvent.click(toggle);

    await waitFor(() => expect(urls.at(-1)?.get('filter')).toBe('online'));
    expect(toggle.getAttribute('aria-pressed')).toBe('true');
  });
});

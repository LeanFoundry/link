import { within } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { describe, expect, it, vi } from 'vitest';

import InboundList from '@/pages/inbounds/list/InboundList';
import { buildRowActionsMenu } from '@/pages/inbounds/list/RowActions';
import type { DBInboundRecord } from '@/pages/inbounds/list/types';
import { renderWithProviders } from './test-utils';

function inbound(id: number): DBInboundRecord {
  return {
    id,
    enable: true,
    remark: `remark-${id}`,
    subSortIndex: 1,
    port: 10000 + id,
    protocol: 'vless',
    up: 1,
    down: 2,
    total: 0,
    expiryTime: 0,
    _expiryTime: null,
    settings: { clients: [] },
    streamSettings: { network: 'tcp', security: 'none' },
  };
}

export function renderList(count: number) {
  return renderWithProviders(
    <MemoryRouter>
      <InboundList
        dbInbounds={Array.from({ length: count }, (_, i) => inbound(i + 1))}
        clientCount={{}}
        onlineClients={[]}
        lastOnlineMap={{}}
        inboundSpeed={{}}
        expireDiff={0}
        trafficDiff={0}
        isMobile={false}
        onAddInbound={vi.fn()}
        onGeneralAction={vi.fn()}
        onRowAction={vi.fn()}
        onBulkDelete={vi.fn()}
      />
    </MemoryRouter>,
  );
}

function headerTitles() {
  return Array.from(document.querySelectorAll('.ant-table-thead th'))
    .map((th) => (th.textContent ?? '').trim())
    .filter(Boolean);
}

describe('Inbounds list, Hysteria2 row', () => {
  const hysteria: DBInboundRecord = {
    ...inbound(1),
    protocol: 'hysteria',
    streamSettings: { network: 'hysteria', security: 'tls' },
  };

  // The generic form only knows VLESS, so saving from it would rewrite the row as VLESS.
  it('disables generic edit in the table and the mobile menu', () => {
    const view = renderWithProviders(
      <MemoryRouter>
        <InboundList
          dbInbounds={[hysteria, inbound(2)]}
          clientCount={{}}
          onlineClients={[]}
          lastOnlineMap={{}}
          inboundSpeed={{}}
          expireDiff={0}
          trafficDiff={0}
          isMobile={false}
          onAddInbound={vi.fn()}
          onGeneralAction={vi.fn()}
          onRowAction={vi.fn()}
          onBulkDelete={vi.fn()}
        />
      </MemoryRouter>,
    );
    const edits = view.getAllByRole('button', { name: 'Edit' }) as HTMLButtonElement[];
    expect(edits.map((button) => button.disabled)).toEqual([true, false]);

    const items = buildRowActionsMenu({ record: hysteria, t: (k) => k, isMobile: true });
    expect(items?.find((item) => item?.key === 'edit')).toMatchObject({ disabled: true });
  });

  it('swaps Edit for the Connections link in the mobile menu of an owned row', () => {
    const items = buildRowActionsMenu({
      record: hysteria,
      t: (k) => k,
      isMobile: true,
      managed: true,
    });
    const keys = items?.map((item) => item?.key);

    expect(keys).toContain('connections');
    expect(keys).not.toContain('edit');
  });

  // A clone would be a second Hysteria2 inbound that no connection owns.
  it('offers Clone to VLESS rows only', () => {
    const keys = (record: DBInboundRecord) =>
      buildRowActionsMenu({ record, t: (k) => k })?.map((item) => item?.key);

    expect(keys(hysteria)).not.toContain('clone');
    expect(keys(inbound(2))).toContain('clone');
  });

  it('tags the row as UDP', () => {
    renderWithProviders(
      <MemoryRouter>
        <InboundList
          dbInbounds={[hysteria]}
          clientCount={{}}
          onlineClients={[]}
          lastOnlineMap={{}}
          inboundSpeed={{}}
          expireDiff={0}
          trafficDiff={0}
          isMobile={false}
          onAddInbound={vi.fn()}
          onGeneralAction={vi.fn()}
          onRowAction={vi.fn()}
          onBulkDelete={vi.fn()}
        />
      </MemoryRouter>,
    );

    const tags = Array.from(document.querySelectorAll('.protocol-tags .ant-tag'));
    expect(tags.map((tag) => tag.textContent)).toEqual(['hysteria', 'HYSTERIA', 'UDP', 'TLS']);
  });
});

describe('Inbounds list chrome', () => {
  it('puts the Actions column first, ahead of the ID', () => {
    renderList(2);
    expect(headerTitles().slice(0, 2)).toEqual(['Actions', 'ID']);
  });

  it('shows no sort arrows until the list reaches 10 rows', () => {
    const { unmount } = renderList(9);
    expect(document.querySelectorAll('.ant-table-column-sorters')).toHaveLength(0);
    unmount();
    renderList(10);
    expect(document.querySelectorAll('.ant-table-column-sorters').length).toBeGreaterThan(0);
  });

  it('left-aligns text headers and right-aligns numeric ones', () => {
    renderList(2);
    const align = (title: string) =>
      (
        Array.from(document.querySelectorAll('.ant-table-thead th')).find(
          (th) => th.textContent?.trim() === title,
        ) as HTMLElement
      ).style.textAlign;
    for (const title of ['Remark', 'Protocol', 'Enabled'])
      expect(align(title)).not.toMatch(/center|right/);
    expect(['ID', 'Port', 'Traffic', 'Speed'].map(align)).toEqual([
      'right',
      'right',
      'right',
      'right',
    ]);
  });

  it('offers a grey More button next to the primary Add button', () => {
    renderList(2);
    const toolbar = within(document.querySelector('.ant-card-head') as HTMLElement);
    const add = toolbar.getByRole('button', { name: 'Add Inbound' });
    const more = toolbar.getByRole('button', { name: 'More' });
    expect(add.className).toContain('ant-btn-primary');
    expect(more.className).toContain('ant-btn-default');
    expect(add.compareDocumentPosition(more) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it('uses the compact card and leaves no gap above the table, like Clients', () => {
    renderList(2);
    expect(document.querySelector('.ant-card')?.classList.contains('ant-card-small')).toBe(true);
    expect(document.querySelector('.ant-table-wrapper')?.getAttribute('style') ?? '').not.toContain(
      'margin-top',
    );
  });
});

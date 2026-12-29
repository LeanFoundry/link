import { describe, expect, it, vi } from 'vitest';
import { act, fireEvent, screen } from '@testing-library/react';

import DnsServerModal, { type DnsServerValue } from '@/pages/xray/dns/DnsServerModal';
import { renderWithProviders } from './test-utils';

describe('DnsServerModal', () => {
  // A Lua dns.script (xray-core 26.10.10) picks servers by id; the modal rebuilds the
  // server on save, and collapsing an otherwise plain one to its address lost the id.
  it('keeps the server id through an edit', async () => {
    const onConfirm = vi.fn();
    renderWithProviders(
      <DnsServerModal
        open
        server={{ address: '1.1.1.1', id: 'cf', timeoutMs: 4000 }}
        isEdit
        onClose={() => {}}
        onConfirm={onConfirm}
      />,
    );

    const ok = document.querySelector('.ant-modal-footer .ant-btn-primary') as HTMLElement;
    await act(async () => {
      fireEvent.click(ok);
    });

    expect(onConfirm).toHaveBeenCalledTimes(1);
    expect(onConfirm.mock.calls[0][0]).toMatchObject({ address: '1.1.1.1', id: 'cf' });
  });

  it('saves an id typed for a plain server', async () => {
    const onConfirm = vi.fn();
    renderWithProviders(
      <DnsServerModal open server="1.1.1.1" isEdit onClose={() => {}} onConfirm={onConfirm} />,
    );

    fireEvent.change(screen.getByLabelText('ID'), { target: { value: 'cf' } });
    const ok = document.querySelector('.ant-modal-footer .ant-btn-primary') as HTMLElement;
    await act(async () => {
      fireEvent.click(ok);
    });

    expect(onConfirm.mock.calls[0][0]).toMatchObject({ address: '1.1.1.1', id: 'cf' });
  });
});

async function confirmServer(server: Record<string, unknown>) {
  const onConfirm = vi.fn();
  renderWithProviders(
    <DnsServerModal
      open
      server={server as DnsServerValue}
      isEdit
      onClose={() => {}}
      onConfirm={onConfirm}
    />,
  );
  await act(async () => {
    fireEvent.click(screen.getByRole('button', { name: 'Confirm' }));
  });
  return onConfirm.mock.calls[0][0];
}

// A per-server cache flag replaces the global one in xray-core, so an unset one must stay unset.
describe('DnsServerModal cache overrides', () => {
  it('writes none for a server that never set them', async () => {
    const saved = await confirmServer({ address: '1.1.1.1', domains: ['a.example'] });

    expect(saved).not.toHaveProperty('disableCache');
    expect(saved).not.toHaveProperty('serveStale');
    expect(saved).not.toHaveProperty('serveExpiredTTL');
  });

  it('keeps an explicit off or zero override', async () => {
    const saved = await confirmServer({
      address: '1.1.1.1',
      disableCache: false,
      serveStale: false,
      serveExpiredTTL: 0,
    });

    expect(saved).toMatchObject({ disableCache: false, serveStale: false, serveExpiredTTL: 0 });
  });
});

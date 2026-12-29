import { fireEvent, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import DnsServerModal, { type DnsServerValue } from '@/pages/xray/dns/DnsServerModal';

import { renderWithProviders } from './test-utils';

describe('DnsServerModal', () => {
  it('keeps keys the form does not know when saving a server', async () => {
    const onConfirm = vi.fn();
    renderWithProviders(
      <DnsServerModal
        open
        isEdit
        server={{ address: '1.1.1.1', extra: 'kept' } as unknown as DnsServerValue}
        onClose={vi.fn()}
        onConfirm={onConfirm}
      />,
    );

    fireEvent.click(screen.getByRole('button', { name: 'Confirm' }));

    await waitFor(() => expect(onConfirm).toHaveBeenCalled());
    expect(onConfirm.mock.calls[0][0]).toMatchObject({ address: '1.1.1.1', extra: 'kept' });
  });

  it.each([
    ['', {}],
    [' on a server the schema rejects', { queryStrategy: 'useipv4' }],
  ])('shows a `clientIp` client IP and saves one spelling%s', async (_name, extra) => {
    const onConfirm = vi.fn();
    renderWithProviders(
      <DnsServerModal
        open
        isEdit
        server={{ address: '1.1.1.1', clientIp: '9.9.9.9', ...extra } as unknown as DnsServerValue}
        onClose={vi.fn()}
        onConfirm={onConfirm}
      />,
    );

    fireEvent.change(screen.getByDisplayValue('9.9.9.9'), { target: { value: '8.8.8.8' } });
    fireEvent.click(screen.getByRole('button', { name: 'Confirm' }));

    await waitFor(() => expect(onConfirm).toHaveBeenCalled());
    expect(onConfirm.mock.calls[0][0]).toMatchObject({ clientIP: '8.8.8.8' });
    expect(onConfirm.mock.calls[0][0]).not.toHaveProperty('clientIp');
  });
});

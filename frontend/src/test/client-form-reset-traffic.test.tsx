import { fireEvent, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import ClientFormModal from '@/pages/clients/ClientFormModal';
import type { ClientRecord } from '@/hooks/useClients';
import { renderWithProviders } from './test-utils';

const DEPLETED = {
  email: 'depleted',
  uuid: '11111111-1111-1111-1111-111111111111',
  subId: 'subid123',
  enable: false,
} as unknown as ClientRecord;

describe('ClientFormModal reset traffic', () => {
  it('saves the client enabled after a reset re-enabled it on the server', async () => {
    const save = vi.fn().mockResolvedValue({ success: true });
    const resetTraffic = vi.fn().mockResolvedValue({ success: true });
    renderWithProviders(
      <ClientFormModal
        open
        mode="edit"
        client={DEPLETED}
        inbounds={[]}
        save={save}
        resetTraffic={resetTraffic}
        onOpenChange={() => {}}
      />,
    );

    fireEvent.click(await screen.findByRole('button', { name: /reset traffic/i }));
    fireEvent.click(await screen.findByRole('button', { name: 'Reset' }));
    await screen.findByText('Traffic reset');
    fireEvent.click(screen.getByRole('button', { name: /save/i }));

    await waitFor(() => expect(save).toHaveBeenCalled());
    expect((save.mock.calls[0][0] as { enable: boolean }).enable).toBe(true);
  });
});

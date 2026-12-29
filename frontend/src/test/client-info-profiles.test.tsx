import { act, fireEvent, screen } from '@testing-library/react';
import { expect, it, vi } from 'vitest';

import ClientInfoModal from '@/pages/clients/ClientInfoModal';
import type { ClientRecord } from '@/hooks/useClients';
import { ClipboardManager, HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

const mode = (file: string) => ({
  url: `https://vpn.example.com/p/token/direct/${file}.json`,
  importUrl: `sing-box://import-remote-profile?url=${file}`,
});

// Catches the wrong profile being copied for a device that an administrator added by hand.
it('copies the profile URL of the chosen connection and mode', async () => {
  vi.mocked(HttpUtil.get).mockImplementation(async (url: string) =>
    url === '/panel/api/clients/profiles/budi-laptop'
      ? new Msg(true, '', [
          { name: 'Home server', slug: 'direct', split: mode('split'), full: mode('full') },
        ])
      : new Msg(true, '', []),
  );
  const copyText = vi.spyOn(ClipboardManager, 'copyText').mockResolvedValue(true);
  renderWithProviders(
    <ClientInfoModal
      open
      client={{ email: 'budi-laptop', subId: 'token', enable: true } as ClientRecord}
      inboundsById={{}}
      isOnline={false}
      onOpenChange={() => {}}
    />,
  );

  const copy = await screen.findByRole('button', { name: 'Copy URL: Home server, All traffic' });
  await act(async () => {
    fireEvent.click(copy);
  });
  expect(copyText).toHaveBeenCalledWith('https://vpn.example.com/p/token/direct/full.json');
  copyText.mockRestore();
});

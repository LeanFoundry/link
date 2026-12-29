import { act, fireEvent, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import SystemHistoryModal from '@/pages/index/SystemHistoryModal';
import { Status } from '@/models/status';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

vi.mock('@/components/viz', () => ({
  Sparkline: ({ data }: { data: number[] }) => <output>{data.join(',')}</output>,
}));

const reply = (v: number) => new Msg(true, '', [{ t: 1, v }]);

describe('SystemHistoryModal refresh', () => {
  afterEach(() => vi.useRealTimers());

  it('ignores a refresh that finishes after the tab changed', async () => {
    vi.useFakeTimers();
    let held = false;
    const pending: (() => void)[] = [];
    vi.mocked(HttpUtil.get).mockImplementation((url: string) => {
      const value = url.includes('/load') ? 7 : 42;
      if (!held || !url.includes('/load')) return Promise.resolve(reply(value));
      return new Promise((resolve) => pending.push(() => resolve(reply(value))));
    });
    renderWithProviders(<SystemHistoryModal open status={new Status()} onClose={() => {}} />);
    await act(async () => {});
    fireEvent.click(screen.getByRole('tab', { name: 'Load' }));
    await act(async () => {});

    held = true;
    await act(async () => {
      vi.advanceTimersByTime(2000);
    });
    fireEvent.click(screen.getByRole('tab', { name: 'CPU' }));
    await act(async () => {});
    held = false;
    await act(async () => {
      while (pending.length) {
        pending.shift()?.();
        await Promise.resolve();
      }
      await vi.advanceTimersByTimeAsync(0);
    });

    expect(document.querySelector('output')?.textContent).toBe('42');
  });
});

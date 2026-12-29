import { act, fireEvent, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';

import LogModal from '@/pages/index/LogModal';
import XrayLogModal from '@/pages/index/XrayLogModal';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

afterEach(() => vi.mocked(HttpUtil.post).mockReset());

function holdReplies() {
  const calls: { body: Record<string, unknown>; reply: (obj: unknown) => void }[] = [];
  vi.mocked(HttpUtil.post).mockImplementation(
    (_url: string, body?: unknown) =>
      new Promise((resolve) => {
        calls.push({
          body: body as Record<string, unknown>,
          reply: (obj) => resolve(new Msg(true, '', obj)),
        });
      }),
  );
  return calls;
}

it('searches the access log on Enter, not on every keystroke', async () => {
  const calls = holdReplies();
  renderWithProviders(<XrayLogModal open onClose={() => {}} />);
  await act(async () => {});
  const filter = screen.getByLabelText('Filter');

  fireEvent.change(filter, { target: { value: 'al' } });
  fireEvent.change(filter, { target: { value: 'ali' } });
  expect(calls).toHaveLength(1);

  await act(async () => {
    fireEvent.keyUp(filter, { key: 'Enter' });
  });
  expect(calls).toHaveLength(2);
  expect(calls[1].body.filter).toBe('ali');

  await act(async () => calls[1].reply([{ Email: 'new@example.com' }]));
  await act(async () => calls[0].reply([{ Email: 'old@example.com' }]));
  expect(document.body.textContent).toContain('new@example.com');
  expect(document.body.textContent).not.toContain('old@example.com');
});

it('keeps the panel log of the selected source when an older request ends last', async () => {
  const calls = holdReplies();
  renderWithProviders(<LogModal open onClose={() => {}} />);
  await act(async () => {});

  fireEvent.click(screen.getByRole('checkbox', { name: 'SysLog' }));
  fireEvent.click(screen.getByRole('checkbox', { name: 'SysLog' }));
  await act(async () => {});
  expect(calls.map((c) => c.body.syslog)).toEqual([false, true, false]);

  await act(async () => calls[2].reply(['app line']));
  await act(async () => calls[1].reply(['journal line']));
  expect(document.body.textContent).toContain('app line');
  expect(document.body.textContent).not.toContain('journal line');
});

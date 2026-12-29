import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { renderHook } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';

import { useWebSocketBridge } from '@/api/websocketBridge';
import { keys } from '@/api/queryKeys';

const handlers = new Map<string, (payload: unknown) => void>();

vi.mock('@/api/websocket', () => ({
  getSharedWebSocketClient: () => ({
    on: (type: string, handler: (payload: unknown) => void) => handlers.set(type, handler),
    off: (type: string) => handlers.delete(type),
    connect: () => {},
  }),
}));

function mountBridge() {
  const queryClient = new QueryClient();
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  );
  renderHook(() => useWebSocketBridge(), { wrapper });
  return queryClient;
}

const isStale = (queryClient: QueryClient, key: readonly unknown[]) =>
  queryClient.getQueryState(key)?.isInvalidated;

beforeEach(() => vi.useFakeTimers());
afterEach(() => vi.useRealTimers());

describe('WebSocket bridge', () => {
  // Above 5,000 clients the server sends both invalidations back to back.
  it('refreshes inbounds and clients when both invalidations arrive together', () => {
    const queryClient = mountBridge();
    queryClient.setQueryData(keys.inbounds.slim(), []);
    queryClient.setQueryData(keys.clients.all(), []);

    handlers.get('invalidate')?.({ type: 'inbounds' });
    handlers.get('invalidate')?.({ type: 'clients' });
    vi.advanceTimersByTime(200);

    expect(isStale(queryClient, keys.inbounds.slim())).toBe(true);
    expect(isStale(queryClient, keys.clients.all())).toBe(true);
  });
});

describe('WebSocket bridge inbound push', () => {
  it('marks the inbound picker options stale along with the list update', () => {
    const queryClient = mountBridge();
    queryClient.setQueryData(keys.inbounds.options(), [{ id: 1 }]);

    handlers.get('inbounds')?.([{ id: 2 }]);

    expect(queryClient.getQueryData(keys.inbounds.slim())).toEqual([{ id: 2 }]);
    expect(isStale(queryClient, keys.inbounds.options())).toBe(true);
  });
});

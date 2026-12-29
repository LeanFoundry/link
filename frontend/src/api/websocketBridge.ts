import { useEffect } from 'react';
import { useQueryClient } from '@tanstack/react-query';

import { getSharedWebSocketClient } from '@/api/websocket';
import { keys } from '@/api/queryKeys';
import { isRecentLocalInvalidate } from '@/api/invalidationTracker';

type Handler = (payload: unknown) => void;

let invalidateTimer: number | null = null;
const pendingInvalidates = new Set<'inbounds' | 'clients'>();

export function useWebSocketBridge() {
  const queryClient = useQueryClient();

  useEffect(() => {
    const client = getSharedWebSocketClient();

    const onInvalidate: Handler = (payload) => {
      const p = payload as { type?: string } | undefined;
      if (!p || (p.type !== 'inbounds' && p.type !== 'clients')) return;
      pendingInvalidates.add(p.type);
      if (invalidateTimer != null) clearTimeout(invalidateTimer);
      invalidateTimer = window.setTimeout(() => {
        invalidateTimer = null;
        const types = [...pendingInvalidates];
        pendingInvalidates.clear();
        if (isRecentLocalInvalidate()) return;
        for (const type of types) queryClient.invalidateQueries({ queryKey: [type] });
      }, 200);
    };

    const onInbounds: Handler = (payload) => {
      if (!Array.isArray(payload)) return;
      queryClient.setQueryData(keys.inbounds.slim(), payload);
      queryClient.invalidateQueries({ queryKey: keys.inbounds.options() });
    };

    client.on('invalidate', onInvalidate);
    client.on('inbounds', onInbounds);
    client.connect();

    return () => {
      client.off('invalidate', onInvalidate);
      client.off('inbounds', onInbounds);
      if (invalidateTimer != null) {
        clearTimeout(invalidateTimer);
        invalidateTimer = null;
      }
      pendingInvalidates.clear();
    };
  }, [queryClient]);
}

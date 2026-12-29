import { useQuery } from '@tanstack/react-query';
import { z } from 'zod';

import { HttpUtil } from '@/utils';
import { parseMsg } from '@/utils/zodValidate';
import { keys } from '@/api/queryKeys';
import { ConnectionViewSchema } from '@/generated/zod';
import type { ConnectionView } from '@/generated/types';

async function fetchConnections(): Promise<ConnectionView[]> {
  const msg = await HttpUtil.get('/panel/api/connections/list', undefined, { silent: true });
  if (!msg?.success) throw new Error(msg?.msg || 'Failed to fetch connections');
  const validated = parseMsg(msg, z.array(ConnectionViewSchema), 'connections/list');
  return Array.isArray(validated.obj) ? validated.obj : [];
}

export function useConnections() {
  return useQuery({ queryKey: keys.connections.list(), queryFn: fetchConnections });
}

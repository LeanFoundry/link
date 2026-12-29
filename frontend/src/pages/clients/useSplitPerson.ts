import { useQuery } from '@tanstack/react-query';

import { keys } from '@/api/queryKeys';
import { fetchClientPage } from '@/hooks/useClients';
import type { ClientQueryParams, ClientRecord } from '@/hooks/useClients';
import { personKey } from './personRows';

// Fetches the single row next to the page; `boundary` refetches it when the edge moves.
function useNeighbour(
  query: ClientQueryParams | null,
  position: number,
  boundary: string | undefined,
  filtered: number,
  enabled: boolean,
) {
  const params = query && { ...query, page: position, pageSize: 1 };
  const { data } = useQuery({
    queryKey: [...keys.clients.list(params), boundary, filtered],
    queryFn: () => fetchClientPage(params!),
    enabled: enabled && params !== null,
    staleTime: Infinity,
  });
  const row = enabled ? data?.items[0] : undefined;
  return row && personKey(row);
}

// Whether the first or last person on this page has devices on another one.
export function useSplitPerson(
  query: ClientQueryParams | null,
  clients: ClientRecord[],
  filtered: number,
  enabled: boolean,
) {
  const first = clients[0];
  const last = clients.at(-1);
  const offset = query ? (query.page - 1) * query.pageSize : 0;
  const end = offset + clients.length;
  // With one row per page, page N holds the row at index N-1.
  const before = useNeighbour(
    query,
    offset,
    first?.email,
    filtered,
    enabled && offset > 0 && !!first,
  );
  const after = useNeighbour(
    query,
    end + 1,
    last?.email,
    filtered,
    enabled && end < filtered && !!last,
  );
  return {
    fromPrevious: !!first && before === personKey(first),
    toNext: !!last && after === personKey(last),
  };
}

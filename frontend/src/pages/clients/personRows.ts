import type { ClientRecord } from '@/hooks/useClients';

export interface PersonLine {
  name: string;
  connected?: number;
  devices: number;
  fromPrevious: boolean;
  toNext: boolean;
}

export type ClientRow = ClientRecord & { personRow?: PersonLine };

// Mirrors the server's sort=owner expression, so one person's clients arrive together.
export function personKey(client: ClientRecord): string {
  return client.ownerEmail || client.email.toLowerCase();
}

interface PersonRowsOptions {
  fromPrevious: boolean;
  toNext: boolean;
  // Absent when a filter hides devices, which would make "1 of 1" a lie.
  isConnected?: (client: ClientRecord) => boolean;
}

export function withPersonRows(clients: ClientRecord[], options: PersonRowsOptions): ClientRow[] {
  const groups: ClientRecord[][] = [];
  for (const client of clients) {
    const group = groups.at(-1);
    if (group && personKey(group[0]) === personKey(client)) group.push(client);
    else groups.push([client]);
  }
  return groups.flatMap((group, index) => {
    const fromPrevious = index === 0 && options.fromPrevious;
    const toNext = index === groups.length - 1 && options.toNext;
    const split = fromPrevious || toNext;
    // A lone client without a device name already is its person's line.
    if (group.length === 1 && !group[0].deviceName && !split) return group;
    const line: ClientRow = {
      email: `person:${personKey(group[0])}`,
      personRow: {
        name: group[0].ownerEmail || group[0].email,
        connected: split
          ? undefined
          : options.isConnected && group.filter(options.isConnected).length,
        devices: group.length,
        fromPrevious,
        toNext,
      },
    };
    return [line, ...group];
  });
}

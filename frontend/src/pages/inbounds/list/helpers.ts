import { coerceInboundJsonField } from '@/models/dbinbound';

import type { StreamHints } from './types';

export function readStreamHints(streamSettings: unknown): StreamHints {
  const stream = coerceInboundJsonField(streamSettings) as { network?: string; security?: string };
  return {
    network: stream.network ?? '',
    isTls: stream.security === 'tls',
    isReality: stream.security === 'reality',
  };
}

// Display label for a network value. All known transports render in
// upper-case for visual consistency with the TCP/UDP/TLS/Reality tags
// already shown alongside; compound names (`httpupgrade`, `splithttp`,
// `xhttp`) get a tiny touch of casing so they don't read as one word.
export function networkLabel(network: string): string {
  const n = (network || '').toLowerCase();
  if (!n) return 'TCP';
  switch (n) {
    case 'httpupgrade':
      return 'HTTPUpgrade';
    case 'splithttp':
      return 'SplitHTTP';
    case 'xhttp':
      return 'XHTTP';
  }
  return n.toUpperCase();
}

// Returns the underlying L4 protocol for transports whose name isn't
// already TCP/UDP. `kcp`, `quic` and `hysteria` ride on UDP; everything else
// (`ws`, `grpc`, `http`, `httpupgrade`, `xhttp`) is TCP-based and gets
// no extra tag (the transport name implies TCP).
export function networkL4(network: string): 'UDP' | '' {
  const n = (network || '').toLowerCase();
  if (n === 'kcp' || n === 'quic' || n === 'hysteria') return 'UDP';
  return '';
}

// The inbound form only models VLESS, so saving another protocol through it would rewrite the row.
export function isInboundEditable(record: { protocol: string }): boolean {
  return record.protocol === 'vless';
}

export function isInboundMultiUser(record: { protocol: string }): boolean {
  return record.protocol === 'vless';
}

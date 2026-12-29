import type { TFunction } from 'i18next';

import type { ConnectionView } from '@/generated/types';
import type { ConnectionFormValues } from '@/schemas/connection';

export const CONNECTION_TYPES = [
  { value: 'ws-cdn', labelKey: 'pages.settings.connections.typeWsCdn' },
  { value: 'ws-direct', labelKey: 'pages.settings.connections.typeWsDirect' },
  { value: 'hysteria2', labelKey: 'pages.settings.connections.typeHysteria' },
] as const;

export const NEW_CONNECTION: ConnectionFormValues = {
  name: '',
  enabled: true,
  slug: '',
  type: 'ws-cdn',
  inboundId: null,
  address: '',
  port: 443,
  listenPort: null,
  certMode: 'self-signed',
  certFile: '',
  keyFile: '',
};

export function formValues(view: ConnectionView): ConnectionFormValues {
  return {
    name: view.name,
    enabled: view.enabled,
    slug: view.slug,
    type: view.type as ConnectionFormValues['type'],
    inboundId: view.inboundId,
    address: view.address,
    port: view.port,
    listenPort: view.listenPort,
    certMode: view.certMode === 'files' ? 'files' : 'self-signed',
    certFile: view.certFile,
    keyFile: view.keyFile,
  };
}

// The body of add and update; a listen port of 0 means the public port, or keep.
export function connectionInput(values: ConnectionFormValues) {
  return { ...values, inboundId: values.inboundId ?? 0, listenPort: values.listenPort ?? 0 };
}

const TEST_STATUS_KEYS: Record<string, string> = {
  ok: 'pages.settings.connections.testOk',
  'the inbound is not a TLS WebSocket endpoint': 'pages.settings.connections.testNotWebSocket',
  'TLS certificate rejected': 'pages.settings.connections.testTlsRejected',
  'timed out': 'pages.settings.connections.testTimedOut',
  'could not connect': 'pages.settings.connections.testUnreachable',
  'the inbound is disabled': 'pages.settings.connections.testDisabled',
  'Xray is not running': 'pages.settings.connections.testXrayStopped',
  'Xray does not have the UDP port open': 'pages.settings.connections.testPortClosed',
  'certificate does not load': 'pages.settings.connections.testCertBroken',
  'certificate has expired': 'pages.settings.connections.testCertExpired',
  'certificate is not valid yet': 'pages.settings.connections.testCertEarly',
  'port open and certificate valid; reachability from outside not tested':
    'pages.settings.connections.testListening',
};

export function connectionTestMessage(t: TFunction, status: string): string {
  const http = /^HTTP (\d+)$/.exec(status);
  if (http) return t('pages.settings.connections.testHttp', { code: http[1] });
  const key = TEST_STATUS_KEYS[status];
  return key ? t(key) : status;
}

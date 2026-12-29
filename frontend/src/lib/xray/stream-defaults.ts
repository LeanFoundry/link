import {
  GrpcStreamSettingsSchema,
  HttpUpgradeStreamSettingsSchema,
  KcpStreamSettingsSchema,
  TcpStreamSettingsSchema,
  WsStreamSettingsSchema,
  XDriveStreamSettingsSchema,
  XHttpStreamSettingsSchema,
} from '@/schemas/protocols/stream';
import { RealityStreamSettingsSchema, TlsStreamSettingsSchema } from '@/schemas/protocols/security';
import { aliasRealityKeys } from '@/schemas/protocols/security/reality';
import { migrateLegacyXhttp } from '@/schemas/protocols/stream/xhttp';

const NETWORK_KEY_MAP = {
  tcp: 'tcpSettings',
  kcp: 'kcpSettings',
  ws: 'wsSettings',
  grpc: 'grpcSettings',
  httpupgrade: 'httpupgradeSettings',
  xhttp: 'xhttpSettings',
  xdrive: 'xdriveSettings',
} as const;

type SchemaWithParse = { safeParse: (v: unknown) => { success: boolean; data?: unknown } };

function isRecord(v: unknown): v is Record<string, unknown> {
  return v != null && typeof v === 'object' && !Array.isArray(v);
}

// Stored values win; a shape the link builder cannot read keeps the default.
function mergeOverDefaults(fallback: unknown, stored: unknown): unknown {
  if (stored == null) return fallback;
  if (fallback === undefined) return stored;
  if (Array.isArray(fallback)) return Array.isArray(stored) ? stored : fallback;
  if (isRecord(fallback)) {
    if (!isRecord(stored)) return fallback;
    const out: Record<string, unknown> = { ...fallback };
    for (const [key, value] of Object.entries(stored)) {
      out[key] = mergeOverDefaults(fallback[key], value);
    }
    return out;
  }
  if (typeof fallback === 'string' && typeof stored !== 'string') {
    return typeof stored === 'number' ? String(stored) : fallback;
  }
  return stored;
}

function parseOrDefault(
  schema: SchemaWithParse,
  value: unknown,
  normalize: (v: unknown) => unknown = (v) => v,
): unknown {
  const parsed = schema.safeParse(value ?? {});
  if (parsed.success) return parsed.data;
  const fallback = schema.safeParse({});
  return fallback.success ? mergeOverDefaults(fallback.data, normalize(value)) : value;
}

function networkSchemaFor(network: string): SchemaWithParse | null {
  switch (network) {
    case 'tcp':
      return TcpStreamSettingsSchema;
    case 'kcp':
      return KcpStreamSettingsSchema;
    case 'ws':
      return WsStreamSettingsSchema;
    case 'grpc':
      return GrpcStreamSettingsSchema;
    case 'httpupgrade':
      return HttpUpgradeStreamSettingsSchema;
    case 'xhttp':
      return XHttpStreamSettingsSchema;
    case 'xdrive':
      return XDriveStreamSettingsSchema;
    default:
      return null;
  }
}

function securitySchemaFor(security: string): { key: string; schema: SchemaWithParse } | null {
  switch (security) {
    case 'tls':
      return { key: 'tlsSettings', schema: TlsStreamSettingsSchema };
    case 'reality':
      return { key: 'realitySettings', schema: RealityStreamSettingsSchema };
    default:
      return null;
  }
}

// Links carry only stored XMUX keys: filled-in defaults can set both exclusive strategies.
function withStoredXmuxKeys(filled: unknown, stored: unknown): unknown {
  if (!isRecord(filled) || !isRecord(filled.xmux)) return filled;
  if (!isRecord(stored) || !isRecord(stored.xmux)) return filled;
  const keys = stored.xmux;
  const xmux = Object.fromEntries(Object.entries(filled.xmux).filter(([key]) => key in keys));
  return { ...filled, xmux };
}

export function fillStreamDefaults(stream: Record<string, unknown>): Record<string, unknown> {
  const network = (stream.network as string | undefined) ?? 'tcp';
  const security = (stream.security as string | undefined) ?? 'none';
  const out: Record<string, unknown> = { ...stream, network, security };
  const subKey = NETWORK_KEY_MAP[network as keyof typeof NETWORK_KEY_MAP];
  const netSchema = networkSchemaFor(network);
  if (subKey && netSchema) {
    const normalize = network === 'xhttp' ? migrateLegacyXhttp : undefined;
    const stored = out[subKey];
    out[subKey] = parseOrDefault(netSchema, stored, normalize);
    if (network === 'xhttp') out[subKey] = withStoredXmuxKeys(out[subKey], stored);
  }
  const sec = securitySchemaFor(security);
  if (sec) {
    const normalize = security === 'reality' ? aliasRealityKeys : undefined;
    out[sec.key] = parseOrDefault(sec.schema, out[sec.key], normalize);
  }
  return out;
}

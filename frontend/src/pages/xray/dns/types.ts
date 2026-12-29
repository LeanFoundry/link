import type { DnsObject } from '@/schemas/dns';
import type { DnsServerValue } from './DnsServerModal';

// Remapped, not Omit: Omit collapses a loose schema's known keys into its index signature.
export type DnsConfig = {
  [K in keyof DnsObject as K extends 'servers' ? never : K]: DnsObject[K];
} & { servers?: DnsServerValue[] };

export interface HostRow {
  domain: string;
  values: string[];
}

export interface FakednsRow {
  ipPool: string;
  poolSize: number;
}

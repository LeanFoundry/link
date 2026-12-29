import { z } from 'zod';

export const ProtocolSchema = z.enum(['vless']);
export type Protocol = z.infer<typeof ProtocolSchema>;

// Const map so call sites can write `Protocols.VLESS`. Frozen so downstream
// code can't mutate the dispatch table.
export const Protocols = Object.freeze({
  VLESS: 'vless',
});

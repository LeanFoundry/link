import { z } from 'zod';

export const DefaultsPayloadSchema = z
  .object({
    expireDiff: z.number().optional(),
    trafficDiff: z.number().optional(),
    ipLimitEnable: z.boolean().optional(),
    accessLogEnable: z.boolean().optional(),
  })
  .loose();

export type DefaultsPayload = z.infer<typeof DefaultsPayloadSchema>;

import { z } from 'zod';

const ProfileLinkSchema = z.object({ url: z.string(), importUrl: z.string() });

export const MyDeviceSchema = z.object({
  id: z.number(),
  name: z.string(),
  status: z.enum(['active', 'disabled', 'expired', 'overQuota']),
  online: z.boolean(),
  lastSeen: z.number(),
  up: z.number(),
  down: z.number(),
  total: z.number(),
  expiryTime: z.number(),
  canRemove: z.boolean(),
  removeBlocked: z.string(),
  setup: z.record(
    z.string(),
    z.object({
      split: ProfileLinkSchema,
      full: ProfileLinkSchema,
      vlessLink: z.string(),
    }),
  ),
});
export type MyDevice = z.infer<typeof MyDeviceSchema>;

export const MyVpnProfileSchema = z.object({
  email: z.string(),
  displayName: z.string(),
  deviceLimit: z.number(),
  addBlocked: z.string(),
  ranges: z.array(z.string()).nullable(),
  dnsServer: z.string(),
  connections: z.array(z.object({ name: z.string(), slug: z.string(), type: z.string() })),
  devices: z.array(MyDeviceSchema),
});
export type MyVpnProfile = z.infer<typeof MyVpnProfileSchema>;

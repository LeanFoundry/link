import { z } from 'zod';

const port = z.number().int().min(1).max(65535);
const absolutePath = z.string().regex(/^\//, 'pages.settings.validation.pathLeadingSlash');

export const AllSettingSchema = z
  .object({
    webPort: port.optional(),
    webBasePath: absolutePath.optional(),
    sessionMaxAge: z.number().int().min(1).max(525600).optional(),
    trustedProxyCIDRs: z.string().optional(),
    remarkTemplate: z.string().optional(),
    twoFactorEnable: z.boolean().optional(),
    twoFactorToken: z.string().optional(),
    xrayTemplateConfig: z.string().optional(),
    restartXrayOnClientDisable: z.boolean().optional(),
    deviceLimit: z.number().int().min(1).max(100).optional(),
    vpnRangeMode: z.enum(['all', 'custom']).optional(),
    vpnPrivateRanges: z.string().optional(),
    vpnDnsServer: z.string().optional(),
    hasTwoFactorToken: z.boolean().optional(),
  })
  .loose();

export type AllSettingInput = z.infer<typeof AllSettingSchema>;

export const FactoryDefaultsSchema = z.record(z.string(), z.string());

export type FactoryDefaults = z.infer<typeof FactoryDefaultsSchema>;

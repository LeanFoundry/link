import { z } from 'zod';

const port = z
  .number('pages.settings.validation.port')
  .int('pages.settings.validation.port')
  .min(1, 'pages.settings.validation.port')
  .max(65535, 'pages.settings.validation.port');
const required = z.string().trim().min(1, 'pages.settings.validation.required');

export const ConnectionFormSchema = z.object({
  name: z
    .string()
    .trim()
    .min(1, 'pages.settings.validation.connectionName')
    .max(40, 'pages.settings.validation.connectionName'),
  enabled: z.boolean(),
  slug: z
    .string()
    .max(40, 'pages.settings.validation.connectionSlug')
    .regex(/^[a-z0-9]+(-[a-z0-9]+)*$/, 'pages.settings.validation.connectionSlug'),
  type: z.enum(['ws-cdn', 'ws-direct', 'hysteria2']),
  inboundId: z.number('pages.settings.validation.required').int().nullable(),
  address: required,
  port,
  listenPort: port.nullable(),
  certMode: z.enum(['self-signed', 'files']),
  certFile: z.string(),
  keyFile: z.string(),
});
export type ConnectionFormValues = z.infer<typeof ConnectionFormSchema>;

export const RequiredTextSchema = required;
export const RequiredInboundSchema = z.number('pages.settings.validation.required');

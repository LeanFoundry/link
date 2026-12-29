import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { FormProvider, useForm, useWatch } from 'react-hook-form';
import { Alert, Button, Card, Col, Form, Input, InputNumber, Row, Select, Space } from 'antd';

import { useInboundOptions } from '@/api/queries/useInboundOptions';
import { FormField, rhfZodValidate } from '@/components/form/rhf';
import type { ConnectionView } from '@/generated/types';
import {
  ConnectionFormSchema,
  RequiredInboundSchema,
  RequiredTextSchema,
  type ConnectionFormValues,
} from '@/schemas/connection';
import { HttpUtil } from '@/utils';
import { CONNECTION_TYPES, NEW_CONNECTION, connectionInput, formValues } from './connectionModel';

interface ConnectionFormProps {
  connection: ConnectionView | null;
  onClose: () => void;
  onSaved: () => Promise<void>;
}

const { shape } = ConnectionFormSchema;
const column = { xs: 24, md: 8 };

export default function ConnectionForm({ connection, onClose, onSaved }: ConnectionFormProps) {
  const { t } = useTranslation();
  const { data: inbounds = [] } = useInboundOptions();
  const [saving, setSaving] = useState(false);
  const methods = useForm<ConnectionFormValues>({
    defaultValues: connection ? formValues(connection) : NEW_CONNECTION,
  });
  const [type, slug, certMode] = useWatch({
    control: methods.control,
    name: ['type', 'slug', 'certMode'],
  });
  const isHysteria = type === 'hysteria2';

  const webSocketInbounds = inbounds.filter(
    (inbound) =>
      inbound.protocol === 'vless' && (inbound.network === 'ws' || inbound.network === 'websocket'),
  );

  const save = methods.handleSubmit(async (values) => {
    setSaving(true);
    try {
      const msg = await HttpUtil.post(
        connection
          ? `/panel/api/connections/update/${connection.id}`
          : '/panel/api/connections/add',
        connectionInput(values),
        { headers: { 'Content-Type': 'application/json' } },
      );
      if (!msg?.success) return;
      onClose();
      await onSaved();
    } finally {
      setSaving(false);
    }
  });

  return (
    <Card
      size="small"
      title={
        connection
          ? t('pages.settings.connections.editTitle', { name: connection.name })
          : t('pages.settings.connections.add')
      }
    >
      <FormProvider {...methods}>
        <Form layout="vertical" onFinish={() => save()}>
          <Row gutter={16}>
            <Col {...column}>
              <FormField
                name="name"
                label={t('pages.settings.connections.name')}
                rules={{ validate: rhfZodValidate(shape.name) }}
              >
                <Input />
              </FormField>
            </Col>
            <Col {...column}>
              <FormField name="type" label={t('pages.settings.connections.type')}>
                <Select
                  id="connection-type"
                  disabled={connection !== null}
                  options={CONNECTION_TYPES.map((entry) => ({
                    value: entry.value,
                    label: t(entry.labelKey),
                  }))}
                />
              </FormField>
            </Col>
            <Col {...column}>
              <FormField
                name="slug"
                label={t('pages.settings.connections.slug')}
                rules={{ validate: rhfZodValidate(shape.slug) }}
              >
                <Input />
              </FormField>
            </Col>
          </Row>
          {connection && slug !== connection.slug && (
            <Alert
              type="warning"
              showIcon
              style={{ marginBottom: 16 }}
              title={t('pages.settings.connections.slugWarning', { slug: connection.slug })}
            />
          )}
          <Row gutter={16}>
            {!isHysteria && (
              <Col {...column}>
                <FormField
                  name="inboundId"
                  label={t('pages.settings.connections.inbound')}
                  rules={{ validate: rhfZodValidate(RequiredInboundSchema) }}
                >
                  <Select
                    options={webSocketInbounds.map((inbound) => ({
                      value: inbound.id,
                      label: `${inbound.remark || inbound.tag} (${inbound.port})`,
                    }))}
                  />
                </FormField>
              </Col>
            )}
            <Col {...column}>
              <FormField
                name="address"
                label={t('pages.settings.connections.address')}
                rules={{ validate: rhfZodValidate(shape.address) }}
              >
                <Input />
              </FormField>
            </Col>
            <Col {...column}>
              <FormField
                name="port"
                label={t(
                  isHysteria
                    ? 'pages.settings.connections.publicPortUdp'
                    : 'pages.settings.connections.publicPort',
                )}
                rules={{ validate: rhfZodValidate(shape.port) }}
              >
                <InputNumber min={1} max={65535} style={{ width: '100%' }} />
              </FormField>
            </Col>
            {isHysteria && (
              <>
                <Col {...column}>
                  <FormField
                    name="listenPort"
                    label={t('pages.settings.connections.listenPort')}
                    extra={t('pages.settings.connections.listenPortHint')}
                    rules={{ validate: rhfZodValidate(shape.listenPort) }}
                  >
                    <InputNumber min={1} max={65535} style={{ width: '100%' }} />
                  </FormField>
                </Col>
                <Col {...column}>
                  <FormField name="certMode" label={t('pages.settings.connections.certificate')}>
                    <Select
                      options={[
                        {
                          value: 'self-signed',
                          label: t('pages.settings.connections.certSelfSigned'),
                        },
                        { value: 'files', label: t('pages.settings.connections.certFiles') },
                      ]}
                    />
                  </FormField>
                </Col>
              </>
            )}
            {isHysteria && certMode === 'files' && (
              <>
                <Col {...column}>
                  <FormField
                    name="certFile"
                    label={t('pages.settings.connections.certFile')}
                    rules={{ validate: rhfZodValidate(RequiredTextSchema) }}
                  >
                    <Input />
                  </FormField>
                </Col>
                <Col {...column}>
                  <FormField
                    name="keyFile"
                    label={t('pages.settings.connections.keyFile')}
                    rules={{ validate: rhfZodValidate(RequiredTextSchema) }}
                  >
                    <Input />
                  </FormField>
                </Col>
              </>
            )}
          </Row>
          {isHysteria && (
            <p className="connection-hint">{t('pages.settings.connections.forwardUdp')}</p>
          )}
          {type !== 'ws-cdn' && (
            <p className="connection-hint">{t('pages.settings.connections.revealsAddress')}</p>
          )}
          <Space>
            <Button type="primary" htmlType="submit" loading={saving}>
              {t('save')}
            </Button>
            <Button onClick={onClose}>{t('cancel')}</Button>
          </Space>
        </Form>
      </FormProvider>
    </Card>
  );
}

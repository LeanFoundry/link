import { useCallback, useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Alert, Button, Card, Modal, Spin, Table } from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { z } from 'zod';

import { HttpUtil } from '@/utils';
import { parseMsg } from '@/utils/zodValidate';
import { getMessage } from '@/utils/messageBus';
import { keys } from '@/api/queryKeys';
import { useClients } from '@/hooks/useClients';
import { useWebSocket } from '@/hooks/useWebSocket';
import ClientSpeedTag, { isActiveSpeed } from '@/components/clients/ClientSpeedTag';
import { ConnectedDeviceSchema, type ConnectedDevice } from '@/generated/zod';
import { ClientPageResponseSchema } from '@/schemas/client';

// Covers a dead websocket: with the server's 5s poll a new device still shows within 10s.
const FALLBACK_REFETCH_MS = 5000;

const ConnectedListSchema = z.array(ConnectedDeviceSchema);

async function fetchConnected(): Promise<ConnectedDevice[]> {
  const msg = await HttpUtil.get('/panel/api/clients/connected', undefined, { silent: true });
  if (!msg?.success) throw new Error(msg?.msg || 'Failed to fetch connected devices');
  return parseMsg(msg, ConnectedListSchema, 'clients/connected', { strict: true }).obj ?? [];
}

async function fetchClientTotal(): Promise<number> {
  const url = '/panel/api/clients/list/paged?page=1&pageSize=1';
  const msg = await HttpUtil.get(url, undefined, { silent: true });
  if (!msg?.success) throw new Error(msg?.msg || 'Failed to fetch clients');
  const validated = parseMsg(msg, ClientPageResponseSchema, 'clients/list/paged', { strict: true });
  return validated.obj?.total ?? 0;
}

function connectedFor(ms: number): string {
  const seconds = Math.max(0, Math.floor(ms / 1000));
  if (seconds < 60) return `${seconds}s`;
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes}m`;
  return `${Math.floor(minutes / 60)}h ${minutes % 60}m`;
}

export default function ConnectedDevicesCard() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [modal, modalContextHolder] = Modal.useModal();
  const { setEnable, clientSpeed, applyTrafficEvent } = useClients({ list: false });

  const connected = useQuery({
    queryKey: keys.clients.connected(),
    queryFn: fetchConnected,
    refetchInterval: FALLBACK_REFETCH_MS,
  });
  const total = useQuery({ queryKey: keys.clients.total(), queryFn: fetchClientTotal });

  const onTraffic = useCallback(
    (payload: unknown) => {
      applyTrafficEvent(payload);
      void queryClient.invalidateQueries(
        { queryKey: keys.clients.connected() },
        { cancelRefetch: false },
      );
    },
    [applyTrafficEvent, queryClient],
  );
  useWebSocket({ traffic: onTraffic });

  const turnOff = useCallback(
    (row: ConnectedDevice) => {
      const person = row.ownerEmail || row.email;
      modal.confirm({
        title: row.deviceName
          ? t('pages.index.turnOffDeviceTitle', { person, device: row.deviceName })
          : t('pages.index.turnOffTitle', { person }),
        content: t('pages.index.turnOffContent'),
        okText: t('pages.index.turnOff'),
        okType: 'danger',
        cancelText: t('cancel'),
        onOk: async () => {
          const msg = await setEnable({ email: row.email }, false);
          if (!msg?.success) getMessage().error(msg?.msg || t('somethingWentWrong'));
        },
      });
    },
    [modal, t, setEnable],
  );

  const now = connected.dataUpdatedAt;
  const columns = useMemo<ColumnsType<ConnectedDevice>>(
    () => [
      {
        title: t('pages.clients.person'),
        key: 'person',
        render: (_v, row) => row.ownerEmail || row.email,
      },
      {
        title: t('pages.clients.device'),
        key: 'device',
        render: (_v, row) => (
          <>
            <span className="ov-online-dot" />
            {row.deviceName || '—'}
          </>
        ),
      },
      {
        title: t('pages.index.connectedFor'),
        key: 'since',
        render: (_v, row) => connectedFor(now - row.connectedSince),
      },
      {
        title: t('pages.clients.speed'),
        key: 'speed',
        render: (_v, row) => {
          const speed = clientSpeed[row.email];
          return isActiveSpeed(speed) ? <ClientSpeedTag speed={speed} /> : '—';
        },
      },
      {
        title: t('pages.index.from'),
        key: 'ips',
        render: (_v, row) => row.ips.join(', ') || '—',
      },
      {
        key: 'actions',
        align: 'right',
        render: (_v, row) => (
          <Button size="small" danger onClick={() => turnOff(row)}>
            {t('pages.index.turnOff')}
          </Button>
        ),
      },
    ],
    [t, now, clientSpeed, turnOff],
  );

  const devices = connected.data ?? [];
  const counted = !connected.isError && devices.length > 0 && total.data !== undefined;

  return (
    <Card
      size="small"
      title={
        counted
          ? t('pages.index.connectedCount', { count: devices.length, total: total.data })
          : t('pages.index.connectedTitle')
      }
    >
      {modalContextHolder}
      {connected.isError ? (
        <Alert
          type="error"
          showIcon
          title={connected.error.message}
          action={
            <Button size="small" onClick={() => void connected.refetch()}>
              {t('refresh')}
            </Button>
          }
        />
      ) : connected.isPending ? (
        <Spin />
      ) : devices.length === 0 ? (
        <p className="ov-empty">{t('pages.index.noDevices')}</p>
      ) : (
        <Table<ConnectedDevice>
          rowKey="email"
          size="small"
          columns={columns}
          dataSource={devices}
          pagination={false}
          scroll={{ x: 'max-content' }}
        />
      )}
    </Card>
  );
}

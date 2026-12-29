import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useQueryClient } from '@tanstack/react-query';
import { Alert, Button, Modal, Space, Switch, Table, type TableColumnType } from 'antd';
import {
  ArrowDownOutlined,
  ArrowUpOutlined,
  HolderOutlined,
  PlusOutlined,
} from '@ant-design/icons';

import { keys } from '@/api/queryKeys';
import { useConnections } from '@/api/queries/useConnections';
import type { ConnectionTestResult, ConnectionView } from '@/generated/types';
import { usePointerRowReorder } from '@/hooks/usePointerRowReorder';
import { HttpUtil } from '@/utils';
import ConnectionForm from './ConnectionForm';
import {
  CONNECTION_TYPES,
  connectionInput,
  connectionTestMessage,
  formValues,
} from './connectionModel';
import './ConnectionsTab.css';

const JSON_HEADERS = { headers: { 'Content-Type': 'application/json' } } as const;

type TestOutcome = ConnectionTestResult & { name: string };

export default function ConnectionsTab() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [modal, modalContextHolder] = Modal.useModal();
  const { data: connections = [], isLoading } = useConnections();
  const [editing, setEditing] = useState<ConnectionView | 'new' | null>(null);
  const [testing, setTesting] = useState<number | null>(null);
  const [outcome, setOutcome] = useState<TestOutcome | null>(null);
  const tableRef = useRef<HTMLDivElement>(null);

  async function refresh() {
    setOutcome(null);
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: keys.connections.list() }),
      queryClient.invalidateQueries({ queryKey: keys.inbounds.root() }),
    ]);
  }

  async function move(from: number, to: number) {
    const next = [...connections];
    const [moved] = next.splice(from, 1);
    next.splice(to, 0, moved);
    queryClient.setQueryData(keys.connections.list(), next);
    await HttpUtil.post(
      '/panel/api/connections/reorder',
      { ids: next.map((c) => c.id) },
      JSON_HEADERS,
    );
    await refresh();
  }

  const { drag, onPointerDown } = usePointerRowReorder<number>({
    containerRef: tableRef,
    getRowKey: (row) => {
      const index = connections.findIndex((c) => String(c.id) === row.dataset.rowKey);
      return index < 0 ? null : index;
    },
    onDrop: ({ from, to }) => void move(from, to),
  });

  async function setEnabled(connection: ConnectionView, enabled: boolean) {
    await HttpUtil.post(
      `/panel/api/connections/update/${connection.id}`,
      connectionInput({ ...formValues(connection), enabled }),
      JSON_HEADERS,
    );
    await refresh();
  }

  async function test(connection: ConnectionView) {
    setTesting(connection.id);
    setOutcome(null);
    try {
      const msg = await HttpUtil.post<ConnectionTestResult>(
        `/panel/api/connections/test/${connection.id}`,
      );
      if (msg?.success && msg.obj) setOutcome({ ...msg.obj, name: connection.name });
    } finally {
      setTesting(null);
    }
  }

  function confirmDelete(connection: ConnectionView) {
    modal.confirm({
      title: t('pages.settings.connections.deleteTitle', { name: connection.name }),
      content: t('pages.settings.connections.slugWarning', { slug: connection.slug }),
      okText: t('delete'),
      okButtonProps: { danger: true },
      cancelText: t('cancel'),
      onOk: async () => {
        const msg = await HttpUtil.post(`/panel/api/connections/del/${connection.id}`);
        if (!msg?.success) return;
        setEditing(null);
        await refresh();
      },
    });
  }

  const columns: TableColumnType<ConnectionView>[] = [
    {
      key: 'order',
      width: 100,
      render: (_, connection, index) => (
        <Space size={0}>
          <HolderOutlined
            aria-hidden
            className="connection-drag-handle"
            onPointerDown={(event) => onPointerDown(index, event)}
          />
          <Button
            type="text"
            size="small"
            icon={<ArrowUpOutlined aria-hidden />}
            aria-label={t('pages.settings.connections.moveUp', { name: connection.name })}
            disabled={index === 0}
            onClick={() => move(index, index - 1)}
          />
          <Button
            type="text"
            size="small"
            icon={<ArrowDownOutlined aria-hidden />}
            aria-label={t('pages.settings.connections.moveDown', { name: connection.name })}
            disabled={index === connections.length - 1}
            onClick={() => move(index, index + 1)}
          />
        </Space>
      ),
    },
    {
      title: t('pages.settings.connections.on'),
      key: 'enabled',
      width: 70,
      render: (_, connection) => (
        <Switch
          aria-label={t('pages.settings.connections.switchLabel', { name: connection.name })}
          checked={connection.enabled}
          onChange={(enabled) => setEnabled(connection, enabled)}
        />
      ),
    },
    { title: t('pages.settings.connections.name'), dataIndex: 'name' },
    {
      title: t('pages.settings.connections.type'),
      key: 'type',
      render: (_, connection) => {
        const type = CONNECTION_TYPES.find((entry) => entry.value === connection.type);
        return type ? t(type.labelKey) : connection.type;
      },
    },
    {
      title: t('pages.settings.connections.address'),
      key: 'address',
      render: (_, connection) => `${connection.address}:${connection.port}`,
    },
    {
      title: t('pages.settings.connections.listen'),
      key: 'listen',
      render: (_, connection) =>
        `${connection.listenPort} ${connection.type === 'hysteria2' ? 'UDP' : 'TCP'}`,
    },
    {
      title: t('pages.settings.connections.slug'),
      key: 'slug',
      render: (_, connection) => `/${connection.slug}/`,
    },
    {
      key: 'actions',
      render: (_, connection) => (
        <Space>
          <Button size="small" onClick={() => setEditing(connection)}>
            {t('edit')}
          </Button>
          <Button size="small" loading={testing === connection.id} onClick={() => test(connection)}>
            {t('pages.settings.connections.test')}
          </Button>
          <Button size="small" danger onClick={() => confirmDelete(connection)}>
            {t('delete')}
          </Button>
        </Space>
      ),
    },
  ];

  return (
    <Space orientation="vertical" size="middle" style={{ width: '100%' }}>
      {modalContextHolder}
      <div ref={tableRef}>
        <Table
          columns={columns}
          dataSource={connections}
          rowKey="id"
          loading={isLoading}
          pagination={false}
          size="small"
          scroll={{ x: 'max-content' }}
          onRow={(_, index = -1) => {
            if (!drag) return {};
            if (index === drag.from) return { className: 'connection-dragging' };
            if (index !== drag.to) return {};
            return { className: index > drag.from ? 'drop-after' : 'drop-before' };
          }}
        />
      </div>
      <Space wrap>
        <Button
          type="primary"
          icon={<PlusOutlined aria-hidden />}
          onClick={() => setEditing('new')}
        >
          {t('pages.settings.connections.add')}
        </Button>
        <span className="connection-hint">{t('pages.settings.connections.orderHint')}</span>
      </Space>
      {outcome && (
        <Alert
          showIcon
          closable={{ onClose: () => setOutcome(null) }}
          type={outcome.ok ? 'success' : 'error'}
          title={`${outcome.name}: ${connectionTestMessage(t, outcome.status)}`}
        />
      )}
      {editing && (
        <ConnectionForm
          key={editing === 'new' ? 'new' : editing.id}
          connection={editing === 'new' ? null : editing}
          onClose={() => setEditing(null)}
          onSaved={refresh}
        />
      )}
    </Space>
  );
}

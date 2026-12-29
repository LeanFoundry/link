import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { Alert, Button, Card, Spin, Tag } from 'antd';

import { useConnections } from '@/api/queries/useConnections';
import type { ConnectionView } from '@/generated/types';
import { CONNECTION_TYPES } from '@/pages/settings/connectionModel';

export default function ConnectionsCard() {
  const { t } = useTranslation();
  const { data = [], isPending, isError, error, refetch } = useConnections();

  function typeLabel(connection: ConnectionView): string {
    const known = CONNECTION_TYPES.find(({ value }) => value === connection.type);
    return known ? t(known.labelKey) : connection.type;
  }

  function renderList() {
    if (isPending) return <Spin />;
    if (isError) {
      return (
        <Alert
          type="error"
          showIcon
          title={error.message}
          action={
            <Button size="small" onClick={() => void refetch()}>
              {t('refresh')}
            </Button>
          }
        />
      );
    }
    if (!data.length) return <p className="ov-empty">{t('pages.index.noConnections')}</p>;
    return (
      <ul className="ov-connections">
        {data.map((connection) => (
          <li key={connection.id}>
            <span className="ov-connection-name">{connection.name}</span>
            <Tag color={connection.enabled ? 'success' : undefined}>
              {t(
                connection.enabled
                  ? 'pages.settings.connections.on'
                  : 'pages.settings.connections.off',
              )}
            </Tag>
            <span className="ov-connection-type">{typeLabel(connection)}</span>
            <span className="ov-connection-address">
              {connection.address}:{connection.port}
            </span>
          </li>
        ))}
      </ul>
    );
  }

  return (
    <Card
      size="small"
      title={t('pages.settings.connections.title')}
      extra={<Link to="/settings#connections">{t('pages.index.changeConnections')}</Link>}
    >
      {renderList()}
    </Card>
  );
}

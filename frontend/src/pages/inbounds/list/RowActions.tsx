import { useTranslation } from 'react-i18next';
import { Button, Dropdown, Tooltip, type MenuProps } from 'antd';
import {
  MoreOutlined,
  EditOutlined,
  CopyOutlined,
  ExportOutlined,
  RetweetOutlined,
  BlockOutlined,
  DeleteOutlined,
  InfoCircleOutlined,
  ApiOutlined,
  UsergroupAddOutlined,
  UsergroupDeleteOutlined,
} from '@ant-design/icons';

import { isInboundEditable, isInboundMultiUser } from './helpers';
import type { DBInboundRecord, RowAction } from './types';

interface RowActionsMenuProps {
  record: DBInboundRecord;
  hasClients: boolean;
  managed: boolean;
  onClick: (key: RowAction) => void;
  isMobile?: boolean;
}

export function buildRowActionsMenu({
  record,
  t,
  isMobile,
  hasClients,
  managed,
}: {
  record: DBInboundRecord;
  t: (k: string) => string;
  isMobile?: boolean;
  hasClients?: boolean;
  managed?: boolean;
}): MenuProps['items'] {
  const items: MenuProps['items'] = [];
  if (isMobile && managed) {
    items.push({
      key: 'connections',
      icon: <ApiOutlined aria-hidden />,
      label: t('pages.inbounds.editInConnections'),
    });
  } else if (isMobile) {
    items.push({
      key: 'edit',
      icon: <EditOutlined aria-hidden />,
      label: t('edit'),
      disabled: !isInboundEditable(record),
    });
  }
  if (isInboundMultiUser(record)) {
    items.push({
      key: 'export',
      icon: <ExportOutlined aria-hidden />,
      label: t('pages.inbounds.export'),
    });
  } else {
    items.push({
      key: 'showInfo',
      icon: <InfoCircleOutlined aria-hidden />,
      label: t('pages.inbounds.inboundInfo'),
    });
  }
  items.push({
    key: 'clipboard',
    icon: <CopyOutlined aria-hidden />,
    label: t('pages.inbounds.exportInbound'),
  });
  items.push({
    key: 'resetTraffic',
    icon: <RetweetOutlined aria-hidden />,
    label: t('pages.inbounds.resetTraffic'),
  });
  // A cloned Hysteria2 inbound would belong to no connection.
  if (record.protocol !== 'hysteria') {
    items.push({
      key: 'clone',
      icon: <BlockOutlined aria-hidden />,
      label: t('pages.inbounds.clone'),
    });
  }
  if (isInboundMultiUser(record)) {
    items.push({
      key: 'attachExisting',
      icon: <UsergroupAddOutlined aria-hidden />,
      label: t('pages.inbounds.attachExistingClients'),
    });
  }
  if (isInboundMultiUser(record) && hasClients) {
    items.push({
      key: 'attachClients',
      icon: <UsergroupAddOutlined aria-hidden />,
      label: t('pages.inbounds.attachClients'),
    });
    items.push({
      key: 'detachClients',
      icon: <UsergroupDeleteOutlined aria-hidden />,
      label: t('pages.inbounds.detachClients'),
    });
    items.push({ type: 'divider' });
    items.push({
      key: 'delAllClients',
      icon: <UsergroupDeleteOutlined aria-hidden />,
      danger: true,
      label: t('pages.inbounds.delAllClients'),
    });
  } else {
    items.push({ type: 'divider' });
  }
  items.push({
    key: 'delete',
    icon: <DeleteOutlined aria-hidden />,
    danger: true,
    label: t('delete'),
  });
  return items;
}

export function RowActionsCell({ record, hasClients, managed, onClick }: RowActionsMenuProps) {
  const { t } = useTranslation();
  return (
    <div className="action-buttons">
      {managed ? (
        <Tooltip title={t('pages.inbounds.editInConnections')}>
          <Button
            type="text"
            size="small"
            style={{ fontSize: 16 }}
            icon={<ApiOutlined aria-hidden />}
            aria-label={t('pages.inbounds.editInConnections')}
            onClick={() => onClick('connections')}
          />
        </Tooltip>
      ) : (
        <Button
          type="text"
          size="small"
          style={{ fontSize: 16 }}
          icon={<EditOutlined aria-hidden />}
          aria-label={t('edit')}
          disabled={!isInboundEditable(record)}
          onClick={() => onClick('edit')}
        />
      )}
      <Dropdown
        trigger={['click']}
        menu={{
          items: buildRowActionsMenu({ record, t, hasClients, managed }),
          onClick: ({ key }) => onClick(key as RowAction),
        }}
      >
        <Button
          type="text"
          size="small"
          style={{ fontSize: 16 }}
          icon={<MoreOutlined aria-hidden />}
          aria-label={t('more')}
        />
      </Dropdown>
    </div>
  );
}

import { useTranslation } from 'react-i18next';
import { Button, Dropdown } from 'antd';
import { BarsOutlined, CloudServerOutlined, DownOutlined } from '@ant-design/icons';

interface OverviewActionsProps {
  accessLogEnable: boolean;
  onOpenLogs: () => void;
  onOpenXrayLogs: () => void;
  onOpenConfig: () => void;
  onOpenBackup: () => void;
  onOpenSystemHistory: () => void;
}

export default function OverviewActions({
  accessLogEnable,
  onOpenLogs,
  onOpenXrayLogs,
  onOpenConfig,
  onOpenBackup,
  onOpenSystemHistory,
}: OverviewActionsProps) {
  const { t } = useTranslation();
  const more = [
    { key: 'history', label: t('pages.index.systemHistoryTitle'), onClick: onOpenSystemHistory },
    ...(accessLogEnable
      ? [{ key: 'accessLogs', label: t('pages.index.accessLogs'), onClick: onOpenXrayLogs }]
      : []),
    { key: 'config', label: t('pages.index.config'), onClick: onOpenConfig },
  ];

  return (
    <>
      <Button icon={<BarsOutlined aria-hidden />} onClick={onOpenLogs}>
        {t('pages.index.logs')}
      </Button>
      <Button icon={<CloudServerOutlined aria-hidden />} onClick={onOpenBackup}>
        {t('pages.index.backupTitle')}
      </Button>
      <Dropdown trigger={['click']} menu={{ items: more }}>
        <Button icon={<DownOutlined aria-hidden />} iconPlacement="end">
          {t('more')}
        </Button>
      </Dropdown>
    </>
  );
}

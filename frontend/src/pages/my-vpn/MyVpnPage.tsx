import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Alert,
  Button,
  Card,
  ConfigProvider,
  Input,
  Layout,
  Modal,
  Result,
  Spin,
  message,
} from 'antd';
import { DeleteOutlined, EditOutlined, PlusOutlined } from '@ant-design/icons';

import PageHeader from '@/components/ui/PageHeader';
import { useTheme } from '@/hooks/useTheme';
import AppSidebar from '@/layouts/AppSidebar';
import type { MyDevice, MyVpnProfile } from '@/schemas/myVpn';
import { setMessageInstance } from '@/utils/messageBus';
import DeviceSetup from './DeviceSetup';
import { deviceExpiry, deviceStatus, deviceTraffic } from './deviceText';
import { useMyVpn } from './useMyVpn';
import './MyVpnPage.css';

const NAME_MAX = 40;

function personLabel({ displayName, email }: MyVpnProfile): string {
  return displayName && displayName !== email ? `${displayName} (${email})` : email;
}

export default function MyVpnPage() {
  const { t } = useTranslation();
  const { isDark, isUltra, antdThemeConfig } = useTheme();
  const [messageApi, messageContextHolder] = message.useMessage();
  const [modal, modalContextHolder] = Modal.useModal();
  const { data: profile, isFetching, refetch, addDevice, renameDevice, removeDevice } = useMyVpn();

  const [selectedId, setSelectedId] = useState(0);
  const [notice, setNotice] = useState('');
  const [naming, setNaming] = useState<{
    device: MyDevice | null;
    name: string;
  } | null>(null);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    setMessageInstance(messageApi);
  }, [messageApi]);

  const device = profile?.devices.find((d) => d.id === selectedId) ?? profile?.devices[0];

  async function saveName() {
    if (!naming?.name.trim()) return;
    setSaving(true);
    if (naming.device) {
      if (await renameDevice(naming.device.id, naming.name)) setNaming(null);
    } else {
      const id = await addDevice(naming.name);
      if (id !== null) {
        setSelectedId(id);
        setNaming(null);
      }
    }
    setSaving(false);
  }

  function startNaming(target: MyDevice | null) {
    setNotice('');
    setNaming({ device: target, name: target?.name ?? '' });
  }

  function confirmRemove(target: MyDevice) {
    setNotice('');
    modal.confirm({
      title: t('pages.myVpn.removeTitle', { device: target.name }),
      content: t('pages.myVpn.removeText'),
      okText: t('remove'),
      okButtonProps: { danger: true },
      cancelText: t('cancel'),
      onOk: async () => {
        const removed = await removeDevice(target.id);
        if (!removed) return;
        const text = t('pages.myVpn.removed', { device: target.name });
        setNotice(
          removed.last && removed.newOnNextVisit ? `${text} ${t('pages.myVpn.removedLast')}` : text,
        );
      },
    });
  }

  function emptyMessage(current: MyVpnProfile): string {
    if (!current.connections.length) return t('pages.myVpn.noConnection');
    if (!device) return current.addBlocked ? '' : t('pages.myVpn.addFirst');
    return device.status === 'active' ? '' : t('pages.myVpn.inactive');
  }

  function renderProfile(current: MyVpnProfile) {
    const problem = emptyMessage(current);
    const removeBlocked = device?.removeBlocked === current.addBlocked ? '' : device?.removeBlocked;
    return (
      <div className="my-vpn-grid">
        <Card title={t('pages.myVpn.devices')} className="my-vpn-devices">
          <p className="my-vpn-person">{personLabel(current)}</p>
          {current.devices.length === 0 && <p>{t('pages.myVpn.noDevices')}</p>}
          {current.devices.map((d) => (
            <button
              key={d.id}
              type="button"
              className="my-vpn-device"
              aria-pressed={d.id === device?.id}
              onClick={() => setSelectedId(d.id)}
            >
              <span className="my-vpn-device-name">{d.name}</span>
              <span className={`my-vpn-device-status${d.online ? ' is-online' : ''}`}>
                {deviceStatus(t, d)}
              </span>
            </button>
          ))}
          <Button
            block
            icon={<PlusOutlined aria-hidden />}
            disabled={Boolean(current.addBlocked)}
            onClick={() => startNaming(null)}
          >
            {t('pages.myVpn.addDevice')}
          </Button>
          {current.addBlocked && <p className="my-vpn-why">{current.addBlocked}</p>}
        </Card>
        {(device || problem) && (
          <Card
            title={device?.name}
            extra={
              device && (
                <div className="my-vpn-actions">
                  <Button
                    icon={<EditOutlined aria-hidden />}
                    aria-label={t('pages.myVpn.renameDevice')}
                    title={t('pages.myVpn.renameDevice')}
                    onClick={() => startNaming(device)}
                  />
                  <Button
                    danger
                    icon={<DeleteOutlined aria-hidden />}
                    aria-label={t('pages.myVpn.removeDevice')}
                    title={t('pages.myVpn.removeDevice')}
                    disabled={!device.canRemove}
                    onClick={() => confirmRemove(device)}
                  />
                </div>
              )
            }
          >
            {device && (
              <p className="my-vpn-usage">
                <span>{deviceTraffic(t, device)}</span>
                {device.expiryTime !== 0 && <span>{deviceExpiry(t, device)}</span>}
              </p>
            )}
            {removeBlocked && <p className="my-vpn-why">{removeBlocked}</p>}
            {problem && <p role="status">{problem}</p>}
            {device && !problem && <DeviceSetup profile={current} device={device} />}
          </Card>
        )}
      </div>
    );
  }

  return (
    <ConfigProvider theme={antdThemeConfig}>
      {messageContextHolder}
      {modalContextHolder}
      <Layout className={`my-vpn-page${isDark ? ' is-dark' : ''}${isUltra ? ' is-ultra' : ''}`}>
        <AppSidebar />
        <Layout className="content-shell">
          <Layout.Content className="content-area">
            <div className="my-vpn-content">
              <PageHeader title={t('menu.myVpn')} />
              {notice && <Alert type="success" showIcon title={notice} role="status" />}
              {profile ? (
                renderProfile(profile)
              ) : isFetching ? (
                <Spin size="large" className="loading-spacer" />
              ) : (
                <Result
                  status="error"
                  title={t('pages.myVpn.loadFailed')}
                  extra={<Button onClick={() => refetch()}>{t('refresh')}</Button>}
                />
              )}
            </div>
          </Layout.Content>
        </Layout>
      </Layout>
      <Modal
        open={naming !== null}
        title={t(naming?.device ? 'pages.myVpn.renameDevice' : 'pages.myVpn.addDevice')}
        okText={t(naming?.device ? 'save' : 'add')}
        cancelText={t('cancel')}
        okButtonProps={{ disabled: !naming?.name.trim() }}
        confirmLoading={saving}
        onOk={saveName}
        onCancel={() => setNaming(null)}
        destroyOnHidden
      >
        <label htmlFor="my-vpn-name">{t('pages.myVpn.deviceName')}</label>
        <Input
          id="my-vpn-name"
          autoFocus
          autoComplete="off"
          maxLength={NAME_MAX}
          value={naming?.name}
          onChange={(e) => setNaming((old) => old && { ...old, name: e.target.value })}
          onPressEnter={saveName}
        />
      </Modal>
    </ConfigProvider>
  );
}

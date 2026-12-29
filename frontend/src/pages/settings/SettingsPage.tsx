import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useLocation } from 'react-router';
import {
  Button,
  Card,
  Col,
  ConfigProvider,
  FloatButton,
  Layout,
  Modal,
  Row,
  Spin,
  message,
} from 'antd';

import { HttpUtil, PromiseUtil } from '@/utils';
import { setMessageInstance } from '@/utils/messageBus';
import { useTheme } from '@/hooks/useTheme';
import { useMediaQuery } from '@/hooks/useMediaQuery';
import { useAllSettings } from '@/api/queries/useAllSettings';
import { AllSettingSchema } from '@/schemas/setting';
import AppSidebar from '@/layouts/AppSidebar';
import { PageHeader } from '@/components/ui';
import { SETTINGS_SECTIONS, activeSection } from '@/routes/panelSections';
import GeneralTab from './GeneralTab';
import SecurityTab from './SecurityTab';
import ConnectionsTab from './ConnectionsTab';
import VpnRoutingTab, { type VpnSaveRefusal } from './VpnRoutingTab';
import { refusedVpnField } from './vpnModel';
import './SettingsPage.css';

interface ApiMsg {
  success?: boolean;
}

// These sections save each change themselves.
const selfSavingSlugs = ['security', 'connections'];

function isIp(h: string): boolean {
  if (typeof h !== 'string') return false;
  const v4 = h.split('.');
  if (v4.length === 4 && v4.every((p) => /^\d{1,3}$/.test(p) && Number(p) <= 255)) return true;
  if (!h.includes(':') || h.includes(':::')) return false;
  const parts = h.split('::');
  if (parts.length > 2) return false;
  const split = (s: string) => (s ? s.split(':').filter(Boolean) : []);
  const head = split(parts[0]);
  const tail = split(parts[1]);
  const valid = (seg: string) => /^[0-9a-fA-F]{1,4}$/.test(seg);
  if (![...head, ...tail].every(valid)) return false;
  const groups = head.length + tail.length;
  return parts.length === 2 ? groups < 8 : groups === 8;
}

function scrollTarget() {
  return document.getElementById('content-layout') as HTMLElement;
}

export default function SettingsPage() {
  const { t } = useTranslation();
  const { isDark, isUltra, antdThemeConfig } = useTheme();
  const { isMobile } = useMediaQuery();
  const [modal, modalContextHolder] = Modal.useModal();
  const [messageApi, messageContextHolder] = message.useMessage();

  useEffect(() => {
    setMessageInstance(messageApi);
  }, [messageApi]);

  const {
    allSetting,
    updateSetting,
    fetched,
    spinning,
    setSpinning,
    saveDisabled,
    saveAll,
    savePayload,
  } = useAllSettings();

  const [refusal, setRefusal] = useState<VpnSaveRefusal | null>(null);

  const [entryHost] = useState(() => window.location.hostname);
  const [entryPort] = useState(() => window.location.port);
  const [entryIsIP] = useState(() => isIp(window.location.hostname));

  const location = useLocation();
  const { slug: activeSlug, titleKey } = activeSection(SETTINGS_SECTIONS, location.hash);

  function rebuildUrlAfterRestart(): string {
    const { webPort, webBasePath } = allSetting;

    let base = webBasePath ? webBasePath.replace(/^\//, '') : '';
    if (base && !base.endsWith('/')) base += '/';

    if (!entryIsIP) {
      const url = new URL(window.location.href);
      url.pathname = `/${base}panel/settings`;
      return url.toString();
    }

    let finalPort = entryPort || '';
    if (webPort && Number(webPort) !== Number(entryPort)) finalPort = String(webPort);

    const url = new URL(`${window.location.protocol}//${entryHost}`);
    if (finalPort) url.port = finalPort;
    url.pathname = `/${base}panel/settings`;
    return url.toString();
  }

  async function onSave() {
    const result = AllSettingSchema.safeParse(allSetting);
    if (!result.success) {
      const issue = result.error.issues[0];
      const fieldPath = issue?.path.join('.') ?? 'value';
      const msgKey = issue?.message ?? 'somethingWentWrong';
      messageApi.error(`${fieldPath}: ${t(msgKey, { defaultValue: msgKey })}`);
      return;
    }
    const msg = await saveAll();
    const field = msg?.success ? null : refusedVpnField(msg?.msg ?? '');
    setRefusal(field ? { field, value: allSetting[field], message: msg.msg } : null);
  }

  function restartPanel() {
    modal.confirm({
      title: t('pages.settings.restartPanel'),
      content: t('pages.settings.restartPanelDesc'),
      okText: t('pages.settings.restartPanel'),
      okButtonProps: { danger: true },
      cancelText: t('cancel'),
      onOk: async () => {
        setSpinning(true);
        try {
          const msg = (await HttpUtil.post('/panel/api/setting/restartPanel')) as ApiMsg;
          if (!msg?.success) return;
          await PromiseUtil.sleep(5000);
          window.location.replace(rebuildUrlAfterRestart());
        } finally {
          setSpinning(false);
        }
      },
    });
  }

  const pageClass = useMemo(() => {
    const classes = ['settings-page'];
    if (isDark) classes.push('is-dark');
    if (isUltra) classes.push('is-ultra');
    return classes.join(' ');
  }, [isDark, isUltra]);

  const categoryBody = (() => {
    switch (activeSlug) {
      case 'security':
        return (
          <SecurityTab
            allSetting={allSetting}
            updateSetting={updateSetting}
            saveSetting={savePayload}
          />
        );
      case 'connections':
        return <ConnectionsTab />;
      case 'vpn-routing':
        return (
          <VpnRoutingTab allSetting={allSetting} updateSetting={updateSetting} refusal={refusal} />
        );
      default:
        return <GeneralTab allSetting={allSetting} updateSetting={updateSetting} />;
    }
  })();

  return (
    <ConfigProvider theme={antdThemeConfig}>
      {messageContextHolder}
      {modalContextHolder}
      <Layout className={pageClass}>
        <AppSidebar />

        <Layout className="content-shell">
          <Layout.Content id="content-layout" className="content-area">
            <Spin
              spinning={spinning || !fetched}
              delay={200}
              description={t('loading')}
              size="large"
            >
              {!fetched ? (
                <div className="loading-spacer" />
              ) : (
                <>
                  <Row gutter={[isMobile ? 8 : 16, isMobile ? 0 : 12]}>
                    <Col span={24}>
                      <FloatButton.BackTop target={scrollTarget} visibilityHeight={200} />
                      <PageHeader
                        title={t(titleKey)}
                        unsavedNotice={
                          saveDisabled ||
                          activeSlug === 'vpn-routing' ||
                          selfSavingSlugs.includes(activeSlug)
                            ? undefined
                            : t('pages.settings.infoDesc')
                        }
                        actions={
                          <>
                            {activeSlug === 'vpn-routing' && (
                              <span className="settings-save-hint">
                                {t('pages.settings.vpn.reconnects')}
                              </span>
                            )}
                            {!selfSavingSlugs.includes(activeSlug) && (
                              <Button type="primary" disabled={saveDisabled} onClick={onSave}>
                                {t('pages.settings.save')}
                              </Button>
                            )}
                            {activeSlug === 'panel' && (
                              <Button
                                type="primary"
                                danger
                                disabled={!saveDisabled}
                                onClick={restartPanel}
                              >
                                {t('pages.settings.restartPanel')}
                              </Button>
                            )}
                          </>
                        }
                      />
                    </Col>

                    <Col span={24}>
                      <Card hoverable>{categoryBody}</Card>
                    </Col>
                  </Row>
                </>
              )}
            </Spin>
          </Layout.Content>
        </Layout>
      </Layout>
    </ConfigProvider>
  );
}

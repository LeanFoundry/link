import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useLocation, useNavigate } from 'react-router';
import {
  Button,
  Card,
  Col,
  ConfigProvider,
  FloatButton,
  Layout,
  message,
  Radio,
  Result,
  Row,
  Spin,
} from 'antd';

import { useTheme } from '@/hooks/useTheme';
import { useMediaQuery } from '@/hooks/useMediaQuery';
import { useXraySetting } from '@/hooks/useXraySetting';
import type { XraySettingsValue } from '@/hooks/useXraySetting';
import AppSidebar from '@/layouts/AppSidebar';
import { PageHeader } from '@/components/ui';
import { XRAY_SECTIONS, activeSection } from '@/routes/panelSections';
import { JsonEditor } from '@/components/form';
import { setMessageInstance } from '@/utils/messageBus';

import { BasicsTab } from './basics';
import { RoutingTab } from './routing';
import { DnsTab } from './dns';
import PrivateRangeHints from './PrivateRangeHints';
import './XrayPage.css';

type AdvKey = 'xraySetting' | 'inboundSettings' | 'outboundSettings' | 'routingRuleSettings';
type SectionKey = Exclude<AdvKey, 'xraySetting'>;

const SECTION_LABELS: Record<SectionKey, string> = {
  inboundSettings: 'pages.xray.Inbounds',
  outboundSettings: 'pages.xray.Outbounds',
  routingRuleSettings: 'pages.xray.Routings',
};

function sectionText(key: SectionKey, tpl: XraySettingsValue | null): string {
  if (!tpl) return '';
  const value = {
    inboundSettings: tpl.inbounds,
    outboundSettings: tpl.outbounds,
    routingRuleSettings: tpl.routing?.rules,
  }[key];
  return JSON.stringify(value || [], null, 2);
}

export default function XrayPage() {
  const { t } = useTranslation();
  const { isDark, isUltra, antdThemeConfig } = useTheme();
  const { isMobile } = useMediaQuery();
  const [messageApi, messageContextHolder] = message.useMessage();
  useEffect(() => {
    setMessageInstance(messageApi);
  }, [messageApi]);
  const xs = useXraySetting();
  const {
    fetched,
    spinning,
    saveDisabled,
    fetchError,
    xraySetting,
    setXraySetting,
    templateSettings,
    setTemplateSettings,
    inboundTags,
    clientReverseTags,
    fetchAll,
    saveAll,
    resetToDefault,
  } = xs;

  const [advSettings, setAdvSettings] = useState<AdvKey>('xraySetting');
  const location = useLocation();
  const navigate = useNavigate();
  const section = activeSection(XRAY_SECTIONS, location.hash);

  const mutate = useCallback(
    (mutator: (next: XraySettingsValue) => void) => {
      setTemplateSettings((prev) => {
        if (!prev) return prev;
        const clone = JSON.parse(JSON.stringify(prev)) as XraySettingsValue;
        mutator(clone);
        return clone;
      });
    },
    [setTemplateSettings],
  );

  // Section text that does not parse, dropped once that section changes elsewhere (base).
  const [drafts, setDrafts] = useState<
    Partial<Record<SectionKey, { text: string; base: string; error: string }>>
  >({});
  const liveDraft = (key: SectionKey) => {
    const draft = drafts[key];
    return draft?.base === sectionText(key, templateSettings) ? draft : undefined;
  };

  const advancedText =
    advSettings === 'xraySetting'
      ? xraySetting
      : (liveDraft(advSettings)?.text ?? sectionText(advSettings, templateSettings));

  function onAdvancedTextChange(next: string) {
    if (advSettings === 'xraySetting') {
      setXraySetting(next);
      return;
    }
    let parsed;
    try {
      parsed = JSON.parse(next);
    } catch (e) {
      const base = sectionText(advSettings, templateSettings);
      const draft = { text: next, base, error: (e as Error).message };
      setDrafts((prev) => ({ ...prev, [advSettings]: draft }));
      return;
    }
    setDrafts((prev) => ({ ...prev, [advSettings]: undefined }));
    mutate((tt) => {
      switch (advSettings) {
        case 'inboundSettings':
          tt.inbounds = parsed;
          break;
        case 'outboundSettings':
          tt.outbounds = parsed;
          break;
        case 'routingRuleSettings':
          if (!tt.routing) tt.routing = {};
          tt.routing.rules = parsed;
          break;
      }
    });
  }

  function onSaveAll() {
    try {
      JSON.parse(xraySetting);
    } catch (e) {
      messageApi.error(`Advanced JSON: ${(e as Error).message}`);
      navigate('/xray#advanced');
      return;
    }
    const broken = (Object.keys(SECTION_LABELS) as SectionKey[]).find(liveDraft);
    if (broken) {
      messageApi.error(`${t(SECTION_LABELS[broken])}: ${liveDraft(broken)?.error}`);
      setAdvSettings(broken);
      navigate('/xray#advanced');
      return;
    }
    saveAll();
  }

  const scrollTarget = () => document.getElementById('content-layout') || window;

  const pageClass = `xray-page ${isDark ? 'is-dark' : ''} ${isUltra ? 'is-ultra' : ''}`.trim();

  const sectionBody = (() => {
    switch (section.slug) {
      case 'routing':
        return (
          <RoutingTab
            templateSettings={templateSettings}
            setTemplateSettings={setTemplateSettings}
            inboundTags={inboundTags}
            clientReverseTags={clientReverseTags}
            isMobile={isMobile}
          />
        );
      case 'dns':
        return (
          <DnsTab templateSettings={templateSettings} setTemplateSettings={setTemplateSettings} />
        );
      case 'advanced':
        return (
          <>
            <div className="advanced-meta">
              <h4>{t('pages.xray.Template')}</h4>
              <p>{t('pages.xray.TemplateDesc')}</p>
            </div>
            <PrivateRangeHints outbounds={templateSettings?.outbounds} />
            <Radio.Group
              value={advSettings}
              buttonStyle="solid"
              size={isMobile ? 'small' : 'middle'}
              style={{ margin: '12px 0' }}
              onChange={(e) => setAdvSettings(e.target.value)}
            >
              <Radio.Button value="xraySetting">{t('pages.xray.completeTemplate')}</Radio.Button>
              <Radio.Button value="inboundSettings">{t('pages.xray.Inbounds')}</Radio.Button>
              <Radio.Button value="outboundSettings">{t('pages.xray.Outbounds')}</Radio.Button>
              <Radio.Button value="routingRuleSettings">{t('pages.xray.Routings')}</Radio.Button>
            </Radio.Group>
            <JsonEditor
              value={advancedText}
              onChange={onAdvancedTextChange}
              minHeight="420px"
              maxHeight="720px"
            />
          </>
        );
      default:
        return (
          <BasicsTab
            templateSettings={templateSettings}
            setTemplateSettings={setTemplateSettings}
            onResetDefault={resetToDefault}
          />
        );
    }
  })();

  return (
    <ConfigProvider theme={antdThemeConfig}>
      {messageContextHolder}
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
              ) : fetchError ? (
                <Result
                  status="error"
                  title={t('somethingWentWrong')}
                  subTitle={fetchError}
                  extra={
                    <Button type="primary" onClick={fetchAll}>
                      {t('check')}
                    </Button>
                  }
                />
              ) : (
                <Row gutter={[isMobile ? 8 : 16, isMobile ? 0 : 12]}>
                  <Col span={24}>
                    <FloatButton.BackTop target={scrollTarget} visibilityHeight={200} />
                    <PageHeader
                      title={t(section.titleKey)}
                      unsavedNotice={saveDisabled ? undefined : t('pages.xray.unsavedRestartsXray')}
                      actions={
                        <Button type="primary" disabled={saveDisabled} onClick={onSaveAll}>
                          {t('pages.xray.save')}
                        </Button>
                      }
                    />
                  </Col>

                  <Col span={24}>
                    <Card hoverable>{sectionBody}</Card>
                  </Col>
                </Row>
              )}
            </Spin>
          </Layout.Content>
        </Layout>
      </Layout>
    </ConfigProvider>
  );
}

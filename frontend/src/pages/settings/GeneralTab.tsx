import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Input, InputNumber, Select, Switch } from 'antd';
import type { AllSetting } from '@/models/setting';
import { LanguageManager } from '@/utils';
import { onNumber } from '@/utils/onNumber';
import { DefaultSettingTag, SettingListItem } from '@/components/ui';
import { sanitizePath } from './uriPath';

interface GeneralTabProps {
  allSetting: AllSetting;
  updateSetting: (patch: Partial<AllSetting>) => void;
}

export default function GeneralTab({ allSetting, updateSetting }: GeneralTabProps) {
  const { t } = useTranslation();

  const [lang, setLang] = useState<string>(() => LanguageManager.getLanguage());

  function onLangChange(value: string) {
    setLang(value);
    LanguageManager.setLanguage(value);
  }

  const langOptions = useMemo(
    () =>
      LanguageManager.supportedLanguages.map(
        (l: { value: string; name: string; icon: string }) => ({
          value: l.value,
          label: (
            <>
              <span role="img" aria-label={l.name}>
                {l.icon}
              </span>
              &nbsp;&nbsp;<span>{l.name}</span>
            </>
          ),
        }),
      ),
    [],
  );

  return (
    <>
      <SettingListItem
        paddings="small"
        title={t('pages.settings.panelPort')}
        badge={<DefaultSettingTag settingKey="webPort" value={allSetting.webPort} />}
        description={t('pages.settings.panelPortDesc')}
      >
        <InputNumber
          value={allSetting.webPort}
          min={1}
          max={65535}
          style={{ width: '100%' }}
          onChange={onNumber((v) => updateSetting({ webPort: v }))}
        />
      </SettingListItem>

      <SettingListItem
        paddings="small"
        title={t('pages.settings.panelUrlPath')}
        description={t('pages.settings.panelUrlPathDesc')}
      >
        <Input
          value={allSetting.webBasePath}
          onChange={(e) => updateSetting({ webBasePath: sanitizePath(e.target.value) })}
        />
      </SettingListItem>

      <SettingListItem
        paddings="small"
        title={t('pages.settings.sessionMaxAge')}
        badge={<DefaultSettingTag settingKey="sessionMaxAge" value={allSetting.sessionMaxAge} />}
        description={t('pages.settings.sessionMaxAgeDesc')}
      >
        <InputNumber
          value={allSetting.sessionMaxAge}
          min={60}
          max={525600}
          style={{ width: '100%' }}
          onChange={onNumber((v) => updateSetting({ sessionMaxAge: v }))}
        />
      </SettingListItem>

      <SettingListItem
        paddings="small"
        title={t('pages.settings.trustedProxyCidrs')}
        description={t('pages.settings.trustedProxyCidrsDesc')}
      >
        <Input
          value={allSetting.trustedProxyCIDRs}
          placeholder="127.0.0.1/32,::1/128"
          onChange={(e) => updateSetting({ trustedProxyCIDRs: e.target.value })}
        />
      </SettingListItem>

      <SettingListItem
        paddings="small"
        title={t('pages.settings.restartXrayOnClientDisable')}
        description={t('pages.settings.restartXrayOnClientDisableDesc')}
      >
        <Switch
          checked={allSetting.restartXrayOnClientDisable}
          onChange={(v) => updateSetting({ restartXrayOnClientDisable: v })}
        />
      </SettingListItem>

      <SettingListItem paddings="small" title={t('pages.settings.language')}>
        <Select
          value={lang}
          onChange={onLangChange}
          style={{ width: '100%' }}
          options={langOptions}
        />
      </SettingListItem>
    </>
  );
}

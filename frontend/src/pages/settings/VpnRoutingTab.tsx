import { useState, type ReactElement } from 'react';
import { useTranslation } from 'react-i18next';
import { Alert, Form, Input, InputNumber, Radio, Space } from 'antd';

import type { AllSetting } from '@/models/setting';
import { onNumber } from '@/utils/onNumber';
import { DefaultSettingTag, SettingListItem } from '@/components/ui';
import { rangesToText, textToRanges, type VpnField } from './vpnModel';

export interface VpnSaveRefusal {
  field: VpnField;
  value: AllSetting[VpnField];
  message: string;
}

interface VpnRoutingTabProps {
  allSetting: AllSetting;
  updateSetting: (patch: Partial<AllSetting>) => void;
  refusal: VpnSaveRefusal | null;
}

export default function VpnRoutingTab({ allSetting, updateSetting, refusal }: VpnRoutingTabProps) {
  const { t } = useTranslation();
  // Kept so blank lines survive typing; dropped when the stored list no longer matches it.
  const [typed, setTyped] = useState('');
  const { vpnRangeMode, vpnPrivateRanges } = allSetting;
  const text = textToRanges(typed) === vpnPrivateRanges ? typed : rangesToText(vpnPrivateRanges);
  const custom = vpnRangeMode === 'custom';

  // The server's refusal stays until the refused value is edited.
  function withRefusal(field: VpnField, control: ReactElement) {
    const refused = refusal?.field === field && refusal.value === allSetting[field];
    return (
      <Form.Item
        style={{ margin: 0 }}
        validateStatus={refused ? 'error' : undefined}
        help={refused ? refusal.message : undefined}
      >
        {control}
      </Form.Item>
    );
  }

  return (
    <>
      <SettingListItem paddings="small" title={t('pages.settings.vpn.reachable')}>
        <Space orientation="vertical" style={{ width: '100%' }}>
          <Radio.Group
            vertical
            value={vpnRangeMode}
            onChange={(e) => updateSetting({ vpnRangeMode: e.target.value })}
            options={[
              {
                value: 'all',
                label: (
                  <>
                    {t('pages.settings.vpn.all')}
                    <div className="vpn-hint">{t('pages.settings.vpn.allHint')}</div>
                  </>
                ),
              },
              { value: 'custom', label: t('pages.settings.vpn.custom') },
            ]}
          />
          {withRefusal(
            'vpnPrivateRanges',
            <Input.TextArea
              aria-label={t('pages.settings.vpn.ranges')}
              placeholder="192.168.1.0/24"
              autoSize={{ minRows: 3 }}
              disabled={!custom}
              value={text}
              onChange={(e) => {
                setTyped(e.target.value);
                updateSetting({ vpnPrivateRanges: textToRanges(e.target.value) });
              }}
            />,
          )}
          {custom && text.trim() === '' && (
            <Alert type="warning" showIcon title={t('pages.settings.vpn.noRange')} />
          )}
        </Space>
      </SettingListItem>

      <SettingListItem paddings="small" title={t('pages.settings.vpn.dns')}>
        {withRefusal(
          'vpnDnsServer',
          <Input
            aria-label={t('pages.settings.vpn.dns')}
            value={allSetting.vpnDnsServer}
            onChange={(e) => updateSetting({ vpnDnsServer: e.target.value })}
          />,
        )}
      </SettingListItem>

      <SettingListItem
        paddings="small"
        title={t('pages.settings.vpn.devices')}
        badge={<DefaultSettingTag settingKey="deviceLimit" value={allSetting.deviceLimit} />}
      >
        {withRefusal(
          'deviceLimit',
          <InputNumber
            aria-label={t('pages.settings.vpn.devices')}
            value={allSetting.deviceLimit}
            min={1}
            max={100}
            style={{ width: '100%' }}
            onChange={onNumber((v) => updateSetting({ deviceLimit: v }))}
          />,
        )}
      </SettingListItem>
    </>
  );
}

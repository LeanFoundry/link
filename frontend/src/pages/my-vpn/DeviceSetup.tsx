import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button, Collapse, Segmented, message } from 'antd';
import { CopyOutlined, DownloadOutlined } from '@ant-design/icons';

import type { MyDevice, MyVpnProfile } from '@/schemas/myVpn';
import { ClipboardManager } from '@/utils';
import { connectionText, scopeText, type Scope } from './deviceText';

interface DeviceSetupProps {
  profile: MyVpnProfile;
  device: MyDevice;
}

export default function DeviceSetup({ profile, device }: DeviceSetupProps) {
  const { t } = useTranslation();
  const [messageApi, messageContextHolder] = message.useMessage();
  const [scope, setScope] = useState<Scope>('split');
  const [slug, setSlug] = useState('');

  const connection = profile.connections.find((c) => c.slug === slug) ?? profile.connections[0];
  const setup = device.setup[connection.slug];
  const link = setup?.[scope];

  async function copy(text: string) {
    if (await ClipboardManager.copyText(text)) messageApi.success(t('copied'));
    else messageApi.error(t('pages.myVpn.copyFailed'));
  }

  const query = new URLSearchParams({
    device: String(device.id),
    connection: connection.slug,
    mode: scope,
  });
  const qrSrc = `${window.X_UI_BASE_PATH || '/'}me/api/qr?${query}`;

  return (
    <div className="my-vpn-setup">
      {messageContextHolder}
      <div className="my-vpn-choices">
        <section>
          <h4 id="my-vpn-scope">{t('pages.myVpn.scope')}</h4>
          <Segmented<Scope>
            aria-labelledby="my-vpn-scope"
            value={scope}
            onChange={setScope}
            options={[
              { value: 'split', label: t('pages.myVpn.split') },
              { value: 'full', label: t('pages.myVpn.full') },
            ]}
          />
          <p>{scopeText(t, scope, profile)}</p>
        </section>
        <section>
          <h4 id="my-vpn-connection">{t('pages.myVpn.connection')}</h4>
          <Segmented
            aria-labelledby="my-vpn-connection"
            value={connection.slug}
            onChange={setSlug}
            options={profile.connections.map((c) => ({
              value: c.slug,
              label: c.name,
            }))}
          />
          <p>{connectionText(t, connection.type)}</p>
        </section>
        {link ? (
          <section>
            <h4>{t('pages.myVpn.profileUrl', { device: device.name })}</h4>
            <code className="my-vpn-url">{link.url}</code>
            <div className="my-vpn-actions">
              <Button type="primary" href={link.importUrl}>
                {t('pages.myVpn.open')}
              </Button>
              <Button icon={<CopyOutlined aria-hidden />} onClick={() => copy(link.url)}>
                {t('pages.myVpn.copyUrl')}
              </Button>
            </div>
            <p>{t('pages.myVpn.secret')}</p>
            <Collapse
              ghost
              className="my-vpn-other"
              items={[
                {
                  key: 'other',
                  label: t('pages.myVpn.otherApps'),
                  children: (
                    <>
                      {setup.vlessLink && <p>{t('pages.myVpn.vlessNote')}</p>}
                      <div className="my-vpn-actions">
                        {setup.vlessLink && (
                          <Button
                            icon={<CopyOutlined aria-hidden />}
                            onClick={() => copy(setup.vlessLink)}
                          >
                            {t('pages.myVpn.copyVless')}
                          </Button>
                        )}
                        <Button icon={<DownloadOutlined aria-hidden />} href={link.url} download>
                          {t('pages.myVpn.downloadJson')}
                        </Button>
                      </div>
                    </>
                  ),
                },
              ]}
            />
          </section>
        ) : (
          <p role="status">{t('pages.myVpn.notSetUp', { connection: connection.name })}</p>
        )}
      </div>
      {link && <img className="my-vpn-qr" src={qrSrc} alt={t('pages.myVpn.qrAlt')} />}
    </div>
  );
}

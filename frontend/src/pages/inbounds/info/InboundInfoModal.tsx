import { useCallback, useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button, Divider, Modal, Tabs, Tag, Tooltip } from 'antd';
import { CopyOutlined, SyncOutlined, DeleteOutlined } from '@ant-design/icons';

import { HttpUtil, IntlUtil, SizeFormatter, ColorUtils } from '@/utils';
import { activateOnKey } from '@/utils/a11y';
import { InfinityIcon } from '@/components/ui';
import { genAllLinks } from '@/lib/xray/inbound-link';
import { inboundFromDb } from '@/lib/xray/inbound-from-db';

import { buildInboundInfo, copyText, formatIpInfo, hasShareLink, statsColor } from './helpers';
import type { ClientSetting, ClientStats, InboundInfo, InboundInfoModalProps } from './types';
import './InboundInfoModal.css';

export default function InboundInfoModal({
  open,
  onClose,
  dbInbound,
  clientIndex = 0,
  expireDiff = 0,
  trafficDiff = 0,
  ipLimitEnable = false,
  lastOnlineMap = {},
}: InboundInfoModalProps) {
  const { t } = useTranslation();

  const [inbound, setInbound] = useState<InboundInfo | null>(null);
  const [clientSettings, setClientSettings] = useState<ClientSetting | null>(null);
  const [clientStats, setClientStats] = useState<ClientStats | null>(null);
  const [links, setLinks] = useState<{ remark?: string; link: string }[]>([]);
  const [refreshing, setRefreshing] = useState(false);
  const [clientIpsArray, setClientIpsArray] = useState<string[]>([]);
  const [clientIpsText, setClientIpsText] = useState('');
  const [activeTab, setActiveTab] = useState('client');

  const loadClientIps = useCallback(async () => {
    if (!clientStats?.email) return;
    setRefreshing(true);
    try {
      const msg = await HttpUtil.post(`/panel/api/clients/ips/${clientStats.email}`);
      if (!msg?.success) {
        setClientIpsText((msg?.obj as string) || 'No IP record');
        setClientIpsArray([]);
        return;
      }
      let ips: unknown = msg.obj;
      if (typeof ips === 'string') {
        try {
          ips = JSON.parse(ips);
        } catch {
          setClientIpsText(String(ips));
          setClientIpsArray([String(ips)]);
          return;
        }
      }
      if (ips && !Array.isArray(ips) && typeof ips === 'object') ips = [ips];
      if (Array.isArray(ips) && ips.length > 0) {
        const arr = (ips as unknown[]).map(formatIpInfo).filter(Boolean) as string[];
        setClientIpsArray(arr);
        setClientIpsText(arr.join(' | '));
      } else {
        setClientIpsArray([]);
        setClientIpsText(String(ips || t('tgbot.noIpRecord')));
      }
    } finally {
      setRefreshing(false);
    }
  }, [clientStats, t]);

  const clearClientIps = useCallback(async () => {
    if (!clientStats?.email) return;
    const msg = await HttpUtil.post(`/panel/api/clients/clearIps/${clientStats.email}`);
    if (msg?.success) {
      setClientIpsArray([]);
      setClientIpsText(t('tgbot.noIpRecord'));
    }
  }, [clientStats, t]);

  // The panel's contents are a pure function of the props, so they are adopted
  // during render; only the IP lookup below stays asynchronous.
  const [syncedProps, setSyncedProps] = useState<{
    dbInbound: typeof dbInbound;
    clientIndex: typeof clientIndex;
    ipLimitEnable: typeof ipLimitEnable;
  } | null>(null);
  if (
    open &&
    dbInbound &&
    (syncedProps === null ||
      syncedProps.dbInbound !== dbInbound ||
      syncedProps.clientIndex !== clientIndex ||
      syncedProps.ipLimitEnable !== ipLimitEnable)
  ) {
    setSyncedProps({ dbInbound, clientIndex, ipLimitEnable });
    const info = buildInboundInfo(dbInbound);
    setInbound(info);
    setActiveTab(info.clients.length > 0 ? 'client' : 'inbound');

    const idx = clientIndex ?? 0;
    const clientSet = info.clients.length > 0 ? info.clients[idx] || null : null;
    setClientSettings(clientSet);
    const stats = clientSet
      ? (dbInbound.clientStats || []).find((s) => s.email === clientSet.email) || null
      : null;
    setClientStats(stats);

    const fallbackHostname = window.location.hostname;
    const inboundForLinks = inboundFromDb(dbInbound);
    setLinks(
      genAllLinks({
        inbound: inboundForLinks,
        remark: dbInbound.remark,
        client: (clientSet ?? {}) as Parameters<typeof genAllLinks>[0]['client'],
        fallbackHostname,
      }),
    );

    setClientIpsArray([]);
    setClientIpsText('');

    if (ipLimitEnable && (clientSet?.limitIp ?? 0) > 0 && stats?.email) {
      void HttpUtil.post(`/panel/api/clients/ips/${stats.email}`).then((msg) => {
        if (!msg?.success) {
          setClientIpsText((msg?.obj as string) || 'No IP record');
          return;
        }
        let ips: unknown = msg.obj;
        if (typeof ips === 'string') {
          try {
            ips = JSON.parse(ips);
          } catch {
            setClientIpsText(String(ips));
            setClientIpsArray([String(ips)]);
            return;
          }
        }
        if (ips && !Array.isArray(ips) && typeof ips === 'object') ips = [ips];
        if (Array.isArray(ips) && ips.length > 0) {
          const arr = (ips as unknown[]).map(formatIpInfo).filter(Boolean) as string[];
          setClientIpsArray(arr);
          setClientIpsText(arr.join(' | '));
        } else {
          setClientIpsText(String(ips || t('tgbot.noIpRecord')));
        }
      });
    }
  }

  // The expiry tag colours against the current time; a state-backed clock keeps
  // render pure and still refreshes the tag while the modal stays open.
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!open) return;
    const id = window.setInterval(() => setNow(Date.now()), 60_000);
    return () => window.clearInterval(id);
  }, [open]);

  const isEnable = useMemo(() => {
    if (clientSettings) return !!clientSettings.enable;
    return dbInbound?.enable ?? true;
  }, [clientSettings, dbInbound]);

  const isDepleted = useMemo(() => {
    if (!clientStats || !clientSettings) return false;
    const total = clientStats.total ?? 0;
    const used = (clientStats.up ?? 0) + (clientStats.down ?? 0);
    if (total > 0 && used >= total) return true;
    const expiry = clientSettings.expiryTime ?? 0;
    if (expiry > 0 && now >= expiry) return true;
    return false;
  }, [clientStats, clientSettings, now]);

  const remainingStats = useMemo(() => {
    if (!clientStats || !clientSettings) return '-';
    const remained = clientStats.total - clientStats.up - clientStats.down;
    return remained > 0 ? SizeFormatter.sizeFormat(remained) : '-';
  }, [clientStats, clientSettings]);

  const formatLastOnline = useCallback(
    (email: string) => {
      const ts = lastOnlineMap[email];
      if (!ts) return '-';
      return IntlUtil.formatDate(ts);
    },
    [lastOnlineMap],
  );

  const networkLabel = inbound?.stream?.network || '';
  const securityLabel = inbound?.stream?.security || 'none';
  const securityColor = securityLabel === 'none' ? 'red' : 'green';
  const encryptionLabel = (inbound?.settings?.encryption as string) || '';
  const serverNameLabel = inbound?.serverName || '';
  const showClientTab = !!clientSettings;

  if (!dbInbound || !inbound) {
    return (
      <Modal
        open={open}
        onCancel={onClose}
        title={t('pages.inbounds.inboundInfo')}
        footer={null}
        width={640}
      />
    );
  }

  const clientTab = (
    <>
      <table className="info-table block">
        <tbody>
          <tr>
            <td>{t('pages.inbounds.email')}</td>
            <td>
              {clientSettings?.email ? (
                <Tag color="green">{clientSettings.email}</Tag>
              ) : (
                <Tag color="red">{t('none')}</Tag>
              )}
            </td>
          </tr>
          {clientSettings?.id && (
            <tr>
              <td>ID</td>
              <td>
                <Tag>{clientSettings.id}</Tag>
              </td>
            </tr>
          )}
          {inbound.isVlessTlsFlow && (
            <tr>
              <td>{t('pages.clients.flow')}</td>
              <td>
                {clientSettings?.flow ? (
                  <Tag>{clientSettings.flow}</Tag>
                ) : (
                  <Tag color="orange">{t('none')}</Tag>
                )}
              </td>
            </tr>
          )}
          <tr>
            <td>{t('status')}</td>
            <td>
              {isDepleted ? (
                <Tag color="red">{t('depleted')}</Tag>
              ) : isEnable ? (
                <Tag color="green">{t('enabled')}</Tag>
              ) : (
                <Tag>{t('disabled')}</Tag>
              )}
            </td>
          </tr>
          {clientStats && (
            <tr>
              <td>{t('usage')}</td>
              <td>
                <Tag color="green">
                  {SizeFormatter.sizeFormat(clientStats.up + clientStats.down)}
                </Tag>
                <Tag>
                  ↑ {SizeFormatter.sizeFormat(clientStats.up)} /{' '}
                  {SizeFormatter.sizeFormat(clientStats.down)} ↓
                </Tag>
              </td>
            </tr>
          )}
          <tr>
            <td>{t('pages.inbounds.createdAt')}</td>
            <td>
              {clientSettings?.created_at ? (
                <Tag>{IntlUtil.formatDate(clientSettings.created_at)}</Tag>
              ) : (
                <Tag>-</Tag>
              )}
            </td>
          </tr>
          <tr>
            <td>{t('pages.inbounds.updatedAt')}</td>
            <td>
              {clientSettings?.updated_at ? (
                <Tag>{IntlUtil.formatDate(clientSettings.updated_at)}</Tag>
              ) : (
                <Tag>-</Tag>
              )}
            </td>
          </tr>
          <tr>
            <td>{t('lastOnline')}</td>
            <td>
              <Tag>{formatLastOnline(clientSettings?.email || '')}</Tag>
            </td>
          </tr>
          {clientSettings?.comment && (
            <tr>
              <td>{t('comment')}</td>
              <td>
                <Tag className="info-large-tag">{clientSettings.comment}</Tag>
              </td>
            </tr>
          )}
          {ipLimitEnable && (
            <tr>
              <td>{t('pages.inbounds.IPLimit')}</td>
              <td>
                <Tag>{clientSettings?.limitIp ?? 0}</Tag>
              </td>
            </tr>
          )}
          {ipLimitEnable && (clientSettings?.limitIp ?? 0) > 0 && (
            <tr>
              <td>{t('pages.inbounds.IPLimitlog')}</td>
              <td>
                <div className="ip-log">
                  {clientIpsArray.length > 0 ? (
                    <div>
                      {clientIpsArray.map((item, idx) => (
                        <Tag color="blue" className="ip-log-row" key={idx}>
                          {item}
                        </Tag>
                      ))}
                    </div>
                  ) : (
                    <Tag>{clientIpsText || t('tgbot.noIpRecord')}</Tag>
                  )}
                </div>
                <div className="ip-log-actions">
                  <SyncOutlined
                    spin={refreshing}
                    role="button"
                    tabIndex={0}
                    aria-label={t('refresh')}
                    onClick={() => loadClientIps()}
                    onKeyDown={activateOnKey(() => loadClientIps())}
                  />
                  <Tooltip title={t('pages.inbounds.IPLimitlogclear')}>
                    <DeleteOutlined
                      role="button"
                      tabIndex={0}
                      aria-label={t('pages.inbounds.IPLimitlogclear')}
                      onClick={() => clearClientIps()}
                      onKeyDown={activateOnKey(() => clearClientIps())}
                    />
                  </Tooltip>
                </div>
              </td>
            </tr>
          )}
        </tbody>
      </table>

      <table className="info-table summary-table">
        <thead>
          <tr>
            <th>{t('remained')}</th>
            <th>{t('pages.inbounds.totalUsage')}</th>
            <th>{t('pages.inbounds.expireDate')}</th>
          </tr>
        </thead>
        <tbody>
          <tr>
            <td>
              {clientStats && (clientSettings?.totalGB ?? 0) > 0 ? (
                <Tag color={statsColor(clientStats, trafficDiff)}>{remainingStats}</Tag>
              ) : !clientSettings?.totalGB || clientSettings.totalGB <= 0 ? (
                <Tag color="purple">
                  <InfinityIcon />
                </Tag>
              ) : null}
            </td>
            <td>
              {(clientSettings?.totalGB ?? 0) > 0 ? (
                <Tag color={clientStats ? statsColor(clientStats, trafficDiff) : 'default'}>
                  {SizeFormatter.sizeFormat(clientSettings!.totalGB!)}
                </Tag>
              ) : (
                <Tag color="purple">
                  <InfinityIcon />
                </Tag>
              )}
            </td>
            <td>
              {(clientSettings?.expiryTime ?? 0) > 0 ? (
                <Tag color={ColorUtils.usageColor(now, expireDiff, clientSettings!.expiryTime!)}>
                  {IntlUtil.formatDate(clientSettings!.expiryTime!)}
                </Tag>
              ) : (clientSettings?.expiryTime ?? 0) < 0 ? (
                <Tag color="green">
                  {clientSettings!.expiryTime! / -86400000} {t('day')}
                </Tag>
              ) : (
                <Tag color="purple">
                  <InfinityIcon />
                </Tag>
              )}
            </td>
          </tr>
        </tbody>
      </table>

      {hasShareLink(dbInbound.protocol) && links.length > 0 && (
        <>
          <Divider>{t('pages.inbounds.copyLink')}</Divider>
          {links.map((link, idx) => (
            <div key={idx} className="link-panel">
              <div className="link-panel-header">
                <Tag color="green">{link.remark || `Link ${idx + 1}`}</Tag>
                <Tooltip title={t('copy')}>
                  <Button
                    size="small"
                    icon={<CopyOutlined aria-hidden />}
                    aria-label={t('copy')}
                    onClick={() => copyText(link.link, t)}
                  />
                </Tooltip>
              </div>
              <code className="link-panel-text">{link.link}</code>
            </div>
          ))}
        </>
      )}
    </>
  );

  const inboundTab = (
    <>
      <dl className="info-list">
        <div className="info-row">
          <dt>{t('pages.inbounds.protocol')}</dt>
          <dd>
            <Tag color="purple">{dbInbound.protocol}</Tag>
          </dd>
        </div>
        <div className="info-row">
          <dt>{t('pages.inbounds.address')}</dt>
          <dd>
            <Tag className="value-tag">{dbInbound.address}</Tag>
          </dd>
        </div>
        <div className="info-row">
          <dt>{t('pages.inbounds.port')}</dt>
          <dd>
            <Tag>{dbInbound.port}</Tag>
          </dd>
        </div>

        <div className="info-row">
          <dt>{t('transmission')}</dt>
          <dd>
            <Tag color="green">{networkLabel}</Tag>
          </dd>
        </div>
        {(inbound.isTcp || inbound.isWs || inbound.isHttpupgrade || inbound.isXHTTP) && (
          <>
            <div className="info-row">
              <dt>{t('host')}</dt>
              <dd>
                {inbound.host ? (
                  <Tag className="value-tag">{inbound.host}</Tag>
                ) : (
                  <Tag color="orange">{t('none')}</Tag>
                )}
              </dd>
            </div>
            <div className="info-row">
              <dt>{t('path')}</dt>
              <dd>
                {inbound.path ? (
                  <Tag className="value-tag">{inbound.path}</Tag>
                ) : (
                  <Tag color="orange">{t('none')}</Tag>
                )}
              </dd>
            </div>
          </>
        )}
        {inbound.isXHTTP && (
          <div className="info-row">
            <dt>{t('pages.inbounds.info.mode')}</dt>
            <dd>
              <Tag>{inbound.stream?.xhttp?.mode}</Tag>
            </dd>
          </div>
        )}
        {inbound.isGrpc && (
          <>
            <div className="info-row">
              <dt>{t('pages.inbounds.info.grpcServiceName')}</dt>
              <dd>
                <Tag className="value-tag">{inbound.serviceName}</Tag>
              </dd>
            </div>
            <div className="info-row">
              <dt>{t('pages.inbounds.info.grpcMultiMode')}</dt>
              <dd>
                <Tag>{String(inbound.stream?.grpc?.multiMode)}</Tag>
              </dd>
            </div>
          </>
        )}

        {hasShareLink(dbInbound.protocol) && (
          <>
            <div className="info-row">
              <dt>{t('security')}</dt>
              <dd>
                <Tag color={securityColor}>{securityLabel}</Tag>
              </dd>
            </div>
            {encryptionLabel && (
              <div className="info-row">
                <dt>{t('encryption')}</dt>
                <dd className="value-block">
                  <code className="value-code">{encryptionLabel}</code>
                  <Tooltip title={t('copy')}>
                    <Button
                      size="small"
                      className="value-copy"
                      icon={<CopyOutlined aria-hidden />}
                      aria-label={t('copy')}
                      onClick={() => copyText(encryptionLabel, t)}
                    />
                  </Tooltip>
                </dd>
              </div>
            )}
            {securityLabel !== 'none' && (
              <div className="info-row">
                <dt>{t('domainName')}</dt>
                <dd>
                  {serverNameLabel ? (
                    <Tag color="green" className="value-tag">
                      {serverNameLabel}
                    </Tag>
                  ) : (
                    <Tag color="orange">{t('none')}</Tag>
                  )}
                </dd>
              </div>
            )}
          </>
        )}
      </dl>
    </>
  );

  const tabItems = [];
  if (showClientTab) {
    tabItems.push({ key: 'client', label: t('pages.inbounds.client'), children: clientTab });
  }
  tabItems.push({ key: 'inbound', label: t('pages.xray.rules.inbound'), children: inboundTab });

  return (
    <Modal
      open={open}
      onCancel={onClose}
      title={t('pages.inbounds.inboundInfo')}
      footer={null}
      width={640}
      destroyOnHidden
    >
      <Tabs activeKey={activeTab} onChange={setActiveTab} items={tabItems} />
    </Modal>
  );
}

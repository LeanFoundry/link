import { useTranslation } from 'react-i18next';
import { Alert, Space } from 'antd';

interface Outbound {
  protocol?: unknown;
  tag?: unknown;
  streamSettings?: { sockopt?: { dialerProxy?: unknown } } | null;
}

// The outbounds egress.Apply writes finalRules into, but that Xray then skips.
function chainedDirectTags(outbounds: unknown): string[] {
  if (!Array.isArray(outbounds)) return [];
  return (outbounds as Outbound[])
    .filter((outbound) => {
      const protocol = String(outbound?.protocol).toLowerCase();
      return (
        (protocol === 'freedom' || protocol === 'direct') &&
        Boolean(outbound.streamSettings?.sockopt?.dialerProxy)
      );
    })
    .map((outbound) => String(outbound.tag || outbound.protocol));
}

export default function PrivateRangeHints({ outbounds }: { outbounds: unknown }) {
  const { t } = useTranslation();
  const tags = chainedDirectTags(outbounds);
  return (
    <Space orientation="vertical" style={{ width: '100%' }}>
      <Alert type="info" showIcon title={t('pages.xray.privateRulesIgnored')} />
      {tags.length > 0 && (
        <Alert
          type="warning"
          showIcon
          title={t('pages.xray.dialerProxyWarning', { tags: tags.join(', ') })}
        />
      )}
    </Space>
  );
}

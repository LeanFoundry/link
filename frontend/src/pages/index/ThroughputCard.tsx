import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { Card, theme } from 'antd';
import { ArrowDownOutlined, ArrowUpOutlined } from '@ant-design/icons';

import { SizeFormatter } from '@/utils';
import { Sparkline } from '@/components/viz';
import type { Status } from '@/models/status';
import { mean } from './useOverviewHistory';

interface ThroughputCardProps {
  status: Status;
  up: number[];
  down: number[];
  labels: string[];
  isMobile: boolean;
}

export default function ThroughputCard({
  status,
  up,
  down,
  labels,
  isMobile,
}: ThroughputCardProps) {
  const { t } = useTranslation();
  const { token } = theme.useToken();
  const accent = token.colorPrimary;
  const downColor = token.colorTextTertiary;

  const referenceLines = useMemo(
    () => [
      { y: status.netIO.down, color: downColor, dash: '2 4' },
      { y: status.netIO.up, color: accent, dash: '2 4' },
    ],
    [status.netIO.up, status.netIO.down, accent, downColor],
  );

  return (
    <Card
      size="small"
      title={t('pages.index.overallSpeed')}
      styles={{ body: { padding: 0 } }}
      extra={
        <div className="ov-legend">
          <span>
            <ArrowUpOutlined aria-hidden style={{ color: accent }} /> {t('pages.index.upload')}{' '}
            <b>{SizeFormatter.speedFormat(status.netIO.up)}</b>
          </span>
          <span>
            <ArrowDownOutlined aria-hidden style={{ color: downColor }} />{' '}
            {t('pages.index.download')} <b>{SizeFormatter.speedFormat(status.netIO.down)}</b>
          </span>
        </div>
      }
    >
      <div className="ov-chart">
        <Sparkline
          data={up}
          data2={down}
          labels={labels}
          height={isMobile ? 140 : 186}
          strokeWidth={1.75}
          fillOpacity={0.24}
          showTooltip
          showLegend={false}
          valueMax={null}
          stroke={accent}
          stroke2={downColor}
          name1={t('pages.index.upload')}
          name2={t('pages.index.download')}
          yFormatter={SizeFormatter.speedFormat}
          referenceLines={referenceLines}
        />
      </div>

      <dl className="ov-facts ov-traffic-facts">
        <div>
          <dt>{t('pages.index.sent')}</dt>
          <dd>{SizeFormatter.sizeFormat(status.netTraffic.sent)}</dd>
        </div>
        <div>
          <dt>{t('pages.index.received')}</dt>
          <dd>{SizeFormatter.sizeFormat(status.netTraffic.recv)}</dd>
        </div>
        <div>
          <dt>{t('pages.index.avgWindow')}</dt>
          <dd>{`↑ ${SizeFormatter.speedFormat(mean(up))}  ↓ ${SizeFormatter.speedFormat(mean(down))}`}</dd>
        </div>
      </dl>
    </Card>
  );
}

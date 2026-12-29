import { useTranslation } from 'react-i18next';
import { Alert, Button, Card } from 'antd';
import { PoweroffOutlined, ReloadOutlined } from '@ant-design/icons';

import { Sparkline } from '@/components/viz';
import type { Status } from '@/models/status';
import { CPUFormatter, SizeFormatter, TimeFormatter } from '@/utils';
import { mean, peak, type OverviewHistory } from './useOverviewHistory';

interface ServerCardProps {
  status: Status;
  series: OverviewHistory['series'];
  onStopXray: () => void;
  onRestartXray: () => void;
  onOpenVersionSwitch: () => void;
}

const XRAY_STATE_KEYS: Record<string, string> = {
  running: 'pages.index.xrayStatusRunning',
  stop: 'pages.index.xrayStatusStop',
  error: 'pages.index.xrayStatusError',
};

function cpuDetail(status: Status): string {
  if (status.resourceScope === 'container') return `${status.logicalPro} vCPU`;
  const cores = CPUFormatter.cpuCoreFormat(status.cpuCores);
  return `${cores} / ${status.logicalPro}T, ${CPUFormatter.cpuSpeedFormat(status.cpuSpeedMhz)}`;
}

export default function ServerCard({
  status,
  series,
  onStopXray,
  onRestartXray,
  onOpenVersionSwitch,
}: ServerCardProps) {
  const { t } = useTranslation();
  const { xray, cpu, mem, disk } = status;
  const hasVersion = !!xray.version && xray.version !== 'Unknown';
  const used = (value: { current: number; total: number }) =>
    `${SizeFormatter.sizeFormat(value.current)} / ${SizeFormatter.sizeFormat(value.total)}`;

  const meters = [
    {
      key: 'cpu',
      label: t('pages.index.cpu'),
      usage: cpu,
      detail: cpuDetail(status),
      data: series.cpu,
    },
    { key: 'mem', label: t('pages.index.memory'), usage: mem, detail: used(mem), data: series.mem },
    {
      key: 'disk',
      label: t('pages.index.storage'),
      usage: disk,
      detail: used(disk),
      data: series.diskUsage,
    },
  ];

  return (
    <Card size="small" title={t('pages.index.server')}>
      <div className="ov-xray">
        <span className="ov-xray-dot" style={{ background: xray.color }} />
        <span className="ov-xray-name">{t('pages.index.xrayStatus')}</span>
        <span>{t(XRAY_STATE_KEYS[xray.state] ?? 'pages.index.xrayStatusUnknown')}</span>
        {/* Always offered: this dialog is how a missing or broken binary gets reinstalled. */}
        <Button
          type="link"
          size="small"
          title={t('pages.index.xraySwitch')}
          onClick={onOpenVersionSwitch}
        >
          {hasVersion ? `v${xray.version}` : t('pages.index.xraySwitch')}
        </Button>
        <span className="ov-xray-actions">
          <Button size="small" icon={<ReloadOutlined aria-hidden />} onClick={onRestartXray}>
            {t('pages.index.restartXray')}
          </Button>
          <Button size="small" icon={<PoweroffOutlined aria-hidden />} onClick={onStopXray}>
            {t('pages.index.stopXray')}
          </Button>
        </span>
      </div>
      {xray.errorMsg && <Alert type="error" title={xray.errorMsg} className="ov-xray-error" />}

      {meters.map(({ key, label, usage, detail, data }) => {
        const available = status.metricAvailable(key);
        return (
          <div key={key} className="ov-meter">
            <div>
              <div className="ov-meter-label">{label}</div>
              <div className="ov-note">{available ? detail : '—'}</div>
            </div>
            <Sparkline
              data={data}
              height={40}
              strokeWidth={1.5}
              fillOpacity={0.2}
              showGrid={false}
              showMarker={false}
              valueMax={peak(data) > 0 ? null : 100}
              stroke={usage.color}
              yFormatter={(v) => `${v.toFixed(0)}%`}
              name1={label}
            />
            <div className="ov-meter-value">
              <div>{available ? `${usage.percent.toFixed(1)}%` : '—'}</div>
              <div className="ov-note">
                {t('pages.index.avg')} {mean(data).toFixed(0)}%
              </div>
            </div>
          </div>
        );
      })}

      <dl className="ov-facts">
        <div>
          <dt>{t('pages.index.uptime')}</dt>
          <dd>
            {status.metricAvailable('uptime') ? TimeFormatter.formatSecond(status.uptime) : '—'}
          </dd>
        </div>
        <div>
          <dt>{t('pages.index.uptime')} (Xray)</dt>
          <dd>{TimeFormatter.formatSecond(status.appStats.uptime)}</dd>
        </div>
        <div>
          <dt>
            {t('pages.index.memory')} ({t('pages.index.panel')})
          </dt>
          <dd>{SizeFormatter.sizeFormat(status.appStats.mem)}</dd>
        </div>
        <div>
          <dt>
            {t('pages.index.threads')} ({t('pages.index.panel')})
          </dt>
          <dd>{status.appStats.threads}</dd>
        </div>
      </dl>
    </Card>
  );
}

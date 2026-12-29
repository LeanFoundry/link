import { describe, expect, it } from 'vitest';

import { Status } from '@/models/status';
import { StatusSchema } from '@/schemas/status';

describe('container metric scope', () => {
  it('preserves backend scope and availability through validation into the UI model', () => {
    const raw = StatusSchema.parse({
      resourceScope: 'container',
      unavailableMetrics: ['cpu'],
      cpu: 0,
      cpuCores: 2,
      logicalPro: 2,
      mem: { current: 134217728, total: 2147483648 },
      uptime: 52624,
      loads: [1.25, 2.5, 3.75],
    });
    const status = new Status(raw);
    expect(status.resourceScope).toBe('container');
    expect(status.logicalPro).toBe(2);
    expect(status.metricAvailable('cpu')).toBe(false);
    expect(status.uptime).toBe(52624);
    expect(status.loads).toEqual([1.25, 2.5, 3.75]);
    expect(status.metricAvailable('load')).toBe(true);
  });

  it('keeps legacy responses available and reports a listed metric as unavailable', () => {
    const legacy = new Status({ cpu: 0 });
    expect(legacy.resourceScope).toBe('');
    expect(legacy.metricAvailable('uptime')).toBe(true);
    const missing = new Status({ unavailableMetrics: ['uptime'] });
    expect(missing.metricAvailable('uptime')).toBe(false);
  });
});

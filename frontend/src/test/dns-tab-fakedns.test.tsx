import { useEffect, useState } from 'react';
import { fireEvent, screen } from '@testing-library/react';
import { expect, it, vi } from 'vitest';

import DnsTab from '@/pages/xray/dns/DnsTab';
import type { SetTemplate, XraySettingsValue } from '@/hooks/useXraySetting';
import { renderWithProviders } from './test-utils';

const pool = { ipPool: '10.10.0.0/16', poolSize: 1000 };

it('keeps a single-object fakedns entry when a pool is added', () => {
  const seen = vi.fn();
  function Harness() {
    const [templateSettings, setTemplateSettings] = useState<XraySettingsValue | null>({
      dns: { servers: [] },
      fakedns: pool,
    } as unknown as XraySettingsValue);
    useEffect(() => seen(templateSettings), [templateSettings]);
    const updateTemplate: SetTemplate = (next) => {
      setTemplateSettings((current) => (typeof next === 'function' ? next(current) : next));
    };
    return <DnsTab templateSettings={templateSettings} setTemplateSettings={updateTemplate} />;
  }

  renderWithProviders(<Harness />);
  fireEvent.click(screen.getByRole('tab', { name: /Fake DNS/ }));
  expect(screen.getByDisplayValue('10.10.0.0/16')).toBeTruthy();

  fireEvent.click(screen.getByRole('button', { name: /Add Fake DNS$/ }));

  const fakedns = seen.mock.lastCall?.[0].fakedns as unknown[];
  expect(fakedns).toHaveLength(2);
  expect(fakedns[0]).toEqual(pool);
});

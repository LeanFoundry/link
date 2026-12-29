import { useEffect, useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

import BasicsTab from '@/pages/xray/basics/BasicsTab';
import RoutingTab from '@/pages/xray/routing/RoutingTab';
import type { SetTemplate, XraySettingsValue } from '@/hooks/useXraySetting';
import { renderWithProviders } from './test-utils';

const SCRIPT_BANNER = 'A routing script is set under Basics, so Xray ignores these rules.';

function renderRoutingRules(routing: Record<string, unknown>) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  renderWithProviders(
    <QueryClientProvider client={queryClient}>
      <RoutingTab
        templateSettings={{ routing } as unknown as XraySettingsValue}
        setTemplateSettings={vi.fn()}
        inboundTags={[]}
        clientReverseTags={[]}
        isMobile={false}
      />
    </QueryClientProvider>,
  );
  fireEvent.click(screen.getByRole('tab', { name: /Routing Rules/ }));
}

// xray-core 26.10.10 routes only through routing.script once it is set, skipping
// every rule, the panel's api rule included.
describe('routing script', () => {
  // The panel refuses every routing script, so Basics only offers to remove a stored one.
  it('offers no field for a new script and removes a stored one', () => {
    const seen = vi.fn();
    const latest = () => seen.mock.lastCall?.[0] as { routing: Record<string, unknown> };
    function Harness({ script }: { script?: string }) {
      const [templateSettings, setTemplateSettings] = useState<XraySettingsValue | null>({
        routing: { domainStrategy: 'AsIs', rules: [], ...(script ? { script } : {}) },
        outbounds: [],
      } as unknown as XraySettingsValue);
      useEffect(() => seen(templateSettings), [templateSettings]);
      const updateTemplate: SetTemplate = (next) => {
        setTemplateSettings((current) => (typeof next === 'function' ? next(current) : next));
      };
      return (
        <BasicsTab
          templateSettings={templateSettings}
          setTemplateSettings={updateTemplate}
          onResetDefault={vi.fn()}
        />
      );
    }

    const { unmount } = renderWithProviders(<Harness />);
    expect(screen.queryByRole('textbox', { name: 'Routing Script' })).toBeNull();
    unmount();

    renderWithProviders(<Harness script="route.lua" />);
    fireEvent.click(screen.getByRole('button', { name: 'Remove' }));
    expect(latest().routing).not.toHaveProperty('script');
  });

  it('warns above the rules while a script is set', () => {
    renderRoutingRules({ rules: [], script: 'route.lua' });

    expect(screen.getByText(SCRIPT_BANNER)).toBeTruthy();
  });

  it('shows no warning without a script', () => {
    renderRoutingRules({ rules: [] });

    expect(screen.queryByText(SCRIPT_BANNER)).toBeNull();
  });
});

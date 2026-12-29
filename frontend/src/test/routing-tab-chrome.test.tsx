import { fireEvent, screen } from '@testing-library/react';
import { expect, it, vi } from 'vitest';

import RoutingTab from '@/pages/xray/routing/RoutingTab';
import type { XraySettingsValue } from '@/hooks/useXraySetting';
import { renderWithProviders } from './test-utils';

it('words the routing add button "Add Rule" like the other list pages', () => {
  renderWithProviders(
    <RoutingTab
      templateSettings={{ routing: { rules: [] } } as unknown as XraySettingsValue}
      setTemplateSettings={vi.fn()}
      inboundTags={[]}
      clientReverseTags={[]}
      isMobile={false}
    />,
  );
  fireEvent.click(screen.getByRole('tab', { name: /Routing Rules/ }));
  expect(screen.getByRole('button', { name: /Add Rule/ })).toBeTruthy();
});

it('splits the basic routing options under Block and Direct headings, without banners', () => {
  renderWithProviders(
    <RoutingTab
      templateSettings={{ routing: { rules: [] } } as unknown as XraySettingsValue}
      setTemplateSettings={vi.fn()}
      inboundTags={[]}
      clientReverseTags={[]}
      isMobile={false}
    />,
  );
  expect(screen.getByRole('heading', { name: 'Block' })).toBeTruthy();
  expect(screen.getByRole('heading', { name: 'Direct' })).toBeTruthy();
  expect(screen.queryByRole('alert')).toBeNull();
});

// A rule limited only by the core's legacy keys must not be listed as unlimited.
it('lists the matchers of a rule written with `source` and `domains`', () => {
  renderWithProviders(
    <RoutingTab
      templateSettings={
        {
          routing: {
            rules: [{ source: ['10.0.0.0/8'], domains: ['example.test'], outboundTag: 'blocked' }],
          },
        } as unknown as XraySettingsValue
      }
      setTemplateSettings={vi.fn()}
      inboundTags={[]}
      clientReverseTags={[]}
      isMobile={false}
    />,
  );
  fireEvent.click(screen.getByRole('tab', { name: /Routing Rules/ }));
  expect(screen.getByText('10.0.0.0/8')).toBeTruthy();
  expect(screen.getByText('example.test')).toBeTruthy();
});

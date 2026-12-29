import { fireEvent, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import RoutingTab from '@/pages/xray/routing/RoutingTab';
import RuleFormModal from '@/pages/xray/routing/RuleFormModal';
import type { XraySettingsValue } from '@/hooks/useXraySetting';
import { RuleObjectSchema } from '@/schemas/routing';
import { renderWithProviders } from './test-utils';

const rule = { type: 'field' as const, network: ['tcp', 'udp'], outboundTag: 'direct' };

describe('routing rule with an array network', () => {
  it('passes the schema', () => {
    expect(RuleObjectSchema.parse(rule).network).toEqual(['tcp', 'udp']);
  });

  it('renders in the rules table', () => {
    renderWithProviders(
      <RoutingTab
        templateSettings={{ routing: { rules: [rule] } } as unknown as XraySettingsValue}
        setTemplateSettings={vi.fn()}
        inboundTags={[]}
        clientReverseTags={[]}
        isMobile={false}
      />,
    );
    fireEvent.click(screen.getByRole('tab', { name: /Routing Rules/ }));

    const row = screen.getByText('L4').parentElement;
    expect(row?.textContent).toBe('L4TCP+1');
  });

  it('saves from the rule form', async () => {
    const onConfirm = vi.fn();
    renderWithProviders(
      <RuleFormModal
        open
        rule={rule}
        inboundTags={[]}
        outboundTags={['direct']}
        balancerTags={[]}
        onClose={vi.fn()}
        onConfirm={onConfirm}
      />,
    );

    fireEvent.click(screen.getByRole('button', { name: 'Save Changes' }));

    await waitFor(() => expect(onConfirm).toHaveBeenCalled());
    expect(onConfirm.mock.calls[0][0].network).toBe('tcp,udp');
  });
});

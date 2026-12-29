import { fireEvent, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import RuleFormModal, { type RoutingRule } from '@/pages/xray/routing/RuleFormModal';
import { HttpUtil, Msg } from '@/utils';

import { renderWithProviders } from './test-utils';

function openRule(rule: Record<string, unknown>) {
  vi.spyOn(HttpUtil, 'get').mockResolvedValue(new Msg(true, '', []));
  vi.spyOn(HttpUtil, 'post').mockResolvedValue(new Msg(true, '', []));
  const onConfirm = vi.fn();
  renderWithProviders(
    <RuleFormModal
      open
      rule={rule as RoutingRule}
      inboundTags={[]}
      outboundTags={['direct', 'blocked']}
      balancerTags={[]}
      onClose={vi.fn()}
      onConfirm={onConfirm}
    />,
  );
  return onConfirm;
}

const textOf = (name: string) => (screen.getByRole('textbox', { name }) as HTMLInputElement).value;
const save = () => fireEvent.click(screen.getByRole('button', { name: 'Save Changes' }));

describe('RuleFormModal stored values', () => {
  afterEach(() => vi.restoreAllMocks());

  it('shows legacy source and domains, and saves them as sourceIP and domain', () => {
    const onConfirm = openRule({
      type: 'field',
      source: ['10.0.0.0/8'],
      domains: ['example.com'],
      outboundTag: 'blocked',
    });

    expect(textOf('Source IPs')).toBe('10.0.0.0/8');
    expect(textOf('Domain Name')).toBe('example.com');
    save();

    expect(onConfirm.mock.calls[0][0]).toStrictEqual({
      type: 'field',
      enabled: true,
      sourceIP: ['10.0.0.0/8'],
      domain: ['example.com'],
      outboundTag: 'blocked',
    });
  });

  it.each([
    ['a quantifier', 'regexp:^cdn.{1,3}\\.example$'],
    ['a literal comma', 'regexp:^a,b$'],
  ])('keeps a regexp domain with %s whole when another field changes', (_, pattern) => {
    const onConfirm = openRule({ type: 'field', domain: [pattern], outboundTag: 'blocked' });

    fireEvent.change(screen.getByRole('textbox', { name: 'Comment' }), {
      target: { value: 'note' },
    });
    save();

    expect(onConfirm.mock.calls[0][0].domain).toEqual([pattern]);
  });

  it('keeps a regexp quantifier whole when a domain is added', () => {
    const pattern = 'regexp:^cdn.{1,3}\\.example$';
    const onConfirm = openRule({ type: 'field', domain: [pattern], outboundTag: 'blocked' });

    fireEvent.change(screen.getByRole('textbox', { name: 'Domain Name' }), {
      target: { value: `${pattern},geosite:cn` },
    });
    save();

    expect(onConfirm.mock.calls[0][0].domain).toEqual([pattern, 'geosite:cn']);
  });

  it('saves a rule whose ports are JSON numbers', () => {
    const onConfirm = openRule({
      type: 'field',
      port: 443,
      sourcePort: 0,
      vlessRoute: 53,
      outboundTag: 'blocked',
    });

    save();

    expect(onConfirm.mock.calls[0]?.[0]).toMatchObject({
      port: '443',
      sourcePort: '0',
      vlessRoute: '53',
    });
  });

  it('says why nothing is saved when a stored value does not fit the form', async () => {
    const onConfirm = openRule({ type: 'field', comment: 7, outboundTag: 'blocked' });

    save();

    expect(await screen.findByText('The input data format is invalid. (comment)')).toBeTruthy();
    expect(onConfirm).not.toHaveBeenCalled();
  });
});

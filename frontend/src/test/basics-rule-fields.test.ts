import { describe, expect, it } from 'vitest';

import type { XraySettingsValue } from '@/hooks/useXraySetting';
import { ruleGetter, ruleSetter } from '@/pages/xray/basics/helpers';

type Rule = Record<string, unknown>;

// Every one of these carries a condition, state or target the Basics field cannot show.
const FOREIGN: Rule[] = [
  { type: 'field', inboundTag: ['a'], ip: ['1.2.3.0/24'], outboundTag: 'blocked' },
  { type: 'field', enabled: false, ip: ['2.2.2.2'], outboundTag: 'blocked' },
  { type: 'field', ip: ['3.3.3.3'], source: ['10.0.0.0/8'], outboundTag: 'blocked' },
  { type: 'field', ip: ['8.8.8.8'], port: 443, outboundTag: 'blocked' },
  { type: 'field', ip: ['4.4.4.4'], outboundTag: 'warp' },
];

function template(...rules: Rule[]): XraySettingsValue {
  return { routing: { rules: structuredClone(rules) } } as unknown as XraySettingsValue;
}

const rulesOf = (t: XraySettingsValue) => t.routing!.rules as unknown as Rule[];

const PRIVATE: Rule = {
  type: 'field',
  ip: ['geoip:private'],
  outboundTag: 'blocked',
  comment: 'lan',
};
const EXTRA: Rule = { type: 'field', ip: ['5.5.5.5', '6.6.6.6'], outboundTag: 'blocked' };

describe('Basics routing fields', () => {
  it('show only enabled rules whose sole matcher is the property', () => {
    const t = template(...FOREIGN, PRIVATE, EXTRA);

    expect(ruleGetter(t, 'blocked', 'ip')).toEqual(['geoip:private', '5.5.5.5', '6.6.6.6']);
  });

  it('edit their own rules in place and leave the others untouched', () => {
    const t = template(...FOREIGN, PRIVATE, EXTRA);

    ruleSetter(t, 'blocked', 'ip', ['geoip:private', '6.6.6.6', '7.7.7.7']);

    expect(rulesOf(t)).toEqual([
      ...FOREIGN,
      { ...PRIVATE, ip: ['geoip:private', '7.7.7.7'] },
      { ...EXTRA, ip: ['6.6.6.6'] },
    ]);
  });

  it('delete only their own rules when cleared', () => {
    const t = template(...FOREIGN, PRIVATE, EXTRA);

    ruleSetter(t, 'blocked', 'ip', []);

    expect(rulesOf(t)).toEqual(FOREIGN);
  });

  it('append a new rule when no rule is theirs', () => {
    const t = template(...FOREIGN);

    ruleSetter(t, 'blocked', 'ip', ['7.7.7.7']);

    expect(rulesOf(t)).toEqual([
      ...FOREIGN,
      { type: 'field', outboundTag: 'blocked', ip: ['7.7.7.7'] },
    ]);
  });

  it('add no empty rule when there is nothing to store', () => {
    const t = template(...FOREIGN);

    ruleSetter(t, 'blocked', 'protocol', []);

    expect(rulesOf(t)).toEqual(FOREIGN);
  });
});

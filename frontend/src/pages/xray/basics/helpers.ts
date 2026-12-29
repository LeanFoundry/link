import type { XraySettingsValue } from '@/hooks/useXraySetting';
import { OutboundDomainStrategies, type OutboundDomainStrategy } from '@/schemas/primitives';
import { blockedSettings, directSettings } from './constants';

// Freedom resolves through the socket layer, so the outbound root and its own
// settings only hold legacy aliases the core warns about (infra/conf/xray.go).
const LEGACY_FREEDOM_STRATEGY_KEYS = ['domainStrategy', 'targetStrategy'] as const;

type Outbound = Record<string, unknown>;

function asObject(value: unknown): Record<string, unknown> {
  return value && typeof value === 'object' && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : {};
}

// xray-core matches targetStrategy/domainStrategy case-insensitively;
// normalize the wire value to the canonical spelling or '' (= AsIs).
function targetStrategyFromWire(value: unknown): OutboundDomainStrategy | '' {
  if (typeof value !== 'string' || !value) return '';
  return OutboundDomainStrategies.find((v) => v.toLowerCase() === value.toLowerCase()) ?? '';
}

// Mirrors the order the loader migrates freedom's legacy strategy keys in:
// root targetStrategy, settings targetStrategy, settings domainStrategy, sockopt.
function freedomDomainStrategyFromWire(outbound: Outbound): OutboundDomainStrategy | '' {
  const settings = asObject(outbound.settings);
  const sockopt = asObject(asObject(outbound.streamSettings).sockopt);
  const root = targetStrategyFromWire(outbound.targetStrategy);
  const settingsKey =
    typeof settings.targetStrategy === 'string' && settings.targetStrategy
      ? settings.targetStrategy
      : settings.domainStrategy;
  const legacy = root && root !== 'AsIs' ? root : targetStrategyFromWire(settingsKey);
  if (legacy && legacy !== 'AsIs') return legacy;
  return targetStrategyFromWire(sockopt.domainStrategy);
}

// The core lowercases a protocol id before it resolves the handler, so matching
// it exactly would append a second "direct" the core refuses to load.
export function isDirectFreedomOutbound(o: Outbound | undefined): boolean {
  const protocol = o?.protocol;
  return (
    typeof protocol === 'string' && protocol.toLowerCase() === 'freedom' && o?.tag === 'direct'
  );
}

function directFreedom(t: XraySettingsValue | null): Outbound | undefined {
  return t?.outbounds?.find((o) => isDirectFreedomOutbound(o)) as Outbound | undefined;
}

export function directFreedomStrategy(t: XraySettingsValue | null): string {
  const outbound = directFreedom(t);
  if (!outbound) return 'AsIs';
  return freedomDomainStrategyFromWire(outbound) || 'AsIs';
}

// The core refuses to load two outbounds sharing a tag, so a "direct" held by
// a non-freedom egress keeps it and the Basics controls have nothing to edit.
export function isDirectTagTaken(t: XraySettingsValue | null): boolean {
  return !directFreedom(t) && !!t?.outbounds?.some((o) => o?.tag === 'direct');
}

export function ensureDirectFreedomOutbound(t: XraySettingsValue): Outbound | undefined {
  if (!Array.isArray(t.outbounds)) t.outbounds = [];
  const found = directFreedom(t);
  if (found) return found;
  if (isDirectTagTaken(t)) return undefined;
  const created: Outbound = { protocol: 'freedom', tag: 'direct', settings: {} };
  t.outbounds.push(created as never);
  return created;
}

export function setDirectFreedomStrategy(t: XraySettingsValue, next: string): void {
  const ob = ensureDirectFreedomOutbound(t);
  if (!ob) return;
  // Drop the legacy placements, or the loader keeps warning and the core keeps
  // preferring the root key it resets over the sockopt value set here.
  const settings = (ob.settings ?? {}) as Outbound;
  for (const key of LEGACY_FREEDOM_STRATEGY_KEYS) delete settings[key];
  delete (ob as Outbound).targetStrategy;
  ob.settings = settings;
  const stream = (ob.streamSettings ?? {}) as Outbound;
  const sockopt = (stream.sockopt ?? {}) as Outbound;
  if (next === 'AsIs') delete sockopt.domainStrategy;
  else sockopt.domainStrategy = next;
  if (Object.keys(sockopt).length === 0) delete stream.sockopt;
  else stream.sockopt = sockopt;
  if (Object.keys(stream).length === 0) delete ob.streamSettings;
  else ob.streamSettings = stream;
}

// Keys that describe a rule without narrowing what it matches.
const NON_MATCHER_KEYS = new Set([
  'type',
  'enabled',
  'comment',
  'ruleTag',
  'outboundTag',
  'webhook',
]);

function isEmptyValue(value: unknown): boolean {
  if (value == null || value === '') return true;
  return typeof value === 'object' && Object.keys(value).length === 0;
}

// A Basics field owns only the enabled rules it can show in full.
function basicRules(t: XraySettingsValue, outboundTag: string, property: string): Outbound[] {
  const rules = (t.routing?.rules ?? []) as Outbound[];
  return rules.filter((rule) => {
    const values = rule?.[property];
    return (
      rule?.outboundTag === outboundTag &&
      rule.enabled !== false &&
      Array.isArray(values) &&
      values.length > 0 &&
      Object.entries(rule).every(
        ([key, value]) => key === property || NON_MATCHER_KEYS.has(key) || isEmptyValue(value),
      )
    );
  });
}

export function ruleGetter(
  t: XraySettingsValue | null,
  outboundTag: string,
  property: string,
): string[] {
  if (!t) return [];
  return basicRules(t, outboundTag, property).flatMap((rule) => rule[property] as string[]);
}

export function ruleSetter(
  t: XraySettingsValue,
  outboundTag: string,
  property: string,
  data: string[],
): void {
  if (!t.routing) return;
  if (!Array.isArray(t.routing.rules)) t.routing.rules = [];
  const own = basicRules(t, outboundTag, property);
  const present = new Set(ruleGetter(t, outboundTag, property));
  const added = data.filter((value) => !present.has(value));
  if (own.length === 0) {
    if (added.length > 0) t.routing.rules.push({ type: 'field', outboundTag, [property]: added });
    return;
  }
  const wanted = new Set(data);
  const emptied = new Set<unknown>();
  own.forEach((rule, i) => {
    const kept = (rule[property] as string[]).filter((value) => wanted.has(value));
    if (i === 0) kept.push(...added);
    rule[property] = kept;
    if (kept.length === 0) emptied.add(rule);
  });
  t.routing.rules = t.routing.rules.filter((rule) => !emptied.has(rule));
}

export function syncOutbound(t: XraySettingsValue, tag: string, settings: Record<string, unknown>) {
  if (!t.outbounds || !t.routing) return;
  const rules = t.routing.rules || [];
  const haveRules = rules.some((r) => r?.outboundTag === tag);
  const idx = t.outbounds.findIndex((o) => o?.tag === tag);
  // direct is never pruned: it carries the private-IP block the recreated stub would lack.
  if (!haveRules && idx > 0 && tag !== 'direct') t.outbounds.splice(idx, 1);
  if (haveRules && idx < 0) t.outbounds.push(settings as never);
}

export function getDefaultOutboundTag(t: XraySettingsValue | null): string {
  const tag = t?.outbounds?.[0]?.tag;
  return typeof tag === 'string' && tag.length > 0 ? tag : 'direct';
}

export function setDefaultOutboundTag(t: XraySettingsValue, tag: string): void {
  if (!tag) return;
  if (!Array.isArray(t.outbounds)) t.outbounds = [];
  const idx = t.outbounds.findIndex((o) => o?.tag === tag);
  if (idx < 0) {
    if (tag === 'direct') t.outbounds.push(directSettings as never);
    else if (tag === 'blocked') t.outbounds.push(blockedSettings as never);
    else return;
    const newIdx = t.outbounds.length - 1;
    const [moved] = t.outbounds.splice(newIdx, 1);
    t.outbounds.unshift(moved);
  } else if (idx > 0) {
    const [moved] = t.outbounds.splice(idx, 1);
    t.outbounds.unshift(moved);
  }
}

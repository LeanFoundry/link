import type { TFunction } from 'i18next';

import type { MyDevice, MyVpnProfile } from '@/schemas/myVpn';
import { LanguageManager, SizeFormatter } from '@/utils';

const DAY_MS = 86_400_000;

function formatDate(time: number, options: Intl.DateTimeFormatOptions): string {
  return new Intl.DateTimeFormat(LanguageManager.getLanguage(), options).format(time);
}

export function deviceStatus(t: TFunction, device: MyDevice): string {
  if (device.status === 'disabled') return t('pages.myVpn.turnedOff');
  if (device.status === 'expired') return t('pages.myVpn.expired');
  if (device.status === 'overQuota') return t('pages.myVpn.outOfTraffic');
  if (device.online) return t('pages.myVpn.connected');
  if (device.lastSeen <= 0) return t('pages.myVpn.never');
  const time = formatDate(device.lastSeen, {
    dateStyle: 'medium',
    timeStyle: 'short',
  });
  return t('pages.myVpn.lastSeen', { time });
}

export function deviceTraffic(t: TFunction, device: MyDevice): string {
  const sizes = {
    up: SizeFormatter.sizeFormat(device.up),
    down: SizeFormatter.sizeFormat(device.down),
    total: SizeFormatter.sizeFormat(device.total),
  };
  return t(device.total > 0 ? 'pages.myVpn.trafficOf' : 'pages.myVpn.traffic', sizes);
}

export function deviceExpiry(t: TFunction, device: MyDevice): string {
  if (device.expiryTime > 0) {
    return t('pages.myVpn.expires', {
      date: formatDate(device.expiryTime, { dateStyle: 'medium' }),
    });
  }
  if (device.expiryTime < 0) {
    return t('pages.myVpn.expiresAfterUse', {
      days: Math.round(-device.expiryTime / DAY_MS),
    });
  }
  return '';
}

// Split profiles always carry this address too: controlDAddress in vpn_profile.go.
const CONTROL_D_DNS = '76.76.2.11';

export type Scope = 'split' | 'full';

export function scopeText(t: TFunction, scope: Scope, profile: MyVpnProfile): string {
  const dns = profile.dnsServer;
  const list = profile.ranges ?? [];
  const ranges = new Intl.ListFormat(LanguageManager.getLanguage()).format(list);
  if (scope === 'split') {
    const splitDns = `${dns}, ${CONTROL_D_DNS}`;
    return list.length
      ? t('pages.myVpn.splitText', { ranges, dns: splitDns })
      : t('pages.myVpn.splitNoRanges', { dns: splitDns });
  }
  return list.length
    ? t('pages.myVpn.fullText', { ranges, dns })
    : t('pages.myVpn.fullNoRanges', { dns });
}

const CONNECTION_TEXT_KEYS: Record<string, string> = {
  'ws-cdn': 'pages.myVpn.typeCdn',
  'ws-direct': 'pages.myVpn.typeDirect',
  hysteria2: 'pages.myVpn.typeHysteria',
};

export function connectionText(t: TFunction, type: string): string {
  const key = CONNECTION_TEXT_KEYS[type];
  return key ? t(key) : '';
}

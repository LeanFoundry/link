export function rangesToText(json: string): string {
  try {
    const list: unknown = JSON.parse(json);
    return Array.isArray(list) ? list.join('\n') : json;
  } catch {
    return json;
  }
}

export function textToRanges(text: string): string {
  return JSON.stringify(
    text
      .split('\n')
      .map((line) => line.trim())
      .filter(Boolean),
  );
}

export type VpnField = 'vpnPrivateRanges' | 'vpnDnsServer' | 'deviceLimit';

// The server names the refused setting only in its message text.
export function refusedVpnField(message: string): VpnField | null {
  if (/private ranges? /.test(message)) return 'vpnPrivateRanges';
  if (message.includes('VPN DNS server')) return 'vpnDnsServer';
  if (message.includes('device limit')) return 'deviceLimit';
  return null;
}

import { ObjectUtil } from '@/utils';

export class AllSetting {
  webPort = 2053;
  webBasePath = '/';
  sessionMaxAge = 360;
  trustedProxyCIDRs = '127.0.0.1/32,::1/128';
  remarkTemplate = '{{INBOUND}}-{{EMAIL}}|📊{{TRAFFIC_LEFT}}|⏳{{DAYS_LEFT}}D';
  twoFactorEnable = false;
  twoFactorToken = '';
  xrayTemplateConfig = '';
  restartXrayOnClientDisable = true;
  deviceLimit = 5;
  vpnRangeMode: 'all' | 'custom' = 'custom';
  vpnPrivateRanges = '[]';
  vpnDnsServer = '1.1.1.1';

  hasTwoFactorToken = false;

  constructor(data?: unknown) {
    if (data != null) {
      ObjectUtil.cloneProps(this, data);
    }
  }

  equals(other: AllSetting): boolean {
    return ObjectUtil.equals(this, other);
  }
}

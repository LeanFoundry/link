import type { ComponentType } from 'react';
import {
  ApiOutlined,
  CodeOutlined,
  DatabaseOutlined,
  GlobalOutlined,
  SafetyOutlined,
  SettingOutlined,
  SwapOutlined,
} from '@ant-design/icons';

export interface PanelSection {
  slug: string;
  icon: ComponentType;
  titleKey: string;
}

export const SETTINGS_SECTIONS: PanelSection[] = [
  { slug: 'panel', icon: SettingOutlined, titleKey: 'pages.settings.panelSettings' },
  { slug: 'security', icon: SafetyOutlined, titleKey: 'pages.settings.securitySettings' },
  { slug: 'connections', icon: ApiOutlined, titleKey: 'pages.settings.connections.title' },
  { slug: 'vpn-routing', icon: GlobalOutlined, titleKey: 'pages.settings.vpn.title' },
];

export const XRAY_SECTIONS: PanelSection[] = [
  { slug: 'routing', icon: SwapOutlined, titleKey: 'pages.xray.basicRouting' },
  { slug: 'basic', icon: SettingOutlined, titleKey: 'pages.xray.basicTemplate' },
  { slug: 'dns', icon: DatabaseOutlined, titleKey: 'DNS' },
  { slug: 'advanced', icon: CodeOutlined, titleKey: 'pages.xray.advancedTemplate' },
];

// The first section is what the page shows for a missing or unknown hash.
export function activeSection(sections: PanelSection[], hash: string): PanelSection {
  return sections.find(({ slug }) => `#${slug}` === hash) ?? sections[0];
}

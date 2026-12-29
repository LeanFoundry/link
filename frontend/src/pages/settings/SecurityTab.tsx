import { useCallback, useEffect, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Alert,
  Button,
  Empty,
  Form,
  Input,
  Modal,
  Space,
  Spin,
  Switch,
  Tabs,
  Tag,
  message,
} from 'antd';
import { KeyOutlined, SafetyOutlined, TeamOutlined, UserOutlined } from '@ant-design/icons';
import { HttpUtil, IntlUtil, RandomUtil } from '@/utils';
import type { AllSetting } from '@/models/setting';
import { SettingListItem } from '@/components/ui';
import { useMediaQuery } from '@/hooks/useMediaQuery';
import { catTabLabel } from './catTabLabel';
import TwoFactorModal from './TwoFactorModal';
import './SecurityTab.css';

interface ApiMsg<T = unknown> {
  success?: boolean;
  msg?: string;
  obj?: T;
}

interface OIDCUserRow {
  id: number;
  email: string;
  subject: string;
  displayName: string;
  isAdmin: boolean;
  lastLogin: number;
  createdAt: number;
}

interface OIDCSettingsForm {
  enabled: boolean;
  providerName: string;
  issuerUrl: string;
  clientId: string;
  clientSecret: string;
  hasClientSecret: boolean;
  redirectUrl: string;
  scopes: string;
  adminEmails: string;
  allowedEmails: string;
  allowedDomains: string;
  allowedSubjects: string;
  allowAll: boolean;
  adminUsername: string;
  autoRedirect: boolean;
  allowUnverifiedEmail: boolean;
  autoCreateClient: boolean;
  defaultInboundRemark: string;
}

const DEFAULT_OIDC_SETTINGS: OIDCSettingsForm = {
  enabled: false,
  providerName: 'SSO',
  issuerUrl: '',
  clientId: '',
  clientSecret: '',
  hasClientSecret: false,
  redirectUrl: '',
  scopes: 'openid email profile',
  adminEmails: '',
  allowedEmails: '',
  allowedDomains: '',
  allowedSubjects: '',
  allowAll: false,
  adminUsername: '',
  autoRedirect: false,
  allowUnverifiedEmail: false,
  autoCreateClient: true,
  defaultInboundRemark: '',
};

interface SecurityTabProps {
  allSetting: AllSetting;
  updateSetting: (patch: Partial<AllSetting>) => void;
  saveSetting: (payload: Partial<AllSetting> & Record<string, unknown>) => Promise<unknown>;
}

const UNIX_MILLISECONDS_THRESHOLD = 100_000_000_000;

function formatLoginDate(ts: number): string {
  return IntlUtil.formatDate(ts < UNIX_MILLISECONDS_THRESHOLD ? ts * 1000 : ts);
}

type TfaType = 'set' | 'confirm';

interface TfaState {
  open: boolean;
  title: string;
  description: string;
  token: string;
  type: TfaType;
  onConfirm: (success: boolean, code?: string) => void;
}

const TFA_INITIAL: TfaState = {
  open: false,
  title: '',
  description: '',
  token: '',
  type: 'set',
  onConfirm: () => {},
};

export default function SecurityTab({ allSetting, updateSetting, saveSetting }: SecurityTabProps) {
  const { t } = useTranslation();
  const uid = useId();
  const { isMobile } = useMediaQuery();
  const [modal, modalContextHolder] = Modal.useModal();
  const [messageApi, messageContextHolder] = message.useMessage();

  const [tfa, setTfa] = useState<TfaState>(TFA_INITIAL);
  const [user, setUser] = useState({
    oldUsername: '',
    oldPassword: '',
    newUsername: '',
    newPassword: '',
  });
  const [updating, setUpdating] = useState(false);

  const [oidcUsers, setOidcUsers] = useState<OIDCUserRow[]>([]);
  const [oidcUsersLoading, setOidcUsersLoading] = useState(true);
  const [oidcSettings, setOidcSettings] = useState<OIDCSettingsForm>(DEFAULT_OIDC_SETTINGS);
  const [oidcSettingsLoading, setOidcSettingsLoading] = useState(true);
  const [oidcLoadError, setOidcLoadError] = useState<string | null>(null);
  const [savingOidcSettings, setSavingOidcSettings] = useState(false);
  const [addOidcOpen, setAddOidcOpen] = useState(false);
  const [addOidcEmail, setAddOidcEmail] = useState('');
  const [addOidcName, setAddOidcName] = useState('');
  const [addOidcAdmin, setAddOidcAdmin] = useState(false);
  const [addingOidc, setAddingOidc] = useState(false);

  const openTfa = useCallback((opts: Omit<TfaState, 'open'>) => {
    setTfa({ ...opts, open: true });
  }, []);

  const onTfaConfirm = useCallback(
    (success: boolean, code?: string) => {
      tfa.onConfirm(success, code);
    },
    [tfa],
  );

  function updateUserField<K extends keyof typeof user>(key: K, value: string) {
    setUser((prev) => ({ ...prev, [key]: value }));
  }

  const sendUpdateUser = useCallback(
    async (twoFactorCode = '') => {
      setUpdating(true);
      try {
        const msg = (await HttpUtil.post('/panel/api/setting/updateUser', {
          ...user,
          twoFactorCode,
        })) as ApiMsg;
        if (msg?.success) {
          if (typeof msg.obj === 'string') await modal.warning({ title: msg.obj });
          await HttpUtil.post('/logout');
          const basePath = window.X_UI_BASE_PATH || '/';
          window.location.replace(basePath);
        }
      } finally {
        setUpdating(false);
      }
    },
    [user, modal],
  );

  function onUpdateUserClick() {
    if (allSetting.twoFactorEnable) {
      openTfa({
        title: t('pages.settings.security.twoFactorModalChangeCredentialsTitle'),
        description: t('pages.settings.security.twoFactorModalChangeCredentialsStep'),
        token: '',
        type: 'confirm',
        onConfirm: (ok: boolean, code?: string) => {
          if (ok) sendUpdateUser(code || '');
        },
      });
    } else {
      sendUpdateUser();
    }
  }

  const fetchOidcSettings = useCallback(async () => {
    try {
      const msg = (await HttpUtil.get('/panel/api/setting/oidcConfig', undefined, {
        silent: true,
      })) as ApiMsg<OIDCSettingsForm>;
      if (msg?.success && msg.obj) {
        setOidcSettings({ ...DEFAULT_OIDC_SETTINGS, ...msg.obj, clientSecret: '' });
        setOidcLoadError(null);
      } else {
        setOidcLoadError(msg?.msg ?? '');
      }
    } finally {
      setOidcSettingsLoading(false);
    }
  }, []);

  const fetchOidcUsers = useCallback(async () => {
    try {
      const msg = (await HttpUtil.get('/panel/api/setting/oidcUsers', undefined, {
        silent: true,
      })) as ApiMsg<OIDCUserRow[]>;
      if (msg?.success) setOidcUsers(Array.isArray(msg.obj) ? msg.obj : []);
    } finally {
      setOidcUsersLoading(false);
    }
  }, []);

  const loadOidcUsers = useCallback(async () => {
    setOidcUsersLoading(true);
    await fetchOidcUsers();
  }, [fetchOidcUsers]);

  useEffect(() => {
    void fetchOidcSettings();
    void fetchOidcUsers();
  }, [fetchOidcSettings, fetchOidcUsers]);

  function updateOidcField<K extends keyof OIDCSettingsForm>(key: K, value: OIDCSettingsForm[K]) {
    setOidcSettings((prev) => ({ ...prev, [key]: value }));
  }

  async function saveOidcSettings() {
    setSavingOidcSettings(true);
    try {
      const msg = (await HttpUtil.post('/panel/api/setting/oidcConfig', oidcSettings, {
        headers: { 'Content-Type': 'application/json' },
      })) as ApiMsg<OIDCSettingsForm>;
      if (msg?.success && msg.obj) {
        setOidcSettings({ ...DEFAULT_OIDC_SETTINGS, ...msg.obj, clientSecret: '' });
        messageApi.success('SSO settings saved');
        await loadOidcUsers();
      }
    } finally {
      setSavingOidcSettings(false);
    }
  }

  async function toggleOidcAdmin(row: OIDCUserRow) {
    const target = !row.isAdmin;
    const msg = (await HttpUtil.post(`/panel/api/setting/oidcUsers/setAdmin/${row.id}`, {
      isAdmin: target,
    })) as ApiMsg<OIDCUserRow>;
    if (msg?.success) {
      setOidcUsers((prev) => prev.map((r) => (r.id === row.id ? { ...r, isAdmin: target } : r)));
    }
  }

  async function confirmAddOidcUser() {
    const email = addOidcEmail.trim();
    if (!email || !email.includes('@')) {
      messageApi.error('Valid email is required');
      return;
    }
    setAddingOidc(true);
    try {
      const msg = (await HttpUtil.post('/panel/api/setting/oidcUsers/add', {
        email,
        displayName: addOidcName.trim(),
        isAdmin: addOidcAdmin,
      })) as ApiMsg<OIDCUserRow>;
      if (msg?.success) {
        setAddOidcOpen(false);
        setAddOidcEmail('');
        setAddOidcName('');
        setAddOidcAdmin(false);
        await loadOidcUsers();
      }
    } finally {
      setAddingOidc(false);
    }
  }

  function confirmDeleteOidcUser(row: OIDCUserRow) {
    modal.confirm({
      title: `${t('delete')} "${row.email}"?`,
      content:
        'This removes the user role override; they will sign in as a normal user if your identity provider still allows it.',
      okText: t('delete'),
      cancelText: t('cancel'),
      okType: 'danger',
      onOk: async () => {
        const msg = (await HttpUtil.post(
          `/panel/api/setting/oidcUsers/delete/${row.id}`,
        )) as ApiMsg;
        if (msg?.success) await loadOidcUsers();
      },
    });
  }

  function toggleTwoFactor() {
    if (!allSetting.twoFactorEnable) {
      const newToken = RandomUtil.randomBase32String();
      openTfa({
        title: t('pages.settings.security.twoFactorModalSetTitle'),
        description: '',
        token: newToken,
        type: 'set',
        onConfirm: async (ok: boolean) => {
          if (!ok) {
            updateSetting({ twoFactorEnable: false });
            return;
          }
          const patch = { twoFactorEnable: true, twoFactorToken: newToken };
          const msg = (await saveSetting(patch)) as ApiMsg;
          if (msg?.success) {
            messageApi.success(t('pages.settings.security.twoFactorModalSetSuccess'));
            updateSetting({ twoFactorToken: newToken, twoFactorEnable: true });
          }
        },
      });
    } else {
      openTfa({
        title: t('pages.settings.security.twoFactorModalDeleteTitle'),
        description: t('pages.settings.security.twoFactorModalRemoveStep'),
        token: '',
        type: 'confirm',
        onConfirm: async (ok: boolean, code?: string) => {
          if (!ok) return;
          const patch = {
            twoFactorEnable: false,
            twoFactorToken: '',
            twoFactorCode: code || '',
          };
          const msg = (await saveSetting(patch)) as ApiMsg;
          if (msg?.success) {
            messageApi.success(t('pages.settings.security.twoFactorModalDeleteSuccess'));
            updateSetting({ twoFactorEnable: false, twoFactorToken: '', hasTwoFactorToken: false });
          }
        },
      });
    }
  }

  return (
    <>
      {messageContextHolder}
      {modalContextHolder}
      <Tabs
        defaultActiveKey="1"
        items={[
          {
            key: '1',
            label: catTabLabel(
              <UserOutlined aria-hidden />,
              t('pages.settings.security.admin'),
              isMobile,
            ),
            children: (
              <>
                <SettingListItem paddings="small" title={t('pages.settings.oldUsername')}>
                  <Input
                    value={user.oldUsername}
                    autoComplete="username"
                    onChange={(e) => updateUserField('oldUsername', e.target.value)}
                  />
                </SettingListItem>
                <SettingListItem paddings="small" title={t('pages.settings.currentPassword')}>
                  <Input.Password
                    value={user.oldPassword}
                    autoComplete="current-password"
                    onChange={(e) => updateUserField('oldPassword', e.target.value)}
                  />
                </SettingListItem>
                <SettingListItem paddings="small" title={t('pages.settings.newUsername')}>
                  <Input
                    value={user.newUsername}
                    onChange={(e) => updateUserField('newUsername', e.target.value)}
                  />
                </SettingListItem>
                <SettingListItem paddings="small" title={t('pages.settings.newPassword')}>
                  <Input.Password
                    value={user.newPassword}
                    autoComplete="new-password"
                    onChange={(e) => updateUserField('newPassword', e.target.value)}
                  />
                </SettingListItem>
                <div className="security-actions">
                  <Space style={{ padding: '0 20px' }}>
                    <Button type="primary" loading={updating} onClick={onUpdateUserClick}>
                      {t('confirm')}
                    </Button>
                  </Space>
                </div>
              </>
            ),
          },
          {
            key: '2',
            label: catTabLabel(
              <SafetyOutlined aria-hidden />,
              t('pages.settings.security.twoFactor'),
              isMobile,
            ),
            children: (
              <SettingListItem
                paddings="small"
                title={t('pages.settings.security.twoFactorEnable')}
                description={t('pages.settings.security.twoFactorEnableDesc')}
              >
                <Switch checked={allSetting.twoFactorEnable} onClick={toggleTwoFactor} />
              </SettingListItem>
            ),
          },
          {
            key: '4',
            label: catTabLabel(<KeyOutlined aria-hidden />, 'SSO Config', isMobile),
            children: (
              <Spin spinning={oidcSettingsLoading}>
                {oidcLoadError !== null ? (
                  <Alert
                    type="error"
                    showIcon
                    title={t('somethingWentWrong')}
                    description={oidcLoadError}
                    action={
                      <Button
                        onClick={() => {
                          setOidcSettingsLoading(true);
                          void fetchOidcSettings();
                        }}
                      >
                        {t('refresh')}
                      </Button>
                    }
                  />
                ) : (
                  <>
                    <SettingListItem
                      paddings="small"
                      title="Enable OIDC / SSO"
                      description="Show SSO login on the sign-in screen and accept OIDC callbacks (applies immediately)"
                    >
                      <Switch
                        checked={oidcSettings.enabled}
                        onChange={(v) => updateOidcField('enabled', v)}
                      />
                    </SettingListItem>
                    <SettingListItem
                      paddings="small"
                      title="Button Label"
                      description="Text shown on the login button"
                    >
                      <Input
                        value={oidcSettings.providerName}
                        placeholder="SSO"
                        onChange={(e) => updateOidcField('providerName', e.target.value)}
                      />
                    </SettingListItem>
                    <SettingListItem
                      paddings="small"
                      title="Issuer URL"
                      description="OIDC discovery base URL"
                    >
                      <Input
                        value={oidcSettings.issuerUrl}
                        placeholder="https://auth.example.com"
                        onChange={(e) => updateOidcField('issuerUrl', e.target.value)}
                      />
                    </SettingListItem>
                    <SettingListItem paddings="small" title="Client ID">
                      <Input
                        value={oidcSettings.clientId}
                        onChange={(e) => updateOidcField('clientId', e.target.value)}
                      />
                    </SettingListItem>
                    <SettingListItem
                      paddings="small"
                      title="Client Secret"
                      description={
                        oidcSettings.hasClientSecret
                          ? 'Secret is configured; leave blank to keep current'
                          : 'Optional for public PKCE clients'
                      }
                    >
                      <Input.Password
                        value={oidcSettings.clientSecret}
                        autoComplete="new-password"
                        placeholder={
                          oidcSettings.hasClientSecret
                            ? '•••••••• (unchanged)'
                            : 'Enter client secret'
                        }
                        onChange={(e) => updateOidcField('clientSecret', e.target.value)}
                      />
                    </SettingListItem>
                    <SettingListItem paddings="small" title="Redirect URL">
                      <Input
                        value={oidcSettings.redirectUrl}
                        placeholder="https://vpn.example.com/auth/oidc/callback"
                        onChange={(e) => updateOidcField('redirectUrl', e.target.value)}
                      />
                    </SettingListItem>
                    <SettingListItem paddings="small" title="Scopes">
                      <Input
                        value={oidcSettings.scopes}
                        placeholder="openid email profile"
                        onChange={(e) => updateOidcField('scopes', e.target.value)}
                      />
                    </SettingListItem>
                    <SettingListItem
                      paddings="small"
                      title="Bootstrap Admin Emails"
                      description="Comma-separated emails seeded as Admin (further role changes live in OIDC Users)"
                    >
                      <Input
                        value={oidcSettings.adminEmails}
                        placeholder="admin@example.com"
                        onChange={(e) => updateOidcField('adminEmails', e.target.value)}
                      />
                    </SettingListItem>
                    <SettingListItem
                      paddings="small"
                      title="Allowed Domains"
                      description="Comma-separated email domains permitted to sign in as normal users"
                    >
                      <Input
                        value={oidcSettings.allowedDomains}
                        placeholder="example.com"
                        onChange={(e) => updateOidcField('allowedDomains', e.target.value)}
                      />
                    </SettingListItem>
                    <SettingListItem
                      paddings="small"
                      title="Allowed Emails"
                      description="Optional explicit email allowlist"
                    >
                      <Input
                        value={oidcSettings.allowedEmails}
                        onChange={(e) => updateOidcField('allowedEmails', e.target.value)}
                      />
                    </SettingListItem>
                    <SettingListItem
                      paddings="small"
                      title="Auto-Create VPN Client"
                      description="Automatically provision a client on first sign-in or /me visit when no matching email exists"
                    >
                      <Switch
                        checked={oidcSettings.autoCreateClient}
                        onChange={(v) => updateOidcField('autoCreateClient', v)}
                      />
                    </SettingListItem>
                    <SettingListItem paddings="small" title="Default Inbound Remark">
                      <Input
                        value={oidcSettings.defaultInboundRemark}
                        placeholder="VLESS-WS-CF"
                        onChange={(e) => updateOidcField('defaultInboundRemark', e.target.value)}
                      />
                    </SettingListItem>
                    <SettingListItem
                      paddings="small"
                      title="Auto-Redirect Login"
                      description="Skip the login screen and redirect straight to the identity provider"
                    >
                      <Switch
                        checked={oidcSettings.autoRedirect}
                        onChange={(v) => updateOidcField('autoRedirect', v)}
                      />
                    </SettingListItem>
                    <SettingListItem
                      paddings="small"
                      title="Allow Unverified Email"
                      description="Accept OIDC tokens that omit email_verified=true"
                    >
                      <Switch
                        checked={oidcSettings.allowUnverifiedEmail}
                        onChange={(v) => updateOidcField('allowUnverifiedEmail', v)}
                      />
                    </SettingListItem>
                    <div className="security-actions">
                      <Space style={{ padding: '0 20px' }}>
                        <Button
                          type="primary"
                          loading={savingOidcSettings}
                          onClick={saveOidcSettings}
                        >
                          Save SSO Settings
                        </Button>
                      </Space>
                    </div>
                  </>
                )}
              </Spin>
            ),
          },
          {
            key: '5',
            label: catTabLabel(<TeamOutlined aria-hidden />, 'OIDC Users', isMobile),
            children: (
              <div className="api-token-section">
                <div className="api-token-header">
                  <p className="api-token-hint">
                    Choose which people get panel Admin access; all other allowed users open the My
                    VPN page.
                  </p>
                  <Button type="primary" size="small" onClick={() => setAddOidcOpen(true)}>
                    + Add OIDC user
                  </Button>
                </div>
                <Spin spinning={oidcUsersLoading}>
                  {!oidcUsers.length && !oidcUsersLoading && (
                    <Empty description="No OIDC users recorded yet" />
                  )}
                  {oidcUsers.map((row) => (
                    <div key={row.id} className="api-token-row">
                      <div className="api-token-row-head">
                        <div className="api-token-name-wrap">
                          <div className="api-token-name-line">
                            <span id={`${uid}-oidc-${row.id}`} className="api-token-name">
                              {row.email}
                            </span>
                            <Tag color={row.isAdmin ? 'blue' : 'default'}>
                              {row.isAdmin ? 'Admin' : 'User'}
                            </Tag>
                          </div>
                          <span className="api-token-created">
                            {row.displayName ? `${row.displayName} · ` : ''}
                            {row.lastLogin
                              ? `Last login ${formatLoginDate(row.lastLogin)}`
                              : 'Never signed in'}
                          </span>
                        </div>
                        <div className="api-token-actions">
                          <Switch
                            size="small"
                            aria-labelledby={`${uid}-oidc-${row.id}`}
                            checkedChildren="Admin"
                            unCheckedChildren="User"
                            checked={row.isAdmin}
                            onChange={() => toggleOidcAdmin(row)}
                          />
                          <Button
                            size="small"
                            danger
                            type="text"
                            onClick={() => confirmDeleteOidcUser(row)}
                          >
                            {t('delete')}
                          </Button>
                        </div>
                      </div>
                    </div>
                  ))}
                </Spin>
              </div>
            ),
          },
        ]}
      />

      <Modal
        open={addOidcOpen}
        title="Add OIDC user"
        confirmLoading={addingOidc}
        okText={t('confirm')}
        cancelText={t('cancel')}
        onOk={confirmAddOidcUser}
        onCancel={() => setAddOidcOpen(false)}
      >
        <Form layout="vertical">
          <Form.Item label="Email" required htmlFor="add-oidc-email">
            <Input
              id="add-oidc-email"
              value={addOidcEmail}
              placeholder="user@example.com"
              onChange={(e) => setAddOidcEmail(e.target.value)}
            />
          </Form.Item>
          <Form.Item label="Display name" htmlFor="add-oidc-name">
            <Input
              id="add-oidc-name"
              value={addOidcName}
              placeholder="Optional"
              onChange={(e) => setAddOidcName(e.target.value)}
            />
          </Form.Item>
          <Form.Item label="Panel Admin" htmlFor="add-oidc-admin">
            <Switch
              id="add-oidc-admin"
              checked={addOidcAdmin}
              checkedChildren="Admin"
              unCheckedChildren="User"
              onChange={setAddOidcAdmin}
            />
          </Form.Item>
        </Form>
      </Modal>

      <TwoFactorModal
        open={tfa.open}
        title={tfa.title}
        description={tfa.description}
        token={tfa.token}
        type={tfa.type}
        onConfirm={onTfaConfirm}
        onOpenChange={(open) => setTfa((prev) => ({ ...prev, open }))}
      />
    </>
  );
}

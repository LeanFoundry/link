import { lazy, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { useLocation, useSearchParams } from 'react-router';
import { useTranslation } from 'react-i18next';
import {
  Badge,
  Button,
  Card,
  Checkbox,
  Col,
  ConfigProvider,
  Dropdown,
  Input,
  Layout,
  Modal,
  Pagination,
  Popover,
  Result,
  Row,
  Select,
  Spin,
  Statistic,
  Switch,
  Table,
  Tag,
  Tooltip,
  message,
} from 'antd';
import type { ColumnType, ColumnsType } from 'antd/es/table';
import {
  ApiOutlined,
  CheckCircleOutlined,
  ClockCircleOutlined,
  DeleteOutlined,
  DisconnectOutlined,
  DownloadOutlined,
  EditOutlined,
  FilterOutlined,
  InfoCircleOutlined,
  MoreOutlined,
  PlusOutlined,
  QrcodeOutlined,
  RestOutlined,
  RetweetOutlined,
  SearchOutlined,
  SortAscendingOutlined,
  StopOutlined,
  TeamOutlined,
  UploadOutlined,
  UsergroupAddOutlined,
  UsergroupDeleteOutlined,
} from '@ant-design/icons';
import { activateOnKey } from '@/utils/a11y';

import { useTheme } from '@/hooks/useTheme';
import { formatInboundLabel } from '@/lib/inbounds/label';
import { useMediaQuery } from '@/hooks/useMediaQuery';
import { useWebSocket } from '@/hooks/useWebSocket';
import { useClients } from '@/hooks/useClients';
import type { ClientRecord, InboundOption } from '@/hooks/useClients';
import ClientTrafficCell from '@/components/clients/ClientTrafficCell';
import ClientSpeedTag, { isActiveSpeed } from '@/components/clients/ClientSpeedTag';
import ClientCardComment from '@/components/clients/ClientCardComment';
import AppSidebar from '@/layouts/AppSidebar';
import { PageHeader } from '@/components/ui';
import { IntlUtil, SizeFormatter } from '@/utils';
import { setMessageInstance } from '@/utils/messageBus';
import { LazyMount } from '@/components/utility';
import {
  SPEED_COLUMN_WIDTH,
  SPEED_TAG_CLASS_NAME,
  SPEED_TAG_STYLE,
} from '@/components/utility/speedTagStyle';
const ClientFormModal = lazy(() => import('./ClientFormModal'));
const ClientInfoModal = lazy(() => import('./ClientInfoModal'));
const ClientQrModal = lazy(() => import('./ClientQrModal'));
const ClientBulkAddModal = lazy(() => import('./ClientBulkAddModal'));
const ClientBulkAdjustModal = lazy(() => import('./ClientBulkAdjustModal'));
const FilterDrawer = lazy(() => import('./FilterDrawer'));
const BulkAttachInboundsModal = lazy(() => import('./BulkAttachInboundsModal'));
const BulkDetachInboundsModal = lazy(() => import('./BulkDetachInboundsModal'));
const TextModal = lazy(() => import('@/components/feedback/TextModal'));
const PromptModal = lazy(() => import('@/components/feedback/PromptModal'));
import { ClientInboundChips, ClientRowActions } from './RowCells';
import { emptyFilters, activeFilterCount } from './filters';
import { withPersonRows } from './personRows';
import type { ClientRow, PersonLine } from './personRows';
import { useSplitPerson } from './useSplitPerson';
import type { ClientFilters } from './filters';
import './ClientsPage.css';

const FILTER_STATE_KEY = 'clientsFilterState';
const DEFAULT_TABLE_PAGE_SIZE = 25;
const FILTER_TOOLS_MIN_CLIENTS = 10;

// The server sends exact counters but caps the email arrays behind them, so a
// panel with thousands of depleted clients neither ships nor renders them all.
// The trailing chip reports what the popover left out.
function ClientEmailList({ emails, total }: { emails: string[]; total: number }) {
  const hidden = total - emails.length;
  return (
    <div className="client-email-list">
      {emails.map((e) => (
        <div key={e}>{e}</div>
      ))}
      {hidden > 0 && <div className="client-email-more">+{hidden}</div>}
    </div>
  );
}

interface SummaryStatProps {
  title: string;
  value: number;
  prefix: ReactNode;
  emails?: string[];
  selected?: boolean;
  onSelect: () => void;
}

function SummaryStat({ title, value, prefix, emails, selected, onSelect }: SummaryStatProps) {
  const stat = (
    <div
      role="button"
      tabIndex={0}
      aria-pressed={selected}
      className={selected ? 'summary-stat selected' : 'summary-stat'}
      onClick={onSelect}
      onKeyDown={activateOnKey(onSelect)}
    >
      <Statistic title={title} value={String(value)} prefix={prefix} />
    </div>
  );
  if (!emails) return stat;
  return (
    <Popover
      title={title}
      open={value ? undefined : false}
      content={<ClientEmailList emails={emails} total={value} />}
    >
      {stat}
    </Popover>
  );
}

type Bucket = 'active' | 'deactive' | 'depleted' | 'expiring';

interface PersistedFilterState {
  searchKey: string;
  filters: ClientFilters;
  // Renamed from `sort`, whose stored old default would keep everyone ungrouped.
  sortBy: string;
  pageSize: number | null;
}

const INBOUND_PROTOCOL_COLORS: Record<string, string> = {
  vless: 'blue',
};
const INBOUND_CHIP_LIMIT = 1;
// A shared empty array keeps the memoised chip cell from seeing a fresh prop for
// every unattached client on every render.
const EMPTY_INBOUND_IDS: number[] = [];

function readFilterState(): PersistedFilterState {
  try {
    const raw = JSON.parse(localStorage.getItem(FILTER_STATE_KEY) || '{}');
    const fromRaw = (raw.filters ?? {}) as Partial<ClientFilters>;
    return {
      searchKey: typeof raw.searchKey === 'string' ? raw.searchKey : '',
      filters: {
        ...emptyFilters(),
        ...fromRaw,
        buckets: Array.isArray(fromRaw.buckets) ? fromRaw.buckets : [],
        protocols: Array.isArray(fromRaw.protocols) ? fromRaw.protocols : [],
        inboundIds: Array.isArray(fromRaw.inboundIds) ? fromRaw.inboundIds : [],
      },
      sortBy: typeof raw.sortBy === 'string' ? raw.sortBy : '',
      pageSize: typeof raw.pageSize === 'number' && raw.pageSize > 0 ? raw.pageSize : null,
    };
  } catch {
    return { searchKey: '', filters: emptyFilters(), sortBy: '', pageSize: null };
  }
}

function gbToBytes(gb: number | undefined): number {
  if (!gb || gb <= 0) return 0;
  return Math.round(gb * 1024 * 1024 * 1024);
}

const SORT_OPTIONS: {
  value: string;
  column: string;
  order: 'ascend' | 'descend';
  labelKey: string;
}[] = [
  {
    value: 'owner:ascend',
    column: 'owner',
    order: 'ascend',
    labelKey: 'pages.clients.sortPerson',
  },
  {
    value: 'createdAt:ascend',
    column: 'createdAt',
    order: 'ascend',
    labelKey: 'pages.clients.sortOldest',
  },
  {
    value: 'createdAt:descend',
    column: 'createdAt',
    order: 'descend',
    labelKey: 'pages.clients.sortNewest',
  },
  {
    value: 'updatedAt:descend',
    column: 'updatedAt',
    order: 'descend',
    labelKey: 'pages.clients.sortRecentlyUpdated',
  },
  {
    value: 'lastOnline:descend',
    column: 'lastOnline',
    order: 'descend',
    labelKey: 'pages.clients.sortRecentlyOnline',
  },
  {
    value: 'email:ascend',
    column: 'email',
    order: 'ascend',
    labelKey: 'pages.clients.sortEmailAZ',
  },
  {
    value: 'email:descend',
    column: 'email',
    order: 'descend',
    labelKey: 'pages.clients.sortEmailZA',
  },
  {
    value: 'traffic:descend',
    column: 'traffic',
    order: 'descend',
    labelKey: 'pages.clients.sortMostTraffic',
  },
  {
    value: 'remaining:descend',
    column: 'remaining',
    order: 'descend',
    labelKey: 'pages.clients.sortHighestRemaining',
  },
  {
    value: 'expiryTime:ascend',
    column: 'expiryTime',
    order: 'ascend',
    labelKey: 'pages.clients.sortExpiringSoonest',
  },
];

const DEFAULT_SORT = SORT_OPTIONS[0];

function sortValueFor(column: string | null, order: 'ascend' | 'descend' | null): string {
  if (!column || !order) return DEFAULT_SORT.value;
  return `${column}:${order}`;
}

export default function ClientsPage() {
  const { t } = useTranslation();
  const { isDark, isUltra, antdThemeConfig } = useTheme();
  const { isMobile } = useMediaQuery();
  const [modal, modalContextHolder] = Modal.useModal();
  const [messageApi, messageContextHolder] = message.useMessage();
  useEffect(() => {
    setMessageInstance(messageApi);
  }, [messageApi]);

  const {
    clients,
    total,
    filtered,
    summary,
    query,
    setQuery,
    inbounds,
    onlines,
    transitioning,
    fetched,
    fetchError,
    expireDiff,
    trafficDiff,
    create,
    update,
    remove,
    bulkDelete,
    bulkAdjust,
    bulkEnable,
    bulkDisable,
    attach,
    bulkAttach,
    detach,
    bulkDetach,
    resetTraffic,
    resetAllTraffics,
    delDepleted,
    delOrphans,
    exportClients,
    importClients,
    setEnable,
    clientSpeed,
    applyTrafficEvent,
    applyClientStatsEvent,
    refresh,
    hydrate,
  } = useClients();

  useWebSocket({
    traffic: applyTrafficEvent,
    client_stats: applyClientStatsEvent,
  });

  const [togglingEmail, setTogglingEmail] = useState<string | null>(null);
  const [formOpen, setFormOpen] = useState(false);
  const [formMode, setFormMode] = useState<'add' | 'edit'>('add');
  const [editingClient, setEditingClient] = useState<ClientRecord | null>(null);
  const [editingAttachedIds, setEditingAttachedIds] = useState<number[]>([]);
  const [infoOpen, setInfoOpen] = useState(false);
  const [infoClient, setInfoClient] = useState<ClientRecord | null>(null);
  const [qrOpen, setQrOpen] = useState(false);
  const [qrClient, setQrClient] = useState<ClientRecord | null>(null);
  const [bulkAddOpen, setBulkAddOpen] = useState(false);
  const [bulkAdjustOpen, setBulkAdjustOpen] = useState(false);
  const [bulkAttachOpen, setBulkAttachOpen] = useState(false);
  const [bulkDetachOpen, setBulkDetachOpen] = useState(false);
  const [selectedRowKeys, setSelectedRowKeys] = useState<string[]>([]);

  const [textOpen, setTextOpen] = useState(false);
  const [textTitle, setTextTitle] = useState('');
  const [textContent, setTextContent] = useState('');
  const [textFileName, setTextFileName] = useState('');
  const [promptOpen, setPromptOpen] = useState(false);
  const [promptTitle, setPromptTitle] = useState('');
  const [promptOkText, setPromptOkText] = useState('');
  const [promptInitial, setPromptInitial] = useState('');
  const [promptLoading, setPromptLoading] = useState(false);
  const [promptHandler, setPromptHandler] = useState<
    ((value: string) => Promise<boolean | void> | boolean | void) | null
  >(null);

  const initial = readFilterState();
  const location = useLocation();
  const [searchParams] = useSearchParams();
  const searchParam = searchParams.get('search');
  const [searchKey, setSearchKey] = useState(
    searchParam !== null ? searchParam : initial.searchKey,
  );
  const [filters, setFilters] = useState<ClientFilters>(initial.filters);
  const [filterDrawerOpen, setFilterDrawerOpen] = useState(false);

  const initialSort = SORT_OPTIONS.find((o) => o.value === initial.sortBy) ?? DEFAULT_SORT;
  const [sortColumn, setSortColumn] = useState<string | null>(initialSort.column);
  const [sortOrder, setSortOrder] = useState<'ascend' | 'descend' | null>(initialSort.order);
  const [currentPage, setCurrentPage] = useState(1);
  const [pageSizeChoice, setPageSizeChoice] = useState<number | null>(initial.pageSize);
  const tablePageSize = pageSizeChoice ?? DEFAULT_TABLE_PAGE_SIZE;
  // debouncedSearch lags behind the input so we don't spam the server on every
  // keystroke; the search box still feels instant locally.
  const [debouncedSearch, setDebouncedSearch] = useState(searchKey);
  const [prevLocationKey, setPrevLocationKey] = useState(location.key);

  if (location.key !== prevLocationKey) {
    setPrevLocationKey(location.key);
    if (searchParam !== null) {
      setSearchKey(searchParam);
      setDebouncedSearch(searchParam);
    }
  }

  useEffect(() => {
    localStorage.setItem(
      FILTER_STATE_KEY,
      JSON.stringify({
        searchKey,
        filters,
        sortBy: sortValueFor(sortColumn, sortOrder),
        pageSize: pageSizeChoice,
      }),
    );
  }, [searchKey, filters, sortColumn, sortOrder, pageSizeChoice]);

  useEffect(() => {
    const handle = window.setTimeout(() => setDebouncedSearch(searchKey), 300);
    return () => window.clearTimeout(handle);
  }, [searchKey]);

  useEffect(() => {
    // Reset to page 1 whenever a filter or sort changes — otherwise an empty
    // result set on a high page number leaves the user staring at "no clients".
    setCurrentPage(1);
  }, [debouncedSearch, filters, sortColumn, sortOrder]);

  // Bulk actions must never reach a client the new search or filter hides.
  useEffect(() => {
    setSelectedRowKeys([]);
  }, [debouncedSearch, filters]);

  useEffect(() => {
    // The server returns an empty list for a page past the end, e.g. after a delete.
    if (!fetched || fetchError || transitioning) return;
    const lastPage = Math.max(1, Math.ceil(filtered / tablePageSize));
    if (currentPage > lastPage) setCurrentPage(lastPage);
  }, [fetched, fetchError, transitioning, filtered, tablePageSize, currentPage]);

  useEffect(() => {
    setQuery({
      page: currentPage,
      pageSize: tablePageSize,
      search: debouncedSearch,
      filter: filters.buckets.join(','),
      protocol: filters.protocols.join(','),
      inbound: filters.inboundIds.join(','),
      expiryFrom: filters.expiryFrom,
      expiryTo: filters.expiryTo,
      usageFrom: gbToBytes(filters.usageFromGB),
      usageTo: gbToBytes(filters.usageToGB),
      autoRenew: filters.autoRenew || undefined,
      hasComment: filters.hasComment || undefined,
      sort: sortColumn || undefined,
      order: sortOrder || undefined,
    });
  }, [setQuery, currentPage, tablePageSize, debouncedSearch, filters, sortColumn, sortOrder]);

  const activeCount = activeFilterCount(filters);
  const grouped = sortColumn === 'owner';
  const showFilterTools = total > FILTER_TOOLS_MIN_CLIENTS || activeCount > 0 || !grouped;

  // Row handlers take an email and look the row up here at call time. Keying
  // them on the record object instead would defeat the memoised cells: every
  // traffic push replaces the row object of every client whose counters moved,
  // so the memo would miss on exactly the rows that are busy. Reading through
  // the ref also means a modal opened mid-poll shows current usage.
  const rowsByEmail = useRef(new Map<string, ClientRecord>());
  rowsByEmail.current = useMemo(() => {
    const map = new Map<string, ClientRecord>();
    for (const c of clients) map.set(c.email, c);
    return map;
  }, [clients]);

  const onlineSet = useMemo(() => new Set(onlines || []), [onlines]);
  const inboundsById = useMemo(() => {
    const out: Record<number, InboundOption> = {};
    for (const ib of inbounds) out[ib.id] = ib;
    return out;
  }, [inbounds]);

  const protocolOptions = useMemo(() => {
    const values = new Set<string>(
      (inbounds || []).map((i) => i.protocol).filter((x): x is string => !!x),
    );
    return [...values].sort();
  }, [inbounds]);

  const isOnline = useCallback((email: string) => !!email && onlineSet.has(email), [onlineSet]);

  function inboundLabel(id: number) {
    const ib = inboundsById[id];
    return formatInboundLabel(ib?.tag, ib?.remark);
  }

  const clientBucket = useCallback(
    (row: ClientRecord | null | undefined): Bucket | null => {
      if (!row) return null;
      const traffic = row.traffic || {};
      const used = (traffic.up || 0) + (traffic.down || 0);
      const total = row.totalGB || 0;
      const now = Date.now();
      const expired = (row.expiryTime ?? 0) > 0 && (row.expiryTime ?? 0) <= now;
      const exhausted = total > 0 && used >= total;
      if (expired || exhausted) return 'depleted';
      if (!row.enable) return 'deactive';
      const nearExpiry =
        (row.expiryTime ?? 0) > 0 && (row.expiryTime ?? 0) - now < (expireDiff || 0);
      const nearLimit = total > 0 && total - used < (trafficDiff || 0);
      if (nearExpiry || nearLimit) return 'expiring';
      return 'active';
    },
    [expireDiff, trafficDiff],
  );

  function bucketBadgeStatus(bucket: Bucket | null): 'success' | 'warning' | 'error' | 'default' {
    switch (bucket) {
      case 'depleted':
        return 'error';
      case 'expiring':
        return 'warning';
      case 'active':
        return 'success';
      default:
        return 'default';
    }
  }

  // The list page renders rows the server already sorted, filtered, and
  // paginated. Local filtering is gone — keep the variable name so the rest
  // of the file (table dataSource, mobile cards, select-all) doesn't need
  // a rename.
  const filteredClients = clients;

  const split = useSplitPerson(query, clients, filtered, grouped && !transitioning);
  const hidesDevices = activeCount > 0 || debouncedSearch.trim().length > 0;
  const rows = useMemo<ClientRow[]>(
    () =>
      grouped
        ? withPersonRows(clients, {
            fromPrevious: split.fromPrevious,
            toNext: split.toNext,
            isConnected: hidesDevices ? undefined : (c) => !!c.enable && isOnline(c.email),
          })
        : clients,
    [grouped, clients, split.fromPrevious, split.toNext, hidesDevices, isOnline],
  );

  function personLine(person: PersonLine) {
    return (
      <div className="person-row">
        <span>{person.name}</span>
        {person.connected !== undefined && (
          <span className="person-note">
            {t('pages.clients.connectedOf', { count: person.connected, total: person.devices })}
          </span>
        )}
        {person.fromPrevious && (
          <span className="person-note">{t('pages.clients.continuedFrom')}</span>
        )}
        {person.toNext && <span className="person-note">{t('pages.clients.continuesOn')}</span>}
      </div>
    );
  }

  function remainingLabel(row: ClientRecord) {
    const total = row.totalGB || 0;
    if (total <= 0) return '∞';
    const used = (row.traffic?.up || 0) + (row.traffic?.down || 0);
    const r = total - used;
    return r > 0 ? SizeFormatter.sizeFormat(r) : '0';
  }

  function remainingColor(row: ClientRecord): string {
    const total = row.totalGB || 0;
    if (total <= 0) return 'purple';
    const used = (row.traffic?.up || 0) + (row.traffic?.down || 0);
    const ratio = used / total;
    if (ratio >= 1) return 'red';
    if (ratio >= 0.85) return 'orange';
    return 'green';
  }

  function expiryLabel(row: ClientRecord) {
    if (!row.expiryTime) return '∞';
    if (row.expiryTime < 0) {
      const days = Math.round(row.expiryTime / -86400000);
      return `${t('pages.clients.delayedStart')}: ${days}d`;
    }
    return IntlUtil.formatDate(row.expiryTime);
  }

  function expiryRelative(row: ClientRecord) {
    if (!row.expiryTime) return '';
    if (row.expiryTime < 0) {
      const days = Math.round(row.expiryTime / -86400000);
      return `${days}d`;
    }
    return IntlUtil.formatRelativeTime(row.expiryTime);
  }

  function expiryColor(row: ClientRecord): string {
    if (!row.expiryTime) return 'purple';
    if (row.expiryTime < 0) return 'blue';
    const now = Date.now();
    if (row.expiryTime <= now) return 'red';
    if (row.expiryTime - now < 86400 * 1000 * 3) return 'orange';
    return 'green';
  }

  async function onToggleEnable(row: ClientRecord, next: boolean) {
    setTogglingEmail(row.email);
    try {
      const msg = await setEnable(row, next);
      if (!msg?.success) {
        messageApi.error(msg?.msg || t('somethingWentWrong'));
      }
    } finally {
      setTogglingEmail(null);
    }
  }

  function onAdd() {
    setFormMode('add');
    setEditingClient(null);
    setEditingAttachedIds([]);
    setFormOpen(true);
  }

  const onEdit = useCallback(
    async (email: string) => {
      const row = rowsByEmail.current.get(email);
      if (!row) return;
      // The paged row lacks fields Save writes back, so never edit from it alone.
      // HttpUtil has already shown the error when the fetch fails.
      const full = await hydrate(row.email);
      if (!full) return;
      setFormMode('edit');
      setEditingClient({ ...row, ...full.client });
      const ids = full.inboundIds ?? (Array.isArray(row.inboundIds) ? row.inboundIds : []);
      setEditingAttachedIds([...ids]);
      setFormOpen(true);
    },
    [hydrate],
  );

  const onDelete = useCallback(
    (email: string) => {
      const row = rowsByEmail.current.get(email);
      if (!row) return;
      modal.confirm({
        title: t('pages.clients.deleteConfirmTitle', { email: row.email }),
        content: t('pages.clients.deleteConfirmContent'),
        okText: t('delete'),
        okType: 'danger',
        cancelText: t('cancel'),
        onOk: async () => {
          const msg = await remove(row.email);
          if (!msg?.success) return;
          setSelectedRowKeys((prev) => prev.filter((key) => key !== row.email));
          messageApi.success(t('pages.clients.toasts.deleted'));
        },
      });
    },
    [modal, t, remove, messageApi],
  );

  const onResetTraffic = useCallback(
    (email: string) => {
      const row = rowsByEmail.current.get(email);
      if (!row?.email) {
        messageApi.warning(t('pages.clients.resetNotPossible'));
        return;
      }
      modal.confirm({
        title: `${t('pages.inbounds.resetTraffic')} — ${row.email}`,
        content: t('pages.inbounds.resetTrafficContent'),
        okText: t('reset'),
        cancelText: t('cancel'),
        onOk: async () => {
          const msg = await resetTraffic(row);
          if (msg?.success) messageApi.success(t('pages.clients.toasts.trafficReset'));
        },
      });
    },
    [modal, t, resetTraffic, messageApi],
  );

  const onShowInfo = useCallback(
    async (email: string) => {
      const row = rowsByEmail.current.get(email);
      if (!row) return;
      const full = await hydrate(row.email);
      setInfoClient(full ? { ...row, ...full.client, inboundIds: full.inboundIds } : row);
      setInfoOpen(true);
    },
    [hydrate],
  );

  const onShowQr = useCallback(
    async (email: string) => {
      const row = rowsByEmail.current.get(email);
      if (!row) return;
      const full = await hydrate(row.email);
      setQrClient(full ? { ...row, ...full.client, inboundIds: full.inboundIds } : row);
      setQrOpen(true);
    },
    [hydrate],
  );

  const [refreshing, setRefreshing] = useState(false);
  const onRefreshClick = useCallback(async () => {
    setRefreshing(true);
    try {
      await refresh();
    } finally {
      setRefreshing(false);
    }
  }, [refresh]);

  const openText = useCallback((opts: { title: string; content: string; fileName?: string }) => {
    setTextTitle(opts.title);
    setTextContent(opts.content);
    setTextFileName(opts.fileName || '');
    setTextOpen(true);
  }, []);

  const openPrompt = useCallback(
    (opts: {
      title: string;
      okText?: string;
      value?: string;
      confirm: (value: string) => Promise<boolean | void> | boolean | void;
    }) => {
      setPromptTitle(opts.title);
      setPromptOkText(opts.okText || t('confirm'));
      setPromptInitial(opts.value || '');
      setPromptHandler(() => opts.confirm);
      setPromptOpen(true);
    },
    [t],
  );

  const onPromptConfirm = useCallback(
    async (value: string) => {
      if (!promptHandler) {
        setPromptOpen(false);
        return;
      }
      setPromptLoading(true);
      try {
        const ok = await promptHandler(value);
        if (ok !== false) setPromptOpen(false);
      } finally {
        setPromptLoading(false);
      }
    },
    [promptHandler],
  );

  function onResetAllTraffics() {
    modal.confirm({
      title: t('pages.clients.resetAllTrafficsTitle'),
      content: t('pages.clients.resetAllTrafficsContent'),
      okText: t('reset'),
      okType: 'danger',
      cancelText: t('cancel'),
      onOk: async () => {
        const msg = await resetAllTraffics();
        if (msg?.success) messageApi.success(t('pages.clients.toasts.allTrafficsReset'));
      },
    });
  }

  function onDelDepleted() {
    modal.confirm({
      title: t('pages.clients.delDepletedConfirmTitle'),
      content: t('pages.clients.delDepletedConfirmContent'),
      okText: t('delete'),
      okType: 'danger',
      cancelText: t('cancel'),
      onOk: async () => {
        const msg = await delDepleted();
        if (msg?.success) {
          const deleted = msg.obj?.deleted ?? 0;
          messageApi.success(t('pages.clients.toasts.delDepleted', { count: deleted }));
        }
      },
    });
  }

  function onDeleteOrphans() {
    modal.confirm({
      title: t('pages.clients.delOrphansConfirmTitle'),
      content: t('pages.clients.delOrphansConfirmContent'),
      okText: t('delete'),
      okType: 'danger',
      cancelText: t('cancel'),
      onOk: async () => {
        const msg = await delOrphans();
        if (msg?.success) {
          const deleted = msg.obj?.deleted ?? 0;
          messageApi.success(t('pages.clients.toasts.delOrphans', { count: deleted }));
        }
      },
    });
  }

  async function onExportClients() {
    const items = await exportClients();
    if (!items) return;
    openText({
      title: t('pages.clients.exportClients'),
      content: JSON.stringify(items, null, 2),
      fileName: 'clients-export.json',
    });
  }

  function onImportClients() {
    openPrompt({
      title: t('pages.clients.importClients'),
      okText: t('pages.clients.import'),
      value: '',
      confirm: async (value) => {
        const msg = await importClients(value);
        if (!msg?.success) return false;
        const created = msg.obj?.created ?? 0;
        const skipped = msg.obj?.skipped ?? [];
        if (skipped.length === 0) {
          messageApi.success(t('pages.clients.toasts.imported', { count: created }));
        } else {
          const firstError = skipped[0]?.reason ?? '';
          messageApi.warning(
            firstError
              ? `${t('pages.clients.toasts.importedMixed', { ok: created, failed: skipped.length })} — ${firstError}`
              : t('pages.clients.toasts.importedMixed', { ok: created, failed: skipped.length }),
          );
        }
        return true;
      },
    });
  }

  function onBulkSetEnable(enable: boolean) {
    const emails = [...selectedRowKeys];
    if (emails.length === 0) return;
    modal.confirm({
      title: t(
        enable ? 'pages.clients.bulkEnableConfirmTitle' : 'pages.clients.bulkDisableConfirmTitle',
        { count: emails.length },
      ),
      content: t(
        enable
          ? 'pages.clients.bulkEnableConfirmContent'
          : 'pages.clients.bulkDisableConfirmContent',
      ),
      okText: t('confirm'),
      okType: enable ? 'primary' : 'danger',
      cancelText: t('cancel'),
      onOk: async () => {
        const msg = enable ? await bulkEnable(emails) : await bulkDisable(emails);
        setSelectedRowKeys([]);
        const changed = msg?.obj?.changed ?? 0;
        const skipped = msg?.obj?.skipped ?? [];
        const failed = skipped.length;
        const firstError = skipped[0]?.reason ?? msg?.msg ?? '';
        const okKey = enable
          ? 'pages.clients.toasts.bulkEnabled'
          : 'pages.clients.toasts.bulkDisabled';
        const mixedKey = enable
          ? 'pages.clients.toasts.bulkEnabledMixed'
          : 'pages.clients.toasts.bulkDisabledMixed';
        if (failed === 0 && msg?.success) {
          messageApi.success(t(okKey, { count: changed }));
        } else {
          messageApi.warning(
            firstError
              ? `${t(mixedKey, { ok: changed, failed })} — ${firstError}`
              : t(mixedKey, { ok: changed, failed }),
          );
        }
      },
    });
  }

  function onBulkDelete() {
    const emails = [...selectedRowKeys];
    if (emails.length === 0) return;
    modal.confirm({
      title: t('pages.clients.bulkDeleteConfirmTitle', { count: emails.length }),
      content: t('pages.clients.bulkDeleteConfirmContent'),
      okText: t('delete'),
      okType: 'danger',
      cancelText: t('cancel'),
      onOk: async () => {
        const msg = await bulkDelete(emails);
        setSelectedRowKeys([]);
        const ok = msg?.obj?.deleted ?? 0;
        const skipped = msg?.obj?.skipped ?? [];
        const failed = skipped.length;
        const firstError = skipped[0]?.reason ?? msg?.msg ?? '';
        if (failed === 0 && msg?.success) {
          messageApi.success(t('pages.clients.toasts.bulkDeleted', { count: ok }));
        } else {
          messageApi.warning(
            firstError
              ? `${t('pages.clients.toasts.bulkDeletedMixed', { ok, failed })} — ${firstError}`
              : t('pages.clients.toasts.bulkDeletedMixed', { ok, failed }),
          );
        }
      },
    });
  }

  const onSave = useCallback(
    async (
      payload: Record<string, unknown> | { client: Record<string, unknown>; inboundIds: number[] },
      meta:
        | { isEdit: false; email: string }
        | { isEdit: true; email: string; attach: number[]; detach: number[] },
    ) => {
      if (!meta.isEdit) {
        const createMsg = await create(payload);
        if (!createMsg?.success) return createMsg;
        return createMsg;
      }
      // Attach first: the update writes flow to the inbounds attached at that moment.
      if (Array.isArray(meta.attach) && meta.attach.length > 0) {
        const r = await attach(meta.email, meta.attach);
        if (!r?.success) return r;
      }
      const updateMsg = await update(meta.email, payload);
      if (!updateMsg?.success) {
        // A save reported as failed must not leave the client with new access.
        if (meta.attach.length > 0) await detach(meta.email, meta.attach);
        return updateMsg;
      }
      const rawEmail = (payload as { email?: unknown }).email;
      const emailKey =
        typeof rawEmail === 'string' && rawEmail.trim() ? rawEmail.trim() : meta.email;
      setSelectedRowKeys((prev) => prev.map((key) => (key === meta.email ? emailKey : key)));
      if (Array.isArray(meta.detach) && meta.detach.length > 0) {
        const r = await detach(emailKey, meta.detach);
        if (!r?.success) return r;
      }
      return updateMsg;
    },
    [create, update, attach, detach],
  );

  const pageClass = useMemo(() => {
    const classes = ['clients-page'];
    if (isDark) classes.push('is-dark');
    if (isUltra) classes.push('is-ultra');
    return classes.join(' ');
  }, [isDark, isUltra]);

  const columns = useMemo<ColumnsType<ClientRecord>>(
    () => [
      {
        title: t('pages.clients.actions'),
        key: 'actions',
        width: 90,
        render: (_v, record) => (
          <ClientRowActions
            email={record.email}
            onShowQr={onShowQr}
            onShowInfo={onShowInfo}
            onResetTraffic={onResetTraffic}
            onEdit={onEdit}
            onDelete={onDelete}
          />
        ),
      },
      {
        title: t('enabled'),
        key: 'enable',
        width: 80,
        render: (_v, record) => (
          <Switch
            checked={!!record.enable}
            size="small"
            loading={togglingEmail === record.email}
            aria-label={t('enabled')}
            onChange={(next) => onToggleEnable(record, next)}
          />
        ),
      },
      {
        title: t('pages.clients.online'),
        key: 'online',
        width: 90,
        render: (_v, record) => {
          const bucket = clientBucket(record);
          const lastOnline = record.traffic?.lastOnline ?? 0;
          const lastOnlineTitle = `${t('lastOnline')}: ${lastOnline > 0 ? IntlUtil.formatDate(lastOnline) : '-'}`;
          if (bucket === 'depleted')
            return (
              <Tooltip title={lastOnlineTitle}>
                <Tag color="red">{t('depleted')}</Tag>
              </Tooltip>
            );
          if (record.enable && isOnline(record.email))
            return (
              <Tag color="green" className="dot-tag">
                <span className="online-dot" />
                {t('pages.clients.online')}
              </Tag>
            );
          if (!record.enable) return <Tag>{t('disabled')}</Tag>;
          if (bucket === 'expiring') return <Tag color="orange">{t('depletingSoon')}</Tag>;
          return (
            <Tooltip title={lastOnlineTitle}>
              <Tag>{t('pages.clients.offline')}</Tag>
            </Tooltip>
          );
        },
      },
      ...(grouped
        ? []
        : [
            {
              title: t('pages.clients.person'),
              key: 'person',
              width: 200,
              render: (_v: unknown, record: ClientRecord) => record.ownerEmail || record.email,
            },
          ]),
      {
        title: t(grouped ? 'pages.clients.personOrDevice' : 'pages.clients.device'),
        key: 'email',
        width: 220,
        render: (_v, record) => (
          <div className={grouped && record.deviceName ? 'email-cell is-device' : 'email-cell'}>
            <span className="email">{record.deviceName || (grouped ? record.email : '—')}</span>
            {record.subId && (
              <span className="sub" title={record.subId}>
                {record.subId}
              </span>
            )}
            <ClientCardComment comment={record.comment} className="sub" />
          </div>
        ),
      },
      {
        title: t('pages.clients.attachedInbounds'),
        key: 'inboundIds',
        width: 170,
        render: (_v, record) => {
          return (
            <ClientInboundChips
              ids={record.inboundIds || EMPTY_INBOUND_IDS}
              inboundsById={inboundsById}
              protocolColors={INBOUND_PROTOCOL_COLORS}
              chipLimit={INBOUND_CHIP_LIMIT}
            />
          );
        },
      },
      {
        title: t('pages.clients.traffic'),
        key: 'traffic',
        align: 'right',
        width: 300,
        render: (_v, record) => (
          <ClientTrafficCell
            up={record.traffic?.up}
            down={record.traffic?.down}
            total={record.totalGB}
            enabled={record.enable}
            trafficDiff={trafficDiff}
          />
        ),
      },
      {
        title: t('pages.clients.speed'),
        key: 'speed',
        width: SPEED_COLUMN_WIDTH,
        align: 'right',
        render: (_v, record) => {
          const speed = clientSpeed[record.email];
          if (!isActiveSpeed(speed)) {
            return (
              <Tag color="default" className={SPEED_TAG_CLASS_NAME} style={SPEED_TAG_STYLE}>
                —
              </Tag>
            );
          }
          return <ClientSpeedTag speed={speed} tableCell />;
        },
      },
      {
        title: t('pages.clients.remaining'),
        key: 'remaining',
        align: 'right',
        width: 130,
        render: (_v, record) => <Tag color={remainingColor(record)}>{remainingLabel(record)}</Tag>,
      },
      {
        title: t('pages.clients.duration'),
        key: 'expiryTime',
        align: 'right',
        width: 130,
        render: (_v, record) => (
          <Tooltip title={expiryLabel(record)}>
            <Tag color={expiryColor(record)}>
              {record.expiryTime ? expiryRelative(record) : '∞'}
            </Tag>
          </Tooltip>
        ),
      },
    ],
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [
      t,
      togglingEmail,
      clientBucket,
      isOnline,
      inboundsById,
      filters,
      trafficDiff,
      clientSpeed,
      grouped,
    ],
  );

  // A person line leaves the columns before the name empty and spans the rest.
  const tableColumns = useMemo<ColumnsType<ClientRow>>(() => {
    const nameAt = columns.findIndex((c) => c.key === 'email');
    return columns.map((column, index) => ({
      ...column,
      onCell: (row: ClientRow) => {
        if (!row.personRow || index < nameAt) return {};
        return { colSpan: index === nameAt ? columns.length - nameAt : 0 };
      },
      render: (value: unknown, row: ClientRow, rowIndex: number) => {
        if (row.personRow) return index === nameAt ? personLine(row.personRow) : null;
        return (column as ColumnType<ClientRecord>).render?.(value, row, rowIndex);
      },
    }));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [columns]);

  const tablePagination = {
    current: currentPage,
    pageSize: tablePageSize,
    total: filtered,
    showSizeChanger: filtered > 10,
    pageSizeOptions: ['10', '25', '50', '100', '200'],
    hideOnSinglePage: filtered <= tablePageSize,
    showTotal: (n: number) => `${n}`,
  };

  function onPageChange(page: number, size: number) {
    setCurrentPage(page);
    if (size !== tablePageSize) setPageSizeChoice(size);
  }

  const rowSelection = {
    selectedRowKeys,
    preserveSelectedRowKeys: true,
    onChange: (keys: React.Key[]) => setSelectedRowKeys(keys as string[]),
    getCheckboxProps: (row: ClientRow) => ({ disabled: !!row.personRow }),
    renderCell: (_checked: boolean, row: ClientRow, _index: number, checkbox: ReactNode) =>
      row.personRow ? null : checkbox,
  };

  function toggleSelect(email: string, checked: boolean) {
    setSelectedRowKeys((prev) => {
      const next = new Set(prev);
      if (checked) next.add(email);
      else next.delete(email);
      return Array.from(next);
    });
  }

  function selectAll(checked: boolean) {
    const onPage = filteredClients.map((c) => c.email);
    setSelectedRowKeys((prev) =>
      checked
        ? Array.from(new Set([...prev, ...onPage]))
        : prev.filter((email) => !onPage.includes(email)),
    );
  }

  const selectedOnPage = filteredClients.filter((c) => selectedRowKeys.includes(c.email)).length;
  const allSelected = filteredClients.length > 0 && selectedOnPage === filteredClients.length;
  const someSelected = selectedOnPage > 0 && !allSelected;

  const isOnlyBucket = (bucket: string) =>
    filters.buckets.length === 1 && filters.buckets[0] === bucket;

  // Clicking the card that is already the sole status filter clears it again.
  function selectBucket(bucket: string | null) {
    const buckets = bucket && !isOnlyBucket(bucket) ? [bucket] : [];
    setFilters({ ...filters, buckets });
  }

  function clearOneFilter<K extends keyof ClientFilters>(key: K) {
    if (key === 'expiryFrom' || key === 'expiryTo') {
      setFilters({ ...filters, expiryFrom: undefined, expiryTo: undefined });
      return;
    }
    if (key === 'usageFromGB' || key === 'usageToGB') {
      setFilters({ ...filters, usageFromGB: undefined, usageToGB: undefined });
      return;
    }
    setFilters({ ...filters, [key]: emptyFilters()[key] });
  }

  return (
    <ConfigProvider theme={antdThemeConfig}>
      {messageContextHolder}
      {modalContextHolder}
      <Layout className={pageClass}>
        <AppSidebar />

        <Layout className="content-shell">
          <Layout.Content id="content-layout" className="content-area">
            <Spin spinning={!fetched} delay={200} description={t('loading')} size="large">
              {!fetched ? (
                <div className="loading-spacer" />
              ) : fetchError ? (
                <Result
                  status="error"
                  title={t('somethingWentWrong')}
                  subTitle={fetchError}
                  extra={
                    <Button type="primary" loading={refreshing} onClick={onRefreshClick}>
                      {t('refresh')}
                    </Button>
                  }
                />
              ) : (
                <Row gutter={[isMobile ? 8 : 16, isMobile ? 8 : 12]}>
                  <Col span={24}>
                    <PageHeader title={t('menu.clients')} />
                  </Col>
                  <Col span={24}>
                    <Card size="small" hoverable className="summary-card">
                      <Row gutter={[16, 12]}>
                        <Col xs={24} sm={8}>
                          <SummaryStat
                            title={t('clients')}
                            value={summary.total}
                            prefix={<TeamOutlined aria-hidden />}
                            onSelect={() => selectBucket(null)}
                          />
                        </Col>
                        <Col xs={24} sm={8}>
                          <SummaryStat
                            title={t('online')}
                            value={summary.onlineCount}
                            emails={summary.online}
                            prefix={<span className="dot dot-blue" />}
                            selected={isOnlyBucket('online')}
                            onSelect={() => selectBucket('online')}
                          />
                        </Col>
                        <Col xs={24} sm={8}>
                          <SummaryStat
                            title={t('disabled')}
                            value={summary.deactiveCount}
                            emails={summary.deactive}
                            prefix={<span className="dot dot-gray" />}
                            selected={isOnlyBucket('deactive')}
                            onSelect={() => selectBucket('deactive')}
                          />
                        </Col>
                      </Row>
                    </Card>
                  </Col>

                  <Col span={24}>
                    <Card
                      size="small"
                      hoverable
                      title={
                        <div className="card-toolbar">
                          {selectedRowKeys.length === 0 ? (
                            <Button
                              type="primary"
                              icon={<PlusOutlined aria-hidden />}
                              onClick={onAdd}
                              aria-label={t('pages.clients.addPerson')}
                            >
                              {!isMobile && t('pages.clients.addPerson')}
                            </Button>
                          ) : (
                            <Tag
                              color="blue"
                              closable
                              onClose={() => setSelectedRowKeys([])}
                              style={{ marginInlineEnd: 0, padding: '4px 8px', fontSize: 13 }}
                            >
                              {t('pages.clients.selectedCount', { count: selectedRowKeys.length })}
                            </Tag>
                          )}
                          <Dropdown
                            trigger={['click']}
                            placement="bottomRight"
                            menu={{
                              items:
                                selectedRowKeys.length > 0
                                  ? [
                                      {
                                        key: 'attach',
                                        icon: <UsergroupAddOutlined aria-hidden />,
                                        label: t('pages.clients.attach'),
                                        onClick: () => setBulkAttachOpen(true),
                                      },
                                      {
                                        key: 'detach',
                                        icon: <UsergroupDeleteOutlined aria-hidden />,
                                        label: t('pages.clients.detach'),
                                        danger: true,
                                        onClick: () => setBulkDetachOpen(true),
                                      },
                                      { type: 'divider' as const },
                                      {
                                        key: 'enable',
                                        icon: <CheckCircleOutlined aria-hidden />,
                                        label: t('pages.clients.enable'),
                                        onClick: () => onBulkSetEnable(true),
                                      },
                                      {
                                        key: 'disable',
                                        icon: <StopOutlined aria-hidden />,
                                        label: t('pages.clients.disable'),
                                        danger: true,
                                        onClick: () => onBulkSetEnable(false),
                                      },
                                      {
                                        key: 'adjust',
                                        icon: <ClockCircleOutlined aria-hidden />,
                                        label: t('pages.clients.adjust'),
                                        onClick: () => setBulkAdjustOpen(true),
                                      },
                                    ]
                                  : [
                                      {
                                        key: 'bulk',
                                        icon: <UsergroupAddOutlined aria-hidden />,
                                        label: t('pages.clients.bulk'),
                                        onClick: () => setBulkAddOpen(true),
                                      },
                                      {
                                        key: 'export',
                                        icon: <DownloadOutlined aria-hidden />,
                                        label: t('pages.clients.exportClients'),
                                        onClick: onExportClients,
                                      },
                                      {
                                        key: 'import',
                                        icon: <UploadOutlined aria-hidden />,
                                        label: t('pages.clients.importClients'),
                                        onClick: onImportClients,
                                      },
                                      {
                                        key: 'resetAll',
                                        icon: <RetweetOutlined aria-hidden />,
                                        label: t('pages.clients.resetAllTraffics'),
                                        onClick: onResetAllTraffics,
                                      },
                                      { type: 'divider' as const },
                                      {
                                        key: 'delDepleted',
                                        icon: <RestOutlined aria-hidden />,
                                        label: t('pages.clients.delDepleted'),
                                        danger: true,
                                        onClick: onDelDepleted,
                                      },
                                      {
                                        key: 'delOrphans',
                                        icon: <DisconnectOutlined aria-hidden />,
                                        label: t('pages.clients.delOrphans'),
                                        danger: true,
                                        onClick: onDeleteOrphans,
                                      },
                                    ],
                            }}
                          >
                            <Button icon={<MoreOutlined aria-hidden />} aria-label={t('more')}>
                              {!isMobile && t('more')}
                            </Button>
                          </Dropdown>
                          <Button
                            icon={<ApiOutlined aria-hidden />}
                            size={isMobile ? 'small' : 'middle'}
                            type={isOnlyBucket('online') ? 'primary' : 'default'}
                            aria-pressed={isOnlyBucket('online')}
                            aria-label={t('pages.clients.connectedOnly')}
                            onClick={() => selectBucket('online')}
                          >
                            {!isMobile && t('pages.clients.connectedOnly')}
                          </Button>
                          <Input
                            value={searchKey}
                            onChange={(e) => setSearchKey(e.target.value)}
                            placeholder={t('pages.clients.searchPlaceholder')}
                            allowClear
                            prefix={<SearchOutlined aria-hidden />}
                            size={isMobile ? 'small' : 'middle'}
                            style={{ maxWidth: 320 }}
                            aria-label={t('search')}
                          />
                          {showFilterTools && (
                            <>
                              <Badge count={activeCount} size="small" offset={[-4, 4]}>
                                <Button
                                  icon={<FilterOutlined aria-hidden />}
                                  size={isMobile ? 'small' : 'middle'}
                                  onClick={() => setFilterDrawerOpen(true)}
                                  type={activeCount > 0 ? 'primary' : 'default'}
                                  aria-label={t('filter')}
                                >
                                  {!isMobile && t('filter')}
                                </Button>
                              </Badge>
                              <Select
                                value={sortValueFor(sortColumn, sortOrder)}
                                aria-label={t('sort')}
                                size={isMobile ? 'small' : 'middle'}
                                suffix={<SortAscendingOutlined aria-hidden />}
                                style={{ minWidth: isMobile ? 130 : 200 }}
                                onChange={(value) => {
                                  const opt = SORT_OPTIONS.find((o) => o.value === value);
                                  setSortColumn(opt?.column ?? null);
                                  setSortOrder(opt?.order ?? null);
                                }}
                                options={SORT_OPTIONS.map((o) => ({
                                  value: o.value,
                                  label: t(o.labelKey),
                                }))}
                              />
                            </>
                          )}
                          {activeCount > 0 && (
                            <Button
                              size={isMobile ? 'small' : 'middle'}
                              onClick={() => setFilters(emptyFilters())}
                            >
                              {t('pages.clients.clearAllFilters')}
                            </Button>
                          )}
                          {(activeCount > 0 || debouncedSearch.trim().length > 0) && (
                            <span className="filter-count">
                              {t('pages.clients.showingCount', { shown: filtered, total })}
                            </span>
                          )}
                          {selectedRowKeys.length > 0 && (
                            <Button
                              danger
                              icon={<DeleteOutlined aria-hidden />}
                              onClick={onBulkDelete}
                              style={{ marginInlineStart: 'auto' }}
                              aria-label={t('delete')}
                            >
                              {!isMobile && t('delete')}
                            </Button>
                          )}
                        </div>
                      }
                    >
                      {activeCount > 0 && (
                        <div className="filter-chips">
                          {filters.buckets.map((b) => (
                            <Tag
                              key={`b-${b}`}
                              closable
                              onClose={() =>
                                setFilters({
                                  ...filters,
                                  buckets: filters.buckets.filter((x) => x !== b),
                                })
                              }
                            >
                              {bucketChipLabel(b, t)}
                            </Tag>
                          ))}
                          {filters.protocols.map((p) => (
                            <Tag
                              key={`p-${p}`}
                              closable
                              color="blue"
                              onClose={() =>
                                setFilters({
                                  ...filters,
                                  protocols: filters.protocols.filter((x) => x !== p),
                                })
                              }
                            >
                              {p}
                            </Tag>
                          ))}
                          {filters.inboundIds.map((id) => (
                            <Tag
                              key={`i-${id}`}
                              closable
                              color="cyan"
                              onClose={() =>
                                setFilters({
                                  ...filters,
                                  inboundIds: filters.inboundIds.filter((x) => x !== id),
                                })
                              }
                            >
                              {inboundLabel(id)}
                            </Tag>
                          ))}
                          {(filters.expiryFrom || filters.expiryTo) && (
                            <Tag
                              closable
                              color="purple"
                              onClose={() => clearOneFilter('expiryFrom')}
                            >
                              {t('pages.clients.expiryTime')}:{' '}
                              {filters.expiryFrom ? IntlUtil.formatDate(filters.expiryFrom) : '…'}
                              {' → '}
                              {filters.expiryTo ? IntlUtil.formatDate(filters.expiryTo) : '…'}
                            </Tag>
                          )}
                          {(filters.usageFromGB || filters.usageToGB) && (
                            <Tag
                              closable
                              color="orange"
                              onClose={() => clearOneFilter('usageFromGB')}
                            >
                              {t('pages.clients.traffic')}: {filters.usageFromGB ?? 0}
                              {filters.usageToGB ? `–${filters.usageToGB}` : '+'} GB
                            </Tag>
                          )}
                          {filters.autoRenew && (
                            <Tag closable color="gold" onClose={() => clearOneFilter('autoRenew')}>
                              {t('pages.clients.renew')}:{' '}
                              {filters.autoRenew === 'on' ? t('enabled') : t('disabled')}
                            </Tag>
                          )}
                          {filters.hasComment && (
                            <Tag closable onClose={() => clearOneFilter('hasComment')}>
                              {t('pages.clients.comment')}:{' '}
                              {filters.hasComment === 'yes'
                                ? t('pages.clients.has')
                                : t('pages.clients.hasNot')}
                            </Tag>
                          )}
                        </div>
                      )}

                      {!isMobile ? (
                        <>
                          <Table<ClientRow>
                            columns={tableColumns}
                            dataSource={rows}
                            loading={transitioning}
                            rowKey="email"
                            rowSelection={rowSelection}
                            // Person lines add rows, so the table must not cut the page itself.
                            pagination={false}
                            size="small"
                            scroll={{ x: 1200 }}
                            locale={{
                              emptyText: (
                                <div className="clients-empty">
                                  <TeamOutlined
                                    aria-hidden
                                    style={{ fontSize: 32, marginBottom: 8 }}
                                  />
                                  <div>{t('noData')}</div>
                                </div>
                              ),
                            }}
                          />
                          <Pagination
                            className="table-pagination"
                            size="small"
                            align="end"
                            {...tablePagination}
                            onChange={onPageChange}
                          />
                        </>
                      ) : (
                        <Spin spinning={transitioning}>
                          <div className="client-cards">
                            {filteredClients.length > 0 && (
                              <div className="card-bulk-bar">
                                <Checkbox
                                  checked={allSelected}
                                  indeterminate={someSelected}
                                  onChange={(e) => selectAll(e.target.checked)}
                                >
                                  {t('pages.clients.selectAll')}
                                </Checkbox>
                                {selectedRowKeys.length > 0 && (
                                  <span className="bulk-count">{selectedRowKeys.length}</span>
                                )}
                              </div>
                            )}
                            {filteredClients.length === 0 && (
                              <div className="card-empty">
                                <TeamOutlined aria-hidden style={{ fontSize: 28, opacity: 0.5 }} />
                                <div>{t('noData')}</div>
                              </div>
                            )}
                            {filteredClients.length > 0 && (
                              <div className="card-pagination">
                                <Pagination
                                  current={currentPage}
                                  pageSize={tablePageSize}
                                  total={filtered}
                                  showSizeChanger={filtered > 10}
                                  pageSizeOptions={['10', '25', '50', '100', '200']}
                                  hideOnSinglePage={filtered <= tablePageSize}
                                  size="small"
                                  showTotal={(n) => `${n}`}
                                  onChange={onPageChange}
                                />
                              </div>
                            )}
                            {rows.map((row) => {
                              if (row.personRow)
                                return <div key={row.email}>{personLine(row.personRow)}</div>;
                              const bucket = clientBucket(row);
                              return (
                                <div
                                  key={row.email}
                                  className={`client-card${selectedRowKeys.includes(row.email) ? ' is-selected' : ''}`}
                                >
                                  <div className="card-head">
                                    <Checkbox
                                      checked={selectedRowKeys.includes(row.email)}
                                      onChange={(e) => toggleSelect(row.email, e.target.checked)}
                                    />
                                    {row.enable && bucket !== 'depleted' && isOnline(row.email) ? (
                                      <span className="online-dot" style={{ marginInlineEnd: 0 }} />
                                    ) : (
                                      <Badge status={bucketBadgeStatus(bucket)} />
                                    )}
                                    <span className="tag-name">{row.deviceName || row.email}</span>
                                    {bucket === 'depleted' && (
                                      <Tag color="red" className="status-tag">
                                        {t('depleted')}
                                      </Tag>
                                    )}
                                    {bucket === 'expiring' && (
                                      <Tag color="orange" className="status-tag">
                                        {t('depletingSoon')}
                                      </Tag>
                                    )}
                                    <div className="card-actions">
                                      <Tooltip title={t('pages.clients.clientInfo')}>
                                        <InfoCircleOutlined
                                          className="row-action-trigger"
                                          role="button"
                                          tabIndex={0}
                                          aria-label={t('pages.clients.clientInfo')}
                                          onClick={() => onShowInfo(row.email)}
                                          onKeyDown={activateOnKey(() => onShowInfo(row.email))}
                                        />
                                      </Tooltip>
                                      <Switch
                                        checked={!!row.enable}
                                        size="small"
                                        loading={togglingEmail === row.email}
                                        aria-label={t('enabled')}
                                        onChange={(next) => onToggleEnable(row, next)}
                                      />
                                      <Dropdown
                                        trigger={['click']}
                                        placement="bottomRight"
                                        menu={{
                                          items: [
                                            {
                                              key: 'qr',
                                              label: (
                                                <>
                                                  <QrcodeOutlined aria-hidden />{' '}
                                                  {t('pages.clients.qrCode')}
                                                </>
                                              ),
                                              onClick: () => onShowQr(row.email),
                                            },
                                            {
                                              key: 'reset',
                                              label: (
                                                <>
                                                  <RetweetOutlined aria-hidden />{' '}
                                                  {t('pages.inbounds.resetTraffic')}
                                                </>
                                              ),
                                              onClick: () => onResetTraffic(row.email),
                                            },
                                            {
                                              key: 'edit',
                                              label: (
                                                <>
                                                  <EditOutlined aria-hidden /> {t('edit')}
                                                </>
                                              ),
                                              onClick: () => onEdit(row.email),
                                            },
                                            {
                                              key: 'delete',
                                              danger: true,
                                              label: (
                                                <>
                                                  <DeleteOutlined aria-hidden /> {t('delete')}
                                                </>
                                              ),
                                              onClick: () => onDelete(row.email),
                                            },
                                          ],
                                        }}
                                      >
                                        <Button
                                          type="text"
                                          size="small"
                                          className="row-action-trigger"
                                          icon={<MoreOutlined aria-hidden />}
                                          aria-label={t('more')}
                                        />
                                      </Dropdown>
                                    </div>
                                  </div>
                                  {!grouped && row.deviceName && (
                                    <div className="person-note">{row.ownerEmail}</div>
                                  )}
                                  <ClientCardComment comment={row.comment} />
                                  <ClientTrafficCell
                                    compact
                                    up={row.traffic?.up}
                                    down={row.traffic?.down}
                                    total={row.totalGB}
                                    enabled={row.enable}
                                    trafficDiff={trafficDiff}
                                  />
                                  {(() => {
                                    const speed = clientSpeed[row.email];
                                    if (!isActiveSpeed(speed)) return null;
                                    return (
                                      <div className="client-card-speed">
                                        <ClientSpeedTag speed={speed} />
                                      </div>
                                    );
                                  })()}
                                </div>
                              );
                            })}
                          </div>
                        </Spin>
                      )}
                    </Card>
                  </Col>
                </Row>
              )}
            </Spin>
          </Layout.Content>
        </Layout>

        <LazyMount when={formOpen}>
          <ClientFormModal
            open={formOpen}
            mode={formMode}
            client={editingClient}
            attachedIds={editingAttachedIds}
            inbounds={inbounds}
            save={onSave}
            resetTraffic={resetTraffic}
            onOpenChange={setFormOpen}
          />
        </LazyMount>
        <LazyMount when={infoOpen}>
          <ClientInfoModal
            open={infoOpen}
            client={infoClient}
            inboundsById={inboundsById}
            isOnline={infoClient ? isOnline(infoClient.email) : false}
            onOpenChange={setInfoOpen}
          />
        </LazyMount>
        <LazyMount when={qrOpen}>
          <ClientQrModal open={qrOpen} client={qrClient} onOpenChange={setQrOpen} />
        </LazyMount>
        <LazyMount when={bulkAddOpen}>
          <ClientBulkAddModal
            open={bulkAddOpen}
            inbounds={inbounds}
            onOpenChange={setBulkAddOpen}
            onSaved={() => setBulkAddOpen(false)}
          />
        </LazyMount>
        <LazyMount when={bulkAdjustOpen}>
          <ClientBulkAdjustModal
            open={bulkAdjustOpen}
            count={selectedRowKeys.length}
            onOpenChange={setBulkAdjustOpen}
            onSubmit={async (addDays, addBytes, flow) => {
              const msg = await bulkAdjust([...selectedRowKeys], addDays, addBytes, flow);
              if (msg?.success) {
                setSelectedRowKeys([]);
                return msg.obj ?? { adjusted: 0 };
              }
              return null;
            }}
          />
        </LazyMount>
        <LazyMount when={bulkAttachOpen}>
          <BulkAttachInboundsModal
            open={bulkAttachOpen}
            count={selectedRowKeys.length}
            inbounds={inbounds}
            onOpenChange={setBulkAttachOpen}
            onSubmit={async (inboundIds) => {
              const msg = await bulkAttach([...selectedRowKeys], inboundIds);
              if (msg?.success) {
                setSelectedRowKeys([]);
                return msg.obj ?? { attached: [], skipped: [], errors: [] };
              }
              return null;
            }}
          />
        </LazyMount>
        <LazyMount when={bulkDetachOpen}>
          <BulkDetachInboundsModal
            open={bulkDetachOpen}
            count={selectedRowKeys.length}
            inbounds={inbounds}
            onOpenChange={setBulkDetachOpen}
            onSubmit={async (inboundIds) => {
              const msg = await bulkDetach([...selectedRowKeys], inboundIds);
              if (msg?.success) {
                setSelectedRowKeys([]);
                return msg.obj ?? { detached: [], skipped: [], errors: [] };
              }
              return null;
            }}
          />
        </LazyMount>
        <LazyMount when={filterDrawerOpen}>
          <FilterDrawer
            open={filterDrawerOpen}
            onOpenChange={setFilterDrawerOpen}
            filters={filters}
            onChange={setFilters}
            inbounds={inbounds}
            protocols={protocolOptions}
          />
        </LazyMount>
        <LazyMount when={textOpen}>
          <TextModal
            open={textOpen}
            onClose={() => setTextOpen(false)}
            title={textTitle}
            content={textContent}
            fileName={textFileName}
            json
          />
        </LazyMount>
        <LazyMount when={promptOpen}>
          <PromptModal
            open={promptOpen}
            onClose={() => setPromptOpen(false)}
            title={promptTitle}
            okText={promptOkText}
            initialValue={promptInitial}
            loading={promptLoading}
            json
            onConfirm={onPromptConfirm}
          />
        </LazyMount>
      </Layout>
    </ConfigProvider>
  );
}

function bucketChipLabel(b: string, t: (k: string) => string): string {
  switch (b) {
    case 'active':
      return t('subscription.active');
    case 'expiring':
      return t('depletingSoon');
    case 'depleted':
      return t('depleted');
    case 'deactive':
      return t('disabled');
    case 'online':
      return t('online');
    default:
      return b;
  }
}

export type ThemeMode = "dark" | "light" | "system";

export interface AuthUser {
  user: string;
  groups: string[];
  permissions: string[];
  is_admin: boolean;
  csrf_token: string;
  created_at?: string;
  expires_at?: string;
}

export interface LoginResponse {
  ok: boolean;
  user: string;
  groups: string[];
  permissions: string[];
  is_admin: boolean;
  csrf_token: string;
  expires_at: string;
}

export interface SessionInfo {
  id: string;
  username: string;
  created_at: string;
  expires_at: string;
  current: boolean;
}

export interface SessionsResponse {
  sessions: SessionInfo[];
}

export interface ModuleInfo {
  id: string;
  version: string;
  name: string;
  icon: string;
  route: string;
  api_base: string;
  required_permission: string;
  order?: number;
}

export interface ModulesResponse {
  modules: ModuleInfo[];
}

export interface Logos {
  light?: string;
  dark?: string;
  favicon?: string;
}

export interface Branding {
  name: string;
  tagline?: string;
  logos: Logos;
  colors?: Record<string, string>;
  typography?: Record<string, string>;
  defaultTheme: ThemeMode;
  loginMessage?: string;
}

export interface NasEvent {
  id: number;
  type: string;
  module: string;
  permission?: string;
  at: string;
  data?: unknown;
}

export interface OkResponse {
  ok: boolean;
}

/* ---------- Network ---------- */

export interface IfaceRate {
  name: string;
  rx_bps: number;
  tx_bps: number;
  rx_pps: number;
  tx_pps: number;
}

export interface MemInfo {
  total: number;
  free: number;
  available: number;
  buffers: number;
  cached: number;
  swap_total: number;
  swap_free: number;
}

export interface NetworkSummary {
  generated: string;
  host: string;
  rx_bps: number;
  tx_bps: number;
  util_pct: number;
  capacity_bps: number;
  interfaces: IfaceRate[];
  smb_sessions: number;
  uptime_seconds: number;
  cpu_pct: number;
  memory: MemInfo;
  accounting: boolean;
  accounting_note?: string;
}

export interface NetworkPoint {
  ts: number;
  rx: number;
  tx: number;
  util_pct: number;
}

export interface NetworkHistory {
  range: string;
  points: NetworkPoint[];
}

/* ---------- Storage ---------- */

export interface Usage {
  total_bytes: number;
  free_bytes: number;
  avail_bytes: number;
  used_bytes: number;
  used_pct: number;
}

export interface RaidProgress {
  kind: string;
  pct: number;
}

export interface RaidMember {
  name: string;
  slot: number;
  state: string;
  device: string;
  size_bytes?: number;
  model?: string;
  serial?: string;
  vendor?: string;
  type?: string;
  temperature?: number;
  read_bps: number;
  write_bps: number;
  array_state: string;
}

export interface RaidArray {
  name: string;
  level: string;
  state: string;
  degraded?: boolean;
  online?: boolean;
  members: string[];
  member_details?: RaidMember[];
  expected: number;
  active: number;
  size_bytes?: number;
  device?: string;
  mount?: string;
  fstype?: string;
  usage?: Usage;
  progress?: RaidProgress;
}

export interface StorageDisk {
  name: string;
  device: string;
  model?: string;
  serial?: string;
  vendor?: string;
  size_bytes: number;
  rotational: boolean;
  type: string;
  temperature?: number;
  arrays: string[];
  array_state?: string;
  status: string;
  read_bps: number;
  write_bps: number;
}

export interface StorageShare {
  name: string;
  path: string;
  comment?: string;
  read_only: boolean;
  browseable: boolean;
  mount?: string;
  fstype?: string;
  online: boolean;
  usage?: Usage;
}

export interface StorageMember {
  array: string;
  name: string;
  read_bps: number;
  write_bps: number;
}

export interface StorageVolume {
  name: string;
  mount: string;
  device: string;
  fstype: string;
  usage: Usage;
  read_bps: number;
  write_bps: number;
  online: boolean;
  alert: boolean;
  raid?: string;
  raid_state?: string;
  progress?: RaidProgress;
}

export interface StorageSummary {
  generated: string;
  volumes: StorageVolume[];
  arrays: RaidArray[];
  disks?: StorageDisk[];
  shares?: StorageShare[];
  members: StorageMember[];
  system: Usage;
  alert_pct: number;
}

export interface StoragePoint {
  ts: number;
  vol: string;
  used_pct: number;
  read_bps: number;
  write_bps: number;
}

export interface StorageHistory {
  range: string;
  points: StoragePoint[];
}

/* ---------- Activity ---------- */

export interface ActivityEvent {
  id: number;
  ts: number;
  user: string;
  kind: string;
  action?: string;
  path: string;
  source: string;
  client?: string;
  detail?: string;
}

export interface ActivityEventsResponse {
  events: ActivityEvent[];
}

export interface ActivitySummary {
  window: string;
  counts: Record<string, number>;
  total?: number;
  by_user?: Record<string, number>;
  by_action?: Record<string, number>;
}

/* ---------- Files ---------- */

export interface FilesRoot {
  path: string;
  label?: string;
  sublabel?: string;
  raid?: string;
  proto?: string;
  dev?: string;
  network?: boolean;
  external?: boolean;
  read_only?: boolean;
  usage?: Usage;
}

export interface FilesRootsResponse {
  roots: FilesRoot[];
}

export interface RemovableVolume {
  name: string;
  device: string;
  size_bytes: number;
  fstype?: string;
  label?: string;
  uuid?: string;
  mountpoint?: string;
  mounted: boolean;
  usage?: Usage;
}

export interface RemovableDevice {
  name: string;
  device: string;
  model?: string;
  vendor?: string;
  serial?: string;
  size_bytes: number;
  mounted: boolean;
  mountpoint?: string;
  fstype?: string;
  label?: string;
  usage?: Usage;
  volumes: RemovableVolume[];
}

export interface RemovableDevicesResponse {
  devices: RemovableDevice[];
}

export interface FilesBrowseEntry {
  name: string;
  path: string;
  is_dir: boolean;
  size: number;
  modified: number;
  mime?: string;
  symlink?: boolean;
  label?: string;
  sublabel?: string;
  raid?: string;
  proto?: string;
  dev?: string;
  network?: boolean;
  external?: boolean;
  read_only?: boolean;
  usage?: Usage;
}

export interface FilesBrowseResponse {
  path: string;
  parent: string;
  root: string;
  entries: FilesBrowseEntry[];
}

export interface FilePathRequest {
  path: string;
  name?: string;
}

export interface FilesPathsRequest {
  path?: string;
  paths?: string[];
}

export interface FilesExtractResponse {
  ok: boolean;
  path: string;
}

export interface FilesDeleteResponse {
  ok: boolean;
  recycled?: string[];
}

export interface FilesTextResponse {
  path: string;
  content: string;
  truncated: boolean;
  size: number;
}

export interface FilesWriteResponse {
  ok: boolean;
  path: string;
  size: number;
}

export interface ShareLink {
  token: string;
  owner: string;
  path: string;
  label: string;
  n_items: number;
  total_bytes: number;
  created_at: number;
  expires_at: number;
  revoked_at: number;
}

export interface LinksResponse {
  links: ShareLink[];
}

export interface CreateLinkRequest {
  path: string;
  label: string;
  expires_in_hours: number;
}

export interface CreateLinkResponse {
  token: string;
  owner: string;
  path: string;
  label: string;
  n_items: number;
  total_bytes: number;
  created_at: number;
  expires_at: number;
  url: string;
}

/* ---------- Transfers ---------- */

export interface TransferJob {
  id: string;
  owner: string;
  source: string;
  dest: string;
  status: string;
  bwlimit_kbps: number;
  bytes_done: number;
  percent: number;
  error?: string;
  created_at: number;
  started_at: number;
  finished_at: number;
}

export interface TransferJobsResponse {
  jobs: TransferJob[];
}

export interface CreateTransferRequest {
  source: string;
  dest_dir: string;
  name: string;
  bwlimit_kbps: number;
}

export interface CreateJobResponse {
  ok: boolean;
  id: string;
  dest?: string;
}

/* ---------- Health ---------- */

export interface ModuleHealth {
  ok: boolean;
  module?: string;
  version?: string;
  rsync?: string;
  rsync_available?: boolean;
  source_roots?: string[];
  dest_roots?: string[];
  rclone?: string;
  rclone_available?: boolean;
  audit_log?: string;
}

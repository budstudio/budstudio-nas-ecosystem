/* ---------- Integrations: CloudSync (rclone) ---------- */

export interface ProviderDescriptor {
  id: string;
  name: string;
  description: string;
  available: boolean;
  oauth: boolean;
  scopes?: string[];
  note?: string;
}

export interface IntegrationConfig {
  provider: string;
  client_id: string;
  has_client_secret: boolean;
  configured: boolean;
  redirect_uri: string;
}

export interface OAuthAuthURLResponse {
  auth_url: string;
  state: string;
}

export type IntegrationOAuthMessage =
  | {
      type: "nas:integration-oauth-success";
      provider: string;
      accountId: string;
    }
  | {
      type: "nas:integration-oauth-error";
      provider: string;
      error: string;
    };

export interface AccountInfo {
  id: string;
  provider: string;
  email: string;
  display_name: string;
  avatar_url?: string;
  storage_limit: number;
  storage_usage: number;
  storage_in_trash: number;
  connected_at: string;
  last_synced_at?: string;
  last_error?: string;
}

export interface AboutInfo {
  email: string;
  display_name: string;
  avatar_url?: string;
  storage_limit: number;
  storage_usage: number;
  storage_in_trash: number;
}

export interface FolderInfo {
  name: string;
  path: string;
}

export type SyncDirection = "bidirectional" | "upload_only" | "download_only";
export type ConflictResolution = "keep_both" | "remote_wins" | "local_wins";
export type GoogleDocHandling = "ignore" | "export_office_pdf";
export type TaskStatus = "pending" | "running" | "paused" | "error";

export interface SyncTaskConfig {
  id: string;
  name: string;
  provider: string;
  account_id: string;
  local_root: string;
  remote_root: string;
  direction: SyncDirection;
  resolution: ConflictResolution;
  doc_handling: GoogleDocHandling;
  filter: "allow" | "deny";
  max_file_size: number;
  allow_patterns: string[];
  deny_patterns: string[];
  concurrency: number;
  debounce: number;
  status: TaskStatus;
  last_error?: string;
  created_at: string;
  updated_at: string;
  last_sync_at?: string;
}

export type SyncTaskInput = Pick<
  SyncTaskConfig,
  | "name"
  | "account_id"
  | "local_root"
  | "remote_root"
  | "direction"
  | "resolution"
  | "doc_handling"
  | "filter"
  | "max_file_size"
  | "allow_patterns"
  | "deny_patterns"
  | "concurrency"
  | "debounce"
>;

export interface SyncItem {
  id: string;
  task_id: string;
  local_rel_path: string;
  remote_id?: string;
  md5_checksum?: string;
  local_mtime: number;
  remote_mtime?: number;
  size?: number;
  status: string;
  updated_at: string;
}

export interface SyncLogEntry {
  id: number;
  task_id?: string;
  level: "info" | "warning" | "error";
  message: string;
  created_at: string;
}

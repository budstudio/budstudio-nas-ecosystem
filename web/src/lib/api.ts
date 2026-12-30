import type {
  ActivityEventsResponse,
  ActivitySummary,
  AuthUser,
  Branding,
  CreateJobResponse,
  CreateLinkRequest,
  CreateLinkResponse,
  CreateTransferRequest,
  FilePathRequest,
  FilesBrowseResponse,
  FilesDeleteResponse,
  FilesExtractResponse,
  FilesPathsRequest,
  FilesRootsResponse,
  FilesTextResponse,
  FilesWriteResponse,
  IntegrationJobsResponse,
  LinksResponse,
  LoginResponse,
  ModuleHealth,
  ModulesResponse,
  NetworkHistory,
  NetworkSummary,
  OkResponse,
  RemotesResponse,
  SessionsResponse,
  StorageHistory,
  StorageSummary,
  SyncRequest,
  TransferJobsResponse,
} from "@/types/api";
import { withBase } from "@/lib/base";

export class ApiError extends Error {
  readonly status: number;

  constructor(status: number, message: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
  }
}

let csrfToken = "";
let unauthorizedHandler: (() => void) | null = null;

export function setCsrfToken(token: string): void {
  csrfToken = token;
}

export function getCsrfToken(): string {
  return csrfToken;
}

/** Registers a callback fired when any authenticated endpoint answers 401. */
export function setUnauthorizedHandler(handler: (() => void) | null): void {
  unauthorizedHandler = handler;
}

type Method = "GET" | "POST" | "PUT" | "DELETE";

interface RequestOptions {
  method?: Method;
  body?: unknown;
  signal?: AbortSignal;
  /** Raw request body (used for branding asset uploads). */
  rawBody?: BodyInit;
  contentType?: string;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

async function parseErrorMessage(res: Response): Promise<string> {
  try {
    const raw: unknown = await res.json();
    if (isRecord(raw) && typeof raw.error === "string" && raw.error !== "") {
      return raw.error;
    }
  } catch {
    // Non-JSON error body: fall through to the status line.
  }
  return `Erro ${res.status}${res.statusText ? `: ${res.statusText}` : ""}`;
}

export function errorMessage(err: unknown): string {
  if (err instanceof ApiError) {
    if (err.status === 401) {
      return "Sessão expirada ou não autenticada.";
    }
    return err.message;
  }
  if (err instanceof Error) {
    return err.message;
  }
  return "Erro inesperado.";
}

export async function apiRequest<T>(path: string, options: RequestOptions = {}): Promise<T> {
  const method: Method = options.method ?? "GET";
  const headers: Record<string, string> = { Accept: "application/json" };
  let body: BodyInit | undefined;

  if (options.rawBody !== undefined) {
    body = options.rawBody;
    headers["Content-Type"] = options.contentType ?? "application/octet-stream";
  } else if (options.body !== undefined) {
    body = JSON.stringify(options.body);
    headers["Content-Type"] = "application/json";
  }

  if (method !== "GET" && csrfToken !== "") {
    headers["X-CSRF-Token"] = csrfToken;
  }

  const init: RequestInit = {
    method,
    headers,
    credentials: "same-origin",
    ...(body !== undefined ? { body } : {}),
    ...(options.signal !== undefined ? { signal: options.signal } : {}),
  };

  const res = await fetch(withBase(path), init);

  if (!res.ok) {
    const message = await parseErrorMessage(res);
    if (res.status === 401 && !path.startsWith("/api/auth/login")) {
      unauthorizedHandler?.();
    }
    throw new ApiError(res.status, message);
  }

  if (res.status === 204) {
    return undefined as T;
  }
  const raw: unknown = await res.json();
  return raw as T;
}

export function buildQuery(params: Record<string, string | number | boolean | undefined>): string {
  const search = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined || value === "" || value === false) {
      continue;
    }
    search.set(key, String(value));
  }
  const query = search.toString();
  return query === "" ? "" : `?${query}`;
}

export function brandingAssetUrl(ref: string): string {
  const encoded = ref
    .split("/")
    .filter((segment) => segment !== "")
    .map((segment) => encodeURIComponent(segment))
    .join("/");
  return withBase(`/api/branding/assets/${encoded}`);
}

export const api = {
  // Auth
  me: (signal?: AbortSignal) => apiRequest<AuthUser>("/api/auth/me", signal ? { signal } : {}),
  login: (username: string, password: string) =>
    apiRequest<LoginResponse>("/api/auth/login", { method: "POST", body: { username, password } }),
  logout: () => apiRequest<OkResponse>("/api/auth/logout", { method: "POST" }),

  // Sessions
  sessions: (all: boolean) => apiRequest<SessionsResponse>(`/api/sessions${buildQuery({ all: all ? "1" : undefined })}`),
  revokeSession: (id: string) => apiRequest<OkResponse>(`/api/sessions/${encodeURIComponent(id)}`, { method: "DELETE" }),

  // Modules & branding
  modules: (signal?: AbortSignal) =>
    apiRequest<ModulesResponse>("/api/modules", signal ? { signal } : {}),
  moduleHealth: (apiBase: string, signal?: AbortSignal) =>
    apiRequest<ModuleHealth>(`${apiBase}/healthz`, signal ? { signal } : {}),
  branding: (signal?: AbortSignal) => apiRequest<Branding>("/api/branding", signal ? { signal } : {}),
  updateBranding: (branding: Branding) =>
    apiRequest<{ ok: boolean; branding: Branding }>("/api/branding", { method: "PUT", body: branding }),
  uploadBrandingAsset: (name: string, file: Blob, contentType: string) => {
    const safeName = name
      .split("/")
      .filter((segment) => segment !== "")
      .map((segment) => encodeURIComponent(segment))
      .join("/");
    return apiRequest<{ ok: boolean; path: string }>(`/api/branding/assets/${safeName}`, {
      method: "PUT",
      rawBody: file,
      contentType,
    });
  },

  // Network
  networkSummary: (signal?: AbortSignal) =>
    apiRequest<NetworkSummary>("/api/network/summary", signal ? { signal } : {}),
  networkHistory: (range: string, signal?: AbortSignal) =>
    apiRequest<NetworkHistory>(`/api/network/history${buildQuery({ range })}`, signal ? { signal } : {}),

  // Storage
  storageSummary: (signal?: AbortSignal) =>
    apiRequest<StorageSummary>("/api/storage/summary", signal ? { signal } : {}),
  storageHistory: (range: string, vol?: string, signal?: AbortSignal) =>
    apiRequest<StorageHistory>(`/api/storage/history${buildQuery({ range, vol })}`, signal ? { signal } : {}),

  // Activity
  activityHealth: (signal?: AbortSignal) =>
    apiRequest<ModuleHealth>("/api/activity/healthz", signal ? { signal } : {}),
  activityEvents: (
    params: {
      limit?: number;
      all?: boolean;
      kind?: string;
      action?: string;
      user?: string;
      sinceHours?: number;
    },
    signal?: AbortSignal,
  ) =>
    apiRequest<ActivityEventsResponse>(
      `/api/activity/events${buildQuery({
        limit: params.limit,
        all: params.all ? "1" : undefined,
        kind: params.kind,
        action: params.action,
        user: params.user,
        since_hours: params.sinceHours,
      })}`,
      signal ? { signal } : {},
    ),
  activitySummary: (signal?: AbortSignal) =>
    apiRequest<ActivitySummary>("/api/activity/summary", signal ? { signal } : {}),

  // Files
  filesRoots: (signal?: AbortSignal) =>
    apiRequest<FilesRootsResponse>("/api/files/roots", signal ? { signal } : {}),
  filesBrowse: (path: string, signal?: AbortSignal) =>
    apiRequest<FilesBrowseResponse>(
      `/api/files/browse${buildQuery({ path })}`,
      signal ? { signal } : {},
    ),
  filesMkdir: (body: FilePathRequest) =>
    apiRequest<{ ok: boolean; path: string }>("/api/files/mkdir", { method: "POST", body }),
  filesRename: (body: FilePathRequest) =>
    apiRequest<{ ok: boolean; path: string }>("/api/files/rename", { method: "POST", body }),
  filesDelete: (body: FilesPathsRequest) =>
    apiRequest<FilesDeleteResponse>("/api/files/delete", { method: "POST", body }),
  filesCompress: (body: FilesPathsRequest) =>
    apiRequest<{ ok: boolean; path: string }>("/api/files/compress", { method: "POST", body }),
  filesExtract: (body: { path: string }) =>
    apiRequest<FilesExtractResponse>("/api/files/extract", { method: "POST", body }),
  filesCopy: (body: { paths: string[]; dest_dir: string }) =>
    apiRequest<{ ok: boolean; copied: string[] }>("/api/files/copy", { method: "POST", body }),
  filesMove: (body: { paths: string[]; dest_dir: string }) =>
    apiRequest<{ ok: boolean; moved: string[] }>("/api/files/move", { method: "POST", body }),
  filesWrite: (path: string, body: Blob, contentType: string) =>
    apiRequest<FilesWriteResponse>(`/api/files/write${buildQuery({ path })}`, {
      method: "POST",
      rawBody: body,
      contentType,
    }),
  filesText: (path: string, signal?: AbortSignal) =>
    apiRequest<FilesTextResponse>(
      `/api/files/text${buildQuery({ path })}`,
      signal ? { signal } : {},
    ),
  filesLinks: (params: { all?: boolean; includeRevoked?: boolean }, signal?: AbortSignal) =>
    apiRequest<LinksResponse>(
      `/api/files/links${buildQuery({
        all: params.all ? "1" : undefined,
        include_revoked: params.includeRevoked ? "1" : undefined,
      })}`,
      signal ? { signal } : {},
    ),
  filesCreateLink: (body: CreateLinkRequest) =>
    apiRequest<CreateLinkResponse>("/api/files/links", { method: "POST", body }),
  filesRevokeLink: (token: string) =>
    apiRequest<OkResponse>(`/api/files/links/${encodeURIComponent(token)}`, { method: "DELETE" }),

  // Transfers
  transfersHealth: (signal?: AbortSignal) =>
    apiRequest<ModuleHealth>("/api/transfers/healthz", signal ? { signal } : {}),
  transferJobs: (all: boolean, signal?: AbortSignal) =>
    apiRequest<TransferJobsResponse>(`/api/transfers/jobs${buildQuery({ all: all ? "1" : undefined })}`, signal ? { signal } : {}),
  transferHistory: (all: boolean, signal?: AbortSignal) =>
    apiRequest<TransferJobsResponse>(`/api/transfers/history${buildQuery({ all: all ? "1" : undefined })}`, signal ? { signal } : {}),
  transferCreate: (body: CreateTransferRequest) =>
    apiRequest<CreateJobResponse>("/api/transfers/jobs", { method: "POST", body }),
  transferCancel: (id: string) =>
    apiRequest<OkResponse>(`/api/transfers/jobs/${encodeURIComponent(id)}`, { method: "DELETE" }),

  // Integrations
  integrationsHealth: (signal?: AbortSignal) =>
    apiRequest<ModuleHealth>("/api/integrations/healthz", signal ? { signal } : {}),
  integrationRemotes: (signal?: AbortSignal) =>
    apiRequest<RemotesResponse>("/api/integrations/remotes", signal ? { signal } : {}),
  integrationJobs: (all: boolean, signal?: AbortSignal) =>
    apiRequest<IntegrationJobsResponse>(`/api/integrations/jobs${buildQuery({ all: all ? "1" : undefined })}`, signal ? { signal } : {}),
  integrationSync: (body: SyncRequest) =>
    apiRequest<CreateJobResponse>("/api/integrations/sync", { method: "POST", body }),
  integrationCancel: (id: string) =>
    apiRequest<OkResponse>(`/api/integrations/jobs/${encodeURIComponent(id)}`, { method: "DELETE" }),
};

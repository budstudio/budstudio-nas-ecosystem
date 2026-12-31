import { useCallback, useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiRequest, buildQuery } from "@/lib/api";
import { withBase } from "@/lib/base";
import type {
  AboutInfo,
  AccountInfo,
  FolderInfo,
  IntegrationConfig,
  IntegrationOAuthMessage,
  OAuthAuthURLResponse,
  ProviderDescriptor,
  SyncItem,
  SyncLogEntry,
  SyncTaskConfig,
  SyncTaskInput,
} from "@/types/integrations";

const BASE = "/api/integrations";

// --- Queries ---

export function useProviders() {
  return useQuery({
    queryKey: ["integrations", "providers"],
    queryFn: () =>
      apiRequest<{ providers: ProviderDescriptor[] }>(`${BASE}/providers`),
    staleTime: 5 * 60 * 1000,
  });
}

export function useIntegrationConfig(provider: string) {
  return useQuery({
    queryKey: ["integrations", "config", provider],
    queryFn: () =>
      apiRequest<IntegrationConfig>(`${BASE}/config${buildQuery({ provider })}`),
    enabled: provider !== "",
    staleTime: 30 * 1000,
  });
}

export function useAccounts() {
  return useQuery({
    queryKey: ["integrations", "accounts"],
    queryFn: () => apiRequest<{ accounts: AccountInfo[] }>(`${BASE}/accounts`),
    staleTime: 30 * 1000,
  });
}

export function useFolders(accountId: string, path: string) {
  return useQuery({
    queryKey: ["integrations", "folders", accountId, path],
    queryFn: () =>
      apiRequest<{ path: string; folders: FolderInfo[] }>(
        `${BASE}/accounts/${encodeURIComponent(accountId)}/folders${buildQuery({ path })}`,
      ),
    enabled: accountId !== "",
    staleTime: 60 * 1000,
  });
}

export function useTasks() {
  return useQuery({
    queryKey: ["integrations", "tasks"],
    queryFn: () => apiRequest<{ tasks: SyncTaskConfig[] }>(`${BASE}/tasks`),
    staleTime: 15 * 1000,
  });
}

export function useTaskItems(taskId: string) {
  return useQuery({
    queryKey: ["integrations", "tasks", taskId, "items"],
    queryFn: () =>
      apiRequest<{ items: SyncItem[] }>(
        `${BASE}/tasks/${encodeURIComponent(taskId)}/items`,
      ),
    enabled: taskId !== "",
    staleTime: 15 * 1000,
  });
}

export function useLogs(limit = 50, taskId = "") {
  return useQuery({
    queryKey: ["integrations", "logs", { limit, taskId }],
    queryFn: () =>
      apiRequest<{ logs: SyncLogEntry[] }>(
        `${BASE}/logs${buildQuery({ limit, task_id: taskId })}`,
      ),
    staleTime: 10 * 1000,
  });
}

// --- Mutations ---

export function useIntegrationMutations() {
  const queryClient = useQueryClient();
  const invalidate = (keys: string[]) => {
    for (const key of keys) {
      void queryClient.invalidateQueries({ queryKey: ["integrations", key] });
    }
  };

  const saveConfig = useMutation({
    mutationFn: (input: {
      provider: string;
      client_id: string;
      client_secret: string;
    }) =>
      apiRequest<{ ok: boolean }>(`${BASE}/config`, {
        method: "PUT",
        body: input,
      }),
    onSuccess: () => {
      invalidate(["config"]);
    },
  });

  const deleteAccount = useMutation({
    mutationFn: (accountId: string) =>
      apiRequest<{ ok: boolean }>(
        `${BASE}/accounts/${encodeURIComponent(accountId)}`,
        { method: "DELETE" },
      ),
    onSuccess: () => {
      invalidate(["accounts", "tasks"]);
    },
  });

  const refreshAbout = useMutation({
    mutationFn: (accountId: string) =>
      apiRequest<AboutInfo>(
        `${BASE}/accounts/${encodeURIComponent(accountId)}/about`,
      ),
    onSuccess: () => {
      invalidate(["accounts"]);
    },
  });

  const createTask = useMutation({
    mutationFn: (task: SyncTaskInput) =>
      apiRequest<SyncTaskConfig>(`${BASE}/tasks`, {
        method: "POST",
        body: task,
      }),
    onSuccess: () => {
      invalidate(["tasks", "logs"]);
    },
  });

  const updateTask = useMutation({
    mutationFn: ({ id, task }: { id: string; task: SyncTaskInput }) =>
      apiRequest<SyncTaskConfig>(`${BASE}/tasks/${encodeURIComponent(id)}`, {
        method: "PATCH",
        body: task,
      }),
    onSuccess: () => {
      invalidate(["tasks", "logs"]);
    },
  });

  const deleteTask = useMutation({
    mutationFn: (taskId: string) =>
      apiRequest<{ ok: boolean }>(
        `${BASE}/tasks/${encodeURIComponent(taskId)}`,
        { method: "DELETE" },
      ),
    onSuccess: () => {
      invalidate(["tasks", "logs"]);
    },
  });

  const triggerAction = useMutation({
    mutationFn: ({
      taskId,
      action,
    }: {
      taskId: string;
      action: "start" | "pause" | "sync_now";
    }) =>
      apiRequest<SyncTaskConfig>(
        `${BASE}/tasks/${encodeURIComponent(taskId)}/action`,
        { method: "POST", body: { action } },
      ),
    onSuccess: () => {
      invalidate(["tasks", "logs"]);
    },
  });

  return {
    saveConfig,
    deleteAccount,
    refreshAbout,
    createTask,
    updateTask,
    deleteTask,
    triggerAction,
  };
}

// --- OAuth popup flow ---

interface OAuthOptions {
  onSuccess?: (account: AccountInfo) => void;
  onError?: (message: string) => void;
}

export function useIntegrationOAuth(providerId: string, options: OAuthOptions = {}) {
  const [loading, setLoading] = useState(false);
  const popupRef = useRef<Window | null>(null);
  const closeTimerRef = useRef<number | null>(null);
  const optionsRef = useRef(options);
  optionsRef.current = options;
  const queryClient = useQueryClient();

  useEffect(() => {
    const onMessage = (event: MessageEvent) => {
      if (event.origin !== window.location.origin) return;
      let parsed: unknown = event.data;
      if (typeof parsed === "string") {
        try {
          parsed = JSON.parse(parsed) as unknown;
        } catch {
          return;
        }
      }
      if (typeof parsed !== "object" || parsed === null) return;
      if (!("type" in parsed) || typeof parsed.type !== "string") return;
      const message = parsed as IntegrationOAuthMessage;
      if ("provider" in message && message.provider !== providerId) return;

      if (message.type === "nas:integration-oauth-error") {
        setLoading(false);
        popupRef.current?.close();
        popupRef.current = null;
        optionsRef.current.onError?.(message.error);
        return;
      }
      if (message.type !== "nas:integration-oauth-success") return;

      const accountId = message.accountId;
      apiRequest<AccountInfo>(
        `${BASE}/accounts/${encodeURIComponent(accountId)}`,
      )
        .then((account) => {
          setLoading(false);
          void queryClient.invalidateQueries({
            queryKey: ["integrations", "accounts"],
          });
          optionsRef.current.onSuccess?.(account);
        })
        .catch((err: unknown) => {
          setLoading(false);
          optionsRef.current.onError?.(
            err instanceof Error ? err.message : "Falha ao carregar a conta",
          );
        })
        .finally(() => {
          popupRef.current?.close();
          popupRef.current = null;
        });
    };
    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  }, [providerId, queryClient]);

  useEffect(
    () => () => {
      if (closeTimerRef.current !== null) {
        window.clearInterval(closeTimerRef.current);
      }
      popupRef.current?.close();
    },
    [],
  );

  const start = useCallback(async () => {
    setLoading(true);
    const width = 540;
    const height = 700;
    const left = (window.screen.width - width) / 2;
    const top = (window.screen.height - height) / 2;
    // Open synchronously so the browser does not block the popup.
    const popup = window.open(
      "about:blank",
      "nas-integration-oauth",
      `width=${width},height=${height},left=${left},top=${top},menubar=no,toolbar=no,status=no`,
    );
    if (popup === null) {
      setLoading(false);
      optionsRef.current.onError?.("O navegador bloqueou a janela de autorização.");
      return;
    }
    popupRef.current = popup;
    if (closeTimerRef.current !== null) {
      window.clearInterval(closeTimerRef.current);
    }
    closeTimerRef.current = window.setInterval(() => {
      if (popup.closed) {
        if (closeTimerRef.current !== null) {
          window.clearInterval(closeTimerRef.current);
          closeTimerRef.current = null;
        }
        setLoading(false);
      }
    }, 600);

    try {
      const redirectURI = `${window.location.origin}${withBase(
        `/api/integrations/providers/${providerId}/callback`,
      )}`;
      const res = await apiRequest<OAuthAuthURLResponse>(
        `${BASE}/providers/${providerId}/auth-url`,
        { method: "POST", body: { redirect_uri: redirectURI } },
      );
      popup.location.href = res.auth_url;
    } catch (err: unknown) {
      popup.close();
      popupRef.current = null;
      setLoading(false);
      optionsRef.current.onError?.(
        err instanceof Error ? err.message : "Falha ao iniciar a autorização",
      );
    }
  }, [providerId]);

  return { start, loading };
}

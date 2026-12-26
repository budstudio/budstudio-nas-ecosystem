import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  type ReactNode,
} from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ApiError, api, setCsrfToken, setUnauthorizedHandler } from "@/lib/api";
import { can as permissionCan } from "@/lib/permissions";
import type { AuthUser } from "@/types/api";

const AUTH_QUERY_KEY = ["auth", "me"] as const;

interface AuthContextValue {
  user: AuthUser | null;
  isLoading: boolean;
  error: unknown;
  login: (username: string, password: string) => Promise<void>;
  logout: () => Promise<void>;
  can: (permission: string) => boolean;
  refetch: () => void;
}

const AuthContext = createContext<AuthContextValue | null>(null);

export function AuthProvider({ children }: { children: ReactNode }) {
  const queryClient = useQueryClient();

  const meQuery = useQuery<AuthUser | null>({
    queryKey: AUTH_QUERY_KEY,
    queryFn: async ({ signal }) => {
      try {
        return await api.me(signal);
      } catch (err) {
        if (err instanceof ApiError && err.status === 401) {
          return null;
        }
        throw err;
      }
    },
    retry: (failureCount, err) => {
      if (err instanceof ApiError && (err.status === 401 || err.status === 403)) {
        return false;
      }
      return failureCount < 2;
    },
  });

  const user = meQuery.data ?? null;

  useEffect(() => {
    if (meQuery.data !== null && meQuery.data !== undefined) {
      setCsrfToken(meQuery.data.csrf_token);
    }
  }, [meQuery.data]);

  useEffect(() => {
    setUnauthorizedHandler(() => {
      setCsrfToken("");
      queryClient.setQueryData<AuthUser | null>(AUTH_QUERY_KEY, null);
    });
    return () => {
      setUnauthorizedHandler(null);
    };
  }, [queryClient]);

  const login = useCallback(
    async (username: string, password: string) => {
      const res = await api.login(username, password);
      setCsrfToken(res.csrf_token);
      const next: AuthUser = {
        user: res.user,
        groups: res.groups,
        permissions: res.permissions,
        is_admin: res.is_admin,
        csrf_token: res.csrf_token,
        expires_at: res.expires_at,
      };
      queryClient.setQueryData<AuthUser | null>(AUTH_QUERY_KEY, next);
    },
    [queryClient],
  );

  const logout = useCallback(async () => {
    try {
      await api.logout();
    } catch {
      // Local state is cleared regardless; the cookie expires server-side.
    } finally {
      setCsrfToken("");
      queryClient.clear();
      queryClient.setQueryData<AuthUser | null>(AUTH_QUERY_KEY, null);
    }
  }, [queryClient]);

  const permissions = useMemo(() => meQuery.data?.permissions ?? [], [meQuery.data]);

  const can = useCallback((required: string) => permissionCan(permissions, required), [permissions]);

  const refetch = useCallback(() => {
    void meQuery.refetch();
  }, [meQuery]);

  const value = useMemo<AuthContextValue>(
    () => ({
      user,
      isLoading: meQuery.isPending,
      error: meQuery.error,
      login,
      logout,
      can,
      refetch,
    }),
    [user, meQuery.isPending, meQuery.error, login, logout, can, refetch],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

// eslint-disable-next-line react-refresh/only-export-components
export function useAuth(): AuthContextValue {
  const ctx = useContext(AuthContext);
  if (ctx === null) {
    throw new Error("useAuth must be used within AuthProvider");
  }
  return ctx;
}

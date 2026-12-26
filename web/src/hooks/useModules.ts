import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api";
import { useAuth } from "@/hooks/useAuth";
import type { ModuleInfo, ModulesResponse } from "@/types/api";

export const MODULES_QUERY_KEY = ["modules"] as const;

export function useModulesQuery() {
  const { user } = useAuth();
  return useQuery<ModulesResponse>({
    queryKey: MODULES_QUERY_KEY,
    queryFn: ({ signal }) => api.modules(signal),
    enabled: user !== null,
    staleTime: 60_000,
  });
}

export function sortModules(modules: readonly ModuleInfo[]): ModuleInfo[] {
  return [...modules].sort((a, b) => {
    const orderDiff = (a.order ?? 100) - (b.order ?? 100);
    if (orderDiff !== 0) {
      return orderDiff;
    }
    return a.name.localeCompare(b.name, "pt-BR");
  });
}

export function useModules(): ModuleInfo[] {
  const query = useModulesQuery();
  return useMemo(() => sortModules(query.data?.modules ?? []), [query.data]);
}

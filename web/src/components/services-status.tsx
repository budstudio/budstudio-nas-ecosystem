import { useQueries } from "@tanstack/react-query";
import { Activity, CircleCheck, CircleX, Loader2 } from "lucide-react";
import { Link } from "react-router-dom";
import { ModuleIcon } from "@/components/ModuleIcon";
import { Badge } from "@/components/ui/badge";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { EmptyState } from "@/components/ui/empty-state";
import { Skeleton } from "@/components/ui/skeleton";
import { api } from "@/lib/api";
import { useModulesQuery } from "@/hooks/useModules";

export function ServicesStatusCard() {
  const modulesQuery = useModulesQuery();
  const modules = modulesQuery.data?.modules ?? [];

  const healthQueries = useQueries({
    queries: modules.map((mod) => ({
      queryKey: ["module-health", mod.id],
      queryFn: ({ signal }: { signal: AbortSignal }) =>
        api.moduleHealth(mod.api_base, signal),
      staleTime: 30_000,
      refetchInterval: 60_000,
      retry: false,
    })),
  });

  const loading =
    modulesQuery.isPending ||
    healthQueries.some((query) => query.isPending);

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Activity className="h-4 w-4 text-muted-foreground" aria-hidden="true" />
          Serviços
        </CardTitle>
        <CardDescription>
          Saúde dos módulos registrados no nas-core
        </CardDescription>
      </CardHeader>
      <CardContent className="p-0">
        {loading ? (
          <div className="flex flex-col gap-2 p-5">
            <Skeleton className="h-9 w-full" />
            <Skeleton className="h-9 w-full" />
            <Skeleton className="h-9 w-full" />
            <Skeleton className="h-9 w-full" />
          </div>
        ) : modulesQuery.error !== null ? (
          <EmptyState
            title="Não foi possível listar os módulos"
            description="O nas-core não respondeu à lista de módulos."
          />
        ) : modules.length === 0 ? (
          <EmptyState
            title="Nenhum serviço disponível"
            description="Sua conta não possui permissão para nenhum módulo."
          />
        ) : (
          <ul className="divide-y divide-border/60">
            {modules.map((mod, index) => {
              const health = healthQueries[index];
              const ok = health?.data?.ok === true;
              const pending = health?.isPending === true;
              return (
                <li
                  key={mod.id}
                  className="flex items-center gap-3 px-5 py-3 text-sm"
                >
                  <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-muted text-muted-foreground [&_svg]:size-4">
                    <ModuleIcon name={mod.icon} />
                  </span>
                  <div className="min-w-0 flex-1">
                    <Link
                      to={mod.route}
                      className="truncate font-medium text-foreground underline-offset-4 hover:underline"
                    >
                      {mod.name}
                    </Link>
                    <p className="truncate font-mono text-[11px] text-muted-foreground">
                      {mod.api_base} · v{mod.version}
                    </p>
                  </div>
                  {pending ? (
                    <Badge variant="outline" className="gap-1.5">
                      <Loader2 className="size-3 animate-spin" aria-hidden="true" />
                      Verificando
                    </Badge>
                  ) : ok ? (
                    <Badge variant="secondary" className="gap-1.5">
                      <CircleCheck className="size-3 text-success" aria-hidden="true" />
                      Online
                    </Badge>
                  ) : (
                    <Badge variant="destructive" className="gap-1.5">
                      <CircleX className="size-3" aria-hidden="true" />
                      Offline
                    </Badge>
                  )}
                </li>
              );
            })}
          </ul>
        )}
      </CardContent>
    </Card>
  );
}

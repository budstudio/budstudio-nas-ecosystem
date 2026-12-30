import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { RefreshCw, ShieldCheck } from "lucide-react";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { EmptyState, ErrorState } from "@/components/ui/empty-state";
import { Field, Select } from "@/components/ui/form";
import { PageHeader } from "@/components/ui/page-header";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { useAuth } from "@/hooks/useAuth";
import { api, errorMessage } from "@/lib/api";
import { formatCount, formatDateTime, formatRelative } from "@/lib/format";
import { badgeVariant } from "@/lib/status";

const KIND_LABELS: Record<string, string> = {
  audit: "Auditoria",
  denied: "Negado",
  samba: "Samba",
  auth: "Acesso",
  config: "Configuração",
  files: "Arquivos",
  transfers: "Transferências",
  integrations: "Integrações",
};

function kindLabel(kind: string): string {
  return KIND_LABELS[kind] ?? kind;
}

function kindTone(kind: string): string {
  if (kind === "denied" || kind === "blocked" || kind === "failed") {
    return "danger";
  }
  if (kind === "samba" || kind === "files") {
    return "accent";
  }
  if (kind === "audit" || kind === "config") {
    return "neutral";
  }
  return "primary";
}

export default function ActivityPage() {
  const { user, can } = useAuth();
  const isAdmin = user?.is_admin ?? false;
  const canWrite = can("activity:write");
  const [kind, setKind] = useState("");
  const [allUsers, setAllUsers] = useState(false);
  const showAll = isAdmin && allUsers;

  const healthQuery = useQuery({
    queryKey: ["activity", "health"],
    queryFn: ({ signal }) => api.activityHealth(signal),
    staleTime: 60000,
  });

  const summaryQuery = useQuery({
    queryKey: ["activity", "summary"],
    queryFn: ({ signal }) => api.activitySummary(signal),
    refetchInterval: 30000,
  });

  const eventsQuery = useQuery({
    queryKey: ["activity", "events", { kind, all: showAll }],
    queryFn: ({ signal }) =>
      api.activityEvents({ limit: 200, all: showAll, kind }, signal),
    refetchInterval: 15000,
  });

  const counts = useMemo(() => {
    const entries = Object.entries(summaryQuery.data?.counts ?? {});
    return entries.sort((a, b) => b[1] - a[1]);
  }, [summaryQuery.data]);

  const events = eventsQuery.data?.events ?? [];
  const auditLog = healthQuery.data?.audit_log;

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        eyebrow="Auditoria"
        title="Atividade"
        description="Eventos do sistema, acessos SMB, ações do painel e atribuição por usuário"
        icon={<ShieldCheck className="h-5 w-5" aria-hidden="true" />}
        actions={
          <Button
            variant="secondary"
            size="sm"
            onClick={() => {
              void eventsQuery.refetch();
              void summaryQuery.refetch();
            }}
          >
            <RefreshCw className="h-3.5 w-3.5" aria-hidden="true" />
            Atualizar
          </Button>
        }
      />

      <Alert variant="default">
        <AlertTitle>Atribuição de usuários</AlertTitle>
        <AlertDescription>
          Os eventos vêm do auditd
          {auditLog !== undefined && auditLog !== "" ? (
            <>
              {" "}
              (
              <code className="rounded bg-muted px-1 py-0.5 font-mono text-xs">
                {auditLog}
              </code>
              )
            </>
          ) : null}{" "}
          e do Samba{" "}
          <code className="rounded bg-muted px-1 py-0.5 font-mono text-xs">
            full_audit
          </code>{" "}
          com atribuição por{" "}
          <code className="rounded bg-muted px-1 py-0.5 font-mono text-xs">
            %u
          </code>
          . Ações no painel (login, links, transferências, integrações e
          branding) também são registradas. Usuários comuns veem apenas os
          próprios eventos.
          {canWrite
            ? " Sua conta pode registrar eventos via POST /api/activity/events."
            : ""}
        </AlertDescription>
      </Alert>

      <section
        aria-label="Resumo de atividade"
        className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4"
      >
        {summaryQuery.isPending ? (
          <>
            <Skeleton className="h-24 w-full rounded-xl" />
            <Skeleton className="h-24 w-full rounded-xl" />
            <Skeleton className="h-24 w-full rounded-xl" />
            <Skeleton className="h-24 w-full rounded-xl" />
          </>
        ) : counts.length === 0 ? (
          <Card className="sm:col-span-2 xl:col-span-4">
            <EmptyState
              title="Nenhum evento nas últimas 24 horas"
              description="A contagem por tipo aparece aqui."
            />
          </Card>
        ) : (
          <>
            <Card className="p-6">
              <div className="flex items-start justify-between gap-3">
                <div>
                  <p className="font-mono text-xs font-medium uppercase text-muted-foreground">
                    Total
                  </p>
                  <p className="mt-1.5 text-[28px] font-semibold leading-8 tracking-[-0.03em] tabular-nums">
                    {formatCount(
                      summaryQuery.data?.total ??
                        counts.reduce((sum, [, n]) => sum + n, 0),
                    )}
                  </p>
                  <p className="mt-1 text-xs text-muted-foreground">
                    últimas 24 horas
                  </p>
                </div>
                <Badge variant="outline">24h</Badge>
              </div>
            </Card>
            {counts.map(([name, count]) => (
              <Card key={name} className="p-6">
                <div className="flex items-start justify-between gap-3">
                  <div>
                    <p className="font-mono text-xs font-medium uppercase text-muted-foreground">
                      {kindLabel(name)}
                    </p>
                    <p className="mt-1.5 text-[28px] font-semibold leading-8 tracking-[-0.03em] tabular-nums">
                      {formatCount(count)}
                    </p>
                    <p className="mt-1 text-xs text-muted-foreground">
                      últimas 24 horas
                    </p>
                  </div>
                  <Badge variant={badgeVariant(kindTone(name))}>
                    {name}
                  </Badge>
                </div>
              </Card>
            ))}
          </>
        )}
      </section>

      <Card>
        <CardHeader className="flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
          <div>
            <CardTitle>Eventos</CardTitle>
            <CardDescription>
              {showAll ? "Todos os usuários" : "Somente sua conta"} · últimos
              200 eventos
            </CardDescription>
          </div>
          <div className="flex flex-wrap items-end gap-3">
            <Field label="Tipo" htmlFor="activity-kind" className="w-44">
              <Select
                id="activity-kind"
                value={kind}
                onChange={(event) => {
                  setKind(event.target.value);
                }}
              >
                <option value="">Todos os tipos</option>
                <option value="samba">samba</option>
                <option value="files">files</option>
                <option value="auth">auth</option>
                <option value="transfers">transfers</option>
                <option value="integrations">integrations</option>
                <option value="config">config</option>
                <option value="audit">audit</option>
                <option value="denied">denied</option>
              </Select>
            </Field>
            {isAdmin ? (
              <label className="flex h-9 cursor-pointer items-center gap-2 text-sm text-muted-foreground">
                <input
                  type="checkbox"
                  className="h-4 w-4 accent-primary"
                  checked={allUsers}
                  onChange={(event) => {
                    setAllUsers(event.target.checked);
                  }}
                />
                Todos os usuários
              </label>
            ) : null}
          </div>
        </CardHeader>
        <CardContent className="p-0">
          {eventsQuery.error !== null ? (
            <div className="p-5">
              <ErrorState
                message={`Falha ao carregar eventos: ${errorMessage(eventsQuery.error)}`}
                onRetry={() => {
                  void eventsQuery.refetch();
                }}
              />
            </div>
          ) : eventsQuery.isPending ? (
            <div className="flex flex-col gap-2 p-5">
              <Skeleton className="h-8 w-full" />
              <Skeleton className="h-8 w-full" />
              <Skeleton className="h-8 w-full" />
              <Skeleton className="h-8 w-full" />
            </div>
          ) : events.length === 0 ? (
            <EmptyState
              title="Nenhum evento encontrado"
              description="Ajuste o filtro de tipo ou aguarde novos eventos do auditd/Samba."
            />
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Quando</TableHead>
                  <TableHead>Usuário</TableHead>
                  <TableHead>Ação</TableHead>
                  <TableHead>Tipo</TableHead>
                  <TableHead>Caminho / share</TableHead>
                  <TableHead>Cliente / origem</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {events.map((ev) => (
                  <TableRow key={ev.id}>
                    <TableCell className="tabular-nums">
                      <span title={formatDateTime(ev.ts)}>
                        {formatRelative(ev.ts)}
                      </span>
                      <span className="block text-[11px] text-muted-foreground">
                        {formatDateTime(ev.ts)}
                      </span>
                    </TableCell>
                    <TableCell className="font-medium">
                      {ev.user !== "" ? (
                        ev.user
                      ) : (
                        <span className="text-muted-foreground">—</span>
                      )}
                    </TableCell>
                    <TableCell>
                      <span className="font-mono text-xs">
                        {ev.action !== undefined && ev.action !== ""
                          ? ev.action
                          : "—"}
                      </span>
                      {ev.detail !== undefined &&
                      ev.detail !== "" &&
                      ev.detail !== ev.path ? (
                        <span
                          className="block max-w-[16rem] truncate text-[11px] text-muted-foreground"
                          title={ev.detail}
                        >
                          {ev.detail}
                        </span>
                      ) : null}
                    </TableCell>
                    <TableCell>
                      <Badge variant={badgeVariant(kindTone(ev.kind))}>
                        {kindLabel(ev.kind)}
                      </Badge>
                    </TableCell>
                    <TableCell
                      className="max-w-[22rem] truncate font-mono text-xs"
                      title={ev.path}
                    >
                      {ev.path !== "" ? (
                        ev.path
                      ) : (
                        <span className="text-muted-foreground">—</span>
                      )}
                    </TableCell>
                    <TableCell className="max-w-[16rem] text-xs">
                      {ev.client !== undefined && ev.client !== "" ? (
                        <span className="block font-mono">{ev.client}</span>
                      ) : null}
                      {ev.source !== "" ? (
                        <span className="block truncate font-mono text-[11px] text-muted-foreground">
                          {ev.source}
                        </span>
                      ) : ev.client === undefined || ev.client === "" ? (
                        <span className="text-muted-foreground">—</span>
                      ) : null}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </CardContent>
      </Card>
    </div>
  );
}

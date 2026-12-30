import { useMemo, useState, type FormEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  Cloud,
  CloudDownload,
  RefreshCw,
  XCircle,
  Loader2Icon,
} from "lucide-react";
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
import { ConfirmButton } from "@/components/ui/confirm-button";
import { EmptyState, ErrorState } from "@/components/ui/empty-state";
import { Field, Input, Select } from "@/components/ui/form";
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
import { formatBps, formatDateTime } from "@/lib/format";
import {
  isActiveStatus,
  transferStatusLabel,
  transferStatusTone,
} from "@/lib/transfers";
import type { SyncRequest } from "@/types/api";
import { badgeVariant } from "@/lib/status";
import { firstIssue, syncSchema } from "@/lib/validation";

function remoteSource(job: { remote: string; source: string }): string {
  return `${job.remote}:${job.source}`;
}

export default function IntegrationsPage() {
  const queryClient = useQueryClient();
  const { user, can } = useAuth();
  const isAdmin = user?.is_admin ?? false;
  const canWrite = can("integrations:write");

  const [remote, setRemote] = useState("");
  const [source, setSource] = useState("");
  const [destDir, setDestDir] = useState("");
  const [bwLimit, setBwLimit] = useState("");
  const [formError, setFormError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [allUsers, setAllUsers] = useState(false);
  const all = isAdmin && allUsers;

  const healthQuery = useQuery({
    queryKey: ["integrations", "health"],
    queryFn: ({ signal }) => api.integrationsHealth(signal),
    staleTime: 60_000,
  });

  const remotesQuery = useQuery({
    queryKey: ["integrations", "remotes"],
    queryFn: ({ signal }) => api.integrationRemotes(signal),
    staleTime: 60_000,
  });

  const jobsQuery = useQuery({
    queryKey: ["integrations", "jobs", all],
    queryFn: ({ signal }) => api.integrationJobs(all, signal),
    refetchInterval: 3000,
  });

  const syncMutation = useMutation({
    mutationFn: (body: SyncRequest) => api.integrationSync(body),
    onSuccess: (res) => {
      setNotice(`Sincronização enfileirada (${res.id}).`);
      setSource("");
      void queryClient.invalidateQueries({
        queryKey: ["integrations", "jobs"],
      });
    },
    onError: (err) => {
      setFormError(errorMessage(err));
    },
  });

  const cancelMutation = useMutation({
    mutationFn: (id: string) => api.integrationCancel(id),
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: ["integrations", "jobs"],
      });
    },
  });

  const remotes = useMemo(
    () => remotesQuery.data?.remotes ?? [],
    [remotesQuery.data],
  );
  const activeRemote = useMemo(() => {
    if (remote !== "" && remotes.includes(remote)) {
      return remote;
    }
    return remotes[0] ?? "";
  }, [remote, remotes]);

  const health = healthQuery.data;
  const jobs = jobsQuery.data?.jobs ?? [];
  const rcloneUnavailable =
    health?.rclone_available === false ||
    remotesQuery.data?.available === false;

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setFormError(null);
    setNotice(null);
    const check = syncSchema.safeParse({
      remote: activeRemote,
      source,
      dest_dir: destDir,
      bwlimit: bwLimit,
    });
    if (!check.success) {
      setFormError(firstIssue(check));
      return;
    }
    syncMutation.mutate({
      remote: check.data.remote,
      source: check.data.source,
      dest_dir: check.data.dest_dir,
      bwlimit_kbps: check.data.bwlimit,
    });
  };

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        eyebrow="Integrações externas"
        title="Integrações"
        description="Sincronizações rclone de nuvens e remotes externos para diretórios locais autorizados"
        icon={<Cloud className="h-5 w-5" aria-hidden="true" />}
        actions={
          <Button
            variant="secondary"
            size="sm"
            onClick={() => {
              void jobsQuery.refetch();
              void remotesQuery.refetch();
              void healthQuery.refetch();
            }}
          >
            <RefreshCw className="h-3.5 w-3.5" aria-hidden="true" />
            Atualizar
          </Button>
        }
      />

      {rcloneUnavailable ? (
        <Alert variant="default">
          <AlertTitle>rclone indisponível</AlertTitle>
          <AlertDescription>
            O binário{" "}
            <code className="rounded bg-muted px-1 py-0.5 font-mono text-xs">
              {health?.rclone ?? "rclone"}
            </code>{" "}
            não foi encontrado ou não lista remotes. Novas sincronizações
            falharão até que o rclone seja configurado no servidor.
          </AlertDescription>
        </Alert>
      ) : null}

      <div className="grid gap-6 xl:grid-cols-[minmax(0,22rem)_minmax(0,1fr)]">
        <Card className="self-start">
          <CardHeader>
            <CardTitle>Nova sincronização</CardTitle>
            <CardDescription>
              Remote rclone → diretório local existente
            </CardDescription>
          </CardHeader>
          <CardContent>
            {canWrite ? (
              <form
                onSubmit={handleSubmit}
                className="flex flex-col gap-4"
                noValidate
              >
                {formError !== null ? (
                  <Alert variant="destructive">
                    <AlertDescription>{formError}</AlertDescription>
                  </Alert>
                ) : null}
                {notice !== null ? (
                  <Alert variant="default">
                    <AlertDescription>{notice}</AlertDescription>
                  </Alert>
                ) : null}

                <Field
                  label="Remote"
                  htmlFor="integration-remote"
                  hint={
                    remotesQuery.isPending
                      ? "Carregando remotes…"
                      : remotes.length === 0
                        ? "Nenhum remote disponível em rclone listremotes."
                        : "Listado pelo rclone no servidor."
                  }
                >
                  {remotesQuery.isPending ? (
                    <Skeleton className="h-8 w-full rounded-2xl" />
                  ) : (
                    <Select
                      id="integration-remote"
                      value={activeRemote}
                      onChange={(event) => {
                        setRemote(event.target.value);
                      }}
                      disabled={syncMutation.isPending || remotes.length === 0}
                    >
                      {remotes.length === 0 ? (
                        <option value="">Nenhum remote</option>
                      ) : null}
                      {remotes.map((item) => (
                        <option key={item} value={item}>
                          {item}:
                        </option>
                      ))}
                    </Select>
                  )}
                </Field>

                <Field
                  label="Origem no remote"
                  htmlFor="integration-source"
                  hint="Caminho relativo dentro do remote, ex.: backups/fotos"
                >
                  <Input
                    id="integration-source"
                    value={source}
                    onChange={(event) => {
                      setSource(event.target.value);
                    }}
                    placeholder="backups/fotos"
                    className="font-mono text-xs"
                    spellCheck={false}
                    disabled={syncMutation.isPending}
                  />
                </Field>

                <Field
                  label="Diretório local de destino"
                  htmlFor="integration-dest"
                  hint="Caminho absoluto existente dentro das raízes de destino."
                >
                  <Input
                    id="integration-dest"
                    value={destDir}
                    onChange={(event) => {
                      setDestDir(event.target.value);
                    }}
                    placeholder="/srv/backup"
                    className="font-mono text-xs"
                    spellCheck={false}
                    disabled={syncMutation.isPending}
                  />
                </Field>

                <Field
                  label="Limite de banda (KiB/s)"
                  htmlFor="integration-bw"
                  hint="0 ou vazio = ilimitado · repassado ao rclone como --bwlimit"
                >
                  <Input
                    id="integration-bw"
                    type="number"
                    min={0}
                    max={1000000}
                    step={1}
                    value={bwLimit}
                    onChange={(event) => {
                      setBwLimit(event.target.value);
                    }}
                    placeholder="0"
                    disabled={syncMutation.isPending}
                  />
                </Field>

                <Button
                  type="submit"
                  className="w-full"
                  disabled={
                    syncMutation.isPending ||
                    rcloneUnavailable ||
                    activeRemote === ""
                  }
                >
                  {syncMutation.isPending ? (
                    <Loader2Icon className="animate-spin" aria-hidden="true" />
                  ) : null}
                  <CloudDownload className="h-4 w-4" aria-hidden="true" />
                  Iniciar sincronização
                </Button>
              </form>
            ) : (
              <EmptyState
                title="Permissão insuficiente"
                description="Sua conta não possui integrations:write para iniciar sincronizações."
              />
            )}
          </CardContent>
        </Card>

        <Card className="flex min-w-0 flex-col">
          <CardHeader className="flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
            <div>
              <CardTitle>Jobs de integração</CardTitle>
              <CardDescription>
                {all ? "Todos os usuários" : "Sua conta"} · atualizados a cada
                3s
              </CardDescription>
            </div>
            {isAdmin ? (
              <label className="flex cursor-pointer items-center gap-2 text-sm text-muted-foreground">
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
          </CardHeader>
          <CardContent className="flex flex-col gap-4">
            {jobsQuery.error !== null ? (
              <ErrorState
                message={`Falha ao carregar jobs: ${errorMessage(jobsQuery.error)}`}
                onRetry={() => {
                  void jobsQuery.refetch();
                }}
              />
            ) : jobsQuery.isPending ? (
              <>
                <Skeleton className="h-16 w-full" />
                <Skeleton className="h-16 w-full" />
                <Skeleton className="h-16 w-full" />
              </>
            ) : jobs.length === 0 ? (
              <EmptyState
                icon={<CloudDownload className="h-5 w-5" aria-hidden="true" />}
                title="Nenhuma sincronização"
                description="Os jobs rclone criados aqui aparecem com status, destino e erro."
              />
            ) : (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Status</TableHead>
                    <TableHead>Remote → origem</TableHead>
                    <TableHead>Destino</TableHead>
                    <TableHead className="text-right">Limite</TableHead>
                    <TableHead>Criado</TableHead>
                    <TableHead>Finalizado</TableHead>
                    <TableHead className="text-right">Ações</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {jobs.map((job) => {
                    const pending =
                      cancelMutation.isPending &&
                      cancelMutation.variables === job.id;
                    return (
                      <TableRow key={job.id}>
                        <TableCell>
                          <Badge
                            variant={badgeVariant(
                              transferStatusTone(job.status),
                            )}
                          >
                            {transferStatusLabel(job.status)}
                          </Badge>
                          <span className="mt-1 block font-mono text-[11px] text-muted-foreground">
                            {job.id}
                          </span>
                        </TableCell>
                        <TableCell className="max-w-[18rem]">
                          <p
                            className="truncate font-mono text-xs"
                            title={remoteSource(job)}
                          >
                            {remoteSource(job)}
                          </p>
                          {isAdmin ? (
                            <p className="truncate text-[11px] text-muted-foreground">
                              dono: {job.owner}
                            </p>
                          ) : null}
                          {job.error !== undefined && job.error !== "" ? (
                            <p
                              className="max-w-[18rem] truncate text-[11px] text-destructive"
                              title={job.error}
                            >
                              {job.error}
                            </p>
                          ) : null}
                        </TableCell>
                        <TableCell
                          className="max-w-[14rem] truncate font-mono text-xs"
                          title={job.dest}
                        >
                          {job.dest}
                        </TableCell>
                        <TableCell className="text-right tabular-nums">
                          {job.bwlimit_kbps > 0
                            ? formatBps(job.bwlimit_kbps * 1024)
                            : "ilimitado"}
                        </TableCell>
                        <TableCell className="text-xs tabular-nums">
                          {job.created_at > 0
                            ? formatDateTime(job.created_at)
                            : "—"}
                        </TableCell>
                        <TableCell className="text-xs tabular-nums">
                          {job.finished_at > 0
                            ? formatDateTime(job.finished_at)
                            : "—"}
                        </TableCell>
                        <TableCell className="text-right">
                          {canWrite && isActiveStatus(job.status) ? (
                            <ConfirmButton
                              size="sm"
                              variant="outline"
                              className="h-8"
                              confirmLabel="Cancelar?"
                              loading={pending}
                              onConfirm={() => {
                                cancelMutation.mutate(job.id);
                              }}
                            >
                              <XCircle
                                className="h-3.5 w-3.5"
                                aria-hidden="true"
                              />
                              Cancelar
                            </ConfirmButton>
                          ) : (
                            <span className="text-xs text-muted-foreground">
                              —
                            </span>
                          )}
                        </TableCell>
                      </TableRow>
                    );
                  })}
                </TableBody>
              </Table>
            )}
          </CardContent>
        </Card>
      </div>
    </div>
  );
}

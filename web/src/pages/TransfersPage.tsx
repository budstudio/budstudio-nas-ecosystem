import { useMemo, useState, type FormEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowLeftRight, ArrowRight, RefreshCw, XCircle } from "lucide-react";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { ConfirmButton } from "@/components/ui/confirm-button";
import { EmptyState, ErrorState } from "@/components/ui/empty-state";
import { Field, Input } from "@/components/ui/form";
import { PageHeader } from "@/components/ui/page-header";
import { Progress } from "@/components/ui/progress";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableWrap, Td, Th, Tr } from "@/components/ui/table";
import { useAuth } from "@/hooks/useAuth";
import { api, errorMessage } from "@/lib/api";
import { formatBps, formatBytes, formatDateTime, formatPercent } from "@/lib/format";
import { isActiveStatus, transferStatusLabel, transferStatusTone } from "@/lib/transfers";
import type { CreateTransferRequest, TransferJob } from "@/types/api";

function timestamp(unix: number): string {
  return unix > 0 ? formatDateTime(unix) : "—";
}

function JobSummary({ job }: { job: TransferJob }) {
  return (
    <div className="min-w-0">
      <p className="truncate font-mono text-xs text-foreground" title={job.source}>
        {job.source}
      </p>
      <p className="flex items-center gap-1.5 truncate font-mono text-xs text-muted" title={job.dest}>
        <ArrowRight className="h-3 w-3 shrink-0" aria-hidden="true" />
        {job.dest}
      </p>
    </div>
  );
}

export default function TransfersPage() {
  const queryClient = useQueryClient();
  const { user, can } = useAuth();
  const isAdmin = user?.is_admin ?? false;
  const canWrite = can("transfers:write");

  const [source, setSource] = useState("");
  const [destDir, setDestDir] = useState("");
  const [name, setName] = useState("");
  const [bwLimit, setBwLimit] = useState("");
  const [formError, setFormError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [allUsers, setAllUsers] = useState(false);
  const all = isAdmin && allUsers;

  const healthQuery = useQuery({
    queryKey: ["transfers", "health"],
    queryFn: ({ signal }) => api.transfersHealth(signal),
    staleTime: 60000,
  });

  const jobsQuery = useQuery({
    queryKey: ["transfers", "jobs", all],
    queryFn: ({ signal }) => api.transferJobs(all, signal),
    refetchInterval: 3000,
  });

  const historyQuery = useQuery({
    queryKey: ["transfers", "history", all],
    queryFn: ({ signal }) => api.transferHistory(all, signal),
    refetchInterval: 10000,
  });

  const createMutation = useMutation({
    mutationFn: (body: CreateTransferRequest) => api.transferCreate(body),
    onSuccess: (res) => {
      setNotice(
        res.dest !== undefined ? `Transferência enfileirada (${res.id}) para ${res.dest}.` : `Transferência enfileirada (${res.id}).`,
      );
      setName("");
      setSource("");
      void queryClient.invalidateQueries({ queryKey: ["transfers"] });
    },
    onError: (err) => {
      setFormError(errorMessage(err));
    },
  });

  const cancelMutation = useMutation({
    mutationFn: (id: string) => api.transferCancel(id),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["transfers"] });
    },
  });

  const jobs = jobsQuery.data?.jobs ?? [];
  const history = historyQuery.data?.jobs ?? [];
  const health = healthQuery.data;
  const sourceRoots = useMemo(() => health?.source_roots ?? [], [health]);
  const destRoots = useMemo(() => health?.dest_roots ?? [], [health]);

  const handleCreate = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setFormError(null);
    setNotice(null);
    const src = source.trim();
    const dest = destDir.trim();
    if (src === "" || dest === "") {
      setFormError("Informe origem e diretório de destino.");
      return;
    }
    let bw = 0;
    if (bwLimit.trim() !== "") {
      bw = Number(bwLimit);
      if (!Number.isInteger(bw) || bw < 0 || bw > 1_000_000) {
        setFormError("Limite de banda deve ser um inteiro entre 0 e 1.000.000 KiB/s (0 = ilimitado).");
        return;
      }
    }
    createMutation.mutate({ source: src, dest_dir: dest, name: name.trim(), bwlimit_kbps: bw });
  };

  const refreshAll = () => {
    void jobsQuery.refetch();
    void historyQuery.refetch();
    void healthQuery.refetch();
  };

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        eyebrow="Transferências"
        title="Transferências"
        description="Cópias rsync entre raízes locais com limite de banda, fila e histórico persistente"
        icon={<ArrowLeftRight className="h-5 w-5" aria-hidden="true" />}
        actions={
          <Button variant="secondary" size="sm" onClick={refreshAll}>
            <RefreshCw className="h-3.5 w-3.5" aria-hidden="true" />
            Atualizar
          </Button>
        }
      />

      {health !== undefined && health.rsync_available === false ? (
        <Alert tone="warning" title="rsync indisponível">
          O binário <code className="rounded bg-surface-2 px-1 py-0.5 font-mono text-xs">{health.rsync ?? "rsync"}</code> não
          foi encontrado no servidor. Novos jobs falharão até que o rsync seja instalado.
        </Alert>
      ) : null}

      <div className="grid gap-6 xl:grid-cols-[minmax(0,22rem)_minmax(0,1fr)]">
        <Card className="self-start">
          <CardHeader>
            <CardTitle>Nova transferência</CardTitle>
            <CardDescription>ORIGEM → DESTINO usando rsync com ionice/nice</CardDescription>
          </CardHeader>
          <CardContent>
            {canWrite ? (
              <form onSubmit={handleCreate} className="flex flex-col gap-4" noValidate>
                {formError !== null ? <Alert tone="danger">{formError}</Alert> : null}
                {notice !== null ? <Alert tone="success">{notice}</Alert> : null}

                <Field
                  label="Origem"
                  htmlFor="transfer-source"
                  hint={sourceRoots.length > 0 ? `Permitido: ${sourceRoots.join(", ")}` : "Caminho absoluto dentro das raízes de origem."}
                >
                  <Input
                    id="transfer-source"
                    value={source}
                    onChange={(event) => {
                      setSource(event.target.value);
                    }}
                    placeholder="/mnt/usb/fotos"
                    className="font-mono text-xs"
                    spellCheck={false}
                    disabled={createMutation.isPending}
                  />
                </Field>

                <Field
                  label="Diretório de destino"
                  htmlFor="transfer-dest"
                  hint={destRoots.length > 0 ? `Permitido: ${destRoots.join(", ")} · precisa existir` : "Diretório existente dentro das raízes de destino."}
                >
                  <Input
                    id="transfer-dest"
                    value={destDir}
                    onChange={(event) => {
                      setDestDir(event.target.value);
                    }}
                    placeholder="/srv/backup"
                    className="font-mono text-xs"
                    spellCheck={false}
                    disabled={createMutation.isPending}
                  />
                </Field>

                <Field label="Nome na origem (opcional)" htmlFor="transfer-name" hint="Vazio usa o nome base da origem.">
                  <Input
                    id="transfer-name"
                    value={name}
                    onChange={(event) => {
                      setName(event.target.value);
                    }}
                    placeholder="nome-da-pasta"
                    spellCheck={false}
                    disabled={createMutation.isPending}
                  />
                </Field>

                <Field
                  label="Limite de banda (KiB/s)"
                  htmlFor="transfer-bw"
                  hint="0 ou vazio = ilimitado · repassado ao rsync como --bwlimit"
                >
                  <Input
                    id="transfer-bw"
                    type="number"
                    min={0}
                    max={1000000}
                    step={1}
                    value={bwLimit}
                    onChange={(event) => {
                      setBwLimit(event.target.value);
                    }}
                    placeholder="0"
                    disabled={createMutation.isPending}
                  />
                </Field>

                <Button type="submit" loading={createMutation.isPending} className="w-full">
                  <ArrowLeftRight className="h-4 w-4" aria-hidden="true" />
                  Iniciar transferência
                </Button>
              </form>
            ) : (
              <EmptyState
                title="Permissão insuficiente"
                description="Sua conta não possui transfers:write para criar transferências."
              />
            )}
          </CardContent>
        </Card>

        <div className="flex min-w-0 flex-col gap-6">
          <Card>
            <CardHeader className="flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
              <div>
                <CardTitle>Em andamento</CardTitle>
                <CardDescription>Jobs na fila ou executando (atualiza a cada 3s)</CardDescription>
              </div>
              {isAdmin ? (
                <label className="flex cursor-pointer items-center gap-2 text-sm text-body">
                  <input
                    type="checkbox"
                    className="h-4 w-4 accent-[rgb(var(--accent))]"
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
                  <Skeleton className="h-20 w-full" />
                  <Skeleton className="h-20 w-full" />
                </>
              ) : jobs.length === 0 ? (
                <EmptyState title="Nenhuma transferência ativa" description="Jobs novos aparecem aqui até terminar." />
              ) : (
                jobs.map((job) => (
                  <div key={job.id} className="flex flex-col gap-3 rounded-xl border border-border bg-surface p-4 shadow-panel">
                    <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
                      <div className="flex min-w-0 flex-1 flex-col gap-1">
                        <div className="flex items-center gap-2">
                          <Badge tone={transferStatusTone(job.status)}>{transferStatusLabel(job.status)}</Badge>
                          <span className="font-mono text-[11px] text-muted">{job.id}</span>
                          {isAdmin ? <span className="text-xs text-muted">· {job.owner}</span> : null}
                        </div>
                        <JobSummary job={job} />
                      </div>
                      {canWrite && isActiveStatus(job.status) ? (
                        <ConfirmButton
                          size="sm"
                          variant="outline"
                          className="shrink-0"
                          confirmLabel="Cancelar job?"
                          loading={cancelMutation.isPending && cancelMutation.variables === job.id}
                          onConfirm={() => {
                            cancelMutation.mutate(job.id);
                          }}
                        >
                          <XCircle className="h-3.5 w-3.5" aria-hidden="true" />
                          Cancelar
                        </ConfirmButton>
                      ) : null}
                    </div>
                    <div className="flex flex-col gap-1.5">
                      <Progress value={job.percent} tone={job.status === "running" ? "accent" : "primary"} label={`Progresso de ${job.id}`} />
                      <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted">
                        <span className="tabular-nums">
                          {formatPercent(job.percent)} · {formatBytes(job.bytes_done)}
                        </span>
                        <span className="tabular-nums">
                          Limite: {job.bwlimit_kbps > 0 ? formatBps(job.bwlimit_kbps * 1024) : "ilimitado"}
                        </span>
                      </div>
                    </div>
                  </div>
                ))
              )}
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle>Histórico</CardTitle>
              <CardDescription>Jobs finalizados, falhos, cancelados ou interrompidos</CardDescription>
            </CardHeader>
            <CardContent className="p-0">
              {historyQuery.error !== null ? (
                <div className="p-5">
                  <ErrorState
                    message={`Falha ao carregar histórico: ${errorMessage(historyQuery.error)}`}
                    onRetry={() => {
                      void historyQuery.refetch();
                    }}
                  />
                </div>
              ) : historyQuery.isPending ? (
                <div className="flex flex-col gap-2 p-5">
                  <Skeleton className="h-8 w-full" />
                  <Skeleton className="h-8 w-full" />
                  <Skeleton className="h-8 w-full" />
                </div>
              ) : history.length === 0 ? (
                <EmptyState title="Nenhum job no histórico" description="Jobs concluídos, falhos ou cancelados aparecem aqui." />
              ) : (
                <TableWrap>
                  <Table>
                    <thead>
                      <tr>
                        <Th>Status</Th>
                        <Th>Origem → Destino</Th>
                        <Th className="text-right">Tamanho</Th>
                        <Th>Criado</Th>
                        <Th>Finalizado</Th>
                        <Th>Detalhe</Th>
                      </tr>
                    </thead>
                    <tbody>
                      {history.map((job) => (
                        <Tr key={job.id}>
                          <Td>
                            <Badge tone={transferStatusTone(job.status)}>{transferStatusLabel(job.status)}</Badge>
                          </Td>
                          <Td className="max-w-[22rem]">
                            <JobSummary job={job} />
                          </Td>
                          <Td className="text-right tabular-nums">{formatBytes(job.bytes_done)}</Td>
                          <Td className="text-xs tabular-nums">{timestamp(job.created_at)}</Td>
                          <Td className="text-xs tabular-nums">{timestamp(job.finished_at)}</Td>
                          <Td className="max-w-[14rem] truncate text-xs text-danger" title={job.error ?? ""}>
                            {job.error !== undefined && job.error !== "" ? job.error : <span className="text-muted">—</span>}
                          </Td>
                        </Tr>
                      ))}
                    </tbody>
                  </Table>
                </TableWrap>
              )}
            </CardContent>
          </Card>
        </div>
      </div>
    </div>
  );
}

import { useMemo, useState } from "react";
import {
  Activity,
  Cloud,
  FolderSync,
  Pause,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  Trash2,
} from "lucide-react";
import { toast } from "sonner";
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
import {
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
} from "@/components/ui/tabs";
import { CloudProviderCard } from "@/components/blocks/cloud-provider-card";
import { SyncTaskDialog } from "@/components/blocks/sync-task-dialog";
import { useAuth } from "@/hooks/useAuth";
import {
  useAccounts,
  useIntegrationMutations,
  useLogs,
  useProviders,
  useTasks,
} from "@/hooks/use-integrations";
import { formatDateTime } from "@/lib/format";
import type { SyncTaskConfig, TaskStatus } from "@/types/integrations";

type PageTab = "providers" | "sync" | "activity";

const directionLabels: Record<string, string> = {
  bidirectional: "Bidirecional",
  upload_only: "Somente envio",
  download_only: "Somente download",
};

const statusLabels: Record<TaskStatus, string> = {
  pending: "Pendente",
  running: "Executando",
  paused: "Pausada",
  error: "Erro",
};

function statusVariant(
  status: TaskStatus,
): "default" | "secondary" | "destructive" | "outline" {
  switch (status) {
    case "running":
      return "default";
    case "error":
      return "destructive";
    case "paused":
      return "outline";
    default:
      return "secondary";
  }
}

function StatusBadge({ status }: { status: TaskStatus }) {
  return (
    <Badge variant={statusVariant(status)}>
      {statusLabels[status] ?? status}
    </Badge>
  );
}

export default function IntegrationsPage() {
  const { can } = useAuth();
  const isAdmin = can("integrations:admin");
  const canWrite = can("integrations:write");

  const providersQuery = useProviders();
  const accountsQuery = useAccounts();
  const tasksQuery = useTasks();
  const logsQuery = useLogs(50);
  const { deleteTask, triggerAction } = useIntegrationMutations();

  const [tab, setTab] = useState<PageTab>("providers");
  const [dialogOpen, setDialogOpen] = useState(false);
  const [editingTask, setEditingTask] = useState<SyncTaskConfig | null>(null);

  const providers = providersQuery.data?.providers ?? [];
  const accounts = useMemo(
    () => accountsQuery.data?.accounts ?? [],
    [accountsQuery.data],
  );
  const tasks = useMemo(() => tasksQuery.data?.tasks ?? [], [tasksQuery.data]);
  const logs = useMemo(() => logsQuery.data?.logs ?? [], [logsQuery.data]);

  const openNewTask = () => {
    if (accounts.length === 0) {
      toast.error("Conecte uma conta Google Drive antes de criar uma sincronização.");
      return;
    }
    setEditingTask(null);
    setDialogOpen(true);
  };

  const runAction = (taskId: string, action: "start" | "pause" | "sync_now") => {
    triggerAction.mutate(
      { taskId, action },
      {
        onSuccess: () => {
          toast.success("Ação executada.");
        },
        onError: (err) => {
          toast.error(err instanceof Error ? err.message : "Falha na ação.");
        },
      },
    );
  };

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        eyebrow="Integrações / Nuvem"
        title="CloudSync"
        description="Configure serviços de nuvem e sincronizações executadas pelo rclone."
        icon={<FolderSync className="size-5" aria-hidden="true" />}
      />

      <Tabs
        value={tab}
        onValueChange={(value: string) => {
          if (value === "providers" || value === "sync" || value === "activity") {
            setTab(value);
          }
        }}
      >
        <TabsList>
          <TabsTrigger value="providers">
            <Cloud />
            Provedores
          </TabsTrigger>
          <TabsTrigger value="sync">
            <FolderSync />
            Sincronizações
          </TabsTrigger>
          <TabsTrigger value="activity">
            <Activity />
            Atividade
          </TabsTrigger>
        </TabsList>

        <TabsContent value="providers" className="flex flex-col gap-4">
          {providersQuery.isPending ? (
            <Card>
              <CardHeader>
                <Skeleton className="h-4 w-40" />
                <Skeleton className="h-3 w-64" />
              </CardHeader>
              <CardContent className="flex flex-col gap-2">
                <Skeleton className="h-8 w-full" />
                <Skeleton className="h-8 w-full" />
              </CardContent>
            </Card>
          ) : providersQuery.error !== null ? (
            <ErrorState
              message={
                providersQuery.error instanceof Error
                  ? providersQuery.error.message
                  : "Falha ao carregar os provedores."
              }
              onRetry={() => {
                void providersQuery.refetch();
              }}
            />
          ) : (
            providers.map((provider) => (
              <CloudProviderCard
                key={provider.id}
                provider={provider}
                accounts={accounts.filter(
                  (account) => account.provider === provider.id,
                )}
                isAdmin={isAdmin}
              />
            ))
          )}
        </TabsContent>

        <TabsContent value="sync" className="flex flex-col gap-4">
          <Card>
            <CardHeader>
              <div className="flex flex-wrap items-start justify-between gap-3">
                <div>
                  <CardTitle>Sincronizações</CardTitle>
                  <CardDescription>
                    Tarefas de sincronização entre pastas locais e a nuvem via
                    rclone.
                  </CardDescription>
                </div>
                {canWrite ? (
                  <Button type="button" onClick={openNewTask}>
                    <Plus />
                    Nova sincronização
                  </Button>
                ) : null}
              </div>
            </CardHeader>
            <CardContent>
              {tasksQuery.isPending ? (
                <div className="flex flex-col gap-2">
                  <Skeleton className="h-9 w-full" />
                  <Skeleton className="h-9 w-full" />
                  <Skeleton className="h-9 w-full" />
                </div>
              ) : tasksQuery.error !== null ? (
                <ErrorState
                  message={
                    tasksQuery.error instanceof Error
                      ? tasksQuery.error.message
                      : "Falha ao carregar as sincronizações."
                  }
                  onRetry={() => {
                    void tasksQuery.refetch();
                  }}
                />
              ) : tasks.length === 0 ? (
                <EmptyState
                  icon={<FolderSync />}
                  title="Nenhuma sincronização configurada"
                  description="Crie uma tarefa para manter uma pasta do NAS sincronizada com o Google Drive."
                  action={
                    canWrite ? (
                      <Button type="button" onClick={openNewTask}>
                        <Plus />
                        Nova sincronização
                      </Button>
                    ) : undefined
                  }
                />
              ) : (
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>Nome</TableHead>
                      <TableHead>Pasta local</TableHead>
                      <TableHead>Pasta remota</TableHead>
                      <TableHead>Direção</TableHead>
                      <TableHead>Status</TableHead>
                      <TableHead className="text-right">Ações</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {tasks.map((task) => {
                      const account = accounts.find(
                        (item) => item.id === task.account_id,
                      );
                      return (
                        <TableRow key={task.id}>
                          <TableCell>
                            <div className="flex flex-col">
                              <span className="font-medium text-foreground">
                                {task.name}
                              </span>
                              <span className="text-xs text-muted-foreground">
                                {account !== undefined
                                  ? account.display_name || account.email
                                  : task.account_id}
                              </span>
                            </div>
                          </TableCell>
                          <TableCell className="font-mono text-xs">
                            {task.local_root}
                          </TableCell>
                          <TableCell className="font-mono text-xs">
                            {task.remote_root === ""
                              ? "/ (raiz do Drive)"
                              : `/${task.remote_root}`}
                          </TableCell>
                          <TableCell className="text-xs">
                            {directionLabels[task.direction] ?? task.direction}
                          </TableCell>
                          <TableCell>
                            <div className="flex flex-col gap-1">
                              <StatusBadge status={task.status} />
                              {task.last_error !== undefined &&
                              task.last_error !== "" ? (
                                <span className="max-w-48 truncate text-xs text-destructive">
                                  {task.last_error}
                                </span>
                              ) : null}
                            </div>
                          </TableCell>
                          <TableCell>
                            <div className="flex items-center justify-end gap-1">
                              {canWrite ? (
                                <>
                                  {task.status === "running" ? (
                                    <Button
                                      type="button"
                                      size="icon-sm"
                                      variant="ghost"
                                      title="Pausar"
                                      onClick={() => {
                                        runAction(task.id, "pause");
                                      }}
                                    >
                                      <Pause />
                                    </Button>
                                  ) : (
                                    <Button
                                      type="button"
                                      size="icon-sm"
                                      variant="ghost"
                                      title="Iniciar"
                                      onClick={() => {
                                        runAction(task.id, "start");
                                      }}
                                    >
                                      <Play />
                                    </Button>
                                  )}
                                  <Button
                                    type="button"
                                    size="icon-sm"
                                    variant="ghost"
                                    title="Sincronizar agora"
                                    onClick={() => {
                                      runAction(task.id, "sync_now");
                                    }}
                                  >
                                    <RefreshCw />
                                  </Button>
                                  <Button
                                    type="button"
                                    size="icon-sm"
                                    variant="ghost"
                                    title="Editar"
                                    onClick={() => {
                                      setEditingTask(task);
                                      setDialogOpen(true);
                                    }}
                                  >
                                    <Pencil />
                                  </Button>
                                  <ConfirmButton
                                    onConfirm={() => {
                                      deleteTask.mutate(task.id, {
                                        onSuccess: () => {
                                          toast.success(
                                            "Sincronização removida.",
                                          );
                                        },
                                        onError: (err) => {
                                          toast.error(
                                            err instanceof Error
                                              ? err.message
                                              : "Falha ao remover.",
                                          );
                                        },
                                      });
                                    }}
                                    confirmLabel="Confirmar exclusão?"
                                    loading={deleteTask.isPending}
                                    size="icon-sm"
                                    variant="ghost"
                                    title="Excluir"
                                  >
                                    <Trash2 />
                                  </ConfirmButton>
                                </>
                              ) : null}
                            </div>
                          </TableCell>
                        </TableRow>
                      );
                    })}
                  </TableBody>
                </Table>
              )}
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="activity" className="flex flex-col gap-4">
          <Card>
            <CardHeader>
              <CardTitle>Atividade recente</CardTitle>
              <CardDescription>
                Últimos eventos e mensagens de sincronização.
              </CardDescription>
            </CardHeader>
            <CardContent>
              {logsQuery.isPending ? (
                <div className="flex flex-col gap-2">
                  <Skeleton className="h-6 w-full" />
                  <Skeleton className="h-6 w-full" />
                  <Skeleton className="h-6 w-full" />
                </div>
              ) : logsQuery.error !== null ? (
                <ErrorState
                  message={
                    logsQuery.error instanceof Error
                      ? logsQuery.error.message
                      : "Falha ao carregar os logs."
                  }
                  onRetry={() => {
                    void logsQuery.refetch();
                  }}
                />
              ) : logs.length === 0 ? (
                <EmptyState
                  icon={<Activity />}
                  title="Sem eventos"
                  description="As ações de sincronização aparecerão aqui."
                />
              ) : (
                <div className="flex flex-col divide-y divide-border">
                  {logs.map((log) => (
                    <div
                      key={log.id}
                      className="flex flex-wrap items-start gap-3 py-2 text-sm"
                    >
                      <Badge
                        variant={
                          log.level === "error"
                            ? "destructive"
                            : log.level === "warning"
                              ? "outline"
                              : "secondary"
                        }
                      >
                        {log.level}
                      </Badge>
                      <span className="min-w-0 flex-1 text-foreground">
                        {log.message}
                      </span>
                      <span className="text-xs text-muted-foreground">
                        {formatDateTime(log.created_at)}
                      </span>
                    </div>
                  ))}
                </div>
              )}
            </CardContent>
          </Card>
        </TabsContent>
      </Tabs>

      <SyncTaskDialog
        open={dialogOpen}
        onOpenChange={setDialogOpen}
        task={editingTask}
        accounts={accounts}
      />
    </div>
  );
}

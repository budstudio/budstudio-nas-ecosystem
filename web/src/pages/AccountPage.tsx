import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { KeyRound, RefreshCw, ShieldCheck, UserRound, Users } from "lucide-react";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { ConfirmButton } from "@/components/ui/confirm-button";
import { EmptyState, ErrorState } from "@/components/ui/empty-state";
import { PageHeader } from "@/components/ui/page-header";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableWrap, Td, Th, Tr } from "@/components/ui/table";
import { useAuth } from "@/hooks/useAuth";
import { api, errorMessage } from "@/lib/api";
import { formatDateTime } from "@/lib/format";

function initials(name: string): string {
  const parts = name.split(/[._\s-]+/).filter((part) => part !== "");
  const first = parts[0]?.charAt(0) ?? "?";
  const second = parts.length > 1 ? (parts[parts.length - 1]?.charAt(0) ?? "") : (parts[0]?.charAt(1) ?? "");
  return `${first}${second}`.toUpperCase();
}

function shortId(id: string): string {
  return id.length > 14 ? `${id.slice(0, 12)}…` : id;
}

function permissionModule(permission: string): string {
  if (permission === "*") {
    return "Tudo";
  }
  const [module] = permission.split(":");
  return module !== undefined && module !== "" ? module : "Outros";
}

export default function AccountPage() {
  const queryClient = useQueryClient();
  const { user } = useAuth();
  const isAdmin = user?.is_admin ?? false;
  const [showAll, setShowAll] = useState(false);
  const all = isAdmin && showAll;

  const sessionsQuery = useQuery({
    queryKey: ["sessions", { all }],
    queryFn: () => api.sessions(all),
    refetchInterval: 30000,
  });

  const revokeMutation = useMutation({
    mutationFn: (id: string) => api.revokeSession(id),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["sessions"] });
    },
  });

  const grouped = useMemo(() => {
    const map = new Map<string, string[]>();
    for (const permission of user?.permissions ?? []) {
      const key = permissionModule(permission);
      const list = map.get(key) ?? [];
      list.push(permission);
      map.set(key, list);
    }
    return [...map.entries()].sort((a, b) => a[0].localeCompare(b[0], "pt-BR"));
  }, [user?.permissions]);

  const sessions = sessionsQuery.data?.sessions ?? [];
  const groups = user?.groups ?? [];

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        eyebrow="Conta"
        title="Minha conta"
        description="Identidade NSS, permissões efetivas e sessões ativas no servidor"
        icon={<UserRound className="h-5 w-5" aria-hidden="true" />}
      />

      <section aria-label="Perfil" className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)]">
        <Card>
          <CardContent className="flex flex-col gap-5">
            <div className="flex items-center gap-4">
              <div className="flex h-14 w-14 shrink-0 items-center justify-center rounded-full border border-border bg-surface-2 text-lg font-semibold text-foreground">
                {initials(user?.user ?? "")}
              </div>
              <div className="min-w-0">
                <p className="truncate text-heading-md text-foreground">{user?.user}</p>
                <p className="mt-0.5 text-sm text-body">
                  {isAdmin ? "Administrador do sistema" : "Conta de usuário"}
                </p>
              </div>
            </div>

            <dl className="grid gap-3 border-t border-border pt-4 text-sm">
              <div className="flex items-center justify-between gap-3">
                <dt className="text-muted">Grupos NSS</dt>
                <dd className="flex flex-wrap justify-end gap-1.5">
                  {groups.length === 0 ? (
                    <span className="text-muted">nenhum</span>
                  ) : (
                    groups.map((group) => (
                      <Badge key={group} tone={group === "openmediavault-admin" ? "primary" : "neutral"}>
                        {group}
                      </Badge>
                    ))
                  )}
                </dd>
              </div>
              <div className="flex items-center justify-between gap-3">
                <dt className="text-muted">Sessão criada</dt>
                <dd className="tabular-nums text-foreground">
                  {user?.created_at !== undefined ? formatDateTime(user.created_at) : "—"}
                </dd>
              </div>
              <div className="flex items-center justify-between gap-3">
                <dt className="text-muted">Sessão expira</dt>
                <dd className="tabular-nums text-foreground">
                  {user?.expires_at !== undefined ? formatDateTime(user.expires_at) : "—"}
                </dd>
              </div>
            </dl>

            <Alert tone="info">
              A identidade vem do NSS do sistema operacional. Senhas são validadas via PAM e nunca
              armazenadas por este painel.
            </Alert>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2">
              <ShieldCheck className="h-4 w-4 text-muted" aria-hidden="true" />
              Permissões efetivas
            </CardTitle>
            <CardDescription>
              União das permissões dos grupos NSS, aplicada pelo core antes de cada requisição
            </CardDescription>
          </CardHeader>
          <CardContent>
            {grouped.length === 0 ? (
              <EmptyState
                icon={<KeyRound className="h-5 w-5" aria-hidden="true" />}
                title="Nenhuma permissão atribuída"
                description="Sua conta está autenticada, mas a política default-deny não libera nenhum módulo."
              />
            ) : (
              <div className="flex flex-col gap-4">
                {grouped.map(([module, permissions]) => (
                  <div key={module} className="flex flex-col gap-2 sm:flex-row sm:items-start sm:gap-4">
                    <p className="w-28 shrink-0 pt-0.5 font-mono text-eyebrow uppercase text-muted">
                      {module}
                    </p>
                    <div className="flex flex-wrap gap-1.5">
                      {permissions.map((permission) => (
                        <Badge key={permission} tone={permission.endsWith(":write") ? "accent" : "outline"}>
                          {permission}
                        </Badge>
                      ))}
                    </div>
                  </div>
                ))}
              </div>
            )}
          </CardContent>
        </Card>
      </section>

      <Card>
        <CardHeader className="flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
          <div>
            <CardTitle>Sessões ativas</CardTitle>
            <CardDescription>
              {all ? "Todos os usuários" : "Sua conta"} · tokens opacos com hash no servidor, revogação
              imediata
            </CardDescription>
          </div>
          <div className="flex flex-wrap items-center gap-3">
            {isAdmin ? (
              <label className="flex cursor-pointer items-center gap-2 text-sm text-body">
                <input
                  type="checkbox"
                  className="h-4 w-4 accent-[rgb(var(--accent))]"
                  checked={showAll}
                  onChange={(event) => {
                    setShowAll(event.target.checked);
                  }}
                />
                Todos os usuários
              </label>
            ) : null}
            <Button
              variant="secondary"
              size="sm"
              onClick={() => {
                void sessionsQuery.refetch();
              }}
            >
              <RefreshCw className="h-3.5 w-3.5" aria-hidden="true" />
              Atualizar
            </Button>
          </div>
        </CardHeader>
        <CardContent className="p-0">
          {revokeMutation.error !== null ? (
            <div className="p-5 pb-0">
              <Alert tone="danger">{errorMessage(revokeMutation.error)}</Alert>
            </div>
          ) : null}
          {sessionsQuery.error !== null ? (
            <div className="p-5">
              <ErrorState
                message={`Falha ao listar sessões: ${errorMessage(sessionsQuery.error)}`}
                onRetry={() => {
                  void sessionsQuery.refetch();
                }}
              />
            </div>
          ) : sessionsQuery.isPending ? (
            <div className="flex flex-col gap-2 p-5">
              <Skeleton className="h-8 w-full" />
              <Skeleton className="h-8 w-full" />
              <Skeleton className="h-8 w-full" />
            </div>
          ) : sessions.length === 0 ? (
            <EmptyState
              icon={<Users className="h-5 w-5" aria-hidden="true" />}
              title="Nenhuma sessão ativa"
              description="Sessões expiradas ou revogadas são removidas automaticamente."
            />
          ) : (
            <TableWrap>
              <Table>
                <thead>
                  <tr>
                    <Th>Sessão</Th>
                    <Th>Usuário</Th>
                    <Th>Criada em</Th>
                    <Th>Expira em</Th>
                    <Th className="text-right">Ações</Th>
                  </tr>
                </thead>
                <tbody>
                  {sessions.map((session) => {
                    const pending =
                      revokeMutation.isPending && revokeMutation.variables === session.id;
                    return (
                      <Tr key={session.id}>
                        <Td>
                          <code
                            className="font-mono text-xs text-body"
                            title={session.id}
                          >
                            {shortId(session.id)}
                          </code>
                          {session.current ? (
                            <Badge tone="success" className="ml-2">
                              Atual
                            </Badge>
                          ) : null}
                        </Td>
                        <Td className="font-medium">{session.username}</Td>
                        <Td className="text-xs tabular-nums">{formatDateTime(session.created_at)}</Td>
                        <Td className="text-xs tabular-nums">{formatDateTime(session.expires_at)}</Td>
                        <Td className="text-right">
                          {session.current ? (
                            <span className="text-xs text-muted">Sessão atual</span>
                          ) : (
                            <ConfirmButton
                              size="sm"
                              variant="outline"
                              className="h-8"
                              confirmLabel="Revogar?"
                              loading={pending}
                              onConfirm={() => {
                                revokeMutation.mutate(session.id);
                              }}
                            >
                              Revogar
                            </ConfirmButton>
                          )}
                        </Td>
                      </Tr>
                    );
                  })}
                </tbody>
              </Table>
            </TableWrap>
          )}
        </CardContent>
      </Card>
    </div>
  );
}

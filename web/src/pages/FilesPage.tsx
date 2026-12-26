import { useState, type FormEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, Copy, ExternalLink, FolderOpen, Link2, Share2 } from "lucide-react";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button, buttonVariants } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { ConfirmButton } from "@/components/ui/confirm-button";
import { EmptyState, ErrorState } from "@/components/ui/empty-state";
import { Field, Input, Select } from "@/components/ui/form";
import { PageHeader } from "@/components/ui/page-header";
import { Progress, usageTone } from "@/components/ui/progress";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableWrap, Td, Th, Tr } from "@/components/ui/table";
import { useAuth } from "@/hooks/useAuth";
import { api, errorMessage } from "@/lib/api";
import { absoluteUrl, copyToClipboard } from "@/lib/clipboard";
import { formatBytes, formatCount, formatDateTime, formatExpiry, formatPercent } from "@/lib/format";
import { cn } from "@/lib/utils";
import type { CreateLinkRequest, CreateLinkResponse, ShareLink } from "@/types/api";

const TTL_OPTIONS = [
  { value: "24", label: "24 horas" },
  { value: "168", label: "7 dias" },
  { value: "720", label: "30 dias" },
  { value: "2160", label: "90 dias" },
] as const;

function linkStatus(link: ShareLink, nowMs = Date.now()): { label: string; tone: "success" | "warning" | "danger" } {
  if (link.revoked_at > 0) {
    return { label: "Revogado", tone: "danger" };
  }
  if (link.expires_at > 0 && link.expires_at * 1000 <= nowMs) {
    return { label: "Expirado", tone: "warning" };
  }
  return { label: "Ativo", tone: "success" };
}

function downloadUrl(token: string): string {
  return absoluteUrl(`/api/files/download/${encodeURIComponent(token)}`);
}

export default function FilesPage() {
  const queryClient = useQueryClient();
  const { user, can } = useAuth();
  const isAdmin = user?.is_admin ?? false;
  const canWrite = can("files:write");

  const [path, setPath] = useState("");
  const [label, setLabel] = useState("");
  const [ttlHours, setTtlHours] = useState("168");
  const [created, setCreated] = useState<CreateLinkResponse | null>(null);
  const [formError, setFormError] = useState<string | null>(null);
  const [showAll, setShowAll] = useState(false);
  const [includeRevoked, setIncludeRevoked] = useState(false);
  const [copied, setCopied] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);

  const rootsQuery = useQuery({
    queryKey: ["files", "roots"],
    queryFn: ({ signal }) => api.filesRoots(signal),
  });

  const linksQuery = useQuery({
    queryKey: ["files", "links", { all: isAdmin && showAll, revoked: includeRevoked }],
    queryFn: ({ signal }) =>
      api.filesLinks({ all: isAdmin && showAll, includeRevoked }, signal),
    refetchInterval: 30000,
  });

  const createMutation = useMutation({
    mutationFn: (body: CreateLinkRequest) => api.filesCreateLink(body),
    onSuccess: (data) => {
      setCreated(data);
      setLabel("");
      void queryClient.invalidateQueries({ queryKey: ["files", "links"] });
    },
  });

  const revokeMutation = useMutation({
    mutationFn: (token: string) => api.filesRevokeLink(token),
    onSuccess: () => {
      setActionError(null);
      void queryClient.invalidateQueries({ queryKey: ["files", "links"] });
    },
    onError: (err) => {
      setActionError(errorMessage(err));
    },
  });

  const handleCreate = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setFormError(null);
    setCreated(null);
    const trimmed = path.trim();
    if (trimmed === "") {
      setFormError("Informe o caminho de um arquivo ou diretório dentro das raízes permitidas.");
      return;
    }
    const ttl = Number(ttlHours);
    if (!Number.isFinite(ttl) || ttl <= 0) {
      setFormError("Validade inválida.");
      return;
    }
    createMutation.mutate(
      { path: trimmed, label: label.trim(), expires_in_hours: ttl },
      {
        onError: (err) => {
          setFormError(errorMessage(err));
        },
      },
    );
  };

  const handleCopy = async (key: string, url: string) => {
    const ok = await copyToClipboard(url);
    setCopied(ok ? key : null);
    if (ok) {
      window.setTimeout(() => {
        setCopied((current) => (current === key ? null : current));
      }, 2000);
    }
  };

  const roots = rootsQuery.data?.roots ?? [];
  const links = linksQuery.data?.links ?? [];
  const createdUrl = created !== null ? absoluteUrl(created.url) : null;

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        eyebrow="Arquivos"
        title="Compartilhamentos"
        description="Links de download com validade, contagem de itens e revogação centralizada"
        icon={<FolderOpen className="h-5 w-5" aria-hidden="true" />}
      />

      <div className="grid gap-6 xl:grid-cols-[minmax(0,22rem)_minmax(0,1fr)]">
        <div className="flex flex-col gap-6">
          <Card>
            <CardHeader>
              <CardTitle>Novo link</CardTitle>
              <CardDescription>Crie um compartilhamento temporário para arquivo ou diretório.</CardDescription>
            </CardHeader>
            <CardContent>
              {canWrite ? (
                <form onSubmit={handleCreate} className="flex flex-col gap-4" noValidate>
                  {formError !== null ? <Alert tone="danger">{formError}</Alert> : null}
                  {created !== null && createdUrl !== null ? (
                    <Alert tone="success" title="Link criado">
                      <p className="break-all font-mono text-xs text-foreground">{createdUrl}</p>
                      <div className="mt-2 flex flex-wrap gap-2">
                        <Button
                          variant="secondary"
                          size="sm"
                          onClick={() => {
                            void handleCopy("created", createdUrl);
                          }}
                        >
                          {copied === "created" ? <Check className="h-3.5 w-3.5" aria-hidden="true" /> : <Copy className="h-3.5 w-3.5" aria-hidden="true" />}
                          {copied === "created" ? "Copiado" : "Copiar link"}
                        </Button>
                        <a
                          href={createdUrl}
                          target="_blank"
                          rel="noreferrer noopener"
                          className={cn(buttonVariants({ variant: "outline", size: "sm" }))}
                        >
                          <ExternalLink className="h-3.5 w-3.5" aria-hidden="true" />
                          Abrir
                        </a>
                      </div>
                    </Alert>
                  ) : null}

                  <Field
                    label="Caminho"
                    htmlFor="files-path"
                    hint={roots.length > 0 ? `Raízes permitidas: ${roots.map((r) => r.path).join(", ")}` : "Caminho absoluto dentro das raízes permitidas."}
                  >
                    <Input
                      id="files-path"
                      value={path}
                      onChange={(event) => {
                        setPath(event.target.value);
                      }}
                      placeholder="/srv/..."
                      className="font-mono text-xs"
                      spellCheck={false}
                      disabled={createMutation.isPending}
                    />
                  </Field>

                  <Field label="Rótulo (opcional)" htmlFor="files-label">
                    <Input
                      id="files-label"
                      value={label}
                      onChange={(event) => {
                        setLabel(event.target.value);
                      }}
                      placeholder="Ex.: Backup fotos 2026"
                      maxLength={120}
                      disabled={createMutation.isPending}
                    />
                  </Field>

                  <Field label="Validade" htmlFor="files-ttl">
                    <Select
                      id="files-ttl"
                      value={ttlHours}
                      onChange={(event) => {
                        setTtlHours(event.target.value);
                      }}
                      disabled={createMutation.isPending}
                    >
                      {TTL_OPTIONS.map((opt) => (
                        <option key={opt.value} value={opt.value}>
                          {opt.label}
                        </option>
                      ))}
                    </Select>
                  </Field>

                  <Button type="submit" loading={createMutation.isPending} className="w-full">
                    <Share2 className="h-4 w-4" aria-hidden="true" />
                    Criar link
                  </Button>
                </form>
              ) : (
                <EmptyState
                  title="Permissão insuficiente"
                  description="Sua conta não possui files:write para criar compartilhamentos."
                />
              )}
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle>Raízes permitidas</CardTitle>
              <CardDescription>Diretórios liberados para compartilhamento</CardDescription>
            </CardHeader>
            <CardContent className="flex flex-col gap-4">
              {rootsQuery.isPending ? (
                <>
                  <Skeleton className="h-12 w-full" />
                  <Skeleton className="h-12 w-full" />
                </>
              ) : rootsQuery.error !== null ? (
                <ErrorState
                  message={errorMessage(rootsQuery.error)}
                  onRetry={() => {
                    void rootsQuery.refetch();
                  }}
                />
              ) : roots.length === 0 ? (
                <EmptyState title="Nenhuma raiz configurada" description="Configure roots em /etc/nas/files.json." />
              ) : (
                roots.map((root) => (
                  <div key={root.path} className="flex flex-col gap-1.5">
                    <div className="flex items-center justify-between gap-2">
                      <span className="truncate font-mono text-xs text-foreground">{root.path}</span>
                      {root.usage !== undefined ? (
                        <span className="shrink-0 text-xs tabular-nums text-muted">{formatPercent(root.usage.used_pct)}</span>
                      ) : null}
                    </div>
                    {root.usage !== undefined ? (
                      <>
                        <Progress value={root.usage.used_pct} tone={usageTone(root.usage.used_pct)} size="sm" label={`Uso de ${root.path}`} />
                        <span className="text-[11px] tabular-nums text-muted">
                          {formatBytes(root.usage.used_bytes)} de {formatBytes(root.usage.total_bytes)}
                        </span>
                      </>
                    ) : null}
                  </div>
                ))
              )}
            </CardContent>
          </Card>
        </div>

        <Card className="flex min-w-0 flex-col">
          <CardHeader className="flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
            <div>
              <CardTitle>Links de compartilhamento</CardTitle>
              <CardDescription>
                {isAdmin && showAll ? "Todos os usuários" : "Criados por você"} · downloads usam o token sem exigir sessão
              </CardDescription>
            </div>
            <div className="flex flex-wrap items-center gap-4">
              <label className="flex cursor-pointer items-center gap-2 text-sm text-body">
                <input
                  type="checkbox"
                  className="h-4 w-4 accent-[rgb(var(--accent))]"
                  checked={includeRevoked}
                  onChange={(event) => {
                    setIncludeRevoked(event.target.checked);
                  }}
                />
                Incluir revogados
              </label>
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
            </div>
          </CardHeader>
          <CardContent className="p-0">
            {actionError !== null ? (
              <div className="p-5 pb-0">
                <Alert tone="danger">{actionError}</Alert>
              </div>
            ) : null}
            {linksQuery.error !== null ? (
              <div className="p-5">
                <ErrorState
                  message={`Falha ao carregar links: ${errorMessage(linksQuery.error)}`}
                  onRetry={() => {
                    void linksQuery.refetch();
                  }}
                />
              </div>
            ) : linksQuery.isPending ? (
              <div className="flex flex-col gap-2 p-5">
                <Skeleton className="h-8 w-full" />
                <Skeleton className="h-8 w-full" />
                <Skeleton className="h-8 w-full" />
              </div>
            ) : links.length === 0 ? (
              <EmptyState
                icon={<Link2 className="h-5 w-5" aria-hidden="true" />}
                title="Nenhum compartilhamento"
                description="Crie um link ao lado para disponibilizar um arquivo ou diretório."
              />
            ) : (
              <TableWrap>
                <Table>
                  <thead>
                    <tr>
                      <Th>Compartilhamento</Th>
                      {isAdmin ? <Th>Dono</Th> : null}
                      <Th className="text-right">Itens</Th>
                      <Th className="text-right">Tamanho</Th>
                      <Th>Validade</Th>
                      <Th>Status</Th>
                      <Th className="text-right">Ações</Th>
                    </tr>
                  </thead>
                  <tbody>
                    {links.map((link) => {
                      const status = linkStatus(link);
                      const shareUrl = downloadUrl(link.token);
                      const key = `link:${link.token}`;
                      const pendingThis = revokeMutation.isPending && revokeMutation.variables === link.token;
                      return (
                        <Tr key={link.token}>
                          <Td className="max-w-[18rem]">
                            <p className="truncate font-medium text-foreground">
                              {link.label !== "" ? link.label : link.path.split("/").filter(Boolean).pop() ?? link.path}
                            </p>
                            <p className="truncate font-mono text-[11px] text-muted" title={link.path}>
                              {link.path}
                            </p>
                          </Td>
                          {isAdmin ? <Td>{link.owner}</Td> : null}
                          <Td className="text-right tabular-nums">{formatCount(link.n_items)}</Td>
                          <Td className="text-right tabular-nums">{formatBytes(link.total_bytes)}</Td>
                          <Td>
                            <span className="block text-xs tabular-nums">{link.expires_at > 0 ? formatDateTime(link.expires_at) : "nunca"}</span>
                            <span className="block text-[11px] text-muted">{formatExpiry(link.expires_at)}</span>
                          </Td>
                          <Td>
                            <Badge tone={status.tone}>{status.label}</Badge>
                          </Td>
                          <Td className="text-right">
                            <div className="flex items-center justify-end gap-1.5">
                              {status.label === "Ativo" ? (
                                <>
                                  <Button
                                    variant="ghost"
                                    size="icon"
                                    className="h-8 w-8"
                                    aria-label="Copiar link de download"
                                    title="Copiar link"
                                    onClick={() => {
                                      void handleCopy(key, shareUrl);
                                    }}
                                  >
                                    {copied === key ? (
                                      <Check className="h-4 w-4 text-success" aria-hidden="true" />
                                    ) : (
                                      <Copy className="h-4 w-4" aria-hidden="true" />
                                    )}
                                  </Button>
                                  <a
                                    href={shareUrl}
                                    target="_blank"
                                    rel="noreferrer noopener"
                                    aria-label="Abrir link de download"
                                    title="Abrir"
                                    className={cn(buttonVariants({ variant: "ghost", size: "icon" }), "h-8 w-8")}
                                  >
                                    <ExternalLink className="h-4 w-4" aria-hidden="true" />
                                  </a>
                                </>
                              ) : null}
                              {canWrite && link.revoked_at === 0 ? (
                                <ConfirmButton
                                  size="sm"
                                  variant="outline"
                                  className="h-8"
                                  loading={pendingThis}
                                  confirmLabel="Revogar?"
                                  onConfirm={() => {
                                    revokeMutation.mutate(link.token);
                                  }}
                                >
                                  Revogar
                                </ConfirmButton>
                              ) : null}
                            </div>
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
    </div>
  );
}

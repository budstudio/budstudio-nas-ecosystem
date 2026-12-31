import { useEffect, useState } from "react";
import {
  AlertCircle,
  CheckCircle2,
  Cloud,
  Copy,
  RefreshCw,
  Unplug,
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
import { EmptyState } from "@/components/ui/empty-state";
import { Field, Input } from "@/components/ui/form";
import { Progress } from "@/components/ui/progress";
import { useIntegrationConfig, useIntegrationMutations, useIntegrationOAuth } from "@/hooks/use-integrations";
import { absoluteUrl, copyToClipboard } from "@/lib/clipboard";
import { formatBytes, formatDateTime } from "@/lib/format";
import { progressClass, usageTone } from "@/lib/status";
import type { AccountInfo, ProviderDescriptor } from "@/types/integrations";

interface CloudProviderCardProps {
  provider: ProviderDescriptor;
  accounts: AccountInfo[];
  isAdmin: boolean;
}

export function CloudProviderCard({
  provider,
  accounts,
  isAdmin,
}: CloudProviderCardProps) {
  const configQuery = useIntegrationConfig(isAdmin ? provider.id : "");
  const { saveConfig, deleteAccount, refreshAbout } = useIntegrationMutations();
  const [clientId, setClientId] = useState("");
  const [clientSecret, setClientSecret] = useState("");

  const oauth = useIntegrationOAuth(provider.id, {
    onSuccess: (account) => {
      toast.success(`Conta conectada: ${account.email}`);
    },
    onError: (message) => {
      toast.error(message);
    },
  });

  useEffect(() => {
    if (configQuery.data !== undefined) {
      setClientId(configQuery.data.client_id);
      setClientSecret("");
    }
  }, [configQuery.data]);

  const configured = configQuery.data?.configured ?? false;
  const hasSecret = configQuery.data?.has_client_secret ?? false;
  const redirectURI =
    configQuery.data?.redirect_uri !== undefined
      ? absoluteUrl(configQuery.data.redirect_uri)
      : `${window.location.origin}/nas/api/integrations/providers/${provider.id}/callback`;

  const save = async () => {
    try {
      await saveConfig.mutateAsync({
        provider: provider.id,
        client_id: clientId.trim(),
        client_secret: clientSecret.trim(),
      });
      setClientSecret("");
      toast.success("Credenciais OAuth salvas.");
    } catch (err: unknown) {
      toast.error(
        err instanceof Error ? err.message : "Falha ao salvar as credenciais.",
      );
    }
  };

  const copyRedirect = async () => {
    const ok = await copyToClipboard(redirectURI);
    if (ok) {
      toast.success("URI de redirecionamento copiada.");
    } else {
      toast.error("Não foi possível copiar a URI.");
    }
  };

  if (!provider.available) {
    return (
      <Card className="opacity-70">
        <CardHeader>
          <div className="flex items-start gap-3">
            <div className="flex size-10 shrink-0 items-center justify-center rounded-2xl bg-muted text-muted-foreground">
              <Cloud className="size-5" aria-hidden="true" />
            </div>
            <div className="min-w-0 flex-1">
              <CardTitle>{provider.name}</CardTitle>
              <CardDescription>{provider.description}</CardDescription>
            </div>
            <Badge variant="outline">Em breve</Badge>
          </div>
        </CardHeader>
        {provider.note !== undefined && provider.note !== "" ? (
          <CardContent>
            <p className="text-sm text-muted-foreground">{provider.note}</p>
          </CardContent>
        ) : null}
      </Card>
    );
  }

  return (
    <Card>
      <CardHeader>
        <div className="flex items-start gap-3">
          <div className="flex size-10 shrink-0 items-center justify-center rounded-2xl bg-muted text-foreground">
            <Cloud className="size-5" aria-hidden="true" />
          </div>
          <div className="min-w-0 flex-1">
            <CardTitle>{provider.name}</CardTitle>
            <CardDescription>{provider.description}</CardDescription>
          </div>
          <Badge variant={configured ? "default" : "outline"}>
            {configured ? (
              <>
                <CheckCircle2 aria-hidden="true" />
                Configurado
              </>
            ) : (
              "Não configurado"
            )}
          </Badge>
        </div>
      </CardHeader>

      <CardContent className="flex flex-col gap-6">
        {isAdmin ? (
          <section className="flex flex-col gap-3 rounded-2xl border border-border p-4">
            <div>
              <h3 className="text-sm font-medium text-foreground">
                Credenciais OAuth (Google Cloud)
              </h3>
              <p className="mt-1 text-xs text-muted-foreground">
                Crie um cliente OAuth do tipo &quot;Aplicativo Web&quot; e
                cadastre a URI de redirecionamento abaixo.
              </p>
            </div>
            <Field
              label="Client ID"
              htmlFor={`${provider.id}-client-id`}
              hint="Substitui as credenciais enviadas por variável de ambiente ou arquivo."
            >
              <Input
                id={`${provider.id}-client-id`}
                value={clientId}
                onChange={(event) => setClientId(event.target.value)}
                placeholder="xxxxx.apps.googleusercontent.com"
                autoComplete="off"
                spellCheck={false}
              />
            </Field>
            <Field
              label="Client Secret"
              htmlFor={`${provider.id}-client-secret`}
              hint={
                hasSecret
                  ? "Um segredo já está salvo. Deixe vazio para mantê-lo."
                  : "Obrigatório na primeira configuração."
              }
            >
              <Input
                id={`${provider.id}-client-secret`}
                type="password"
                value={clientSecret}
                onChange={(event) => setClientSecret(event.target.value)}
                placeholder={hasSecret ? "•••••••• (mantido)" : "GOCSPX-..."}
                autoComplete="new-password"
              />
            </Field>
            <Field
              label="URI de redirecionamento autorizada"
              htmlFor={`${provider.id}-redirect`}
            >
              <div className="flex gap-2">
                <Input
                  id={`${provider.id}-redirect`}
                  readOnly
                  value={redirectURI}
                  className="font-mono text-xs"
                />
                <Button
                  type="button"
                  variant="outline"
                  onClick={() => {
                    void copyRedirect();
                  }}
                >
                  <Copy />
                  Copiar
                </Button>
              </div>
            </Field>
            <div className="flex justify-end">
              <Button
                type="button"
                loading={saveConfig.isPending}
                disabled={clientId.trim() === ""}
                onClick={() => {
                  void save();
                }}
              >
                Salvar credenciais
              </Button>
            </div>
          </section>
        ) : (
          <p className="rounded-2xl border border-border bg-muted/40 px-4 py-3 text-xs text-muted-foreground">
            A configuração do cliente OAuth exige a permissão
            integrations:admin.
          </p>
        )}

        <section className="flex flex-col gap-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <h3 className="text-sm font-medium text-foreground">Contas conectadas</h3>
              <p className="text-xs text-muted-foreground">
                {accounts.length === 0
                  ? "Conecte uma conta para criar sincronizações."
                  : `${String(accounts.length)} conta(s) conectada(s)`}
              </p>
            </div>
            <Button
              type="button"
              loading={oauth.loading}
              disabled={!configured}
              onClick={() => {
                void oauth.start();
              }}
            >
              <Cloud />
              Conectar {provider.name}
            </Button>
          </div>

          {!configured ? (
            <p className="flex items-center gap-2 text-xs text-muted-foreground">
              <AlertCircle className="size-4" aria-hidden="true" />
              Configure o Client ID e o Client Secret para conectar uma conta.
            </p>
          ) : null}

          {accounts.length === 0 ? (
            <EmptyState
              icon={<Cloud />}
              title="Nenhuma conta conectada"
              description="Use o botão acima para autorizar o acesso ao Google Drive. O token fica criptografado no servidor."
            />
          ) : (
            <div className="flex flex-col gap-2">
              {accounts.map((account) => {
                const pct =
                  account.storage_limit > 0
                    ? (account.storage_usage / account.storage_limit) * 100
                    : 0;
                return (
                  <div
                    key={account.id}
                    className="flex flex-col gap-3 rounded-2xl border border-border p-4"
                  >
                    <div className="flex flex-wrap items-start justify-between gap-2">
                      <div className="min-w-0">
                        <p className="truncate text-sm font-medium text-foreground">
                          {account.display_name || account.email}
                        </p>
                        <p className="truncate text-xs text-muted-foreground">
                          {account.email}
                        </p>
                        <p className="mt-1 text-xs text-muted-foreground">
                          Conectada em {formatDateTime(account.connected_at)}
                        </p>
                      </div>
                      <div className="flex items-center gap-1">
                        <Button
                          type="button"
                          variant="ghost"
                          size="sm"
                          loading={refreshAbout.isPending}
                          onClick={() => {
                            refreshAbout.mutate(account.id, {
                              onSuccess: () => {
                                toast.success("Cota atualizada.");
                              },
                              onError: (err) => {
                                toast.error(
                                  err instanceof Error
                                    ? err.message
                                    : "Falha ao atualizar a cota.",
                                );
                              },
                            });
                          }}
                        >
                          <RefreshCw />
                          Atualizar cota
                        </Button>
                        {isAdmin ? (
                          <ConfirmButton
                            onConfirm={() => {
                              deleteAccount.mutate(account.id, {
                                onSuccess: () => {
                                  toast.success("Conta desconectada.");
                                },
                                onError: (err) => {
                                  toast.error(
                                    err instanceof Error
                                      ? err.message
                                      : "Falha ao desconectar.",
                                  );
                                },
                              });
                            }}
                            confirmLabel="Confirmar desconexão?"
                            loading={deleteAccount.isPending}
                            size="sm"
                            variant="outline"
                          >
                            <Unplug />
                            Desconectar
                          </ConfirmButton>
                        ) : null}
                      </div>
                    </div>

                    {account.storage_limit > 0 ? (
                      <div className="flex flex-col gap-1.5">
                        <Progress
                          value={Math.min(100, pct)}
                          aria-label={`Uso do armazenamento de ${account.email}`}
                          className={progressClass(usageTone(pct))}
                        />
                        <div className="flex flex-wrap justify-between gap-2 text-xs text-muted-foreground">
                          <span>
                            {formatBytes(account.storage_usage)} de{" "}
                            {formatBytes(account.storage_limit)}
                          </span>
                          <span>
                            Lixeira: {formatBytes(account.storage_in_trash)}
                          </span>
                        </div>
                      </div>
                    ) : (
                      <p className="text-xs text-muted-foreground">
                        Cota ainda não consultada. Use &quot;Atualizar cota&quot;.
                      </p>
                    )}

                    {account.last_error !== undefined &&
                    account.last_error !== "" ? (
                      <p className="text-xs text-destructive">
                        {account.last_error}
                      </p>
                    ) : null}
                  </div>
                );
              })}
            </div>
          )}
        </section>
      </CardContent>
    </Card>
  );
}

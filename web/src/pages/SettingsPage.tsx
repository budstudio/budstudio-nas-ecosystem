import { useRef, useState, type ChangeEvent, type FormEvent } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import {
  Boxes,
  ImageUp,
  Palette,
  RotateCcw,
  Save,
  Settings,
  Type,
  Loader2Icon,
} from "lucide-react";
import { Forbidden } from "@/components/layout/Forbidden";
import { Alert, AlertDescription } from "@/components/ui/alert";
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
import { Field, Input, Select, Textarea } from "@/components/ui/form";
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
import { useBranding } from "@/hooks/useBranding";
import { sortModules, useModulesQuery } from "@/hooks/useModules";
import { api, brandingAssetUrl, errorMessage } from "@/lib/api";
import type { BRANDABLE_COLOR_KEYS } from "@/lib/branding";
import { brandingSchema, firstIssue } from "@/lib/validation";
import type { Branding, Logos, ThemeMode } from "@/types/api";

const BRANDING_QUERY_KEY = ["branding"] as const;
const ALLOWED_ASSET_EXT = new Set([
  ".png",
  ".svg",
  ".jpg",
  ".jpeg",
  ".webp",
  ".gif",
  ".ico",
]);

type LogoKey = keyof Logos;
type BrandColorKey = (typeof BRANDABLE_COLOR_KEYS)[number];

const LOGO_FIELDS: readonly { key: LogoKey; label: string; hint: string }[] = [
  {
    key: "light",
    label: "Logo (tema claro)",
    hint: "Exibido na barra lateral e login no tema claro.",
  },
  {
    key: "dark",
    label: "Logo (tema escuro)",
    hint: "Exibido na barra lateral e login no tema escuro.",
  },
  {
    key: "favicon",
    label: "Favicon",
    hint: "Ícone da aba; use SVG, PNG ou ICO.",
  },
];

const COLOR_FIELDS: readonly {
  key: BrandColorKey;
  label: string;
  hint: string;
}[] = [
  {
    key: "primary",
    label: "Cor primária",
    hint: "Primeiro stop do mesh gradient do herói.",
  },
  {
    key: "accent",
    label: "Cor de acento",
    hint: "Segundo stop do mesh gradient do herói.",
  },
];

const COLOR_FALLBACK: Record<BrandColorKey, string> = {
  primary: "#007cf0",
  accent: "#00dfd8",
};

function cloneBranding(source: Branding): Branding {
  return {
    ...source,
    logos: { ...source.logos },
    colors: { ...(source.colors ?? {}) },
    typography: { ...(source.typography ?? {}) },
  };
}

function asThemeMode(value: string): ThemeMode {
  if (value === "dark" || value === "system") {
    return value;
  }
  return "light";
}

function normalizeHexColor(
  value: string | undefined,
  fallback: string,
): string {
  if (value !== undefined && /^#[0-9a-fA-F]{6}$/.test(value.trim())) {
    return value.trim().toLowerCase();
  }
  return fallback;
}

function BrandingEditor({ current }: { current: Branding }) {
  const queryClient = useQueryClient();
  const [draft, setDraft] = useState<Branding>(() => cloneBranding(current));
  const [notice, setNotice] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [uploading, setUploading] = useState<LogoKey | null>(null);
  const fileInputs = useRef<Partial<Record<LogoKey, HTMLInputElement | null>>>(
    {},
  );

  const saveMutation = useMutation({
    mutationFn: (body: Branding) => api.updateBranding(body),
    onSuccess: (res) => {
      setDraft(cloneBranding(res.branding));
      queryClient.setQueryData(BRANDING_QUERY_KEY, res.branding);
      setError(null);
      setNotice(
        "Branding salvo em /etc/nas/branding.json e aplicado nesta sessão.",
      );
    },
    onError: (err) => {
      setNotice(null);
      setError(errorMessage(err));
    },
  });

  const setLogo = (key: LogoKey, value: string) => {
    setDraft((prev) => ({ ...prev, logos: { ...prev.logos, [key]: value } }));
  };

  const setColor = (key: BrandColorKey, value: string) => {
    setDraft((prev) => ({
      ...prev,
      colors: { ...(prev.colors ?? {}), [key]: value },
    }));
  };

  const setTypography = (key: "sans" | "mono", value: string) => {
    setDraft((prev) => ({
      ...prev,
      typography: { ...(prev.typography ?? {}), [key]: value },
    }));
  };

  const uploadAsset = async (key: LogoKey, file: File | undefined) => {
    setNotice(null);
    setError(null);
    if (file === undefined) {
      return;
    }
    const dot = file.name.lastIndexOf(".");
    const ext = dot >= 0 ? file.name.slice(dot).toLowerCase() : "";
    if (!ALLOWED_ASSET_EXT.has(ext)) {
      setError(
        "Formato de imagem não suportado. Use PNG, SVG, JPG, WEBP, GIF ou ICO.",
      );
      return;
    }
    setUploading(key);
    try {
      const assetName = `brand-${key}${ext}`;
      const res = await api.uploadBrandingAsset(
        assetName,
        file,
        file.type !== "" ? file.type : "application/octet-stream",
      );
      setLogo(key, res.path);
      setNotice(
        `Asset enviado como ${res.path}. Salve o branding para aplicar.`,
      );
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setUploading(null);
    }
  };

  const onFileChange =
    (key: LogoKey) => (event: ChangeEvent<HTMLInputElement>) => {
      const file = event.target.files?.[0];
      event.target.value = "";
      void uploadAsset(key, file);
    };

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setError(null);
    setNotice(null);
    const check = brandingSchema.safeParse({
      name: draft.name,
      tagline: draft.tagline ?? "",
      loginMessage: draft.loginMessage ?? "",
      defaultTheme: draft.defaultTheme,
    });
    if (!check.success) {
      setError(firstIssue(check));
      return;
    }
    const payload: Branding = {
      ...cloneBranding(draft),
      name: check.data.name,
      tagline: check.data.tagline,
      loginMessage: check.data.loginMessage,
      defaultTheme: check.data.defaultTheme,
    };
    saveMutation.mutate(payload);
  };

  const handleReset = () => {
    setDraft(cloneBranding(current));
    setNotice(null);
    setError(null);
  };

  const colors = draft.colors ?? {};
  const typography = draft.typography ?? {};

  return (
    <form onSubmit={handleSubmit} className="flex flex-col gap-6" noValidate>
      {error !== null ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}
      {notice !== null ? (
        <Alert variant="default">
          <AlertDescription>{notice}</AlertDescription>
        </Alert>
      ) : null}

      <div className="grid gap-6 xl:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle>Identidade</CardTitle>
            <CardDescription>
              Nome, mensagem e tema padrão do painel
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-4">
            <Field
              label="Nome"
              htmlFor="branding-name"
              hint="Até 64 caracteres; aparece na barra lateral e no título."
            >
              <Input
                id="branding-name"
                value={draft.name}
                maxLength={64}
                onChange={(event) => {
                  setDraft((prev) => ({ ...prev, name: event.target.value }));
                }}
                disabled={saveMutation.isPending}
              />
            </Field>

            <Field
              label="Tagline"
              htmlFor="branding-tagline"
              hint="Frase curta exibida na tela de login."
            >
              <Input
                id="branding-tagline"
                value={draft.tagline ?? ""}
                maxLength={160}
                onChange={(event) => {
                  setDraft((prev) => ({
                    ...prev,
                    tagline: event.target.value,
                  }));
                }}
                disabled={saveMutation.isPending}
              />
            </Field>

            <Field
              label="Mensagem de login"
              htmlFor="branding-login-message"
              hint="Até 400 caracteres; opcional."
            >
              <Textarea
                id="branding-login-message"
                value={draft.loginMessage ?? ""}
                maxLength={400}
                rows={3}
                onChange={(event) => {
                  setDraft((prev) => ({
                    ...prev,
                    loginMessage: event.target.value,
                  }));
                }}
                disabled={saveMutation.isPending}
              />
            </Field>

            <Field
              label="Tema padrão"
              htmlFor="branding-theme"
              hint="Aplicado quando o usuário ainda não escolheu um tema neste navegador."
            >
              <Select
                id="branding-theme"
                value={draft.defaultTheme}
                onChange={(event) => {
                  setDraft((prev) => ({
                    ...prev,
                    defaultTheme: asThemeMode(event.target.value),
                  }));
                }}
                disabled={saveMutation.isPending}
              >
                <option value="light">Claro</option>
                <option value="dark">Escuro</option>
                <option value="system">Seguir o sistema</option>
              </Select>
            </Field>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2">
              <Palette
                className="h-4 w-4 text-muted-foreground"
                aria-hidden="true"
              />
              Cores e tipografia
            </CardTitle>
            <CardDescription>
              Cores alimentam apenas o mesh gradient do herói; o restante do
              painel segue a paleta Geist
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-4">
            <div className="grid gap-4 sm:grid-cols-2">
              {COLOR_FIELDS.map((field) => {
                const value = normalizeHexColor(
                  colors[field.key],
                  COLOR_FALLBACK[field.key],
                );
                return (
                  <Field
                    key={field.key}
                    label={field.label}
                    htmlFor={`branding-color-${field.key}`}
                    hint={field.hint}
                  >
                    <div className="flex items-center gap-2">
                      <input
                        id={`branding-color-${field.key}`}
                        type="color"
                        value={value}
                        onChange={(event) => {
                          setColor(field.key, event.target.value);
                        }}
                        className="h-9 w-11 shrink-0 cursor-pointer rounded-md border border-border bg-card p-1"
                        disabled={saveMutation.isPending}
                      />
                      <Input
                        value={colors[field.key] ?? value}
                        maxLength={32}
                        onChange={(event) => {
                          setColor(field.key, event.target.value);
                        }}
                        className="font-mono text-xs"
                        spellCheck={false}
                        disabled={saveMutation.isPending}
                      />
                    </div>
                  </Field>
                );
              })}
            </div>

            <div className="grid gap-4 border-t border-border pt-4 sm:grid-cols-2">
              <Field
                label="Fonte sans-serif"
                htmlFor="branding-font-sans"
                hint="Vazio usa Geist Variable."
              >
                <Input
                  id="branding-font-sans"
                  value={typography.sans ?? ""}
                  maxLength={200}
                  onChange={(event) => {
                    setTypography("sans", event.target.value);
                  }}
                  className="font-mono text-xs"
                  spellCheck={false}
                  disabled={saveMutation.isPending}
                />
              </Field>
              <Field
                label="Fonte monoespaçada"
                htmlFor="branding-font-mono"
                hint="Vazio usa Geist Mono Variable."
              >
                <Input
                  id="branding-font-mono"
                  value={typography.mono ?? ""}
                  maxLength={200}
                  onChange={(event) => {
                    setTypography("mono", event.target.value);
                  }}
                  className="font-mono text-xs"
                  spellCheck={false}
                  disabled={saveMutation.isPending}
                />
              </Field>
            </div>

            <div className="flex items-start gap-2 rounded-md border border-border bg-muted px-3 py-2 text-xs text-muted-foreground">
              <Type
                className="mt-0.5 h-3.5 w-3.5 shrink-0 text-muted-foreground"
                aria-hidden="true"
              />
              <p>
                O design system usa Geist Sans (600 em títulos, tracking
                negativo) e Geist Mono em eyebrows e código. Ajuste as fontes
                apenas se o servidor servir as famílias escolhidas.
              </p>
            </div>
          </CardContent>
        </Card>
      </div>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <ImageUp
              className="h-4 w-4 text-muted-foreground"
              aria-hidden="true"
            />
            Logos e favicon
          </CardTitle>
          <CardDescription>
            Arquivos de até 2 MiB armazenados em /etc/nas/branding/
          </CardDescription>
        </CardHeader>
        <CardContent className="grid gap-4 lg:grid-cols-3">
          {LOGO_FIELDS.map((field) => {
            const refValue = draft.logos[field.key] ?? "";
            const preview = refValue !== "" ? brandingAssetUrl(refValue) : null;
            return (
              <div
                key={field.key}
                className="flex flex-col gap-3 rounded-xl border border-border bg-muted/40 p-4"
              >
                <Field
                  label={field.label}
                  htmlFor={`branding-logo-${field.key}`}
                  hint={field.hint}
                >
                  <Input
                    id={`branding-logo-${field.key}`}
                    value={refValue}
                    onChange={(event) => {
                      setLogo(field.key, event.target.value);
                    }}
                    placeholder="ex.: brand-logo-light.svg"
                    className="font-mono text-xs"
                    spellCheck={false}
                    disabled={saveMutation.isPending}
                  />
                </Field>

                <div className="flex h-20 items-center justify-center rounded-md border border-dashed border-border bg-card">
                  {preview !== null ? (
                    <img
                      src={preview}
                      alt=""
                      className="max-h-16 max-w-[70%] object-contain"
                    />
                  ) : (
                    <span className="text-xs text-muted-foreground">
                      Sem asset
                    </span>
                  )}
                </div>

                <div className="flex items-center gap-2">
                  <input
                    ref={(node) => {
                      fileInputs.current[field.key] = node;
                    }}
                    type="file"
                    accept=".png,.svg,.jpg,.jpeg,.webp,.gif,.ico,image/*"
                    className="sr-only"
                    onChange={onFileChange(field.key)}
                  />
                  <Button
                    type="button"
                    variant="secondary"
                    size="sm"
                    onClick={() => {
                      fileInputs.current[field.key]?.click();
                    }}
                    disabled={uploading === field.key}
                  >
                    {uploading === field.key ? (
                      <Loader2Icon
                        className="animate-spin"
                        aria-hidden="true"
                      />
                    ) : null}
                    <ImageUp className="h-3.5 w-3.5" aria-hidden="true" />
                    Enviar arquivo
                  </Button>
                  {refValue !== "" ? (
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      onClick={() => {
                        setLogo(field.key, "");
                      }}
                      disabled={saveMutation.isPending}
                    >
                      Limpar
                    </Button>
                  ) : null}
                </div>
              </div>
            );
          })}
        </CardContent>
      </Card>

      <div className="sticky bottom-0 z-10 flex flex-wrap items-center justify-between gap-3 rounded-xl border border-border bg-card/95 px-4 py-3 shadow-sm backdrop-blur">
        <p className="text-xs text-muted-foreground">
          Alterações são gravadas em{" "}
          <code className="font-mono">/etc/nas/branding.json</code> e aplicadas
          imediatamente.
        </p>
        <div className="flex items-center gap-2">
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={handleReset}
            disabled={saveMutation.isPending}
          >
            <RotateCcw className="h-3.5 w-3.5" aria-hidden="true" />
            Descartar
          </Button>
          <Button type="submit" size="sm" disabled={saveMutation.isPending}>
            {saveMutation.isPending ? (
              <Loader2Icon className="animate-spin" aria-hidden="true" />
            ) : null}
            <Save className="h-3.5 w-3.5" aria-hidden="true" />
            Salvar branding
          </Button>
        </div>
      </div>
    </form>
  );
}

function ModulesCard() {
  const query = useModulesQuery();
  const modules = sortModules(query.data?.modules ?? []);

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Boxes className="h-4 w-4 text-muted-foreground" aria-hidden="true" />
          Módulos registrados
        </CardTitle>
        <CardDescription>
          Manifestos descobertos em{" "}
          <code className="font-mono">/etc/nas/modules.d/*.json</code>
        </CardDescription>
      </CardHeader>
      <CardContent className="p-0">
        {query.error !== null ? (
          <div className="p-5">
            <ErrorState
              message={`Falha ao carregar módulos: ${errorMessage(query.error)}`}
              onRetry={() => {
                void query.refetch();
              }}
            />
          </div>
        ) : query.isPending ? (
          <div className="flex flex-col gap-2 p-5">
            <Skeleton className="h-8 w-full" />
            <Skeleton className="h-8 w-full" />
            <Skeleton className="h-8 w-full" />
          </div>
        ) : modules.length === 0 ? (
          <EmptyState
            title="Nenhum módulo disponível"
            description="Verifique os manifests e permissões em /etc/nas/modules.d."
          />
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Módulo</TableHead>
                <TableHead>Versão</TableHead>
                <TableHead>Rota</TableHead>
                <TableHead>API</TableHead>
                <TableHead>Permissão mínima</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {modules.map((mod) => (
                <TableRow key={mod.id}>
                  <TableCell className="font-medium">{mod.name}</TableCell>
                  <TableCell className="font-mono text-xs text-muted-foreground">
                    {mod.version}
                  </TableCell>
                  <TableCell className="font-mono text-xs">
                    {mod.route}
                  </TableCell>
                  <TableCell className="font-mono text-xs">
                    {mod.api_base}
                  </TableCell>
                  <TableCell>
                    <Badge variant="outline">{mod.required_permission}</Badge>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </CardContent>
    </Card>
  );
}

export default function SettingsPage() {
  const { can } = useAuth();
  const { branding, isLoading } = useBranding();

  if (!can("core:admin")) {
    return <Forbidden permission="core:admin" />;
  }

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        eyebrow="Administração"
        title="Configurações"
        description="Branding em conffile, tema padrão, assets e módulos registrados"
        icon={<Settings className="h-5 w-5" aria-hidden="true" />}
      />

      {isLoading ? (
        <div className="grid gap-6 xl:grid-cols-2">
          <Skeleton className="h-96 w-full rounded-xl" />
          <Skeleton className="h-96 w-full rounded-xl" />
        </div>
      ) : (
        <BrandingEditor current={branding} />
      )}

      <ModulesCard />
    </div>
  );
}

import { useState, type FormEvent } from "react";
import { Navigate, useLocation } from "react-router-dom";
import { ArrowRight, LockKeyhole, UserRound, Loader2Icon } from "lucide-react";
import { ThemeToggle } from "@/components/layout/ThemeToggle";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Field, Input } from "@/components/ui/form";
import { useAuth } from "@/hooks/useAuth";
import { useBranding } from "@/hooks/useBranding";
import { errorMessage } from "@/lib/api";
import { logoSrc } from "@/lib/branding";
import { firstIssue, loginSchema } from "@/lib/validation";
import { LoginPageSkeleton } from "@/components/ui/skeletons";

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function redirectTarget(state: unknown): string {
  if (isRecord(state) && typeof state.from === "string") {
    const from = state.from;
    if (
      from.startsWith("/") &&
      !from.startsWith("//") &&
      !from.startsWith("/login")
    ) {
      return from;
    }
  }
  return "/";
}

const FEATURES = [
  {
    index: "01",
    title: "Rede e armazenamento",
    body: "Métricas de tráfego, volumes e RAID em tempo real.",
  },
  {
    index: "02",
    title: "Arquivos e transferências",
    body: "Links expiráveis, rsync com limite de banda e rclone.",
  },
  {
    index: "03",
    title: "Auditoria e sessões",
    body: "Eventos do sistema e revogação centralizada.",
  },
] as const;

export default function LoginPage() {
  const { user, login, isLoading } = useAuth();
  const { branding, theme } = useBranding();
  const location = useLocation();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const target = redirectTarget(location.state);
  const logo = logoSrc(branding, theme);
  const tagline = branding.tagline ?? "";

  if (isLoading) {
    return <LoginPageSkeleton />;
  }

  if (user !== null) {
    return <Navigate to={target} replace />;
  }

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const check = loginSchema.safeParse({ username, password });
    if (!check.success) {
      setError(firstIssue(check));
      return;
    }
    setSubmitting(true);
    setError(null);
    try {
      await login(check.data.username, check.data.password);
    } catch (err) {
      setError(errorMessage(err));
      setPassword("");
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="relative min-h-screen overflow-hidden bg-background">
      {/* Hero band: the only place the mesh gradient is allowed to bloom. */}
      <div
        aria-hidden="true"
        className="pointer-events-none absolute -left-56 -top-64 h-[56rem] w-[72rem] max-w-[160vw] bg-[image:var(--mesh-hero)] opacity-90 blur-3xl"
      />
      <div className="absolute right-4 top-4 z-20 sm:right-6 sm:top-6">
        <ThemeToggle />
      </div>

      <div className="relative mx-auto flex min-h-screen w-full max-w-6xl flex-col justify-center px-6 py-14 lg:px-10">
        <div className="grid items-center gap-12 lg:grid-cols-[minmax(0,1.1fr)_minmax(0,25rem)]">
          <section className="flex flex-col">
            <div className="flex items-center gap-3">
              {logo !== null ? (
                <img
                  src={logo}
                  alt=""
                  className="h-9 w-auto max-w-[9rem] object-contain"
                />
              ) : (
                <div className="flex h-9 w-9 items-center justify-center rounded-md bg-primary text-sm font-semibold text-primary-foreground">
                  {branding.name.trim().charAt(0).toUpperCase() || "N"}
                </div>
              )}
              <p className="font-mono text-xs font-medium uppercase text-muted-foreground">
                Console do servidor
              </p>
            </div>

            <h1 className="mt-8 max-w-xl text-[40px] font-semibold leading-[44px] tracking-[-0.05em] text-foreground sm:text-5xl">
              {branding.name}
            </h1>
            {tagline !== "" ? (
              <p className="mt-4 max-w-xl font-heading text-xl font-semibold text-foreground">
                {tagline}
              </p>
            ) : null}
            <p className="mt-3 max-w-lg text-base leading-6 text-muted-foreground">
              Painel unificado de monitoramento, armazenamento, arquivos e
              transferências. Acesso protegido pela conta do sistema, com sessão
              no servidor e autorização por grupo.
            </p>

            <ul className="mt-10 grid max-w-xl gap-3 sm:grid-cols-3">
              {FEATURES.map((feature) => (
                <li
                  key={feature.index}
                  className="rounded-xl border border-border bg-card p-4 shadow-xs"
                >
                  <p className="font-mono text-xs text-muted-foreground">
                    {feature.index}
                  </p>
                  <p className="mt-2 text-sm font-medium text-foreground">
                    {feature.title}
                  </p>
                  <p className="mt-1 text-xs leading-4 text-muted-foreground">
                    {feature.body}
                  </p>
                </li>
              ))}
            </ul>
          </section>

          <section aria-label="Formulário de acesso">
            <div className="rounded-2xl border border-border bg-card p-7 shadow-sm sm:p-8">
              <p className="font-mono text-xs font-medium uppercase text-muted-foreground">
                Entrar
              </p>
              <h2 className="mt-1 font-heading text-xl text-foreground">
                Acessar o painel
              </h2>
              <p className="mt-1 text-sm text-muted-foreground">
                Use suas credenciais do sistema.
              </p>

              <form
                onSubmit={(event) => {
                  void handleSubmit(event);
                }}
                className="mt-6 flex flex-col gap-4"
                noValidate
              >
                {error !== null ? (
                  <Alert variant="destructive">
                    <AlertDescription>{error}</AlertDescription>
                  </Alert>
                ) : null}

                <Field label="Usuário" htmlFor="login-username">
                  <div className="relative">
                    <UserRound
                      className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground"
                      aria-hidden="true"
                    />
                    <Input
                      id="login-username"
                      name="username"
                      className="h-10 pl-9"
                      autoComplete="username"
                      autoCapitalize="none"
                      spellCheck={false}
                      autoFocus
                      maxLength={64}
                      value={username}
                      onChange={(event) => {
                        setUsername(event.target.value);
                      }}
                      placeholder="seu.usuario"
                      disabled={submitting}
                    />
                  </div>
                </Field>

                <Field label="Senha" htmlFor="login-password">
                  <div className="relative">
                    <LockKeyhole
                      className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground"
                      aria-hidden="true"
                    />
                    <Input
                      id="login-password"
                      name="password"
                      type="password"
                      className="h-10 pl-9"
                      autoComplete="current-password"
                      maxLength={1024}
                      value={password}
                      onChange={(event) => {
                        setPassword(event.target.value);
                      }}
                      placeholder="••••••••"
                      disabled={submitting}
                    />
                  </div>
                </Field>

                <Button
                  type="submit"
                  size="lg"
                  className="mt-2 h-12 w-full"
                  disabled={submitting}
                >
                  {submitting ? (
                    <Loader2Icon className="animate-spin" aria-hidden="true" />
                  ) : null}
                  Entrar
                  {submitting ? null : (
                    <ArrowRight className="h-4 w-4" aria-hidden="true" />
                  )}
                </Button>

                {branding.loginMessage !== undefined &&
                branding.loginMessage !== "" ? (
                  <p className="rounded-md border border-border bg-muted px-3 py-2 text-center text-xs text-muted-foreground">
                    {branding.loginMessage}
                  </p>
                ) : null}
              </form>
            </div>
          </section>
        </div>

        <footer className="mt-14 flex flex-col items-center justify-between gap-2 border-t border-border pt-6 text-xs text-muted-foreground sm:flex-row">
          <span>
            {branding.name} · {new Date().getFullYear()}
          </span>
          <span className="font-mono text-xs font-medium uppercase">
            PAM · sessão HttpOnly · SameSite Lax
          </span>
        </footer>
      </div>
    </div>
  );
}

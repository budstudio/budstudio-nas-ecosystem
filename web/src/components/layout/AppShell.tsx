import { useEffect, useMemo, useState } from "react";
import { NavLink, Outlet, useLocation } from "react-router-dom";
import { LogOut, Menu, X } from "lucide-react";
import { ModuleIcon } from "@/components/ModuleIcon";
import { ThemeToggle } from "@/components/layout/ThemeToggle";
import { Button } from "@/components/ui/button";
import { useAuth } from "@/hooks/useAuth";
import { useBranding } from "@/hooks/useBranding";
import { useEvents } from "@/hooks/useEvents";
import { useModules } from "@/hooks/useModules";
import { logoSrc } from "@/lib/branding";
import { cn } from "@/lib/utils";

interface NavItem {
  to: string;
  label: string;
  icon: string;
  end?: boolean;
}

function initials(name: string): string {
  const parts = name.split(/[._\s-]+/).filter((part) => part !== "");
  const first = parts[0]?.charAt(0) ?? "?";
  const second = parts.length > 1 ? (parts[parts.length - 1]?.charAt(0) ?? "") : (parts[0]?.charAt(1) ?? "");
  return `${first}${second}`.toUpperCase();
}

function roleLabel(isAdmin: boolean, groups: readonly string[]): string {
  if (isAdmin) {
    return "Administrador";
  }
  const shown = groups.filter((group) => group !== "users").slice(0, 2);
  return shown.length > 0 ? shown.join(", ") : "Sessão ativa";
}

export function AppShell() {
  const { user, logout, can } = useAuth();
  const { branding, theme } = useBranding();
  const { connected } = useEvents();
  const modules = useModules();
  const location = useLocation();
  const [mobileOpen, setMobileOpen] = useState(false);
  const [loggingOut, setLoggingOut] = useState(false);

  useEffect(() => {
    setMobileOpen(false);
  }, [location.pathname]);

  const navItems = useMemo<NavItem[]>(() => {
    const items: NavItem[] = [{ to: "/", label: "Visão geral", icon: "dashboard", end: true }];
    for (const mod of modules) {
      items.push({ to: mod.route, label: mod.name, icon: mod.icon });
    }
    items.push({ to: "/account", label: "Minha conta", icon: "account" });
    if (can("core:admin")) {
      items.push({ to: "/settings", label: "Configurações", icon: "settings" });
    }
    return items;
  }, [modules, can]);

  const currentTitle = useMemo(() => {
    if (location.pathname === "/") {
      return "Visão geral";
    }
    const matched = modules.find(
      (mod) => location.pathname === mod.route || location.pathname.startsWith(`${mod.route}/`),
    );
    if (matched !== undefined) {
      return matched.name;
    }
    if (location.pathname.startsWith("/account")) {
      return "Minha conta";
    }
    if (location.pathname.startsWith("/settings")) {
      return "Configurações";
    }
    return branding.name;
  }, [location.pathname, modules, branding.name]);

  const logo = logoSrc(branding, theme);

  const handleLogout = () => {
    setLoggingOut(true);
    void logout().finally(() => {
      setLoggingOut(false);
    });
  };

  return (
    <div className="flex min-h-screen bg-background">
      {mobileOpen ? (
        <button
          type="button"
          aria-label="Fechar menu de navegação"
          className="fixed inset-0 z-30 bg-black/40 lg:hidden"
          onClick={() => {
            setMobileOpen(false);
          }}
        />
      ) : null}

      <aside
        aria-label="Barra lateral"
        className={cn(
          "fixed inset-y-0 left-0 z-40 flex w-64 flex-col border-r border-border bg-background transition-transform duration-200 lg:sticky lg:top-0 lg:h-screen lg:translate-x-0",
          mobileOpen ? "translate-x-0" : "-translate-x-full",
        )}
      >
        <div className="flex h-16 items-center gap-3 border-b border-border px-4">
          {logo !== null ? (
            <img src={logo} alt="" className="h-8 w-auto max-w-[7rem] object-contain" />
          ) : (
            <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-md bg-primary text-sm font-semibold text-on-primary">
              {branding.name.trim().charAt(0).toUpperCase() || "N"}
            </div>
          )}
          <div className="min-w-0 flex-1">
            <p className="truncate text-sm font-semibold tracking-[-0.02em] text-foreground">{branding.name}</p>
            {branding.tagline !== undefined && branding.tagline !== "" ? (
              <p className="truncate text-xs text-muted">{branding.tagline}</p>
            ) : null}
          </div>
          <Button
            variant="ghost"
            size="icon"
            className="lg:hidden"
            onClick={() => {
              setMobileOpen(false);
            }}
            aria-label="Fechar menu"
          >
            <X className="h-4 w-4" aria-hidden="true" />
          </Button>
        </div>

        <nav aria-label="Navegação principal" className="flex flex-1 flex-col gap-0.5 overflow-y-auto px-3 py-4">
          <p className="px-3 pb-2 font-mono text-eyebrow uppercase text-muted">Módulos</p>
          {navItems.map((item) => (
            <NavLink
              key={item.to}
              to={item.to}
              end={item.end === true}
              onClick={() => {
                setMobileOpen(false);
              }}
              className={({ isActive }) =>
                cn(
                  "flex items-center gap-3 rounded-full border px-3 py-1.5 text-sm font-medium transition-colors",
                  isActive
                    ? "border-border bg-surface text-foreground shadow-panel"
                    : "border-transparent text-body hover:bg-surface-2 hover:text-foreground",
                )
              }
            >
              <ModuleIcon name={item.icon} className="h-4 w-4 shrink-0" />
              <span className="truncate">{item.label}</span>
            </NavLink>
          ))}
        </nav>

        <div className="border-t border-border p-3">
          <div className="flex items-center gap-3 rounded-xl border border-border bg-surface px-3 py-2 shadow-panel">
            <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full border border-border bg-surface-2 text-xs font-semibold text-foreground">
              {initials(user?.user ?? "")}
            </div>
            <div className="min-w-0 flex-1">
              <p className="truncate text-sm font-medium text-foreground">{user?.user}</p>
              <p className="truncate text-xs text-muted">{roleLabel(user?.is_admin ?? false, user?.groups ?? [])}</p>
            </div>
            <Button
              variant="ghost"
              size="icon"
              className="h-8 w-8"
              onClick={handleLogout}
              loading={loggingOut}
              aria-label="Sair"
              title="Sair"
            >
              {loggingOut ? null : <LogOut className="h-4 w-4" aria-hidden="true" />}
            </Button>
          </div>
        </div>
      </aside>

      <div className="flex min-h-screen min-w-0 flex-1 flex-col">
        <header className="sticky top-0 z-20 flex h-14 items-center gap-3 border-b border-border bg-background/85 px-4 backdrop-blur-xl sm:px-6 lg:px-8">
          <Button
            variant="ghost"
            size="icon"
            className="lg:hidden"
            onClick={() => {
              setMobileOpen(true);
            }}
            aria-label="Abrir menu de navegação"
          >
            <Menu className="h-4 w-4" aria-hidden="true" />
          </Button>
          <p className="truncate font-mono text-eyebrow uppercase text-muted">{currentTitle}</p>
          <div className="ml-auto flex items-center gap-3">
            <span
              title={connected ? "Eventos em tempo real conectados" : "Reconectando ao stream de eventos"}
              className="inline-flex items-center gap-2 font-mono text-eyebrow uppercase text-muted"
            >
              <span
                className={cn("h-1.5 w-1.5 rounded-full", connected ? "bg-success" : "bg-muted")}
                aria-hidden="true"
              />
              <span className="hidden sm:inline">{connected ? "Tempo real" : "Offline"}</span>
            </span>
            <ThemeToggle />
          </div>
        </header>

        <main className="mx-auto w-full max-w-7xl flex-1 px-4 py-8 sm:px-6 lg:px-10">
          <Outlet />
        </main>
      </div>
    </div>
  );
}

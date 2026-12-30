import { Suspense, useEffect, useMemo } from "react";
import { Outlet, useLocation } from "react-router-dom";
import { AppSidebar } from "@/components/app-sidebar";
import { SiteHeader } from "@/components/site-header";
import { PageSkeleton } from "@/components/ui/skeletons";
import { SidebarInset, SidebarProvider } from "@/components/ui/sidebar";
import { useBranding } from "@/hooks/useBranding";
import { sortModules, useModulesQuery } from "@/hooks/useModules";

export function AppShell() {
  const location = useLocation();
  const { branding } = useBranding();
  const modulesQuery = useModulesQuery();
  const modules = useMemo(
    () => sortModules(modulesQuery.data?.modules ?? []),
    [modulesQuery.data],
  );

  useEffect(() => {
    // Scroll to top on navigation between modules.
    window.scrollTo({ top: 0, behavior: "auto" });
  }, [location.pathname]);

  const title = useMemo(() => {
    if (location.pathname === "/") return "Visão geral";
    const matched = modules.find(
      (mod) =>
        location.pathname === mod.route ||
        location.pathname.startsWith(`${mod.route}/`),
    );
    if (matched !== undefined) return matched.name;
    if (location.pathname.startsWith("/account")) return "Minha conta";
    if (location.pathname.startsWith("/settings")) return "Configurações";
    return branding.name;
  }, [location.pathname, modules, branding.name]);

  return (
    <SidebarProvider
      style={
        {
          "--sidebar-width": "calc(var(--spacing) * 72)",
          "--header-height": "calc(var(--spacing) * 12)",
        } as React.CSSProperties
      }
    >
      <AppSidebar variant="inset" />
      <SidebarInset>
        <SiteHeader title={title} loading={modulesQuery.isPending} />
        <div className="flex flex-1 flex-col">
          <div className="@container/main flex flex-1 flex-col gap-2">
            <div className="flex flex-col gap-4 px-4 py-4 md:gap-6 md:py-6 lg:px-6">
              <Suspense fallback={<PageSkeleton />}>
                <Outlet />
              </Suspense>
            </div>
          </div>
        </div>
      </SidebarInset>
    </SidebarProvider>
  );
}

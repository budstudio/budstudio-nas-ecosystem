import { useEffect, useMemo, useState } from "react";
import type * as React from "react";
import { Link, useLocation } from "react-router-dom";
import { ChevronDown } from "lucide-react";
import { NavUser } from "@/components/nav-user";
import { ModuleIcon } from "@/components/ModuleIcon";
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarMenuSub,
  SidebarMenuSubButton,
  SidebarMenuSubItem,
  useSidebar,
} from "@/components/ui/sidebar";
import { useAuth } from "@/hooks/useAuth";
import { useBranding } from "@/hooks/useBranding";
import { useModulesQuery } from "@/hooks/useModules";
import { logoSrc } from "@/lib/branding";
import { Skeleton } from "@/components/ui/skeleton";
import {
  INTEGRATION_BASE_ROUTE,
  integrationNavGroups,
} from "@/lib/integrations-nav";
import { cn } from "cn";

interface NavItem {
  id: string;
  to: string;
  label: string;
  icon: string;
  hasIntegrationSubmenu: boolean;
}

export function AppSidebar({ ...props }: React.ComponentProps<typeof Sidebar>) {
  const { can } = useAuth();
  const { branding, theme, isLoading: brandingLoading } = useBranding();
  const modulesQuery = useModulesQuery();
  const modules = useMemo(
    () => modulesQuery.data?.modules ?? [],
    [modulesQuery.data],
  );
  const location = useLocation();
  const { isMobile, setOpenMobile, state } = useSidebar();
  const [integrationsOpen, setIntegrationsOpen] = useState(true);

  const logo = logoSrc(branding, theme);
  const integrationsActive = location.pathname.startsWith(INTEGRATION_BASE_ROUTE);

  useEffect(() => {
    if (integrationsActive) {
      setIntegrationsOpen(true);
    }
  }, [integrationsActive, location.pathname]);

  const mainItems = useMemo<NavItem[]>(() => {
    const items: NavItem[] = [
      {
        id: "dashboard",
        to: "/",
        label: "Visão geral",
        icon: "dashboard",
        hasIntegrationSubmenu: false,
      },
    ];
    for (const mod of modules) {
      items.push({
        id: mod.id,
        to: mod.route,
        label: mod.name,
        icon: mod.icon,
        hasIntegrationSubmenu:
          mod.id === "integrations" ||
          mod.route.startsWith(INTEGRATION_BASE_ROUTE),
      });
    }
    return items;
  }, [modules]);

  const secondaryItems = useMemo<NavItem[]>(() => {
    const items: NavItem[] = [];
    if (can("core:admin")) {
      items.push({
        id: "settings",
        to: "/settings",
        label: "Configurações",
        icon: "settings",
        hasIntegrationSubmenu: false,
      });
    }
    return items;
  }, [can]);

  const isItemActive = (to: string) =>
    to === "/"
      ? location.pathname === "/"
      : location.pathname === to || location.pathname.startsWith(`${to}/`);

  const closeMobile = () => {
    if (isMobile) {
      setOpenMobile(false);
    }
  };

  const renderIntegrationSubmenu = () => {
    if (state === "collapsed") {
      const firstItem = integrationNavGroups[0]?.items[0];
      if (firstItem === undefined) return null;
      return (
        <SidebarMenuSubItem>
          <SidebarMenuSubButton
            render={<Link to={firstItem.to} onClick={closeMobile} />}
            isActive={isItemActive(firstItem.to)}
          >
            <span>{firstItem.label}</span>
          </SidebarMenuSubButton>
        </SidebarMenuSubItem>
      );
    }
    return integrationNavGroups.map((group) => (
      <li key={group.id} className="list-none">
        <p className="px-3 pt-1 pb-0.5 font-mono text-[10px] font-medium uppercase tracking-wide text-sidebar-foreground/50">
          {group.label}
        </p>
        <SidebarMenuSub className="mx-0 border-l-0 px-0">
          {group.items.map((item) => (
            <SidebarMenuSubItem key={item.to}>
              <SidebarMenuSubButton
                render={<Link to={item.to} onClick={closeMobile} />}
                isActive={isItemActive(item.to)}
                title={item.description}
              >
                <ModuleIcon name={item.icon} />
                <span>{item.label}</span>
              </SidebarMenuSubButton>
            </SidebarMenuSubItem>
          ))}
        </SidebarMenuSub>
      </li>
    ));
  };

  const renderItems = (items: NavItem[]) =>
    items.map((item) => {
      if (!item.hasIntegrationSubmenu) {
        return (
          <SidebarMenuItem key={item.to}>
            <SidebarMenuButton
              render={<Link to={item.to} onClick={closeMobile} />}
              isActive={isItemActive(item.to)}
              tooltip={item.label}
            >
              <ModuleIcon name={item.icon} />
              <span>{item.label}</span>
            </SidebarMenuButton>
          </SidebarMenuItem>
        );
      }
      const active = isItemActive(item.to);
      return (
        <SidebarMenuItem key={item.to} className="flex flex-col gap-1">
          <SidebarMenuButton
            type="button"
            isActive={active}
            tooltip={item.label}
            aria-expanded={integrationsOpen}
            onClick={() => setIntegrationsOpen((open) => !open)}
          >
            <ModuleIcon name={item.icon} />
            <span>{item.label}</span>
            <ChevronDown
              className={cn(
                "ml-auto transition-transform duration-200",
                integrationsOpen && "rotate-180",
              )}
              aria-hidden="true"
            />
          </SidebarMenuButton>
          {integrationsOpen ? (
            <SidebarMenuSub className="mt-0">{renderIntegrationSubmenu()}</SidebarMenuSub>
          ) : null}
        </SidebarMenuItem>
      );
    });

  return (
    <Sidebar collapsible="icon" {...props}>
      <SidebarHeader>
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton
              size="lg"
              render={<Link to="/" onClick={closeMobile} />}
              tooltip={branding.name}
            >
              {brandingLoading ? (
                <Skeleton className="size-8 shrink-0 rounded-lg" />
              ) : logo !== null ? (
                <img
                  src={logo}
                  alt=""
                  className="size-8 shrink-0 rounded-lg object-contain"
                />
              ) : (
                <div className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-sidebar-primary text-sm font-semibold text-sidebar-primary-foreground">
                  {branding.name.trim().charAt(0).toUpperCase() || "N"}
                </div>
              )}
              {brandingLoading ? (
                <div className="flex flex-1 flex-col gap-1.5">
                  <Skeleton className="h-4 w-24" />
                  <Skeleton className="h-3 w-32" />
                </div>
              ) : (
                <div className="grid flex-1 text-left text-sm leading-tight">
                  <span className="truncate font-medium">{branding.name}</span>
                  {branding.tagline !== undefined && branding.tagline !== "" ? (
                    <span className="truncate text-xs text-muted-foreground">
                      {branding.tagline}
                    </span>
                  ) : null}
                </div>
              )}
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarHeader>
      <SidebarContent>
        <SidebarGroup>
          <SidebarGroupLabel>Módulos</SidebarGroupLabel>
          <SidebarGroupContent>
            <SidebarMenu>
              {modulesQuery.isPending ? (
                <>
                  {Array.from({ length: 4 }, (_, index) => (
                    <SidebarMenuItem key={index}>
                      <div className="flex h-8 items-center gap-2 px-2">
                        <Skeleton className="size-4 rounded" />
                        <Skeleton className="h-4 flex-1" />
                      </div>
                    </SidebarMenuItem>
                  ))}
                </>
              ) : (
                renderItems(mainItems)
              )}
            </SidebarMenu>
          </SidebarGroupContent>
        </SidebarGroup>
        {secondaryItems.length > 0 ? (
          <SidebarGroup className="mt-auto">
            <SidebarGroupContent>
              <SidebarMenu>{renderItems(secondaryItems)}</SidebarMenu>
            </SidebarGroupContent>
          </SidebarGroup>
        ) : null}
      </SidebarContent>
      <SidebarFooter>
        <NavUser />
      </SidebarFooter>
    </Sidebar>
  );
}

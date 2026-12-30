import { useNavigate } from "react-router-dom";
import {
  CircleUserRoundIcon,
  EllipsisVerticalIcon,
  LogOutIcon,
  Settings2Icon,
} from "lucide-react";
import { Avatar, AvatarFallback } from "@/components/ui/avatar";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import {
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  useSidebar,
} from "@/components/ui/sidebar";
import { useAuth } from "@/hooks/useAuth";

function initials(name: string): string {
  const parts = name.split(/[._\s-]+/).filter((part) => part !== "");
  const first = parts[0]?.charAt(0) ?? "?";
  const second =
    parts.length > 1
      ? (parts[parts.length - 1]?.charAt(0) ?? "")
      : (parts[0]?.charAt(1) ?? "");
  return `${first}${second}`.toUpperCase();
}

function roleLabel(isAdmin: boolean, groups: readonly string[]): string {
  if (isAdmin) {
    return "Administrador";
  }
  const shown = groups.filter((group) => group !== "users").slice(0, 2);
  return shown.length > 0 ? shown.join(", ") : "Sessão ativa";
}

export function NavUser() {
  const { user, logout, can } = useAuth();
  const { isMobile } = useSidebar();
  const navigate = useNavigate();

  if (user === null) {
    return null;
  }

  const fallback = initials(user.user);
  const subtitle = roleLabel(user.is_admin, user.groups);

  const handleLogout = () => {
    void logout().finally(() => {
      void navigate("/login", { replace: true });
    });
  };

  return (
    <SidebarMenu>
      <SidebarMenuItem>
        <DropdownMenu>
          <DropdownMenuTrigger
            render={
              <SidebarMenuButton size="lg" className="aria-expanded:bg-muted" />
            }
          >
            <Avatar className="size-8 rounded-lg">
              <AvatarFallback className="rounded-lg">{fallback}</AvatarFallback>
            </Avatar>
            <div className="grid flex-1 text-left text-sm leading-tight">
              <span className="truncate font-medium">{user.user}</span>
              <span className="truncate text-xs text-muted-foreground">
                {subtitle}
              </span>
            </div>
            <EllipsisVerticalIcon className="ml-auto size-4" />
          </DropdownMenuTrigger>
          <DropdownMenuContent
            className="min-w-56"
            side={isMobile ? "bottom" : "right"}
            align="end"
            sideOffset={4}
          >
            <DropdownMenuGroup>
              <DropdownMenuLabel className="p-0 font-normal">
                <div className="flex items-center gap-2 px-1 py-1.5 text-left text-sm">
                  <Avatar className="size-8">
                    <AvatarFallback className="rounded-lg">
                      {fallback}
                    </AvatarFallback>
                  </Avatar>
                  <div className="grid flex-1 text-left text-sm leading-tight">
                    <span className="truncate font-medium">{user.user}</span>
                    <span className="truncate text-xs text-muted-foreground">
                      {subtitle}
                    </span>
                  </div>
                </div>
              </DropdownMenuLabel>
            </DropdownMenuGroup>
            <DropdownMenuSeparator />
            <DropdownMenuGroup>
              <DropdownMenuItem onClick={() => void navigate("/account")}>
                <CircleUserRoundIcon />
                Minha conta
              </DropdownMenuItem>
              {can("core:admin") ? (
                <DropdownMenuItem onClick={() => void navigate("/settings")}>
                  <Settings2Icon />
                  Configurações
                </DropdownMenuItem>
              ) : null}
            </DropdownMenuGroup>
            <DropdownMenuSeparator />
            <DropdownMenuItem variant="destructive" onClick={handleLogout}>
              <LogOutIcon />
              Sair
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </SidebarMenuItem>
    </SidebarMenu>
  );
}

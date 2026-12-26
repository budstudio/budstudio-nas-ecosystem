import { Outlet } from "react-router-dom";
import { Forbidden } from "@/components/layout/Forbidden";
import { useAuth } from "@/hooks/useAuth";

/** Route guard for module pages; renders the shared 403 surface when denied. */
export function RequirePermission({ permission }: { permission: string }) {
  const { can } = useAuth();
  if (!can(permission)) {
    return <Forbidden permission={permission} />;
  }
  return <Outlet />;
}

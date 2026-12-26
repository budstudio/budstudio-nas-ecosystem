import { Navigate, Outlet, useLocation } from "react-router-dom";
import { Loader2 } from "lucide-react";
import { ErrorState } from "@/components/ui/empty-state";
import { useAuth } from "@/hooks/useAuth";
import { useBranding } from "@/hooks/useBranding";

export function RequireAuth() {
  const { user, isLoading, error, refetch } = useAuth();
  const { branding } = useBranding();
  const location = useLocation();

  if (isLoading) {
    return (
      <div className="flex min-h-screen items-center justify-center">
        <div className="flex flex-col items-center gap-3 text-muted">
          <Loader2 className="h-6 w-6 animate-spin text-primary" aria-hidden="true" />
          <p className="text-sm">
            Carregando <span className="font-medium text-foreground">{branding.name}</span>…
          </p>
        </div>
      </div>
    );
  }

  if (user === null) {
    if (error !== null && error !== undefined) {
      return (
        <div className="flex min-h-screen items-center justify-center px-4">
          <ErrorState
            className="w-full max-w-md"
            message="Não foi possível verificar a sessão com o servidor."
            onRetry={refetch}
          />
        </div>
      );
    }
    return <Navigate to="/login" replace state={{ from: location.pathname }} />;
  }

  return <Outlet />;
}

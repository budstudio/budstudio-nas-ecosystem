import { Navigate, Outlet, useLocation } from "react-router-dom";
import { ErrorState } from "@/components/ui/empty-state";
import { AuthLoadingSkeleton } from "@/components/ui/skeletons";
import { useAuth } from "@/hooks/useAuth";

export function RequireAuth() {
  const { user, isLoading, error, refetch } = useAuth();
  const location = useLocation();

  if (isLoading) {
    return <AuthLoadingSkeleton />;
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
    return (
      <Navigate
        to="/login"
        replace
        state={{ from: `${location.pathname}${location.search}` }}
      />
    );
  }

  return <Outlet />;
}

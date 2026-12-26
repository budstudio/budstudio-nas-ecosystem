import { lazy, Suspense } from "react";
import { Navigate, Route, Routes } from "react-router-dom";
import { Loader2 } from "lucide-react";
import { AppShell } from "@/components/layout/AppShell";
import { RequireAuth } from "@/components/layout/RequireAuth";
import { RequirePermission } from "@/components/layout/RequirePermission";
import { useAuth } from "@/hooks/useAuth";
import { EventsProvider } from "@/hooks/useEvents";

const LoginPage = lazy(() => import("@/pages/LoginPage"));
const DashboardPage = lazy(() => import("@/pages/DashboardPage"));
const NetworkPage = lazy(() => import("@/pages/NetworkPage"));
const StoragePage = lazy(() => import("@/pages/StoragePage"));
const ActivityPage = lazy(() => import("@/pages/ActivityPage"));
const FilesPage = lazy(() => import("@/pages/FilesPage"));
const TransfersPage = lazy(() => import("@/pages/TransfersPage"));
const IntegrationsPage = lazy(() => import("@/pages/IntegrationsPage"));
const AccountPage = lazy(() => import("@/pages/AccountPage"));
const SettingsPage = lazy(() => import("@/pages/SettingsPage"));
const NotFoundPage = lazy(() => import("@/pages/NotFoundPage"));

function RouteFallback() {
  return (
    <div className="flex min-h-screen items-center justify-center bg-background">
      <div className="flex items-center gap-2 font-mono text-eyebrow uppercase text-muted">
        <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" />
        Carregando módulo…
      </div>
    </div>
  );
}

export default function App() {
  const { user } = useAuth();

  return (
    <EventsProvider enabled={user !== null}>
      <Suspense fallback={<RouteFallback />}>
        <Routes>
          <Route path="/login" element={<LoginPage />} />

          {/* Legacy paths; the core and nginx also issue 301 redirects. */}
          <Route path="/apps" element={<Navigate to="/" replace />} />
          <Route path="/nas-status" element={<Navigate to="/network" replace />} />
          <Route path="/transfer" element={<Navigate to="/transfers" replace />} />
          <Route path="/explorer" element={<Navigate to="/files" replace />} />
          <Route path="/dl" element={<Navigate to="/files" replace />} />
          <Route path="/gdrive-backup-tool" element={<Navigate to="/integrations" replace />} />

          <Route element={<RequireAuth />}>
            <Route element={<AppShell />}>
              <Route element={<RequirePermission permission="dashboard:read" />}>
                <Route index element={<DashboardPage />} />
              </Route>

              <Route element={<RequirePermission permission="network:read" />}>
                <Route path="network" element={<NetworkPage />} />
              </Route>

              <Route element={<RequirePermission permission="storage:read" />}>
                <Route path="storage" element={<StoragePage />} />
              </Route>

              <Route element={<RequirePermission permission="activity:read" />}>
                <Route path="activity" element={<ActivityPage />} />
              </Route>

              <Route element={<RequirePermission permission="files:read" />}>
                <Route path="files" element={<FilesPage />} />
              </Route>

              <Route element={<RequirePermission permission="transfers:read" />}>
                <Route path="transfers" element={<TransfersPage />} />
              </Route>

              <Route element={<RequirePermission permission="integrations:read" />}>
                <Route path="integrations" element={<IntegrationsPage />} />
              </Route>

              <Route path="account" element={<AccountPage />} />

              <Route element={<RequirePermission permission="core:admin" />}>
                <Route path="settings" element={<SettingsPage />} />
              </Route>

              <Route path="*" element={<NotFoundPage />} />
            </Route>
          </Route>
        </Routes>
      </Suspense>
    </EventsProvider>
  );
}

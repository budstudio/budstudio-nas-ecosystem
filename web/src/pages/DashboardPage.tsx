import { useMemo } from "react";
import { Link } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import {
  Activity,
  ArrowDownUp,
  Cpu,
  Gauge,
  HardDrive,
  MemoryStick,
  Server,
  Timer,
  Users,
} from "lucide-react";
import type { EChartsOption } from "echarts";
import { Chart } from "@/components/Chart";
import { Badge } from "@/components/ui/badge";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { EmptyState, ErrorState } from "@/components/ui/empty-state";
import { PageHeader } from "@/components/ui/page-header";
import { Progress, usageTone } from "@/components/ui/progress";
import { Skeleton } from "@/components/ui/skeleton";
import { StatCard } from "@/components/ui/stat-card";
import { useAuth } from "@/hooks/useAuth";
import { useBranding, useChartPalette } from "@/hooks/useBranding";
import { useEvents } from "@/hooks/useEvents";
import { api, errorMessage } from "@/lib/api";
import { describeEvent, eventTime } from "@/lib/events";
import {
  formatAxisTime,
  formatBps,
  formatBytes,
  formatCount,
  formatDuration,
  formatPercent,
} from "@/lib/format";

function toNumber(value: unknown): number {
  if (typeof value === "number" && Number.isFinite(value)) {
    return value;
  }
  if (typeof value === "string") {
    const parsed = Number(value);
    return Number.isFinite(parsed) ? parsed : 0;
  }
  return 0;
}

const toneDot: Record<string, string> = {
  success: "bg-success",
  warning: "bg-warning",
  danger: "bg-danger",
  info: "bg-primary",
  neutral: "bg-muted",
};

export default function DashboardPage() {
  const { user, can } = useAuth();
  const { branding } = useBranding();
  const palette = useChartPalette();
  const { events, connected } = useEvents();
  const canNetwork = can("network:read");
  const canStorage = can("storage:read");

  const networkQuery = useQuery({
    queryKey: ["network", "summary"],
    queryFn: ({ signal }) => api.networkSummary(signal),
    enabled: canNetwork,
    refetchInterval: 5000,
  });

  const historyQuery = useQuery({
    queryKey: ["network", "history", "1h"],
    queryFn: ({ signal }) => api.networkHistory("1h", signal),
    enabled: canNetwork,
    refetchInterval: 20000,
  });

  const storageQuery = useQuery({
    queryKey: ["storage", "summary"],
    queryFn: ({ signal }) => api.storageSummary(signal),
    enabled: canStorage,
    refetchInterval: 30000,
  });

  const network = networkQuery.data;
  const storage = storageQuery.data;

  const trafficOption = useMemo<EChartsOption>(() => {
    const points = historyQuery.data?.points ?? [];
    return {
      backgroundColor: "transparent",
      color: [palette.rx, palette.tx],
      grid: { left: 12, right: 16, top: 36, bottom: 8, containLabel: true },
      legend: { top: 0, right: 0, icon: "roundRect", textStyle: { color: palette.muted } },
      tooltip: {
        trigger: "axis",
        backgroundColor: palette.tooltipBg,
        borderColor: palette.tooltipBorder,
        textStyle: { color: palette.text },
        valueFormatter: (value) => formatBps(toNumber(value)),
      },
      xAxis: {
        type: "time",
        axisLine: { lineStyle: { color: palette.grid } },
        axisLabel: { color: palette.muted, formatter: (value: number) => formatAxisTime(Math.round(value / 1000)) },
        splitLine: { show: false },
      },
      yAxis: {
        type: "value",
        axisLabel: { color: palette.muted, formatter: (value: number) => formatBytes(value) },
        splitLine: { lineStyle: { color: palette.grid } },
      },
      series: [
        {
          name: "Recebido",
          type: "line",
          smooth: true,
          showSymbol: false,
          lineStyle: { width: 2, color: palette.rx },
          itemStyle: { color: palette.rx },
          areaStyle: { opacity: 0.12 },
          data: points.map((p) => [p.ts * 1000, p.rx] as [number, number]),
        },
        {
          name: "Enviado",
          type: "line",
          smooth: true,
          showSymbol: false,
          lineStyle: { width: 2, color: palette.tx },
          itemStyle: { color: palette.tx },
          areaStyle: { opacity: 0.1 },
          data: points.map((p) => [p.ts * 1000, p.tx] as [number, number]),
        },
      ],
    };
  }, [historyQuery.data, palette]);

  const volumes = storage?.volumes ?? [];
  const alerted = volumes.filter((vol) => vol.alert || vol.progress !== undefined).length;
  const mem = network?.memory;
  const memUsedPct = mem !== undefined && mem.total > 0 ? ((mem.total - mem.available) / mem.total) * 100 : 0;
  const recentEvents = events.slice(0, 8);

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title="Visão geral"
        description={`Bem-vindo de volta, ${user?.user ?? ""}. Estado atual de ${branding.name}.`}
      />

      {networkQuery.error !== null ? (
        <ErrorState
          message={`Falha ao carregar métricas de rede: ${errorMessage(networkQuery.error)}`}
          onRetry={() => {
            void networkQuery.refetch();
          }}
        />
      ) : null}

      <section aria-label="Indicadores principais" className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <StatCard
          label="Tráfego atual"
          value={canNetwork ? formatBps((network?.rx_bps ?? 0) + (network?.tx_bps ?? 0)) : "—"}
          hint={
            canNetwork && network !== undefined
              ? `↓ ${formatBps(network.rx_bps)} · ↑ ${formatBps(network.tx_bps)}`
              : canNetwork
                ? "Coletando…"
                : "Sem permissão network:read"
          }
          icon={<ArrowDownUp className="h-5 w-5" aria-hidden="true" />}
          tone="accent"
          loading={canNetwork && networkQuery.isPending}
        />
        <StatCard
          label="Utilização da rede"
          value={canNetwork ? formatPercent(network?.util_pct ?? 0) : "—"}
          hint={
            canNetwork && network !== undefined && network.capacity_bps > 0
              ? `Capacidade ${formatBps(network.capacity_bps)}`
              : "Capacidade não configurada"
          }
          icon={<Gauge className="h-5 w-5" aria-hidden="true" />}
          tone="primary"
          loading={canNetwork && networkQuery.isPending}
        />
        <StatCard
          label="Sessões SMB"
          value={canNetwork ? formatCount(network?.smb_sessions ?? 0) : "—"}
          hint={canNetwork ? "Conexões Samba ativas" : "Sem permissão network:read"}
          icon={<Users className="h-5 w-5" aria-hidden="true" />}
          tone="success"
          loading={canNetwork && networkQuery.isPending}
        />
        <StatCard
          label="Volumes em alerta"
          value={canStorage ? formatCount(alerted) : "—"}
          hint={canStorage ? `${volumes.length} volumes monitorados` : "Sem permissão storage:read"}
          icon={<HardDrive className="h-5 w-5" aria-hidden="true" />}
          tone={alerted > 0 ? "warning" : "neutral"}
          loading={canStorage && storageQuery.isPending}
        />
      </section>

      {canNetwork && network !== undefined ? (
        <Card>
          <CardContent className="flex flex-wrap items-center gap-x-8 gap-y-3 py-4">
            <div className="flex items-center gap-2 text-sm">
              <Server className="h-4 w-4 text-muted" aria-hidden="true" />
              <span className="text-muted">Servidor</span>
              <span className="font-medium">{network.host || "—"}</span>
            </div>
            <div className="flex items-center gap-2 text-sm">
              <Timer className="h-4 w-4 text-muted" aria-hidden="true" />
              <span className="text-muted">Uptime</span>
              <span className="font-medium tabular-nums">{formatDuration(network.uptime_seconds)}</span>
            </div>
            <div className="flex items-center gap-2 text-sm">
              <Cpu className="h-4 w-4 text-muted" aria-hidden="true" />
              <span className="text-muted">CPU</span>
              <span className="font-medium tabular-nums">{formatPercent(network.cpu_pct)}</span>
            </div>
            <div className="flex min-w-[200px] flex-1 items-center gap-2 text-sm">
              <MemoryStick className="h-4 w-4 text-muted" aria-hidden="true" />
              <span className="text-muted">Memória</span>
              <div className="w-24">
                <Progress value={memUsedPct} tone={usageTone(memUsedPct)} size="sm" label="Uso de memória" />
              </div>
              <span className="font-medium tabular-nums">
                {formatBytes(mem?.total ?? 0)} total
              </span>
            </div>
          </CardContent>
        </Card>
      ) : null}

      <div className="grid gap-6 xl:grid-cols-[1.6fr_1fr]">
        <Card>
          <CardHeader className="flex-row items-start justify-between gap-3">
            <div>
              <CardTitle>Tráfego de rede</CardTitle>
              <CardDescription>Última hora · recebido e enviado</CardDescription>
            </div>
            <Badge tone="accent">1h</Badge>
          </CardHeader>
          <CardContent>
            {!canNetwork ? (
              <EmptyState
                icon={<Gauge className="h-5 w-5" aria-hidden="true" />}
                title="Módulo de rede indisponível"
                description="Sua conta não possui a permissão network:read."
              />
            ) : historyQuery.isPending ? (
              <Skeleton className="h-[280px] w-full" />
            ) : (historyQuery.data?.points.length ?? 0) === 0 ? (
              <EmptyState
                title="Ainda sem amostras"
                description="As amostras de tráfego são gravadas a cada minuto."
              />
            ) : (
              <Chart option={trafficOption} height={280} ariaLabel="Gráfico de tráfego de rede da última hora" />
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="flex-row items-start justify-between gap-3">
            <div>
              <CardTitle>Volumes</CardTitle>
              <CardDescription>Uso atual por volume montado</CardDescription>
            </div>
            <Link to="/storage" className="text-xs font-medium text-primary hover:underline">
              Ver detalhes
            </Link>
          </CardHeader>
          <CardContent className="flex flex-col gap-4">
            {!canStorage ? (
              <EmptyState
                icon={<HardDrive className="h-5 w-5" aria-hidden="true" />}
                title="Módulo de armazenamento indisponível"
                description="Sua conta não possui a permissão storage:read."
              />
            ) : storageQuery.isPending ? (
              <>
                <Skeleton className="h-12 w-full" />
                <Skeleton className="h-12 w-full" />
                <Skeleton className="h-12 w-full" />
              </>
            ) : storageQuery.error !== null ? (
              <ErrorState
                message={errorMessage(storageQuery.error)}
                onRetry={() => {
                  void storageQuery.refetch();
                }}
              />
            ) : volumes.length === 0 ? (
              <EmptyState title="Nenhum volume encontrado" description="Nenhum ponto de montagem monitorado." />
            ) : (
              volumes.map((vol) => (
                <div key={vol.mount} className="flex flex-col gap-1.5">
                  <div className="flex items-center justify-between gap-2 text-sm">
                    <div className="flex min-w-0 items-center gap-2">
                      <span className="truncate font-medium capitalize">{vol.name}</span>
                      {vol.raid !== undefined ? <Badge tone="primary">{vol.raid}</Badge> : null}
                      {vol.alert ? <Badge tone="warning">Alerta</Badge> : null}
                    </div>
                    <span className="shrink-0 tabular-nums text-muted">
                      {vol.online ? formatPercent(vol.usage.used_pct) : "offline"}
                    </span>
                  </div>
                  <Progress value={vol.online ? vol.usage.used_pct : 0} tone={usageTone(vol.usage.used_pct)} label={`Uso de ${vol.name}`} />
                  <div className="flex items-center justify-between text-[11px] text-muted">
                    <span className="truncate font-mono">{vol.mount}</span>
                    <span className="tabular-nums">
                      {formatBytes(vol.usage.used_bytes)} / {formatBytes(vol.usage.total_bytes)}
                    </span>
                  </div>
                </div>
              ))
            )}
          </CardContent>
        </Card>
      </div>

      <Card>
        <CardHeader className="flex-row items-start justify-between gap-3">
          <div>
            <CardTitle>Eventos recentes</CardTitle>
            <CardDescription>Stream de eventos do servidor em tempo real</CardDescription>
          </div>
          <Badge tone={connected ? "success" : "neutral"}>{connected ? "Conectado" : "Desconectado"}</Badge>
        </CardHeader>
        <CardContent className="p-0">
          {recentEvents.length === 0 ? (
            <EmptyState
              icon={<Activity className="h-5 w-5" aria-hidden="true" />}
              title="Nenhum evento recente"
              description="Alertas de armazenamento, saturação de rede e eventos de login aparecerão aqui."
            />
          ) : (
            <ul className="divide-y divide-border/50">
              {recentEvents.map((ev) => {
                const info = describeEvent(ev);
                return (
                  <li key={ev.id} className="flex items-start gap-3 px-5 py-3">
                    <span className={`mt-1.5 h-2 w-2 shrink-0 rounded-full ${toneDot[info.tone] ?? "bg-muted"}`} aria-hidden="true" />
                    <div className="min-w-0 flex-1">
                      <p className="text-sm font-medium">{info.title}</p>
                      <p className="truncate text-xs text-muted">{info.detail}</p>
                    </div>
                    <time className="shrink-0 text-[11px] tabular-nums text-muted" dateTime={ev.at}>
                      {eventTime(ev)}
                    </time>
                  </li>
                );
              })}
            </ul>
          )}
        </CardContent>
      </Card>
    </div>
  );
}

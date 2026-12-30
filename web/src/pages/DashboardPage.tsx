import { useMemo } from "react";
import { Link } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import {
  Activity,
  Cpu,
  Gauge,
  HardDrive,
  MemoryStick,
  Server,
  Timer,
} from "lucide-react";
import type { EChartsOption } from "echarts";
import { ChartAreaInteractive } from "@/components/chart-area-interactive";
import { SectionCards } from "@/components/section-cards";
import { ServicesStatusCard } from "@/components/services-status";
import { Badge } from "@/components/ui/badge";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { EmptyState, ErrorState } from "@/components/ui/empty-state";
import { PageHeader } from "@/components/ui/page-header";
import { Progress } from "@/components/ui/progress";
import { Skeleton } from "@/components/ui/skeleton";
import { ListRowsSkeleton, TableSkeleton } from "@/components/ui/skeletons";
import { useAuth } from "@/hooks/useAuth";
import { useBranding, useChartPalette } from "@/hooks/useBranding";
import { useEvents } from "@/hooks/useEvents";
import { api, errorMessage } from "@/lib/api";
import { describeEvent, eventTime } from "@/lib/events";
import {
  formatAxisTime,
  formatBps,
  formatBytes,
  formatDuration,
  formatPercent,
} from "@/lib/format";
import { progressClass, usageTone } from "@/lib/status";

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
  danger: "bg-destructive",
  info: "bg-primary",
  neutral: "bg-muted-foreground",
};

export default function DashboardPage() {
  const { user, can } = useAuth();
  const { branding } = useBranding();
  const palette = useChartPalette();
  const { events, connected, loading: eventsLoading } = useEvents();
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
      grid: { left: 12, right: 16, top: 32, bottom: 8, containLabel: true },
      legend: {
        top: 0,
        right: 0,
        icon: "roundRect",
        textStyle: { color: palette.muted },
      },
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
        axisLabel: {
          color: palette.muted,
          formatter: (value: number) =>
            formatAxisTime(Math.round(value / 1000)),
        },
        splitLine: { show: false },
      },
      yAxis: {
        type: "value",
        axisLabel: {
          color: palette.muted,
          formatter: (value: number) => formatBytes(value),
        },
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
  const alerted = volumes.filter(
    (vol) => vol.alert || vol.progress !== undefined,
  ).length;
  const mem = network?.memory;
  const memUsed = mem !== undefined ? mem.total - mem.available : 0;
  const memUsedPct =
    mem !== undefined && mem.total > 0
      ? (memUsed / mem.total) * 100
      : 0;
  const swapUsed =
    mem !== undefined ? Math.max(0, mem.swap_total - mem.swap_free) : 0;
  const swapUsedPct =
    mem !== undefined && mem.swap_total > 0
      ? (swapUsed / mem.swap_total) * 100
      : 0;
  const recentEvents = events.slice(0, 8);
  const totalTraffic = (network?.rx_bps ?? 0) + (network?.tx_bps ?? 0);

  return (
    <div className="flex flex-col gap-4 md:gap-6">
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

      <SectionCards
        loadingNetwork={canNetwork && networkQuery.isPending}
        loadingStorage={canStorage && storageQuery.isPending}
        canNetwork={canNetwork}
        canStorage={canStorage}
        trafficBps={totalTraffic}
        rxBps={network?.rx_bps ?? 0}
        txBps={network?.tx_bps ?? 0}
        utilPct={network?.util_pct ?? 0}
        capacityBps={network?.capacity_bps ?? 0}
        smbSessions={network?.smb_sessions ?? 0}
        volumeCount={volumes.length}
        alertedCount={alerted}
      />

      {canNetwork ? (
        <div className="grid gap-4 md:gap-6 xl:grid-cols-[1.2fr_1fr]">
          <Card>
            <CardHeader>
              <CardTitle className="flex items-center gap-2">
                <Server
                  className="h-4 w-4 text-muted-foreground"
                  aria-hidden="true"
                />
                Sistema
              </CardTitle>
              <CardDescription>
                {network !== undefined
                  ? `${network.host || "—"} · uptime ${formatDuration(network.uptime_seconds)}`
                  : "Carregando dados do servidor…"}
              </CardDescription>
            </CardHeader>
            <CardContent className="flex flex-col gap-5">
              {networkQuery.isPending || network === undefined ? (
                <>
                  <div className="flex flex-col gap-2">
                    <div className="flex items-center justify-between">
                      <Skeleton className="h-4 w-24" />
                      <Skeleton className="h-4 w-12" />
                    </div>
                    <Skeleton className="h-2 w-full" />
                  </div>
                  <div className="flex flex-col gap-2">
                    <div className="flex items-center justify-between">
                      <Skeleton className="h-4 w-24" />
                      <Skeleton className="h-4 w-28" />
                    </div>
                    <Skeleton className="h-2 w-full" />
                  </div>
                  <div className="flex flex-col gap-2">
                    <div className="flex items-center justify-between">
                      <Skeleton className="h-4 w-24" />
                      <Skeleton className="h-4 w-28" />
                    </div>
                    <Skeleton className="h-2 w-full" />
                  </div>
                </>
              ) : (
                <>
                  <div className="flex flex-col gap-2">
                    <div className="flex items-center justify-between text-sm">
                      <span className="flex items-center gap-2 text-muted-foreground">
                        <Cpu className="h-4 w-4" aria-hidden="true" /> CPU
                      </span>
                      <span className="font-medium tabular-nums">
                        {formatPercent(network.cpu_pct)}
                      </span>
                    </div>
                    <Progress
                      value={network.cpu_pct}
                      aria-label="Uso de CPU"
                      className={progressClass(usageTone(network.cpu_pct))}
                    />
                  </div>
                  <div className="flex flex-col gap-2">
                    <div className="flex items-center justify-between text-sm">
                      <span className="flex items-center gap-2 text-muted-foreground">
                        <MemoryStick className="h-4 w-4" aria-hidden="true" />
                        Memória
                      </span>
                      <span className="font-medium tabular-nums">
                        {formatBytes(memUsed)} / {formatBytes(mem?.total ?? 0)}
                        {" "}
                        <span className="text-muted-foreground">
                          ({formatPercent(memUsedPct)})
                        </span>
                      </span>
                    </div>
                    <Progress
                      value={memUsedPct}
                      aria-label="Uso de memória"
                      className={progressClass(usageTone(memUsedPct))}
                    />
                    <p className="text-[11px] text-muted-foreground">
                      Disponível para novos processos:{" "}
                      {formatBytes(mem?.available ?? 0)} · cache{" "}
                      {formatBytes(mem?.cached ?? 0)}
                    </p>
                  </div>
                  <div className="flex flex-col gap-2">
                    <div className="flex items-center justify-between text-sm">
                      <span className="flex items-center gap-2 text-muted-foreground">
                        <Gauge className="h-4 w-4" aria-hidden="true" />
                        Swap
                      </span>
                      <span className="font-medium tabular-nums">
                        {formatBytes(swapUsed)} /{" "}
                        {formatBytes(mem?.swap_total ?? 0)}
                        {" "}
                        <span className="text-muted-foreground">
                          ({formatPercent(swapUsedPct)})
                        </span>
                      </span>
                    </div>
                    <Progress
                      value={swapUsedPct}
                      aria-label="Uso de swap"
                      className={progressClass(usageTone(swapUsedPct), "sm")}
                    />
                  </div>
                  <div className="flex items-center gap-2 border-t border-border pt-3 text-xs text-muted-foreground">
                    <Timer className="h-3.5 w-3.5" aria-hidden="true" />
                    <span>
                      Uptime: {formatDuration(network.uptime_seconds)}
                    </span>
                  </div>
                </>
              )}
            </CardContent>
          </Card>
          <ServicesStatusCard />
        </div>
      ) : null}
      {!canNetwork ? <ServicesStatusCard /> : null}

      <div className="grid gap-4 md:gap-6 xl:grid-cols-[1.6fr_1fr]">
        <ChartAreaInteractive
          title="Tráfego de rede"
          description="Amostras por minuto · recebido e enviado"
          option={trafficOption}
          loading={canNetwork && historyQuery.isPending}
          empty={!canNetwork || (historyQuery.data?.points.length ?? 0) === 0}
          emptyMessage={
            !canNetwork
              ? "Sua conta não possui a permissão network:read."
              : "As amostras de tráfego são gravadas a cada minuto."
          }
          canView={canNetwork}
        />

        <Card>
          <CardHeader className="flex flex-row items-start justify-between gap-3">
            <div>
              <CardTitle>Volumes</CardTitle>
              <CardDescription>Uso atual por volume montado</CardDescription>
            </div>
            <Link
              to="/storage"
              className="text-xs font-medium text-foreground underline-offset-4 hover:underline"
            >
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
              <ListRowsSkeleton rows={3} />
            ) : storageQuery.error !== null ? (
              <ErrorState
                message={errorMessage(storageQuery.error)}
                onRetry={() => {
                  void storageQuery.refetch();
                }}
              />
            ) : volumes.length === 0 ? (
              <EmptyState
                title="Nenhum volume encontrado"
                description="Nenhum ponto de montagem monitorado."
              />
            ) : (
              volumes.map((vol) => (
                <div key={vol.mount} className="flex flex-col gap-1.5">
                  <div className="flex items-center justify-between gap-2 text-sm">
                    <div className="flex min-w-0 items-center gap-2">
                      <span className="truncate font-medium capitalize">
                        {vol.name}
                      </span>
                      {vol.raid !== undefined ? (
                        <Badge variant="outline">{vol.raid}</Badge>
                      ) : null}
                      {vol.alert ? (
                        <Badge variant="destructive">Alerta</Badge>
                      ) : null}
                    </div>
                    <span className="shrink-0 tabular-nums text-muted-foreground">
                      {vol.online
                        ? formatPercent(vol.usage.used_pct)
                        : "offline"}
                    </span>
                  </div>
                  <Progress
                    value={vol.online ? vol.usage.used_pct : 0}
                    aria-label={`Uso de ${vol.name}`}
                    className={progressClass(usageTone(vol.usage.used_pct))}
                  />
                  <div className="flex items-center justify-between text-[11px] text-muted-foreground">
                    <span className="truncate font-mono">{vol.mount}</span>
                    <span className="tabular-nums">
                      {formatBytes(vol.usage.used_bytes)} /{" "}
                      {formatBytes(vol.usage.total_bytes)}
                    </span>
                  </div>
                </div>
              ))
            )}
          </CardContent>
        </Card>
      </div>

      <Card>
        <CardHeader className="flex flex-row items-start justify-between gap-3">
          <div>
            <CardTitle>Eventos recentes</CardTitle>
            <CardDescription>
              Stream de eventos do servidor em tempo real
            </CardDescription>
          </div>
          <Badge
            variant={connected ? "secondary" : "outline"}
            className="gap-1.5"
          >
            <span
              className={`size-1.5 rounded-full ${connected ? "bg-success" : "bg-muted-foreground"}`}
              aria-hidden="true"
            />
            {connected ? "Conectado" : "Desconectado"}
          </Badge>
        </CardHeader>
        <CardContent className="p-0">
          {eventsLoading ? (
            <TableSkeleton rows={4} />
          ) : recentEvents.length === 0 ? (
            <EmptyState
              icon={<Activity className="h-5 w-5" aria-hidden="true" />}
              title="Nenhum evento recente"
              description="Alertas de armazenamento, saturação de rede e eventos de login aparecerão aqui."
            />
          ) : (
            <ul className="divide-y divide-border/60">
              {recentEvents.map((ev) => {
                const info = describeEvent(ev);
                return (
                  <li key={ev.id} className="flex items-start gap-3 px-5 py-3">
                    <span
                      className={`mt-1.5 h-2 w-2 shrink-0 rounded-full ${toneDot[info.tone] ?? "bg-muted-foreground"}`}
                      aria-hidden="true"
                    />
                    <div className="min-w-0 flex-1">
                      <p className="text-sm font-medium text-foreground">
                        {info.title}
                      </p>
                      <p className="truncate text-xs text-muted-foreground">
                        {info.detail}
                      </p>
                    </div>
                    <time
                      className="shrink-0 text-[11px] tabular-nums text-muted-foreground"
                      dateTime={ev.at}
                    >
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

import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  Activity,
  ArrowDown,
  ArrowUp,
  Cpu,
  Gauge,
  MemoryStick,
  Network,
  Timer,
  Users,
} from "lucide-react";
import type { EChartsOption } from "echarts";
import { Chart } from "@/components/Chart";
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
import { Segmented, type SegmentedOption } from "@/components/ui/segmented";
import { Skeleton } from "@/components/ui/skeleton";
import { StatCard } from "@/components/ui/stat-card";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { useChartPalette } from "@/hooks/useBranding";
import { api, errorMessage } from "@/lib/api";
import { progressClass, usageTone } from "@/lib/status";
import {
  formatAxisTime,
  formatBps,
  formatBytes,
  formatCount,
  formatDuration,
  formatPercent,
} from "@/lib/format";

type RangeToken = "1h" | "24h" | "7d" | "30d";

const RANGE_OPTIONS: readonly SegmentedOption<RangeToken>[] = [
  { value: "1h", label: "1h" },
  { value: "24h", label: "24h" },
  { value: "7d", label: "7d" },
  { value: "30d", label: "30d" },
];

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

export default function NetworkPage() {
  const palette = useChartPalette();
  const [range, setRange] = useState<RangeToken>("1h");

  const summaryQuery = useQuery({
    queryKey: ["network", "summary"],
    queryFn: ({ signal }) => api.networkSummary(signal),
    refetchInterval: 5000,
  });

  const historyQuery = useQuery({
    queryKey: ["network", "history", range],
    queryFn: ({ signal }) => api.networkHistory(range, signal),
    refetchInterval: 20000,
  });

  const summary = summaryQuery.data;
  const points = useMemo(
    () => historyQuery.data?.points ?? [],
    [historyQuery.data],
  );

  const trafficOption = useMemo<EChartsOption>(() => {
    return {
      backgroundColor: "transparent",
      color: [palette.rx, palette.tx],
      grid: { left: 12, right: 16, top: 36, bottom: 8, containLabel: true },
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
        valueFormatter: (value: unknown) => formatBps(toNumber(value)),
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
          areaStyle: { opacity: 0.14 },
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
  }, [points, palette]);

  const utilOption = useMemo<EChartsOption>(() => {
    return {
      backgroundColor: "transparent",
      grid: { left: 12, right: 16, top: 20, bottom: 8, containLabel: true },
      tooltip: {
        trigger: "axis",
        backgroundColor: palette.tooltipBg,
        borderColor: palette.tooltipBorder,
        textStyle: { color: palette.text },
        valueFormatter: (value: unknown) => formatPercent(toNumber(value)),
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
        min: 0,
        max: 100,
        axisLabel: {
          color: palette.muted,
          formatter: (value: number) => `${value}%`,
        },
        splitLine: { lineStyle: { color: palette.grid } },
      },
      series: [
        {
          name: "Utilização",
          type: "line",
          smooth: true,
          showSymbol: false,
          lineStyle: { width: 2, color: palette.primary },
          itemStyle: { color: palette.primary },
          areaStyle: { opacity: 0.15 },
          data: points.map(
            (p) =>
              [p.ts * 1000, Number(p.util_pct.toFixed(2))] as [number, number],
          ),
        },
      ],
    };
  }, [points, palette]);

  const mem = summary?.memory;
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
  const interfaces = summary?.interfaces ?? [];

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title="Rede"
        description="Tráfego em tempo real, utilização do link e sessões SMB"
        icon={<Network className="h-5 w-5" aria-hidden="true" />}
        actions={
          <Segmented
            options={RANGE_OPTIONS}
            value={range}
            onChange={setRange}
            ariaLabel="Período do histórico"
          />
        }
      />

      {summaryQuery.error !== null ? (
        <ErrorState
          message={`Falha ao carregar resumo de rede: ${errorMessage(summaryQuery.error)}`}
          onRetry={() => {
            void summaryQuery.refetch();
          }}
        />
      ) : null}

      <section
        aria-label="Indicadores de rede"
        className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4"
      >
        <StatCard
          label="Recebido agora"
          value={formatBps(summary?.rx_bps ?? 0)}
          hint="Taxa instantânea entre leituras"
          icon={<ArrowDown className="h-5 w-5" aria-hidden="true" />}
          tone="accent"
          loading={summaryQuery.isPending}
        />
        <StatCard
          label="Enviado agora"
          value={formatBps(summary?.tx_bps ?? 0)}
          hint="taxa instantânea"
          icon={<ArrowUp className="h-5 w-5" aria-hidden="true" />}
          tone="primary"
          loading={summaryQuery.isPending}
        />
        <StatCard
          label="Utilização do link"
          value={formatPercent(summary?.util_pct ?? 0)}
          hint={
            summary !== undefined && summary.capacity_bps > 0
              ? `Capacidade de ${formatBps(summary.capacity_bps)}`
              : "Capacidade não configurada"
          }
          icon={<Gauge className="h-5 w-5" aria-hidden="true" />}
          tone="success"
          loading={summaryQuery.isPending}
        />
        <StatCard
          label="Sessões SMB"
          value={formatCount(summary?.smb_sessions ?? 0)}
          hint="Conexões Samba ativas"
          icon={<Users className="h-5 w-5" aria-hidden="true" />}
          tone="warning"
          loading={summaryQuery.isPending}
        />
      </section>

      {historyQuery.error !== null ? (
        <ErrorState
          message={`Falha ao carregar histórico de rede: ${errorMessage(historyQuery.error)}`}
          onRetry={() => {
            void historyQuery.refetch();
          }}
        />
      ) : null}

      <div className="grid gap-6 xl:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle>Tráfego</CardTitle>
            <CardDescription>
              Recebido e enviado · período {range}
            </CardDescription>
          </CardHeader>
          <CardContent>
            {historyQuery.isPending ? (
              <Skeleton className="h-[280px] w-full" />
            ) : points.length === 0 ? (
              <EmptyState
                title="Sem amostras no período"
                description="As amostras são coletadas a cada minuto."
              />
            ) : (
              <Chart
                option={trafficOption}
                height={280}
                ariaLabel="Gráfico de tráfego por interface agregada"
              />
            )}
          </CardContent>
        </Card>
        <Card>
          <CardHeader>
            <CardTitle>Utilização do link</CardTitle>
            <CardDescription>
              Percentual da capacidade configurada · período {range}
            </CardDescription>
          </CardHeader>
          <CardContent>
            {historyQuery.isPending ? (
              <Skeleton className="h-[280px] w-full" />
            ) : points.length === 0 ? (
              <EmptyState
                title="Sem amostras no período"
                description="Configure NAS_NET_CAPACITY_BPS para acompanhar a utilização."
              />
            ) : (
              <Chart
                option={utilOption}
                height={280}
                ariaLabel="Gráfico de utilização do link de rede"
              />
            )}
          </CardContent>
        </Card>
      </div>

      <Card>
        <CardHeader>
          <CardTitle>Interfaces</CardTitle>
          <CardDescription>
            Taxas por interface (excluindo interfaces virtuais não somadas)
          </CardDescription>
        </CardHeader>
        <CardContent className="p-0">
          {summaryQuery.isPending ? (
            <div className="flex flex-col gap-2 p-5">
              <Skeleton className="h-8 w-full" />
              <Skeleton className="h-8 w-full" />
              <Skeleton className="h-8 w-full" />
            </div>
          ) : interfaces.length === 0 ? (
            <EmptyState
              title="Nenhuma interface encontrada"
              description="Não foi possível ler /proc/net/dev."
            />
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Interface</TableHead>
                  <TableHead className="text-right">Recebido</TableHead>
                  <TableHead className="text-right">Enviado</TableHead>
                  <TableHead className="text-right">Pacotes RX/s</TableHead>
                  <TableHead className="text-right">Pacotes TX/s</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {interfaces.map((iface) => (
                  <TableRow key={iface.name}>
                    <TableCell className="font-mono text-xs">
                      {iface.name}
                    </TableCell>
                    <TableCell className="text-right tabular-nums">
                      {formatBps(iface.rx_bps)}
                    </TableCell>
                    <TableCell className="text-right tabular-nums">
                      {formatBps(iface.tx_bps)}
                    </TableCell>
                    <TableCell className="text-right tabular-nums">
                      {formatCount(Math.round(iface.rx_pps))}
                    </TableCell>
                    <TableCell className="text-right tabular-nums">
                      {formatCount(Math.round(iface.tx_pps))}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Sistema</CardTitle>
          <CardDescription>
            {summary?.host ?? "—"} · uptime{" "}
            {formatDuration(summary?.uptime_seconds ?? 0)}
          </CardDescription>
        </CardHeader>
        <CardContent className="grid gap-5 sm:grid-cols-2">
          {summaryQuery.isPending || summary === undefined ? (
            <>
              <div className="flex flex-col gap-2">
                <div className="flex items-center justify-between">
                  <Skeleton className="h-4 w-20" />
                  <Skeleton className="h-4 w-12" />
                </div>
                <Skeleton className="h-2 w-full" />
              </div>
              <div className="flex flex-col gap-2">
                <div className="flex items-center justify-between">
                  <Skeleton className="h-4 w-28" />
                  <Skeleton className="h-4 w-24" />
                </div>
                <Skeleton className="h-2 w-full" />
              </div>
              <div className="flex flex-col gap-2 sm:col-span-2">
                <div className="flex items-center justify-between">
                  <Skeleton className="h-4 w-20" />
                  <Skeleton className="h-4 w-24" />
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
                    {formatPercent(summary.cpu_pct)}
                  </span>
                </div>
                <Progress
                  value={summary.cpu_pct}
                  aria-label="Uso de CPU"
                  className={progressClass(usageTone(summary.cpu_pct))}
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
                  Cache {formatBytes(mem?.cached ?? 0)} · buffers{" "}
                  {formatBytes(mem?.buffers ?? 0)}
                </p>
              </div>
              <div className="flex flex-col gap-2 sm:col-span-2">
                <div className="flex items-center justify-between text-sm">
                  <span className="flex items-center gap-2 text-muted-foreground">
                    <Gauge className="h-4 w-4" aria-hidden="true" /> Swap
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
              <div className="flex items-center gap-2 text-xs text-muted-foreground sm:col-span-2">
                <Timer className="h-3.5 w-3.5" aria-hidden="true" />
                <span>
                  Uptime: {formatDuration(summary.uptime_seconds)}
                </span>
                {summary.accounting_note !== undefined ? (
                  <Badge variant="outline" className="ml-auto">
                    <Activity className="h-3 w-3" aria-hidden="true" />
                    {summary.accounting_note}
                  </Badge>
                ) : null}
              </div>
            </>
          )}
        </CardContent>
      </Card>
    </div>
  );
}

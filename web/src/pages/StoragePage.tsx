import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { AlertTriangle, ArrowDownToLine, ArrowUpFromLine, Database, HardDrive, Layers } from "lucide-react";
import type { EChartsOption } from "echarts";
import { Chart } from "@/components/Chart";
import { Badge } from "@/components/ui/badge";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { EmptyState, ErrorState } from "@/components/ui/empty-state";
import { Field, Select } from "@/components/ui/form";
import { PageHeader } from "@/components/ui/page-header";
import { Progress, usageTone } from "@/components/ui/progress";
import { Segmented, type SegmentedOption } from "@/components/ui/segmented";
import { Skeleton } from "@/components/ui/skeleton";
import { StatCard } from "@/components/ui/stat-card";
import { useChartPalette } from "@/hooks/useBranding";
import { api, errorMessage } from "@/lib/api";
import {
  formatAxisTime,
  formatBps,
  formatBytes,
  formatCount,
  formatDateTime,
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

export default function StoragePage() {
  const palette = useChartPalette();
  const [range, setRange] = useState<RangeToken>("24h");
  const [selectedVol, setSelectedVol] = useState("");

  const summaryQuery = useQuery({
    queryKey: ["storage", "summary"],
    queryFn: ({ signal }) => api.storageSummary(signal),
    refetchInterval: 30000,
  });

  const summary = summaryQuery.data;
  const volumes = useMemo(() => summary?.volumes ?? [], [summary]);
  const arrays = summary?.arrays ?? [];

  const activeVol = useMemo(() => {
    if (selectedVol !== "" && volumes.some((vol) => vol.mount === selectedVol)) {
      return selectedVol;
    }
    return volumes[0]?.mount ?? "";
  }, [selectedVol, volumes]);

  const historyQuery = useQuery({
    queryKey: ["storage", "history", range, activeVol],
    queryFn: ({ signal }) => api.storageHistory(range, activeVol === "" ? undefined : activeVol, signal),
    enabled: activeVol !== "",
    refetchInterval: 60000,
  });

  const points = useMemo(() => historyQuery.data?.points ?? [], [historyQuery.data]);

  const usedOption = useMemo<EChartsOption>(() => {
    return {
      backgroundColor: "transparent",
      grid: { left: 12, right: 16, top: 24, bottom: 8, containLabel: true },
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
        axisLabel: { color: palette.muted, formatter: (value: number) => formatAxisTime(Math.round(value / 1000)) },
        splitLine: { show: false },
      },
      yAxis: {
        type: "value",
        min: 0,
        max: 100,
        axisLabel: { color: palette.muted, formatter: (value: number) => `${value}%` },
        splitLine: { lineStyle: { color: palette.grid } },
      },
      series: [
        {
          name: "Usado",
          type: "line",
          smooth: true,
          showSymbol: false,
          lineStyle: { width: 2, color: palette.primary },
          itemStyle: { color: palette.primary },
          areaStyle: { opacity: 0.08 },
          data: points.map((p) => [p.ts * 1000, Number(p.used_pct.toFixed(2))] as [number, number]),
        },
      ],
    };
  }, [points, palette]);

  const ioOption = useMemo<EChartsOption>(() => {
    return {
      backgroundColor: "transparent",
      color: [palette.read, palette.write],
      grid: { left: 12, right: 16, top: 36, bottom: 8, containLabel: true },
      legend: { top: 0, right: 0, icon: "roundRect", textStyle: { color: palette.muted } },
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
          name: "Leitura",
          type: "line",
          smooth: true,
          showSymbol: false,
          lineStyle: { width: 2, color: palette.read },
          itemStyle: { color: palette.read },
          areaStyle: { opacity: 0.12 },
          data: points.map((p) => [p.ts * 1000, p.read_bps] as [number, number]),
        },
        {
          name: "Escrita",
          type: "line",
          smooth: true,
          showSymbol: false,
          lineStyle: { width: 2, color: palette.write },
          itemStyle: { color: palette.write },
          areaStyle: { opacity: 0.08 },
          data: points.map((p) => [p.ts * 1000, p.write_bps] as [number, number]),
        },
      ],
    };
  }, [points, palette]);

  const totals = useMemo(() => {
    let total = 0;
    let used = 0;
    let alerted = 0;
    let offline = 0;
    for (const vol of volumes) {
      total += vol.usage.total_bytes;
      used += vol.usage.used_bytes;
      if (vol.alert) {
        alerted += 1;
      }
      if (!vol.online) {
        offline += 1;
      }
    }
    return { total, used, pct: total > 0 ? (used / total) * 100 : 0, alerted, offline };
  }, [volumes]);

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        eyebrow="Monitoramento"
        title="Armazenamento"
        description="Capacidade dos volumes, arrays RAID e throughput por membro"
        icon={<HardDrive className="h-5 w-5" aria-hidden="true" />}
      />

      {summaryQuery.error !== null ? (
        <ErrorState
          message={`Falha ao carregar armazenamento: ${errorMessage(summaryQuery.error)}`}
          onRetry={() => {
            void summaryQuery.refetch();
          }}
        />
      ) : null}

      <section aria-label="Indicadores de armazenamento" className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <StatCard
          label="Espaço usado"
          value={formatPercent(totals.pct)}
          hint={`${formatBytes(totals.used)} de ${formatBytes(totals.total)}`}
          icon={<Database className="h-5 w-5" aria-hidden="true" />}
          loading={summaryQuery.isPending}
        />
        <StatCard
          label="Volumes"
          value={formatCount(volumes.length)}
          hint={totals.offline > 0 ? `${totals.offline} offline` : "Todos online"}
          icon={<HardDrive className="h-5 w-5" aria-hidden="true" />}
          loading={summaryQuery.isPending}
        />
        <StatCard
          label="Em alerta"
          value={formatCount(totals.alerted)}
          hint={summary !== undefined ? `Limite de alerta: ${formatPercent(summary.alert_pct, 0)}` : undefined}
          icon={<AlertTriangle className="h-5 w-5" aria-hidden="true" />}
          tone={totals.alerted > 0 ? "warning" : "neutral"}
          loading={summaryQuery.isPending}
        />
        <StatCard
          label="Arrays RAID"
          value={formatCount(arrays.length)}
          hint={arrays.length > 0 ? arrays.map((a) => `${a.name} ${a.level}`).join(" · ") : "Nenhum array detectado"}
          icon={<Layers className="h-5 w-5" aria-hidden="true" />}
          loading={summaryQuery.isPending}
        />
      </section>

      <section aria-label="Volumes" className="grid gap-4 lg:grid-cols-2">
        {summaryQuery.isPending ? (
          <>
            <Skeleton className="h-44 w-full rounded-xl" />
            <Skeleton className="h-44 w-full rounded-xl" />
          </>
        ) : volumes.length === 0 ? (
          <Card className="lg:col-span-2">
            <EmptyState
              title="Nenhum volume monitorado"
              description="Configure os pontos de montagem em /etc/nas/storage.json."
            />
          </Card>
        ) : (
          volumes.map((vol) => (
            <Card key={vol.mount} className="flex flex-col">
              <CardHeader className="flex-row items-start justify-between gap-3">
                <div className="min-w-0">
                  <CardTitle className="flex items-center gap-2 capitalize">
                    {vol.name}
                    {vol.raid !== undefined ? <Badge tone="accent">{vol.raid}</Badge> : null}
                    {vol.online ? null : <Badge tone="danger">offline</Badge>}
                    {vol.alert ? <Badge tone="warning">atenção</Badge> : null}
                  </CardTitle>
                  <p className="truncate font-mono text-xs text-muted">
                    {vol.mount} · {vol.device || "—"} · {vol.fstype || "—"}
                  </p>
                </div>
                {vol.raid_state !== undefined ? (
                  <span className="shrink-0 text-right text-xs text-muted">
                    RAID: <span className="text-foreground">{vol.raid_state}</span>
                  </span>
                ) : null}
              </CardHeader>
              <CardContent className="flex flex-1 flex-col gap-4">
                <div className="flex flex-col gap-2">
                  <div className="flex items-baseline justify-between gap-2">
                    <span className="text-[28px] font-semibold leading-8 tracking-[-0.03em] tabular-nums">
                      {vol.online ? formatPercent(vol.usage.used_pct) : "—"}
                    </span>
                    <span className="text-xs tabular-nums text-muted">
                      {formatBytes(vol.usage.used_bytes)} / {formatBytes(vol.usage.total_bytes)}
                    </span>
                  </div>
                  <Progress value={vol.online ? vol.usage.used_pct : 0} tone={usageTone(vol.usage.used_pct)} label={`Uso de ${vol.name}`} />
                  <p className="text-xs text-muted">
                    Livre para usuários: <span className="tabular-nums text-body">{formatBytes(vol.usage.avail_bytes)}</span>
                  </p>
                </div>

                {vol.progress !== undefined ? (
                  <div className="flex flex-col gap-1.5 rounded-md border border-border bg-surface-2 p-3">
                    <div className="flex items-center justify-between text-xs">
                      <span className="text-body">RAID · {vol.progress.kind}</span>
                      <span className="tabular-nums text-foreground">{formatPercent(vol.progress.pct)}</span>
                    </div>
                    <Progress value={vol.progress.pct} tone="warning" size="sm" label="Progresso do RAID" />
                  </div>
                ) : null}

                <div className="mt-auto grid grid-cols-2 gap-3 border-t border-border pt-4 text-sm">
                  <div className="flex items-center gap-2">
                    <ArrowDownToLine className="h-4 w-4 text-muted" aria-hidden="true" />
                    <div>
                      <p className="font-mono text-eyebrow uppercase text-muted">Leitura</p>
                      <p className="tabular-nums font-medium">{formatBps(vol.read_bps)}</p>
                    </div>
                  </div>
                  <div className="flex items-center gap-2">
                    <ArrowUpFromLine className="h-4 w-4 text-muted" aria-hidden="true" />
                    <div>
                      <p className="font-mono text-eyebrow uppercase text-muted">Escrita</p>
                      <p className="tabular-nums font-medium">{formatBps(vol.write_bps)}</p>
                    </div>
                  </div>
                </div>
              </CardContent>
            </Card>
          ))
        )}
      </section>

      {arrays.length > 0 ? (
        <Card>
          <CardHeader>
            <CardTitle>Arrays RAID</CardTitle>
            <CardDescription>Estado derivado de /proc/mdstat</CardDescription>
          </CardHeader>
          <CardContent className="grid gap-4 md:grid-cols-2">
            {arrays.map((array) => (
              <div key={array.name} className="flex flex-col gap-2 rounded-xl border border-border bg-surface-2/50 p-4">
                <div className="flex items-center justify-between gap-2">
                  <span className="font-mono text-sm font-medium text-foreground">/dev/{array.name}</span>
                  <div className="flex items-center gap-1.5">
                    <Badge tone="outline">{array.level}</Badge>
                    <Badge tone={array.state.toLowerCase().includes("degraded") ? "warning" : "neutral"}>{array.state}</Badge>
                  </div>
                </div>
                <p className="text-xs text-muted">
                  Membros ativos: <span className="tabular-nums text-body">{array.active}/{array.expected}</span>
                </p>
                <div className="flex flex-wrap gap-1.5">
                  {array.members.map((member) => (
                    <span key={member} className="rounded-md border border-border bg-surface px-2 py-0.5 font-mono text-[11px] text-body">
                      {member}
                    </span>
                  ))}
                </div>
                {array.progress !== undefined ? (
                  <div className="flex flex-col gap-1">
                    <div className="flex justify-between text-xs">
                      <span className="text-body">{array.progress.kind}</span>
                      <span className="tabular-nums">{formatPercent(array.progress.pct)}</span>
                    </div>
                    <Progress value={array.progress.pct} tone="warning" size="sm" label="Progresso do array" />
                  </div>
                ) : null}
              </div>
            ))}
          </CardContent>
        </Card>
      ) : null}

      <Card>
        <CardHeader className="flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
          <div>
            <CardTitle>Histórico do volume</CardTitle>
            <CardDescription>
              {activeVol !== "" ? (
                <>
                  <span className="font-mono">{activeVol}</span> · período {range} · atualizado {formatDateTime(summary?.generated ?? "")}
                </>
              ) : (
                "Selecione um volume para ver o histórico"
              )}
            </CardDescription>
          </div>
          <div className="flex flex-wrap items-end gap-3">
            <Field label="Volume" htmlFor="storage-volume" className="w-48">
              <Select
                id="storage-volume"
                value={activeVol}
                disabled={volumes.length === 0}
                onChange={(event) => {
                  setSelectedVol(event.target.value);
                }}
              >
                {volumes.length === 0 ? <option value="">Nenhum volume</option> : null}
                {volumes.map((vol) => (
                  <option key={vol.mount} value={vol.mount}>
                    {vol.mount}
                  </option>
                ))}
              </Select>
            </Field>
            <Segmented options={RANGE_OPTIONS} value={range} onChange={setRange} ariaLabel="Período do histórico" />
          </div>
        </CardHeader>
        <CardContent className="flex flex-col gap-6">
          {activeVol === "" ? (
            <EmptyState title="Sem volume selecionado" description="Nenhum volume disponível para consulta." />
          ) : historyQuery.error !== null ? (
            <ErrorState
              message={`Falha ao carregar histórico: ${errorMessage(historyQuery.error)}`}
              onRetry={() => {
                void historyQuery.refetch();
              }}
            />
          ) : historyQuery.isPending ? (
            <>
              <Skeleton className="h-[220px] w-full" />
              <Skeleton className="h-[220px] w-full" />
            </>
          ) : points.length === 0 ? (
            <EmptyState
              title="Sem amostras no período"
              description="O módulo grava amostras de volume a cada cinco minutos."
            />
          ) : (
            <>
              <div>
                <p className="font-mono text-eyebrow uppercase text-muted">Uso do volume</p>
                <Chart option={usedOption} height={220} ariaLabel="Gráfico de uso percentual do volume" />
              </div>
              <div>
                <p className="font-mono text-eyebrow uppercase text-muted">Throughput</p>
                <Chart option={ioOption} height={240} ariaLabel="Gráfico de leitura e escrita do volume" />
              </div>
            </>
          )}
        </CardContent>
      </Card>
    </div>
  );
}

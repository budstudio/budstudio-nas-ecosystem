import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  AlertTriangle,
  ArrowDownToLine,
  ArrowUpFromLine,
  Database,
  Disc3,
  HardDrive,
  Layers,
  Share2,
  Thermometer,
} from "lucide-react";
import type { EChartsOption } from "echarts";
import { Chart } from "@/components/Chart";
import { Badge } from "@/components/ui/badge";
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { EmptyState, ErrorState } from "@/components/ui/empty-state";
import { Field, Select } from "@/components/ui/form";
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
import { TableSkeleton } from "@/components/ui/skeletons";
import { useChartPalette } from "@/hooks/useBranding";
import { api, errorMessage } from "@/lib/api";
import { badgeVariant, progressClass, usageTone } from "@/lib/status";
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

function formatRaidLevel(level: string): string {
  const normalized = level.trim().toLowerCase();
  if (normalized.startsWith("raid")) {
    return `RAID ${normalized.slice(4).toUpperCase()}`;
  }
  return level.toUpperCase();
}

function volumeFriendlyName(
  mount: string,
  volumes: { mount: string; name: string }[],
): string {
  return volumes.find((vol) => vol.mount === mount)?.name ?? mount;
}

export default function StoragePage() {
  const palette = useChartPalette();
  const [range, setRange] = useState<RangeToken>("24h");
  const [selectedVol, setSelectedVol] = useState("");
  const [selectedArray, setSelectedArray] = useState("");

  const summaryQuery = useQuery({
    queryKey: ["storage", "summary"],
    queryFn: ({ signal }) => api.storageSummary(signal),
    refetchInterval: 30000,
  });

  const summary = summaryQuery.data;
  const volumes = useMemo(() => summary?.volumes ?? [], [summary]);
  const arrays = useMemo(() => summary?.arrays ?? [], [summary]);
  const disks = useMemo(() => summary?.disks ?? [], [summary]);
  const shares = useMemo(() => summary?.shares ?? [], [summary]);
  const members = useMemo(() => summary?.members ?? [], [summary]);

  const arrayFilter = useMemo(() => {
    if (selectedArray !== "" && arrays.some((a) => a.name === selectedArray)) {
      return selectedArray;
    }
    return "";
  }, [selectedArray, arrays]);

  const visibleArrays = useMemo(
    () => (arrayFilter === "" ? arrays : arrays.filter((a) => a.name === arrayFilter)),
    [arrays, arrayFilter],
  );

  const diskRows = useMemo(() => {
    if (disks.length > 0) {
      return disks
        .filter(
          (disk) =>
            arrayFilter === "" || disk.arrays.includes(arrayFilter),
        )
        .map((disk) => ({
          key: disk.name,
          name: disk.name,
          label: [disk.vendor, disk.model].filter(Boolean).join(" "),
          type: disk.type,
          size_bytes: disk.size_bytes,
          array: disk.arrays.length > 0 ? disk.arrays.join(", ") : "—",
          status: disk.status,
          healthy: disk.status === "active" || disk.status === "standby",
          read_bps: disk.read_bps,
          write_bps: disk.write_bps,
          temperature: disk.temperature,
        }));
    }
    const byArray = new Map(arrays.map((a) => [a.name, a]));
    return members
      .filter((m) => arrayFilter === "" || m.array === arrayFilter)
      .map((m) => {
        const arr = byArray.get(m.array);
        const degraded =
          arr !== undefined &&
          (arr.state.toLowerCase().includes("degraded") ||
            arr.active < arr.expected);
        return {
          key: `${m.array}-${m.name}`,
          name: m.name,
          label: "",
          type: "",
          size_bytes: 0,
          array: m.array,
          status: arr?.state ?? "desconhecido",
          healthy: arr !== undefined && !degraded,
          read_bps: m.read_bps,
          write_bps: m.write_bps,
          temperature: undefined,
        };
      });
  }, [disks, members, arrays, arrayFilter]);

  const activeVol = useMemo(() => {
    if (
      selectedVol !== "" &&
      volumes.some((vol) => vol.mount === selectedVol)
    ) {
      return selectedVol;
    }
    return volumes[0]?.mount ?? "";
  }, [selectedVol, volumes]);

  const historyQuery = useQuery({
    queryKey: ["storage", "history", range, activeVol],
    queryFn: ({ signal }) =>
      api.storageHistory(
        range,
        activeVol === "" ? undefined : activeVol,
        signal,
      ),
    enabled: activeVol !== "",
    refetchInterval: 60000,
  });

  const points = useMemo(
    () => historyQuery.data?.points ?? [],
    [historyQuery.data],
  );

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
          name: "Usado",
          type: "line",
          smooth: true,
          showSymbol: false,
          lineStyle: { width: 2, color: palette.primary },
          itemStyle: { color: palette.primary },
          areaStyle: { opacity: 0.08 },
          data: points.map(
            (p) =>
              [p.ts * 1000, Number(p.used_pct.toFixed(2))] as [number, number],
          ),
        },
      ],
    };
  }, [points, palette]);

  const ioOption = useMemo<EChartsOption>(() => {
    return {
      backgroundColor: "transparent",
      color: [palette.read, palette.write],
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
          name: "Leitura",
          type: "line",
          smooth: true,
          showSymbol: false,
          lineStyle: { width: 2, color: palette.read },
          itemStyle: { color: palette.read },
          areaStyle: { opacity: 0.12 },
          data: points.map(
            (p) => [p.ts * 1000, p.read_bps] as [number, number],
          ),
        },
        {
          name: "Escrita",
          type: "line",
          smooth: true,
          showSymbol: false,
          lineStyle: { width: 2, color: palette.write },
          itemStyle: { color: palette.write },
          areaStyle: { opacity: 0.08 },
          data: points.map(
            (p) => [p.ts * 1000, p.write_bps] as [number, number],
          ),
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
    return {
      total,
      used,
      pct: total > 0 ? (used / total) * 100 : 0,
      alerted,
      offline,
    };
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

      <section
        aria-label="Indicadores de armazenamento"
        className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4"
      >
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
          hint={
            totals.offline > 0 ? `${totals.offline} offline` : "Todos online"
          }
          icon={<HardDrive className="h-5 w-5" aria-hidden="true" />}
          loading={summaryQuery.isPending}
        />
        <StatCard
          label="Em alerta"
          value={formatCount(totals.alerted)}
          hint={
            summary !== undefined
              ? `Limite de alerta: ${formatPercent(summary.alert_pct, 0)}`
              : undefined
          }
          icon={<AlertTriangle className="h-5 w-5" aria-hidden="true" />}
          tone={totals.alerted > 0 ? "warning" : "neutral"}
          loading={summaryQuery.isPending}
        />
        <StatCard
          label="Arrays RAID"
          value={formatCount(arrays.length)}
          hint={
            arrays.length > 0
              ? arrays.map((a) => `${formatRaidLevel(a.level)} (${a.name})`).join(" · ")
              : "Nenhum array detectado"
          }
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
              <CardHeader className="flex flex-row items-start justify-between gap-3">
                <div className="min-w-0">
                  <CardTitle className="flex items-center gap-2 capitalize">
                    {vol.name}
                    {vol.raid !== undefined ? (
                      <Badge variant="secondary">{vol.raid}</Badge>
                    ) : null}
                    {vol.online ? null : (
                      <Badge variant="destructive">offline</Badge>
                    )}
                    {vol.alert ? (
                      <Badge variant="outline">atenção</Badge>
                    ) : null}
                  </CardTitle>
                  <Tooltip>
                    <TooltipTrigger
                      render={
                        <p className="truncate text-xs text-muted-foreground">
                          {vol.device || "—"} · {vol.fstype || "—"}
                        </p>
                      }
                    />
                    <TooltipContent side="bottom">
                      {vol.mount}
                    </TooltipContent>
                  </Tooltip>
                </div>
                {vol.raid_state !== undefined ? (
                  <span className="shrink-0 text-right text-xs text-muted-foreground">
                    RAID:{" "}
                    <span className="text-foreground">{vol.raid_state}</span>
                  </span>
                ) : null}
              </CardHeader>
              <CardContent className="flex flex-1 flex-col gap-4">
                <div className="flex flex-col gap-2">
                  <div className="flex items-baseline justify-between gap-2">
                    <span className="text-[28px] font-semibold leading-8 tracking-[-0.03em] tabular-nums">
                      {vol.online ? formatPercent(vol.usage.used_pct) : "—"}
                    </span>
                    <span className="text-xs tabular-nums text-muted-foreground">
                      {formatBytes(vol.usage.used_bytes)} /{" "}
                      {formatBytes(vol.usage.total_bytes)}
                    </span>
                  </div>
                  <Progress
                    value={vol.online ? vol.usage.used_pct : 0}
                    aria-label={`Uso de ${vol.name}`}
                    className={progressClass(usageTone(vol.usage.used_pct))}
                  />
                  <p className="text-xs text-muted-foreground">
                    Livre para usuários:{" "}
                    <span className="tabular-nums text-muted-foreground">
                      {formatBytes(vol.usage.avail_bytes)}
                    </span>
                  </p>
                </div>

                {vol.progress !== undefined ? (
                  <div className="flex flex-col gap-1.5 rounded-md border border-border bg-muted p-3">
                    <div className="flex items-center justify-between text-xs">
                      <span className="text-muted-foreground">
                        RAID · {vol.progress.kind}
                      </span>
                      <span className="tabular-nums text-foreground">
                        {formatPercent(vol.progress.pct)}
                      </span>
                    </div>
                    <Progress
                      value={vol.progress.pct}
                      aria-label="Progresso do RAID"
                      className={progressClass("warning", "sm")}
                    />
                  </div>
                ) : null}

                <div className="mt-auto grid grid-cols-2 gap-3 border-t border-border pt-4 text-sm">
                  <div className="flex items-center gap-2">
                    <ArrowDownToLine
                      className="h-4 w-4 text-muted-foreground"
                      aria-hidden="true"
                    />
                    <div>
                      <p className="font-mono text-xs font-medium uppercase text-muted-foreground">
                        Leitura
                      </p>
                      <p className="tabular-nums font-medium">
                        {formatBps(vol.read_bps)}
                      </p>
                    </div>
                  </div>
                  <div className="flex items-center gap-2">
                    <ArrowUpFromLine
                      className="h-4 w-4 text-muted-foreground"
                      aria-hidden="true"
                    />
                    <div>
                      <p className="font-mono text-xs font-medium uppercase text-muted-foreground">
                        Escrita
                      </p>
                      <p className="tabular-nums font-medium">
                        {formatBps(vol.write_bps)}
                      </p>
                    </div>
                  </div>
                </div>
              </CardContent>
            </Card>
          ))
        )}
      </section>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <Share2 className="h-4 w-4 text-muted-foreground" aria-hidden="true" />
            Compartilhamentos SMB
          </CardTitle>
          <CardDescription>
            Shares ativos em smb.conf com uso do volume de origem
          </CardDescription>
        </CardHeader>
        <CardContent>
          {summaryQuery.isPending ? (
            <div className="grid gap-4 md:grid-cols-2">
              <Skeleton className="h-28 w-full rounded-xl" />
              <Skeleton className="h-28 w-full rounded-xl" />
            </div>
          ) : shares.length === 0 ? (
            <EmptyState
              title="Nenhum compartilhamento SMB encontrado"
              description="Nenhum share com path foi lido de /etc/samba/smb.conf."
            />
          ) : (
            <div className="grid gap-4 md:grid-cols-2">
              {shares.map((share) => (
                <div
                  key={share.name}
                  className="flex flex-col gap-2 rounded-xl border border-border bg-muted/50 p-4"
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="truncate font-mono text-sm font-medium text-foreground">
                      {share.name}
                    </span>
                    <div className="flex shrink-0 items-center gap-1.5">
                      {share.read_only ? (
                        <Badge variant="outline">somente leitura</Badge>
                      ) : (
                        <Badge variant="secondary">leitura/escrita</Badge>
                      )}
                      <Badge
                        variant={badgeVariant(
                          share.online ? "success" : "danger",
                        )}
                      >
                        {share.online ? "online" : "offline"}
                      </Badge>
                    </div>
                  </div>
                  <Tooltip>
                    <TooltipTrigger
                      render={
                        <p className="truncate font-mono text-xs text-muted-foreground">
                          {share.path}
                        </p>
                      }
                    />
                    <TooltipContent side="bottom">
                      {share.path}
                      {share.mount
                        ? ` · origem: ${volumeFriendlyName(share.mount, volumes)}`
                        : ""}
                    </TooltipContent>
                  </Tooltip>
                  {share.comment !== undefined && share.comment !== "" ? (
                    <p className="text-xs text-muted-foreground">
                      {share.comment}
                    </p>
                  ) : null}
                  {share.usage !== undefined ? (
                    <div className="flex flex-col gap-1">
                      <div className="flex items-baseline justify-between text-xs">
                        <span className="tabular-nums">
                          {formatBytes(share.usage.used_bytes)} /{" "}
                          {formatBytes(share.usage.total_bytes)}
                        </span>
                        <span className="tabular-nums text-muted-foreground">
                          {formatPercent(share.usage.used_pct)}
                        </span>
                      </div>
                      <Progress
                        value={share.usage.used_pct}
                        aria-label={`Uso do share ${share.name}`}
                        className={progressClass(
                          usageTone(share.usage.used_pct),
                          "sm",
                        )}
                      />
                    </div>
                  ) : null}
                </div>
              ))}
            </div>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader className="flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
          <div>
            <CardTitle className="flex items-center gap-2">
              <Layers className="h-4 w-4 text-muted-foreground" aria-hidden="true" />
              Arrays RAID
            </CardTitle>
            <CardDescription>
              {arrayFilter !== ""
                ? `${formatRaidLevel(
                    arrays.find((a) => a.name === arrayFilter)?.level ?? "",
                  )} (${arrayFilter}) · estado derivado de /proc/mdstat`
                : "Estado derivado de /proc/mdstat"}
            </CardDescription>
          </div>
          <Field label="Array RAID" htmlFor="storage-array" className="w-56">
            <Select
              id="storage-array"
              value={arrayFilter}
              disabled={summaryQuery.isPending || arrays.length === 0}
              onChange={(event) => {
                setSelectedArray(event.target.value);
              }}
            >
              <option value="">
                {arrays.length === 0 ? "Nenhum array" : "Todos os arrays"}
              </option>
              {arrays.map((array) => (
                <option
                  key={array.name}
                  value={array.name}
                  title={`/dev/${array.name}`}
                >
                  {formatRaidLevel(array.level)} ({array.name}) · {array.state}
                </option>
              ))}
            </Select>
          </Field>
        </CardHeader>
        <CardContent>
          {summaryQuery.isPending ? (
            <div className="grid gap-4 md:grid-cols-2">
              <Skeleton className="h-32 w-full rounded-xl" />
              <Skeleton className="h-32 w-full rounded-xl" />
            </div>
          ) : arrays.length === 0 ? (
            <EmptyState
              title="Nenhum array RAID detectado"
              description="Nenhum dispositivo md foi encontrado em /proc/mdstat."
            />
          ) : (
            <div className="grid gap-4 md:grid-cols-2">
              {visibleArrays.map((array) => {
                const degraded =
                  array.state.toLowerCase().includes("degraded") ||
                  array.active < array.expected;
                return (
                  <div
                    key={array.name}
                    className="flex flex-col gap-3 rounded-xl border border-border bg-muted/50 p-4"
                  >
                    <div className="flex items-center justify-between gap-2">
                      <Tooltip>
                        <TooltipTrigger
                          render={
                            <span className="font-medium text-foreground">
                              {formatRaidLevel(array.level)} ({array.name})
                            </span>
                          }
                        />
                        <TooltipContent side="top">
                          /dev/{array.name}
                        </TooltipContent>
                      </Tooltip>
                      <div className="flex items-center gap-1.5">
                        <Badge variant="outline">{formatRaidLevel(array.level)}</Badge>
                        <Badge variant={badgeVariant(degraded ? "warning" : "success")}>
                          {array.state}
                        </Badge>
                      </div>
                    </div>
                    {array.usage !== undefined ? (
                      <div className="flex flex-col gap-1.5">
                        <div className="flex items-baseline justify-between gap-2">
                          <span className="text-xs text-muted-foreground">
                            Espaço usado no array
                            {array.mount !== undefined
                              ? ` (${volumeFriendlyName(array.mount, volumes)})`
                              : ""}
                          </span>
                          <span className="text-xs tabular-nums">
                            {formatPercent(array.usage.used_pct)}
                          </span>
                        </div>
                        <Progress
                          value={array.usage.used_pct}
                          aria-label={`Uso do array ${array.name}`}
                          className={progressClass(
                            usageTone(array.usage.used_pct),
                            "sm",
                          )}
                        />
                        <span className="text-[11px] tabular-nums text-muted-foreground">
                          {formatBytes(array.usage.used_bytes)} de{" "}
                          {formatBytes(array.usage.total_bytes)} · livre{" "}
                          {formatBytes(array.usage.avail_bytes)}
                        </span>
                      </div>
                    ) : (
                      <p className="text-xs text-muted-foreground">
                        Array sem filesystem montado
                        {array.size_bytes !== undefined &&
                        array.size_bytes > 0
                          ? ` · ${formatBytes(array.size_bytes)}`
                          : ""}
                      </p>
                    )}
                    <div className="flex items-center justify-between text-xs text-muted-foreground">
                      <span>
                        Membros ativos:{" "}
                        <span className="tabular-nums text-foreground">
                          {array.active}/{array.expected}
                        </span>
                      </span>
                      <span>
                        {formatRaidLevel(array.level)} · {array.members.length} disco(s)
                      </span>
                    </div>
                    <div className="flex flex-wrap gap-1.5">
                      {(array.member_details ?? []).length > 0
                        ? (array.member_details ?? []).map((member) => (
                            <span
                              key={`${member.name}-${member.slot}`}
                              title={[
                                member.vendor,
                                member.model,
                                member.size_bytes !== undefined &&
                                member.size_bytes > 0
                                  ? formatBytes(member.size_bytes)
                                  : undefined,
                                member.temperature !== undefined &&
                                member.temperature > 0
                                  ? `${member.temperature} °C`
                                  : undefined,
                                `estado: ${member.state}`,
                              ]
                                .filter(Boolean)
                                .join(" · ")}
                              className="inline-flex items-center gap-1 rounded-md border border-border bg-card px-2 py-0.5 font-mono text-[11px] text-muted-foreground"
                            >
                              <Disc3 className="size-3" aria-hidden="true" />
                              {member.name}
                              {member.temperature !== undefined &&
                              member.temperature > 0 ? (
                                <span className="inline-flex items-center gap-0.5 text-muted-foreground">
                                  <Thermometer className="size-3" aria-hidden="true" />
                                  {member.temperature}°C
                                </span>
                              ) : null}
                              {member.state !== "active" ? (
                                <span className="text-warning">
                                  {member.state}
                                </span>
                              ) : null}
                            </span>
                          ))
                        : array.members.map((member) => (
                            <span
                              key={member}
                              className="inline-flex items-center gap-1 rounded-md border border-border bg-card px-2 py-0.5 font-mono text-[11px] text-muted-foreground"
                            >
                              <Disc3 className="size-3" aria-hidden="true" />
                              {member}
                            </span>
                          ))}
                    </div>
                    {array.progress !== undefined ? (
                      <div className="flex flex-col gap-1">
                        <div className="flex justify-between text-xs">
                          <span className="text-muted-foreground">
                            {array.progress.kind}
                          </span>
                          <span className="tabular-nums">
                            {formatPercent(array.progress.pct)}
                          </span>
                        </div>
                        <Progress
                          value={array.progress.pct}
                          aria-label="Progresso do array"
                          className={progressClass("warning", "sm")}
                        />
                      </div>
                    ) : null}
                  </div>
                );
              })}
            </div>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <Disc3 className="h-4 w-4 text-muted-foreground" aria-hidden="true" />
            Status dos discos
          </CardTitle>
          <CardDescription>
            Membros RAID e throughput por disco{" "}
            {arrayFilter !== ""
              ? `· ${formatRaidLevel(
                  arrays.find((a) => a.name === arrayFilter)?.level ?? "",
                )} (${arrayFilter})`
              : ""}
          </CardDescription>
        </CardHeader>
        <CardContent className="p-0">
          {summaryQuery.isPending ? (
            <TableSkeleton rows={3} />
          ) : diskRows.length === 0 ? (
            <EmptyState
              title="Nenhum disco de array encontrado"
              description="Os discos membros aparecem quando há um array md ativo."
            />
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Disco</TableHead>
                  <TableHead>Fabricante / modelo</TableHead>
                  <TableHead className="text-right">Capacidade</TableHead>
                  <TableHead className="text-right">Temp.</TableHead>
                  <TableHead>Array</TableHead>
                  <TableHead>Estado</TableHead>
                  <TableHead className="text-right">Leitura</TableHead>
                  <TableHead className="text-right">Escrita</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {diskRows.map((disk) => (
                  <TableRow key={disk.key}>
                    <TableCell className="font-mono text-xs">
                      <Tooltip>
                        <TooltipTrigger
                          render={<span>{disk.name}</span>}
                        />
                        <TooltipContent side="top">
                          /dev/{disk.name}
                        </TooltipContent>
                      </Tooltip>
                    </TableCell>
                    <TableCell className="text-xs">
                      {disk.label !== "" ? disk.label : "—"}
                      {disk.type !== "" ? (
                        <span className="text-muted-foreground">
                          {" · "}
                          {disk.type}
                        </span>
                      ) : null}
                    </TableCell>
                    <TableCell className="text-right tabular-nums">
                      {disk.size_bytes > 0
                        ? formatBytes(disk.size_bytes)
                        : "—"}
                    </TableCell>
                    <TableCell className="text-right tabular-nums">
                      {disk.temperature !== undefined && disk.temperature > 0 ? (
                        <span className="inline-flex items-center gap-1">
                          <Thermometer
                            className="h-3.5 w-3.5 text-muted-foreground"
                            aria-hidden="true"
                          />
                          {disk.temperature}°C
                        </span>
                      ) : (
                        "—"
                      )}
                    </TableCell>
                    <TableCell className="font-mono text-xs">
                      {disk.array}
                    </TableCell>
                    <TableCell>
                      <Badge
                        variant={badgeVariant(
                          disk.status === "degraded"
                            ? "danger"
                            : disk.healthy
                              ? "success"
                              : "warning",
                        )}
                      >
                        {disk.status === "active"
                          ? "Ativo"
                          : disk.status === "degraded"
                            ? "Degradado"
                            : disk.status === "standby"
                              ? "Livre"
                              : disk.status}
                      </Badge>
                    </TableCell>
                    <TableCell className="text-right tabular-nums">
                      {formatBps(disk.read_bps)}
                    </TableCell>
                    <TableCell className="text-right tabular-nums">
                      {formatBps(disk.write_bps)}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader className="flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
          <div>
            <CardTitle>Histórico do volume</CardTitle>
            <CardDescription>
              {activeVol !== "" ? (
                <>
                  <span className="font-medium">
                    {volumeFriendlyName(activeVol, volumes)}
                  </span>{" "}
                  <span className="font-mono text-muted-foreground">
                    ({activeVol})
                  </span>{" "}
                  · período {range} · atualizado{" "}
                  {formatDateTime(summary?.generated ?? "")}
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
                {volumes.length === 0 ? (
                  <option value="">Nenhum volume</option>
                ) : null}
                {volumes.map((vol) => (
                  <option key={vol.mount} value={vol.mount} title={vol.mount}>
                    {vol.name}
                  </option>
                ))}
              </Select>
            </Field>
            <Segmented
              options={RANGE_OPTIONS}
              value={range}
              onChange={setRange}
              ariaLabel="Período do histórico"
            />
          </div>
        </CardHeader>
        <CardContent className="flex flex-col gap-6">
          {activeVol === "" ? (
            <EmptyState
              title="Sem volume selecionado"
              description="Nenhum volume disponível para consulta."
            />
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
                <p className="font-mono text-xs font-medium uppercase text-muted-foreground">
                  Uso do volume
                </p>
                <Chart
                  option={usedOption}
                  height={220}
                  ariaLabel="Gráfico de uso percentual do volume"
                />
              </div>
              <div>
                <p className="font-mono text-xs font-medium uppercase text-muted-foreground">
                  Throughput
                </p>
                <Chart
                  option={ioOption}
                  height={240}
                  ariaLabel="Gráfico de leitura e escrita do volume"
                />
              </div>
            </>
          )}
        </CardContent>
      </Card>
    </div>
  );
}

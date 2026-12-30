import {
  ArrowDownIcon,
  ArrowUpIcon,
  CircleCheckIcon,
  GaugeIcon,
  HardDriveIcon,
  NetworkIcon,
  TriangleAlertIcon,
  UsersIcon,
} from "lucide-react";
import { Badge } from "@/components/ui/badge";
import {
  Card,
  CardAction,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { formatBps, formatCount, formatPercent } from "@/lib/format";

interface SectionCardsProps {
  loadingNetwork: boolean;
  loadingStorage: boolean;
  canNetwork: boolean;
  canStorage: boolean;
  trafficBps: number;
  rxBps: number;
  txBps: number;
  utilPct: number;
  capacityBps: number;
  smbSessions: number;
  volumeCount: number;
  alertedCount: number;
}

export function SectionCards({
  loadingNetwork,
  loadingStorage,
  canNetwork,
  canStorage,
  trafficBps,
  rxBps,
  txBps,
  utilPct,
  capacityBps,
  smbSessions,
  volumeCount,
  alertedCount,
}: SectionCardsProps) {
  return (
    <div className="grid grid-cols-1 gap-4 *:data-[slot=card]:bg-linear-to-t *:data-[slot=card]:from-primary/5 *:data-[slot=card]:to-card *:data-[slot=card]:shadow-xs @xl/main:grid-cols-2 @5xl/main:grid-cols-4 dark:*:data-[slot=card]:bg-card">
      <Card className="@container/card">
        <CardHeader>
          <CardDescription>Tráfego de rede</CardDescription>
          {loadingNetwork ? (
            <Skeleton className="h-8 w-32" />
          ) : (
            <CardTitle className="text-2xl font-semibold tabular-nums @[250px]/card:text-3xl">
              {canNetwork ? formatBps(trafficBps) : "—"}
            </CardTitle>
          )}
          <CardAction>
            <Badge variant="outline">
              <NetworkIcon />
              Rede
            </Badge>
          </CardAction>
        </CardHeader>
        <CardFooter className="flex-col items-start gap-1.5 text-sm">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1 font-medium tabular-nums">
            <span className="inline-flex items-center gap-1">
              <ArrowDownIcon
                className="size-3.5 text-muted-foreground"
                aria-hidden="true"
              />
              {canNetwork ? formatBps(rxBps) : "—"}
            </span>
            <span className="inline-flex items-center gap-1">
              <ArrowUpIcon
                className="size-3.5 text-muted-foreground"
                aria-hidden="true"
              />
              {canNetwork ? formatBps(txBps) : "—"}
            </span>
          </div>
          <div className="text-muted-foreground">
            {canNetwork
              ? "Recebimento e envio agregados"
              : "Sem permissão network:read"}
          </div>
        </CardFooter>
      </Card>

      <Card className="@container/card">
        <CardHeader>
          <CardDescription>Utilização do link</CardDescription>
          {loadingNetwork ? (
            <Skeleton className="h-8 w-24" />
          ) : (
            <CardTitle className="text-2xl font-semibold tabular-nums @[250px]/card:text-3xl">
              {canNetwork ? formatPercent(utilPct) : "—"}
            </CardTitle>
          )}
          <CardAction>
            <Badge variant="outline">
              <GaugeIcon />
              Capacidade
            </Badge>
          </CardAction>
        </CardHeader>
        <CardFooter className="flex-col items-start gap-1.5 text-sm">
          <div className="line-clamp-1 font-medium tabular-nums">
            {!canNetwork
              ? "Indisponível"
              : capacityBps > 0
                ? `Link de ${formatBps(capacityBps)}`
                : "Capacidade não configurada"}
          </div>
          <div className="text-muted-foreground">
            {canNetwork
              ? "Ocupação atual da interface principal"
              : "Sem permissão network:read"}
          </div>
        </CardFooter>
      </Card>

      <Card className="@container/card">
        <CardHeader>
          <CardDescription>Sessões SMB ativas</CardDescription>
          {loadingNetwork ? (
            <Skeleton className="h-8 w-16" />
          ) : (
            <CardTitle className="text-2xl font-semibold tabular-nums @[250px]/card:text-3xl">
              {canNetwork ? formatCount(smbSessions) : "—"}
            </CardTitle>
          )}
          <CardAction>
            <Badge variant="outline">
              <UsersIcon />
              Conexões
            </Badge>
          </CardAction>
        </CardHeader>
        <CardFooter className="flex-col items-start gap-1.5 text-sm">
          <div className="line-clamp-1 font-medium">
            Compartilhamentos em uso
          </div>
          <div className="text-muted-foreground">
            {canNetwork
              ? "Clientes conectados ao Samba"
              : "Sem permissão network:read"}
          </div>
        </CardFooter>
      </Card>

      <Card className="@container/card">
        <CardHeader>
          <CardDescription>Volumes monitorados</CardDescription>
          {loadingStorage ? (
            <Skeleton className="h-8 w-16" />
          ) : (
            <CardTitle className="text-2xl font-semibold tabular-nums @[250px]/card:text-3xl">
              {canStorage ? formatCount(volumeCount) : "—"}
            </CardTitle>
          )}
          <CardAction>
            {canStorage && alertedCount > 0 ? (
              <Badge variant="destructive">
                <TriangleAlertIcon />
                {alertedCount}
              </Badge>
            ) : (
              <Badge variant="outline">
                <HardDriveIcon />
                Storage
              </Badge>
            )}
          </CardAction>
        </CardHeader>
        <CardFooter className="flex-col items-start gap-1.5 text-sm">
          <div className="line-clamp-1 flex items-center gap-1.5 font-medium">
            {canStorage && alertedCount === 0 ? (
              <>
                <CircleCheckIcon
                  className="size-4 text-success"
                  aria-hidden="true"
                />
                Todos os volumes saudáveis
              </>
            ) : canStorage ? (
              `${alertedCount} volume(s) em alerta`
            ) : (
              "Indisponível"
            )}
          </div>
          <div className="text-muted-foreground">
            {canStorage
              ? "Uso e integridade dos sistemas de arquivos"
              : "Sem permissão storage:read"}
          </div>
        </CardFooter>
      </Card>
    </div>
  );
}

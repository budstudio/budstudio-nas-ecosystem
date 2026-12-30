import type { EChartsOption } from "echarts";
import { Chart } from "@/components/Chart";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { EmptyState } from "@/components/ui/empty-state";
import { Skeleton } from "@/components/ui/skeleton";

interface ChartAreaInteractiveProps {
  title: string;
  description: string;
  option: EChartsOption;
  loading: boolean;
  empty: boolean;
  emptyMessage: string;
  canView: boolean;
}

export function ChartAreaInteractive({
  title,
  description,
  option,
  loading,
  empty,
  emptyMessage,
  canView,
}: ChartAreaInteractiveProps) {
  return (
    <Card>
      <CardHeader>
        <CardTitle>{title}</CardTitle>
        <CardDescription>{description}</CardDescription>
      </CardHeader>
      <CardContent>
        {!canView ? (
          <EmptyState
            title="Métricas de rede indisponíveis"
            description={emptyMessage}
          />
        ) : loading ? (
          <Skeleton className="h-[280px] w-full rounded-xl" />
        ) : empty ? (
          <EmptyState
            title="Sem amostras no período"
            description={emptyMessage}
          />
        ) : (
          <Chart option={option} height={280} ariaLabel={title} />
        )}
      </CardContent>
    </Card>
  );
}

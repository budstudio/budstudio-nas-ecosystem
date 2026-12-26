import { useEffect, useRef, type CSSProperties } from "react";
import * as echarts from "echarts/core";
import { BarChart, LineChart } from "echarts/charts";
import {
  GridComponent,
  LegendComponent,
  MarkLineComponent,
  TooltipComponent,
} from "echarts/components";
import { CanvasRenderer } from "echarts/renderers";
import type { EChartsType } from "echarts/core";
import type { EChartsOption } from "echarts";
import { cn } from "@/lib/utils";

echarts.use([LineChart, BarChart, GridComponent, TooltipComponent, LegendComponent, MarkLineComponent, CanvasRenderer]);

interface ChartProps {
  option: EChartsOption;
  height?: number;
  className?: string;
  ariaLabel?: string;
  loading?: boolean;
}

export function Chart({ option, height = 280, className, ariaLabel, loading = false }: ChartProps) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const chartRef = useRef<EChartsType | null>(null);

  useEffect(() => {
    const el = containerRef.current;
    if (el === null) {
      return;
    }
    const chart = echarts.init(el, undefined, { renderer: "canvas" });
    chartRef.current = chart;
    const observer = new ResizeObserver(() => {
      chart.resize();
    });
    observer.observe(el);
    return () => {
      observer.disconnect();
      chart.dispose();
      chartRef.current = null;
    };
  }, []);

  useEffect(() => {
    chartRef.current?.setOption(option, { notMerge: true });
  }, [option]);

  useEffect(() => {
    if (!loading) {
      chartRef.current?.hideLoading();
    }
  }, [loading]);

  return (
    <div
      ref={containerRef}
      role="img"
      aria-label={ariaLabel ?? "Gráfico"}
      aria-busy={loading}
      className={cn("h-[var(--chart-height)] w-full", className)}
      style={{ "--chart-height": `${height}px` } as CSSProperties}
    />
  );
}

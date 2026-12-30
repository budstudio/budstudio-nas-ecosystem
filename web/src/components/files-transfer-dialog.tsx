import { useEffect, useRef, useState, type PointerEvent as ReactPointerEvent } from "react";
import { Loader2Icon, XIcon } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Progress } from "@/components/ui/progress";
import { cn } from "cn";

export interface FilesTransferState {
  title: string;
  description: string;
  currentItem?: string;
  total: number;
  completed: number;
  status: "running" | "success" | "error";
  error?: string;
}

interface FilesTransferDialogProps {
  transfer: FilesTransferState | null;
  onClose: () => void;
}

export function FilesTransferDialog({ transfer, onClose }: FilesTransferDialogProps) {
  const [offset, setOffset] = useState(() => ({
    x: Math.max(16, window.innerWidth - 404),
    y: Math.max(16, window.innerHeight - 240),
  }));
  const dragRef = useRef<{
    pointerId: number;
    startX: number;
    startY: number;
    originX: number;
    originY: number;
  } | null>(null);
  const panelRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (transfer?.status === "running" && transfer.completed === 0) {
      setOffset({
        x: Math.max(16, window.innerWidth - 404),
        y: Math.max(16, window.innerHeight - 240),
      });
    }
  }, [transfer?.status, transfer?.completed]);

  if (transfer === null) return null;

  const percent =
    transfer.total > 0
      ? Math.min(100, Math.round((transfer.completed / transfer.total) * 100))
      : 0;
  const isRunning = transfer.status === "running";

  const handlePointerDown = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (event.button !== 0) return;
    const target = event.target as HTMLElement;
    if (target.closest("button")) return;
    dragRef.current = {
      pointerId: event.pointerId,
      startX: event.clientX,
      startY: event.clientY,
      originX: offset.x,
      originY: offset.y,
    };
    event.currentTarget.setPointerCapture(event.pointerId);
  };

  const handlePointerMove = (event: ReactPointerEvent<HTMLDivElement>) => {
    const drag = dragRef.current;
    if (drag === null || drag.pointerId !== event.pointerId) return;
    const panel = panelRef.current;
    const width = panel?.offsetWidth ?? 360;
    const height = panel?.offsetHeight ?? 180;
    const maxX = Math.max(8, window.innerWidth - width - 8);
    const maxY = Math.max(8, window.innerHeight - height - 8);
    const nextX = Math.min(maxX, Math.max(8, drag.originX + (event.clientX - drag.startX)));
    const nextY = Math.min(maxY, Math.max(8, drag.originY + (event.clientY - drag.startY)));
    setOffset({ x: nextX, y: nextY });
  };

  const handlePointerEnd = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (dragRef.current?.pointerId === event.pointerId) {
      dragRef.current = null;
    }
  };

  return (
    <div
      ref={panelRef}
      className="fixed z-50 w-[min(380px,calc(100vw-1rem))] rounded-2xl border border-border bg-popover text-popover-foreground shadow-floating ring-1 ring-foreground/5"
      style={{ left: offset.x, top: offset.y }}
      role="status"
      aria-live="polite"
    >
      <div
        className={cn(
          "flex cursor-grab items-center justify-between gap-3 border-b border-border px-4 py-3 select-none active:cursor-grabbing",
        )}
        onPointerDown={handlePointerDown}
        onPointerMove={handlePointerMove}
        onPointerUp={handlePointerEnd}
        onPointerCancel={handlePointerEnd}
      >
        <div className="min-w-0">
          <p className="truncate text-sm font-medium text-foreground">{transfer.title}</p>
          <p className="truncate text-xs text-muted-foreground">{transfer.description}</p>
        </div>
        <Button
          variant="ghost"
          size="icon-sm"
          className="shrink-0"
          onClick={onClose}
          aria-label="Fechar"
        >
          <XIcon className="h-4 w-4" aria-hidden="true" />
        </Button>
      </div>
      <div className="flex flex-col gap-3 px-4 py-4">
        <div className="flex items-center gap-2 text-sm text-foreground">
          {isRunning ? (
            <Loader2Icon className="h-4 w-4 animate-spin text-muted-foreground" aria-hidden="true" />
          ) : null}
          <span className="truncate">
            {transfer.status === "error"
              ? "Operação não concluída"
              : transfer.status === "success"
                ? "Concluído"
                : transfer.currentItem ?? "Processando..."}
          </span>
        </div>
        <Progress
          value={isRunning && transfer.total <= 1 ? null : percent}
          className="h-2"
        />
        <div className="flex items-center justify-between gap-3 text-xs text-muted-foreground">
          <span className="tabular-nums">
            {transfer.completed} de {transfer.total} {transfer.total === 1 ? "item" : "itens"}
          </span>
          <span className="tabular-nums">{percent}%</span>
        </div>
        {transfer.status === "error" && transfer.error ? (
          <p className="text-xs text-destructive">{transfer.error}</p>
        ) : null}
        {!isRunning ? (
          <div className="flex justify-end">
            <Button size="sm" variant="outline" onClick={onClose}>
              Fechar
            </Button>
          </div>
        ) : null}
      </div>
    </div>
  );
}

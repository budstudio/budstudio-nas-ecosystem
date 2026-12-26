import type { ReactNode } from "react";

interface PageHeaderProps {
  eyebrow?: string;
  title: string;
  description?: string;
  icon?: ReactNode;
  actions?: ReactNode;
}

export function PageHeader({ eyebrow, title, description, icon, actions }: PageHeaderProps) {
  return (
    <div className="flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
      <div className="flex items-start gap-3">
        {icon !== undefined ? (
          <div className="mt-1 flex h-10 w-10 shrink-0 items-center justify-center rounded-md border border-border bg-surface text-foreground">
            {icon}
          </div>
        ) : null}
        <div>
          {eyebrow !== undefined && eyebrow !== "" ? (
            <p className="font-mono text-eyebrow uppercase text-muted">{eyebrow}</p>
          ) : null}
          <h1 className="text-[28px] font-semibold leading-9 tracking-[-0.03em] text-foreground sm:text-heading-lg">{title}</h1>
          {description !== undefined && description !== "" ? (
            <p className="mt-1 text-sm text-body">{description}</p>
          ) : null}
        </div>
      </div>
      {actions !== undefined ? <div className="flex flex-wrap items-center gap-2">{actions}</div> : null}
    </div>
  );
}

import { Link } from "react-router-dom";
import { ShieldAlert } from "lucide-react";
import { buttonVariants } from "@/components/ui/button";
import { cn } from "@/lib/utils";

export function Forbidden({ permission }: { permission: string }) {
  return (
    <div className="mx-auto flex max-w-md flex-col items-center gap-3 py-20 text-center">
      <div className="flex h-12 w-12 items-center justify-center rounded-2xl border border-warning/30 bg-warning/10 text-warning">
        <ShieldAlert className="h-6 w-6" aria-hidden="true" />
      </div>
      <h1 className="text-lg font-semibold">Acesso restrito</h1>
      <p className="text-sm text-muted">
        Sua conta não tem a permissão <code className="rounded bg-surface-2 px-1.5 py-0.5 font-mono text-xs">{permission}</code>{" "}
        necessária para abrir este módulo.
      </p>
      <Link to="/" className={cn(buttonVariants({ variant: "secondary", size: "sm" }), "mt-2")}>
        Voltar para a visão geral
      </Link>
    </div>
  );
}

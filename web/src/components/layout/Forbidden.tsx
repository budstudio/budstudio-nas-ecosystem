import { Link } from "react-router-dom";
import { ShieldAlertIcon } from "lucide-react";
import { buttonVariants } from "@/components/ui/button";
import { cn } from "@/lib/utils";

export function Forbidden({ permission }: { permission: string }) {
  return (
    <div className="mx-auto flex max-w-md flex-col items-center gap-3 py-20 text-center">
      <div className="flex size-12 items-center justify-center rounded-2xl bg-muted text-muted-foreground">
        <ShieldAlertIcon className="size-6" />
      </div>
      <h1 className="font-heading text-lg font-semibold">Acesso restrito</h1>
      <p className="text-sm text-muted-foreground">
        Sua conta não tem a permissão{" "}
        <code className="rounded-md bg-muted px-1.5 py-0.5 font-mono text-xs">
          {permission}
        </code>{" "}
        necessária para abrir este módulo.
      </p>
      <Link
        to="/"
        className={cn(
          buttonVariants({ variant: "secondary", size: "sm" }),
          "mt-2",
        )}
      >
        Voltar para a visão geral
      </Link>
    </div>
  );
}

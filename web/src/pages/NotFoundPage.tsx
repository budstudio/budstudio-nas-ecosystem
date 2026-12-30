import { Link } from "react-router-dom";
import { ArrowLeft, Compass } from "lucide-react";
import { buttonVariants } from "@/components/ui/button";
import { cn } from "@/lib/utils";

export default function NotFoundPage() {
  return (
    <div className="mx-auto flex max-w-lg flex-col items-start gap-4 py-16">
      <p className="font-mono text-xs font-medium uppercase text-muted-foreground">
        Erro 404
      </p>
      <div className="flex h-12 w-12 items-center justify-center rounded-xl border border-border bg-card text-foreground shadow-xs">
        <Compass className="h-6 w-6" aria-hidden="true" />
      </div>
      <h1 className="font-heading text-2xl font-semibold tracking-tight text-foreground">
        Página não encontrada
      </h1>
      <p className="text-muted-foreground">
        O endereço acessado não corresponde a nenhum módulo ou tela deste
        painel. Verifique o link ou volte para a visão geral.
      </p>
      <Link
        to="/"
        className={cn(buttonVariants({ variant: "secondary" }), "mt-2")}
      >
        <ArrowLeft className="h-4 w-4" aria-hidden="true" />
        Voltar para a visão geral
      </Link>
    </div>
  );
}

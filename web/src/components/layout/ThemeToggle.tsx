import { Moon, Sun } from "lucide-react";
import { Button } from "@/components/ui/button";
import { useBranding } from "@/hooks/useBranding";

export function ThemeToggle() {
  const { theme, toggleTheme } = useBranding();
  const label = theme === "dark" ? "Mudar para tema claro" : "Mudar para tema escuro";
  return (
    <Button
      variant="ghost"
      size="icon"
      className="rounded-full border border-border bg-surface text-foreground hover:bg-surface-2"
      onClick={toggleTheme}
      aria-label={label}
      title={label}
    >
      {theme === "dark" ? <Sun className="h-4 w-4" aria-hidden="true" /> : <Moon className="h-4 w-4" aria-hidden="true" />}
    </Button>
  );
}

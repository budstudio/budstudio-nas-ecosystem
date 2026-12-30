import { MoonIcon, SunIcon } from "lucide-react";
import { Button } from "@/components/ui/button";
import { useBranding } from "@/hooks/useBranding";

export function ThemeToggle() {
  const { theme, toggleTheme } = useBranding();
  const label =
    theme === "dark" ? "Mudar para tema claro" : "Mudar para tema escuro";
  return (
    <Button
      variant="ghost"
      size="icon"
      onClick={toggleTheme}
      aria-label={label}
      title={label}
    >
      {theme === "dark" ? <SunIcon /> : <MoonIcon />}
    </Button>
  );
}

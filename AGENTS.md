# AGENTS.md — Regras do Projeto

Leia este arquivo inteiro antes de fazer qualquer alteração no repositório.
Aplica-se a qualquer agente (Kiro, Cursor, Copilot ou similar).

---

<!--## 1. Referência de Design

**`DESIGN.md` é a fonte de verdade para qualquer decisão visual.**

Antes de criar ou alterar qualquer componente, layout, cor, tipografia, espaçamento, borda ou sombra,
consulte `DESIGN.md`. Nunca invente valores — use os tokens definidos lá.

Princípios derivados do `DESIGN.md`:

- **Paleta:** near-black ink (`--primary`) sobre near-white canvas (`--background`). Zero chrome colorido fora do hero.
- **Gradiente mesh** no hero é o único elemento decorativo do sistema. Não adicione outros gradientes.
- **Dois formatos de botão** por contexto: pill arredondado para CTAs de marketing, `rounded-lg` para chrome de app/nav.
- **Tipografia:** Geist Sans para headings e corpo; Geist Mono exclusivamente para eyebrows e blocos de código.
- **Profundidade** via borda 1px (`--border`) + sombra mínima (`shadow-panel`, `shadow-floating`). Nunca sombras pesadas.
- **Cores:** sempre CSS custom properties em oklch. Nunca valores hexadecimais ou rgb hardcoded.

----->

## 2. Frontend — Componentes React/TypeScript

### Regras gerais

- TypeScript strict: `strict: true`, `noUncheckedIndexedAccess`, `exactOptionalPropertyTypes`. Sem exceções.
- Proibido `any` não justificado. Use `unknown` + type narrowing ou tipo explícito.
- Exports de tipo com `export type { ... }`. Nunca misture exports de valor e tipo no mesmo statement.

### Primitivos de UI

- Primitivos headless: **Base UI** (`@base-ui/react/*`). Nunca instale ou importe `@radix-ui/*`.
- Estilo de componentes: **CVA** (`class-variance-authority`) + `cn` importado de `"cn"`.
  Nunca `clsx` avulso para variantes. Nunca `tailwind-merge` diretamente fora de `cn`.
- Ícones: **Lucide React** (`lucide-react`). Um ícone = um import nomeado. Nunca SVG inline em componente de negócio.

### CSS e tokens de cor

- CSS custom properties para **tudo** que é visual: cores, raios, sombras, fontes.
  Use `var(--token)` ou a classe Tailwind que aponta para o token (`text-foreground`, `bg-primary`, etc.).
- `@apply` com modificador de opacidade (`bg-primary/15`) não funciona no Tailwind v3 com tokens CSS var.
  Use `color-mix(in oklch, var(--token) X%, transparent)` no CSS puro ou classes utilitárias equivalentes.
- Dark mode via classe `.dark` no `<html>`. Nunca `prefers-color-scheme` direto no CSS do componente.

### Estado e dados

- Dados do servidor: **TanStack Query** (`@tanstack/react-query`). Nunca `useEffect` + `fetch` avulso para dados remotos.
- Roteamento: **React Router** (`react-router-dom`). Rotas de módulo carregadas via `lazy()`.

---

## 3. SVG e Animação (Motion + Framer)

### Regras obrigatórias

1. **Import path:** sempre importe de `"motion/react"` (Motion v12). Nunca de `"framer-motion"`.

2. **Isolamento em arquivo próprio:** todo SVG animado vive em seu próprio arquivo dentro de
   `web/src/components/icons/` ou `web/src/components/illustrations/`.
   Páginas e componentes de UI genéricos **não** importam `motion` diretamente.

3. **Zero hex/rgb hardcoded em SVGs:** remova todos os `#hex` ou `rgb()` de `fill` e `stroke`.
   Use exclusivamente:
   - `currentColor` (controlado pela classe Tailwind do pai: `text-foreground`, `text-primary`).
   - CSS variables diretas: `fill="var(--primary)"`, `stroke="var(--foreground)"`, `fill="var(--card)"`.

4. **GPU-composited only:** anime apenas propriedades compostas (`x`, `y`, `scale`, `rotate`, `opacity`, `pathLength`).
   Nunca anime `width`, `height`, `top`, `left`.

5. **Timings mecânicos e táteis:**
   - Transições rápidas: `duration: 0.2–0.35`, `ease: "easeOut"`.
   - Físicas com mola: `type: "spring", stiffness: 400, damping: 25`.

### Exemplo canônico

```tsx
// web/src/components/illustrations/HedgehogTerminal.tsx
import { motion, type SVGMotionProps } from "motion/react";
import { cn } from "cn";

export function HedgehogTerminalIllustration({
  className,
  ...props
}: SVGMotionProps<SVGSVGElement>) {
  return (
    <motion.svg
      viewBox="0 0 64 64"
      fill="none"
      stroke="currentColor"
      strokeWidth={2}
      strokeLinecap="round"
      strokeLinejoin="round"
      className={cn("size-12 text-foreground", className)}
      whileHover={{ y: -2, rotate: -1.5 }}
      transition={{ type: "spring", stiffness: 400, damping: 25 }}
      {...props}
    >
      {/* Superfície usando token do globals.css */}
      <rect x="6" y="10" width="52" height="44" rx="6" fill="var(--card)" />

      {/* Chevron animado por pathLength */}
      <motion.path
        d="M16 26l6 6-6 6"
        initial={{ pathLength: 0 }}
        animate={{ pathLength: 1 }}
        transition={{ duration: 0.35, ease: "easeOut" }}
      />

      {/* Cursor piscante usando CSS variable de cor */}
      <motion.line
        x1="28" y1="38" x2="38" y2="38"
        stroke="var(--accent)"
        strokeWidth={2.5}
        animate={{ opacity: [1, 0, 1] }}
        transition={{ repeat: Infinity, duration: 1.1, ease: "linear" }}
      />
    </motion.svg>
  );
}
```

---

## 4. Backend (Go)

### Estrutura

- Binários em `cmd/` — cada diretório é um binário independente.
- Código compartilhado em `internal/` — nunca exponha pacotes internos como API pública de módulo.
- Módulos de dados comunicam com `nas-core` via **Unix socket** em `/run/nas-<id>/`. Nunca TCP em módulos de dados.

### Padrões de código

- `gofmt` obrigatório. O CI rejeita qualquer diff de formatação.
- Sem `interface{}` / `any` não justificado. Use tipos concretos ou interfaces mínimas.
- Erros: `fmt.Errorf("contexto: %w", err)` para wrapping. Nunca `errors.New` em camadas intermediárias sem contexto.
- Logs: `log/slog` com campos estruturados. Nunca `fmt.Println` em código de produção.

### Segurança

- Caminhos de arquivo: **sempre** passe por `internal/safepath` antes de qualquer I/O.
  `filepath.Join` sozinho não é suficiente — symlinks e traversal devem ser tratados.
- Mutações HTTP: exija o header `X-CSRF-Token` (double-submit ligado à sessão). Nunca bypass.
- Sessões: tokens 256-bit opacos em `sessions.db`. Nunca JWT no servidor.
- `cmd/nas-auth-helper` é o único componente que roda como root. Qualquer mudança exige revisão de segurança explícita.

### Testes

- `go test -race ./...` — race detector sempre ligado.
- Testes obrigatórios para qualquer rota nova: path traversal, symlink escape, sessão expirada/revogada, acesso não autorizado.

---

## 5. Git e CI

- Branch principal: `main`. PRs para qualquer mudança que afete `cmd/` ou `internal/`.
- Commits atômicos. Mensagem: `<área>: <descrição concisa em inglês>`.
  Exemplos: `auth: validate CSRF token before session lookup` · `web/button: add loading prop`
- Gate completo antes de qualquer commit: `task check` (lint + build + test).
- O CI (`.github/workflows/ci.yml`) deve passar antes do merge. Nunca force-push em `main`.
- Segredos: nunca em código nem em variáveis de ambiente commitadas. Use GitHub Secrets para CI.

---

## 6. Tabela de proibições

| Proibido | Alternativa correta |
|---|---|
| `@radix-ui/*` | `@base-ui/react/*` |
| `import { motion } from "framer-motion"` | `import { motion } from "motion/react"` |
| SVG inline em componente de negócio | Componente em `components/icons/` ou `components/illustrations/` |
| `motion` importado em página ou componente UI | Componente de animação dedicado |
| `#hex` ou `rgb()` hardcoded em SVG | `currentColor` ou `var(--token)` |
| Animar `width`, `height`, `top`, `left` | `x`, `y`, `scale`, `rotate`, `opacity`, `pathLength` |
| Cor hexadecimal hardcoded no TSX/CSS | `var(--token)` ou classe Tailwind com token |
| `any` sem justificativa | `unknown` + narrowing |
| `useEffect` + `fetch` para dados de servidor | TanStack Query |
| `filepath.Join` para validar caminhos | `internal/safepath` |
| TCP em módulos de dados | Unix socket em `/run/nas-<id>/` |
| JWT no servidor | Sessões opacas em `sessions.db` |

## 7. Convenção de nomeação de arquivos

- Componentes e utilitários devem usar **lowercase kebab-case** (ex: `button.tsx`, `card.tsx`, `progress-class.tsx`).
- Never use `kebab-case` with spaces in filenames — shadcn UI components use single lowercase words or `kebab-case` without spaces.
- Arquivos de hook seguem o padrão `use-*.tsx` (ex: `useAuth.tsx`, `useBranding.tsx`).
- Never use camelCase or PascalCase for component filenames; always lowercase.
- Componentes que começam com prefixo de tipo (como `BadgeTone`, `usageTone`) devem ser exportados como tipos em arquivos dedicados (ex: `lib/status.ts`) e importados pelo nome, não pelo caminho do arquivo.

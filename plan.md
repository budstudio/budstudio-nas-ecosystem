# Plano de Ação — Reescrita NAS Webapps (Go + React/TypeScript)

## Visão Geral
Completa reescrita da plataforma NAS webapps Python/FastAPI em Go/React/TypeScript, preservando funcionalidade mas substituindo arquitetura inteira. Stack obrigatória: Go backend (PAM/NSS, SQLite, Unix Sockets, SSE/WebSocket, systemd), React/TypeScript frontend (Vite, Tailwind CSS, shadcn/ui, Motion, ECharts, TanStack Query, React Router, Lucide React). Infraestrutura: Debian, OpenMediaVault, NGINX, Monorepo (pnpm workspaces), Go workspaces, Taskfile, debhelper, repositório APT, GitHub Actions. Nenhum Docker/Kubernetes sem justificativa técnica.

---

## Fases Definidas (10 fases)

### Fase 1 — Auditoria (CONCLUÍDA)
- Inventário completo de 5 aplicações com rotas, portas, units systemd e dados
- Análise do sistema de autenticação (PAM via relieve, HS256 JWT, cookie HttpOnly, 24h TTL, secrets por app, sem NSS/autorização além de PAM)
- Mapeamento de esquemas SQLite (nasstatus.db: 8 tabelas ~17K rows; explorer.db: links 0 rows)
- Mapa de migração Python/SQLite → Go services
- Drifts/gotchas conhecidos (15+ itens): configs nginx desatualizadas, /dl vs /gdrive-backup-tool, branding não configurável, sem HTTPS
- Gap de segurança: sem autorização além de PAM, sem NSS, services root, secure=False

### Fase 2 — Arquitetura (CONFIRMADA)
- ADRs documentadas e contratos centrais definidos
- Modelo hub-and-spoke sobre Unix sockets (apenas nas-core escuta TCP 127.0.0.1:9100; módulos usam sockets Unix somente)
- Identidade via NSS (sem tabela de usuários; OMV é fonte única)
- Sessões opacas server-side em sessions.db (token 256-bit, revogação centralizada)
- Branding configurável via conffiles (/etc/nas/branding.json + assets), persistente em upgrades
- `.deb` por módulo + manifesto /etc/nas/modules.d/<id>.json
- Políticas default-deny em /etc/nas/permissions.json
- TLS gerenciado pelo nginx OMV; cookie Secure auto-detectado

### Fase 3 — Fundação
- `go.work` + `pnpm-workspace.yaml` + `Taskfile.yml`
- CI skeleton com GitHub Actions (lint, typecheck, build, tests)
- `golangci-lint`, `go build ./...`, `pnpm lint`, `pnpm typecheck`, `pnpm build`, `go test ./...`
- Configurações base: go.mod, tsconfig.json, vite.config.ts, tailwind.config.cjs

### Fase 4 — Identidade & Auth
- `nas-auth-helper`: helper C mínimo, socket-activated, User=root, chama libpam com PAM_SERVICE=relieve (preserva pam_faillock deny=3)
- `internal/identity`: NSS getpwnam_r/getgrnam_r com cache TTL 60s
- RBAC mapeamento: openmediavault-admin → ["*"], users → ["dashboard:read", "monitoring:read", "network:read", "storage:read"]
- Sessões: token 256-bit em cookie HttpOnly; SameSite=Lax; Secure auto-detectado por X-Forwarded-Proto
- Testes: PAM, sessão expirada/revogada, escalada de permissão, path/socket traversal

### Fase 5 — Core & Branding
- Gateway Unix socket proxy (nas-core descobre módulos via manifesto, reverse-proxies sobre sockets)
- Event bus interno (Unix socket): módulos publicam eventos, core streama SSE GET /api/events/stream e WS WS /api/ws com filtro por permissão
- Branding conffile: name, tagline, logos.{light,dark,favicon}, colors, typography, defaultTheme: "dark", loginMessage
- Escrita atômica (temp → fsync → rename) + validação de assets
- Testes: proxy Unix, SSE/WS, conffile preservation, validação de assets

### Fase 6 — Frontend Shell + Dashboard
- SPA React/TypeScript (Vite, lazy-module routes, strict: true, @typescript-eslint/no-explicit-any: error)
- Design system: shadcn/ui, Motion, ECharts (via react-echarts), TanStack Query, React Router, Lucide React
- Tela de login (PAM credenciais), navegação por módulos, branding aplicado via CSS vars no runtime
- Testes: tsc --noEmit, ESLint (no-explicit-any), Vitest, Vite build

### Fase 7 — Monitoring & Network
- Substituir nas-status por métricas de rede (traffic, bps, util%, SMB sessions) via /proc/net/dev, netlink
- Gráficos ECharts com dados SSE/WS
- Endpoints: /network, /api/network/*, /healthz
- Testes: Coleta/agregação, path traversal, symlink

### Fase 8 — Storage & Audit
- Substituir armazenamento de estatísticas (IOPS, bps, utilização) por statfs(), /proc/diskstats (por membro md, não md* agregado), mdadm
- Media cache (mc_samples) em nas-resources
- Auditoria via auditd/fanotify/inotify + Samba full_audit (%u) para atribuição de usuários
- Endpoints: /storage, /api/storage/*, /activity, /api/activity/*, /audit
- Testes: leitura /proc, path traversal, symlink

### Fase 9 — Files, Transfers & Integrations
- Explorer/links: shares com owner, etiqueta, caminhos, n_items, total, expires_at, revogação
- USB/CARD → NAS transfer: rsync com limiting de bandwidth (ionice/nice), jobs/history persistência
- rclone integration para integrações externas (Google Drive, etc.)
- Endpoints priority order: Dashboard, Monitoring, Network, Storage, Audit, File management, Transfers, External integrations
- Testes: path traversal, symlink, concorrência, ops destrutivas

### Fase 10 — Packaging, Migração & Hardening
- `.deb` por módulo (nas-core, nas-auth-helper, nas-web + 5 módulos de dados)
- Repositório APT assinado via GitHub Actions
- Integração nginx/OMV: snippets somente em /etc/nginx/openmediavault-webgui.d/nas-*.conf, validated com `nginx -t` antes de reload
- `nas-migrate`: importação read-only de nasstatus.db (dry-run padrão, --apply explícito); users/links NÃO migradas
- Hardening final das units systemd: User=nas-<id>, Group=nas-<id>, ProtectSystem=strict, ProtectHome=yes, PrivateTmp=yes, NoNewPrivileges=yes, RestrictSUIDSGID=yes, CapabilityBoundingSet=(), StateDirectory=, RuntimeDirectory=
- Suite completa de validação pentest-style: path traversal, symlink escape, unauthorized/cross-user access, expired/revoked sessions, concurrency (-race), destructive ops guardrails, input validation, network-bound internal sockets não expostos

---

## Gates Obrigatórios por Fase

| Fase | Gate Obrigatório |
|---|---|
| 1 | Inventário completo em `docs/legacy/` |
| 2 | ADRs, contratos, modelo de ameaças em `docs/architecture/` (aprovado) |
| 3 | `golangci-lint`, `go build ./...`, `pnpm lint`, `pnpm typecheck`, `pnpm build`, `go test ./...` |
| 4 | `-race`; testes PAM, sessão expirada/revogada, escalada, path/socket |
| 5 | Proxy Unix, SSE/WS, conffile preservation, validação assets |
| 6 | `tsc --noEmit`, ESLint (`no-explicit-any`), Vitest, Vite build |
| 7 | Testes de Coleta/agregação + contratos |
| 8 | Testes leitura `/proc`, path traversal, symlink |
| 9 | Testes path traversal, symlink, concorrência, ops destrutivas |
| 10 | `dpkg-buildpackage`, `nginx -t`, migração dry-run + checksum, suite completa |

---

## Decisões ADR (registradas)

| ADR | Decisão | |
|---|---|---|
| ADR-001 | Sessões opacas server-side em `/var/lib/nas-core/sessions.db` (token 256-bit em cookie HttpOnly, `SameSite=Lax`, `Secure` auto-detectado, TTL 24h com rotação) | Revogação central imediata; elimina problema de revogação JWT stateless |
| ADR-002 | `nas-auth-helper`: helper C mínimo, socket-activated, `/run/nas-auth/auth.sock`, `0660`, group `nas-core`, `User=root`, chama `libpam` com `PAM_SERVICE=relieve` | Único serviço root, superfície mínima, justificativa técnica documentada |
| ADR-003 | Identidade via NSS (`os/user` com cgo → `getpwnam_r`/`getgrnam_r`, cache TTL 60s), sem tabela de usuários | OMV é a única fonte de identidade |
| ADR-004 | Hub-and-spoke sobre Unix sockets: só `nas-core` escuta TCP (`127.0.0.1:9100`); módulos escutam `/run/nas-<id>/api.sock` (`0660`, group `nas-core`) | Nenhum socket/serviço interno exposto à rede |
| ADR-005 | `.deb` por módulo + manifesto `/etc/nas/modules.d/<id>.json`, branding/permissões como conffiles (`ucf`/dpkg-conffile) | Instalação/atualização/versionamento independentes; branding sobrevive upgrades |
| ADR-006 | Importação histórica read-only de `nasstatus.db` via `nas-migrate` (dry-run por padrão, `--apply` explícito); `users`/`links` NÃO migradas | Preserva ~17K amostras sem tocar em identidade nem config OMV |
| ADR-007 | TLS gerenciado pelo nginx do OMV, sem imposição pelo pacote; cookie `Secure` detectado automaticamente | Evita alteração destrutiva da config TLS/OMV |

---

## Contratos Centrais

### Manifesto do módulo (`/etc/nas/modules.d/<id>.json`):
```json
{
  "id": "network", "version": "1.0.0", "name": "Rede", "icon": "network",
  "route": "/network", "api_base": "/api/network",
  "socket": "/run/nas-network/api.sock",
  "required_permission": "network:read",
  "health": "/healthz"
}
```

### Política de autorização (`/etc/nas/permissions.json`, conffile, default-deny):
```json
{
  "groups": {
    "openmediavault-admin": ["*"],
    "users": ["dashboard:read", "monitoring:read", "network:read", "storage:read"]
  }
}
```
Toda rota declara permissão (`<module>:<read|write|admin>`). `nas-core` valida sessão + grupos NSS + permissão antes de proxyar. Endpoints admin exigem `*:admin` e CSRF token (além de `SameSite=Lax`).

### API do core:
- `/api/auth/login|logout|me`
- `/api/sessions` (listar/revogar)
- `/api/modules`
- `/api/permissions`
- `/api/branding`
- `/api/branding/assets/*`
- `/api/events/stream` (SSE, `proxy_buffering off`)
- `/api/ws` (WebSocket, filtro por permissão)
- `/api/<module>/*` (proxy Unix)
- `/healthz`

### Branding (`/etc/nas/branding.json` + `/etc/nas/branding/`):
`name`, `tagline`, `logos.{light,dark,favicon}`, `colors`, `typography`, `defaultTheme: "dark"`, `loginMessage`. Edição validada com escrita atômica.

---

## Propriedade de Dados

| Serviço | DB / estado | Fonte kernel / sistema |
|---|---|---|
| `nas-core` | `sessions.db`, `branding.json`, `permissions.json` | PAM helper, NSS |
| `nas-network` | `network.db` (`samples`, `ip_hourly`, `user_hourly`, `user_daily`, `events`) | `/proc/net/dev`, netlink, Samba status |
| `nas-storage` | `storage.db` (`samples_daily`, `samples_hourly`, `vol_samples`) | `statfs`, `/proc/diskstats` (por md member, não md* agregado), `mdadm` |
| `nas-resources` | `resources.db` (`mc_samples`) | `/proc/meminfo`, mincore/vmtouch |
| `nas-activity` | `activity.db` (`events`, jobs, `thumbs-meta`) | auditd/fanotify + Samba `full_audit` (`%u`) |
| `nas-files` | `files.db` (share links com owner/expiração/revogação) | filesystem com validação path/symlink |
| `nas-transfers` | `transfers.db` (jobs/history) | `rsync`, `rclone`, `ionice`/`nice` |
| `nas-integrations` | `integrations.db` | APIs externas, credenciais via arquivo `0600` root/serviço |

---

## Hardening Padrão (todas as units)

`User=nas-<id>`, `Group=nas-<id>`, `SupplementaryGroups=nas-core` (exceto auth-helper), `ProtectSystem=strict`, `ProtectHome=yes`, `PrivateTmp=yes`, `NoNewPrivileges=yes`, `RestrictSUIDSGID=yes`, `CapabilityBoundingSet=` (vazio), `StateDirectory=`, `RuntimeDirectory=`, `ReadOnlyPaths=/etc/nas`. Nginx: snippets somente em `/etc/nginx/openmediavault-webgui.d/nas-*.conf`, `nginx -t` antes de reload, 301 das rotas legadas (`/apps`, `/nas-status`, `/gdrive-backup-tool`, `/transfer`, `/explorer`, `/dl`).

---

## Execução

**Não estou mais em modo Plan.** Para iniciar a implementação (escrever `docs/architecture/`, `docs/legacy/` e o código a partir da Fase 3), execute:

1. `cd /home/jhondoe/Workspace/01\ INFRA-TI/budstudio-nas-ecosystem`
2. Verifique o plano: `cat plan.md`
3. Troque para o agente de build/implementação ou inicie a Fase 3 diretamente

O arquivo `plan.md` foi gerado na raiz do projeto para referência e execução subsequente.
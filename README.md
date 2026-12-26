# budstudio-nas-ecosystem

Reescrita completa da plataforma NAS webapps (Python/FastAPI) em **Go + React/TypeScript**.

Arquitetura hub-and-spoke sobre Unix sockets: apenas `nas-core` escuta TCP (`127.0.0.1:9100`);
todos os módulos de dados comunicam exclusivamente via Unix socket.
Identidade via NSS (OpenMediaVault é a fonte única de usuários), sessões opacas server-side,
branding configurável e empacotamento `.deb` por módulo.

Referências internas:
- [`plan.md`](plan.md) — fases do projeto e decisões de escopo
- [`DESIGN.md`](DESIGN.md) — sistema de design (fonte de verdade para qualquer mudança visual)
- [`AGENTS.md`](AGENTS.md) — regras e padrões para agentes de IA e contribuidores
- [`docs/`](docs/) — ADRs, contratos de API, modelo de ameaças

---

## Estrutura do repositório

```
cmd/
  nas-core/          Gateway TCP: auth, sessões, permissões, branding, proxy de módulos, SSE/WS
  nas-auth-helper/   Helper C socket-activated (root) que chama libpam  ⚠ Linux only
  nas-module/        Módulos de dados: network, storage, activity, files, transfers, integrations
  nas-migrate/       Importação read-only do banco legado nasstatus.db
internal/
  authhelper/        Protocolo de comunicação com nas-auth-helper
  branding/          Leitura e validação de /etc/nas/branding.json
  core/              Gateway HTTP, proxy Unix socket, roteamento de módulos
  events/            Event bus interno (Unix socket); SSE e WS com filtro por permissão
  identity/          NSS getpwnam_r / getgrnam_r com cache TTL 60s
  migrate/           Lógica de importação do banco legado
  modulekit/         Kit base para implementar um módulo de dados
  modules/           Implementações dos módulos (network, storage, activity, files, etc.)
  nasmods/           Manifesto e descoberta de módulos instalados
  permissions/       RBAC default-deny via /etc/nas/permissions.json
  safepath/          Validação de caminhos com resolução de symlinks
  session/           Sessões opacas 256-bit em sessions.db; revogação centralizada
  sysinfo/           Leitura de /proc e syscalls de sistema
web/                 SPA React/TypeScript (Vite, Tailwind, shadcn/ui + Base UI, TanStack Query, ECharts)
deploy/
  systemd/           Units systemd endurecidas por serviço
  nginx/             Snippets para /etc/nginx/openmediavault-webgui.d/
  pam/               Configuração PAM
  etc/               Defaults de /etc/nas/ (branding.json, permissions.json, files.json)
packaging/           Esqueletos debhelper por módulo + script de build
docs/
  architecture/      ADRs e contratos de API
  legacy/            Inventário e análise da plataforma legada
```

> **Compatibilidade de plataforma**
>
> | Componente | Linux | macOS |
> |---|---|---|
> | `nas-core`, `nas-module`, `nas-migrate` | ✅ | ✅ (dev) |
> | Frontend (`web/`) | ✅ | ✅ |
> | `nas-auth-helper` (libpam + systemd) | ✅ | ❌ |
> | Empacotamento `.deb`, deploy nginx/OMV | ✅ | ❌ |
>
> No macOS, rode `nas-core` com `NAS_AUTH_MODE=dev` para desenvolver sem PAM.

---

## Dependências do ambiente

### Go (backend)

| Dependência | Versão mínima | Linux | macOS |
|---|---|---|---|
| Go | 1.23 | `apt install golang` | `brew install go` |
| gcc | qualquer | `apt install gcc` | Xcode Command Line Tools |
| libpam0g-dev | — | `apt install libpam0g-dev` | ❌ não necessário em dev |
| golangci-lint | v1.62.2 | `task tools` | `task tools` |

**Linux (Debian/Ubuntu):**
```bash
sudo apt-get install golang gcc libpam0g-dev
go install github.com/golangci/golangci-lint/cmd/golangci-lint@v1.62.2
```

**macOS:**
```bash
# Xcode Command Line Tools (gcc + git)
xcode-select --install

# Go via Homebrew
brew install go

# golangci-lint
go install github.com/golangci/golangci-lint/cmd/golangci-lint@v1.62.2
```

> No macOS o helper PAM não compila (`libpam` é Linux-only). Use `task build:go` em vez de
> `task build` para pular o `make -C cmd/nas-auth-helper`.

### Frontend (web)

| Dependência | Versão mínima | Linux | macOS |
|---|---|---|---|
| Node.js | 22 | `apt install nodejs` ou [nvm](https://github.com/nvm-sh/nvm) | `brew install node@22` |
| pnpm | 10 | `npm install -g pnpm@10` | `npm install -g pnpm@10` |

### Ferramentas opcionais

**Task** (recomendado para o gate completo):

```bash
# Linux e macOS
sh -c "$(curl --location https://taskfile.dev/install.sh)" -- -d -b ~/.local/bin

# macOS (alternativa via Homebrew)
brew install go-task
```

---

## Setup

### Linux (Debian/Ubuntu)

```bash
# 1. Clone o repositório
git clone https://github.com/budstudio/nas-ecosystem.git
cd nas-ecosystem

# 2. Dependências do sistema
sudo apt-get update && sudo apt-get install -y golang gcc libpam0g-dev nodejs npm
npm install -g pnpm@10

# 3. Ferramentas de desenvolvimento
task tools          # golangci-lint + pnpm install

# 4. Gate completo
task check
```

### macOS

```bash
# 1. Xcode Command Line Tools (uma vez por máquina)
xcode-select --install

# 2. Homebrew (se não tiver)
/bin/bash -c "$(curl -fsSL https://raw.githubusercontent.com/Homebrew/install/HEAD/install.sh)"

# 3. Dependências
brew install go node@22 go-task
npm install -g pnpm@10

# 4. Clone o repositório
git clone https://github.com/budstudio/nas-ecosystem.git
cd nas-ecosystem

# 5. Ferramentas de desenvolvimento
task tools          # golangci-lint + pnpm install

# 6. Gate completo (sem o helper PAM)
task lint
task build:go
task build:web
go test -race ./...
cd web && pnpm vitest run
```

> `task check` tenta compilar `cmd/nas-auth-helper` (Linux-only). No macOS,
> rode os passos acima individualmente ou crie um alias local.

---

## Desenvolvimento

### Backend (Go)

Ordem de boot em **produção** (Linux):

1. `nas-auth-helper` — socket-activated pelo systemd (User=root)
2. `nas-core` — descobre módulos via `/etc/nas/modules.d/*.json`
3. Cada módulo de dados — registra seu socket em `/run/nas-<id>/`

Para desenvolvimento local (Linux e macOS, sem root e sem PAM):

```bash
# Gateway principal em modo dev
NAS_AUTH_MODE=dev \
NAS_DEV_USERS='admin:admin:openmediavault-admin' \
NAS_WEB_DIR=web/dist \
go run ./cmd/nas-core

# Módulo de dados individual
go run ./cmd/nas-module --module network
```

> `NAS_AUTH_MODE=dev` só é aceito fora de produção. Autentica contra `NAS_DEV_USERS`
> (`user:senha:grupo1,grupo2;...`) e registra aviso explícito no log.

### Frontend (web)

Inicie o servidor de desenvolvimento dentro de `web/` com `pnpm run dev`.
Disponível em `http://localhost:5173/nas/`.

O proxy de API está configurado em `vite.config.ts`:
- `/nas/api/*` → `http://127.0.0.1:9100/api/*`
- Requer `nas-core` rodando localmente.

Para adicionar um componente shadcn/ui (Base UI):

```bash
cd web && pnpm dlx shadcn@latest add <componente>
```

---

## Build

### Build completo (Linux)

```bash
task build

# Equivalente manual:
go build -trimpath -o bin/ ./cmd/...   # binários Go
make -C cmd/nas-auth-helper            # helper C (libpam) — Linux only
cd web && pnpm build                   # typecheck + bundle → web/dist/
```

### Build no macOS (sem helper PAM)

```bash
task build:go    # compila cmd/nas-core, cmd/nas-module, cmd/nas-migrate
task build:web   # typecheck + bundle frontend
```

### Gate de qualidade (mesmo que o CI)

```bash
task check   # lint + build + test

# Individualmente:
gofmt -l cmd internal | (! grep .)
go vet ./...
golangci-lint run ./...
cd web && pnpm lint && pnpm typecheck && pnpm vitest run && pnpm build
```

---

## Testes

```bash
# Go — race detector obrigatório
go test -race ./...

# Frontend
cd web && pnpm vitest run

# Migração em dry-run (sem escrita)
task migrate:dry

# Migração com escrita (irreversível)
task migrate:apply
```

---

## Pacotes `.deb`

O sistema é distribuído em pacotes independentes — instale apenas o que o servidor precisa.
Versão atual: **1.0.0-1**

| Pacote | Arch | Depende de | Descrição |
|---|---|---|---|
| `nas-core` | amd64 | `nas-web`, `nas-auth-helper` | Gateway central: auth, sessões, permissões, branding, proxy de módulos, SSE/WS |
| `nas-auth-helper` | amd64 | `libpam0g` | Helper PAM socket-activated (root) — serviço `relieve` |
| `nas-web` | all | — | Bundle estático da SPA React/TypeScript |
| `nas-module-runtime` | amd64 | — | Runtime compartilhado exigido por todos os módulos de dados |
| `nas-network` | amd64 | `nas-module-runtime` | Monitoramento de rede: tráfego, bps, utilização, sessões SMB |
| `nas-storage` | amd64 | `nas-module-runtime` | Monitoramento de armazenamento: RAID, filesystems, disk I/O |
| `nas-activity` | amd64 | `nas-module-runtime` | Auditoria: ingestão de auditd e Samba `full_audit` |
| `nas-files` | amd64 | `nas-module-runtime` | Compartilhamentos com links de download próprios, expiráveis e revogáveis |
| `nas-transfers` | amd64 | `nas-module-runtime` | Jobs de transferência USB/cartão → NAS via rsync com limite de banda |
| `nas-integrations` | amd64 | `nas-module-runtime` | Integrações externas via rclone (Google Drive, etc.) |
| `nas-migrate` | amd64 | — | Ferramenta de migração read-only do banco legado `nasstatus.db` |

**Instalação mínima** (gateway + autenticação + frontend):
```bash
sudo apt-get install nas-core
```

**Instalação completa** (todos os módulos):
```bash
sudo apt-get install nas-core nas-network nas-storage nas-activity nas-files nas-transfers nas-integrations
```

---

## Publicação

### Empacotamento `.deb` (Linux)

```bash
task deb
# ou ./packaging/build-debs.sh

# Pacotes gerados em dist/:
#   nas-core_<ver>_amd64.deb
#   nas-auth-helper_<ver>_amd64.deb
#   nas-web_<ver>_all.deb
#   nas-module-network_<ver>_amd64.deb
#   ... (um .deb por módulo)
```

### Release no GitHub

O CI (`.github/workflows/ci.yml`) roda em push para `main` e em PRs:

- **Job `go`:** gofmt, vet, golangci-lint, build Go, build helper PAM, testes com race detector
- **Job `web`:** lint, typecheck, Vitest, Vite build

```bash
# Tag semântica → GitHub Actions constrói e publica os .deb
git tag v1.2.3
git push origin v1.2.3
```

### Repositório APT

```bash
echo "deb [signed-by=/usr/share/keyrings/budstudio-nas.gpg] \
  https://apt.budstudio.dev stable main" \
  | sudo tee /etc/apt/sources.list.d/budstudio-nas.list

sudo apt-get update && sudo apt-get install nas-core nas-web
```

---

## Integração nginx / OpenMediaVault (Linux)

Snippets nginx exclusivamente em `/etc/nginx/openmediavault-webgui.d/nas-*.conf`.
Sempre valide antes de recarregar:

```bash
nginx -t && systemctl reload nginx
```

---

## Variáveis de ambiente

| Variável | Padrão | Descrição |
|---|---|---|
| `NAS_AUTH_MODE` | `helper` | `helper` (produção via PAM) ou `dev` (somente fora de produção) |
| `NAS_DEV_USERS` | — | Usuários dev: `user:senha:grupo1,grupo2;...` |
| `NAS_WEB_DIR` | `/usr/lib/nas/web` | Assets do frontend |
| `NAS_CONFIG_DIR` | `/etc/nas` | `branding.json`, `permissions.json`, `files.json` |
| `NAS_MODULES_DIR` | `/etc/nas/modules.d` | Manifestos de módulos instalados |
| `NAS_BIND` | `127.0.0.1:9100` | Endereço TCP do gateway (somente loopback) |

> `NAS_BIND` nunca deve ser exposto em interface pública. O nginx gerencia TLS e proxy.

---

## Segurança

- Apenas `nas-core` escuta TCP (`127.0.0.1:9100`). Módulos usam Unix sockets `0660` em `/run/nas-<id>/`.
- Toda rota declara permissão (`<módulo>:<read|write|admin>`). Política default-deny em `/etc/nas/permissions.json`.
- Sessões opacas 256-bit com hash SHA-256 em `sessions.db`. Revogação central em `nas-core`.
- Mutações exigem header `X-CSRF-Token` (double-submit ligado à sessão).
- Caminhos de arquivo passam por `internal/safepath` — EvalSymlinks + restrição a raízes em `/etc/nas/files.json`.
- `nas-auth-helper` é o único componente que roda como root. Qualquer mudança exige revisão de segurança explícita.

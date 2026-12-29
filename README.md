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
scripts/             dev-vm.sh — sobe/para toda a stack da VM em modo real (PAM)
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
> O backend em modo real (PAM/OMV) roda em Linux; desenvolva o frontend no macOS
> apontando o Vite para uma VM OMV8 (ou outra máquina Linux com a stack).

---

## Dependências do ambiente

### Go (backend)

| Dependência | Versão mínima | Linux | macOS |
|---|---|---|---|
| Go | 1.23 | `apt install golang` | `brew install go` |
| gcc | qualquer | `apt install gcc` | Xcode Command Line Tools |
| libpam0g-dev | — | `apt install libpam0g-dev` | ❌ helper Linux-only |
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
git clone https://github.com/budstudio/budstudio-nas-ecosystem.git
cd budstudio-nas-ecosystem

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
git clone https://github.com/budstudio/budstudio-nas-ecosystem.git
cd budstudio-nas-ecosystem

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

## Desenvolvimento (frontend local + VM OMV8, modo real)

O backend **sempre** roda em modo real (PAM do OMV, usuários e dados reais da VM).
Você edita React/TSX na sua máquina com hotreload do Vite; o backend roda na VM OMV8.

```
Sua máquina (localhost:5173)  ──proxy /nas/api/*──▶  VM OMV8 (0.0.0.0:9100)
                                                       ├─ nas-auth-helper (PAM)
                                                       ├─ nas-core
                                                       └─ nas-module × 6 (Unix sockets)
```

### Preparação única

**Na VM OMV8:**

```bash
sudo apt-get update && sudo apt-get install -y golang-go make libpam0g-dev
cd ~/budstudio-nas-ecosystem && git pull origin main
```

> `scripts/dev-vm.sh` cuida automaticamente de `/etc/nas/`, `/etc/pam.d/relieve`,
> do helper PAM compilado e dos diretórios `/run/nas-*` na primeira execução.

**Na máquina local:**

```bash
cd ~/budstudio-nas-ecosystem/web && pnpm install
```

`web/vite.config.ts` já aponta `/nas/api/*` para `http://192.168.100.76:9100` com
`changeOrigin: true` (ajuste o IP apenas se a VM mudar).

### Rotina diária (2 comandos)

**1. Na VM — um comando sobe tudo (helper PAM + core + 6 módulos):**

```bash
cd ~/budstudio-nas-ecosystem && sudo ./scripts/dev-vm.sh
```

Saída esperada no log:
```
level=INFO msg="nas-core listening" addr=0.0.0.0:9100 modules=6 dev_auth=false
```

**2. Na sua máquina — frontend com hotreload:**

```bash
cd ~/budstudio-nas-ecosystem/web && pnpm run dev
```

Acesse `http://localhost:5173/nas/` e logue com **usuário e senha reais do OMV**
(ex.: `admin` / `openmediavault`).

**Encerrar:**

```bash
# VM
cd ~/budstudio-nas-ecosystem && sudo ./scripts/dev-vm.sh stop

# Máquina local
pkill -f "node.*vite"
```

`sudo ./scripts/dev-vm.sh status` exibe a porta, os sockets e o log do core.

### Notas de diagnóstico

| Sintoma | Causa / solução |
|---|---|
| `GET /api/auth/me` → `401` antes de logar | **Normal**: `AuthProvider` verifica sessão existente; `useAuth` trata 401 como `user = null` |
| `stream (pending)` no DevTools | **Normal**: `EventSource` SSE de longa duração |
| `502 module <id> unavailable` | Módulo não está rodando: `sudo ./scripts/dev-vm.sh` |
| `ECONNREFUSED <ip>:9100` no Vite | Stack parada na VM ou firewall bloqueando 9100: `sudo ./scripts/dev-vm.sh status` |
| `400 Incorrect username or password` | `faillock` bloqueou o usuário: `sudo faillock --user admin --reset` |
| `web bundle not installed` (503 em `/nas/`) | `nas-core` sem `NAS_WEB_DIR`; em dev use o Vite local |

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
# 1. Construa os .deb localmente (Linux, dpkg-dev)
task deb    # gera dist/debs/*.deb

# 2. Crie a tag semântica e publique os pacotes na Release do GitHub
git tag v1.2.3 && git push origin v1.2.3
gh release create v1.2.3 --generate-notes dist/debs/*.deb
```

> O workflow `ci.yml` executa apenas lint/build/test em push para `main` e PRs;
> o empacotamento `.deb` é feito localmente com `task deb` e anexado à Release.

### Repositório APT

```bash
echo "deb [signed-by=/usr/share/keyrings/budstudio-nas.gpg] \
  https://apt.budstudio.dev stable main" \
  | sudo tee /etc/apt/sources.list.d/budstudio-nas.list

sudo apt-get update && sudo apt-get install nas-core nas-web
```

---

## Fluxo Git e GitHub (conta `budstudio`)

Repositório: `https://github.com/budstudio/budstudio-nas-ecosystem`
Branches: `trunk` (integração/desenvolvimento) e `main` (branch principal, CI e releases).
Nunca use `git push --force` em `main` nem `trunk`.

### Autenticação com `gh`

```bash
# Verifique qual conta está ativa (deve ser budstudio, não allyssonharry)
gh auth status

# Se necessário, troque para a conta budstudio
gh auth switch -u budstudio

# Para operações git (push) forçando o token da conta budstudio
export GH_TOKEN="$(gh auth token -u budstudio)"
git push origin trunk
```

### Ciclo de trabalho

```bash
# 1. Gate completo antes de commitar (lint + build + test)
task check

# 2. Commit atômico, mensagem "<área>: <descrição concisa em inglês>"
git add -A
git commit -m "web/vite: point API proxy to OMV8 VM"

# 3. Push para trunk e sincronização com main (fast-forward)
git push origin trunk
git checkout main
git merge --ff-only trunk
git push origin main
git checkout trunk
```

> Mudanças em `cmd/` ou `internal/` exigem PR para `main` (regra em `AGENTS.md`):
>
> ```bash
> gh pr create --base main --head trunk --title "feat: ..." --body "..."
> gh pr checks          # acompanha o CI
> gh pr merge --squash  # após o CI passar
> ```

### Abas do GitHub

| Aba | O que acompanhar |
|---|---|
| **Code** | Branches `trunk`/`main`, tags e arquivos do repositório |
| **Pull requests** | PRs de `trunk`/feature → `main` e status do CI |
| **Actions** | Jobs `go` e `web` de `.github/workflows/ci.yml` (disparam em push para `main` e PRs) |
| **Releases** | Tags `vX.Y.Z` e `.deb` anexados via `gh release create` |

```bash
# Atalhos gh (sempre com a conta budstudio ativa)
gh repo view --web                # abre a aba Code
gh pr list                        # aba Pull requests
gh run list                       # aba Actions
gh release list                   # aba Releases

# Criar release/tag semântica com os pacotes gerados por task deb
git tag v1.2.3 && git push origin v1.2.3
gh release create v1.2.3 --generate-notes dist/debs/*.deb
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
| `NAS_AUTH_SOCKET` | `/run/nas-auth/auth.sock` | Socket do helper PAM (`nas-auth-helper`) |
| `NAS_WEB_DIR` | `/usr/lib/nas/web` | Assets do frontend |
| `NAS_ETC_DIR` | `/etc/nas` | `branding.json`, `permissions.json`, `files.json`, `modules.d/` |
| `NAS_LISTEN` | `127.0.0.1:9100` | Endereço TCP do gateway (loopback em produção; `0.0.0.0:9100` em dev via `scripts/dev-vm.sh`) |

> Em produção, `NAS_LISTEN` nunca deve ser exposto em interface pública: o nginx gerencia TLS e proxy.

---

## Segurança

- Apenas `nas-core` escuta TCP (`127.0.0.1:9100`). Módulos usam Unix sockets `0660` em `/run/nas-<id>/`.
- Toda rota declara permissão (`<módulo>:<read|write|admin>`). Política default-deny em `/etc/nas/permissions.json`.
- Sessões opacas 256-bit com hash SHA-256 em `sessions.db`. Revogação central em `nas-core`.
- Mutações exigem header `X-CSRF-Token` (double-submit ligado à sessão).
- Caminhos de arquivo passam por `internal/safepath` — EvalSymlinks + restrição a raízes em `/etc/nas/files.json`.
- `nas-auth-helper` é o único componente que roda como root. Qualquer mudança exige revisão de segurança explícita.

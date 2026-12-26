# Arquitetura

Monorepo com dois planos:

- **Plano de controle** — `nas-core` (único processo que escuta TCP,
  `127.0.0.1:9100`). Termina sessão, autoriza, aplica branding, agrega eventos
  e faz proxy para os módulos via Unix sockets.
- **Plano de dados** — um processo `nas-module serve <id>` por módulo. Cada um
  tem DB SQLite, unit systemd e `.deb` próprios. Nenhum escuta TCP.

```
nginx (OMV, TLS)
   └── 127.0.0.1:9100  nas-core ──unix──> nas-network
                         │                 nas-storage
                         ├── auth.sock     nas-activity
                         │   (PAM root)    nas-files
                         └── events.sock   nas-transfers
                                           nas-integrations
```

`nas-core` descobre módulos em `/etc/nas/modules.d/<id>.json`, valida a
permissão da rota e injeta headers de identidade (`X-NAS-User`,
`X-NAS-Groups`, `X-NAS-Permissions`) no proxy. Os módulos confiam nesses
headers porque só são alcançáveis pelo socket Unix `0660` do grupo `nas-core`.

## ADRs

| ADR | Decisão | Motivo |
|---|---|---|
| 001 | Sessões opacas em `/var/lib/nas-core/sessions.db`; token 256-bit, hash SHA-256, cookie `HttpOnly`+`SameSite=Lax`+`Secure` auto, TTL 24h, CSRF token por sessão | Revogação central imediata; sem JWT stateless |
| 002 | `nas-auth-helper` em C, socket-activated, `User=root`, `PAM_SERVICE=relieve` | Único serviço root, superfície mínima |
| 003 | Identidade via NSS (`os/user` com CGO), cache TTL 60s, sem tabela de usuários | OMV é a fonte única |
| 004 | Hub-and-spoke em Unix sockets (`0660`, grupo `nas-core`) | Nenhum serviço interno exposto à rede |
| 005 | `.deb` por módulo + manifesto e conffiles (`/etc/nas`) | Upgrade independente; branding sobrevive |
| 006 | `nas-migrate` read-only, dry-run por padrão, `--apply` explícito; `users`/`links` não migram | Preserva histórico sem tocar identidade/OMV |
| 007 | TLS no nginx do OMV; cookie `Secure` detectado por `X-Forwarded-Proto` | Evita alteração destrutiva do OMV |

## Contratos

Módulo (`/etc/nas/modules.d/<id>.json`):

```json
{
  "id": "network", "version": "1.0.0", "name": "Rede", "icon": "network",
  "route": "/network", "api_base": "/api/network",
  "socket": "/run/nas-network/api.sock",
  "required_permission": "network:read",
  "health": "/healthz"
}
```

Permissões (`/etc/nas/permissions.json`, default-deny):

```json
{
  "groups": {
    "openmediavault-admin": ["*"],
    "users": ["dashboard:read", "monitoring:read", "network:read",
              "storage:read", "activity:read", "files:read", "transfers:read"]
  }
}
```

Casamento de permissão: exato, `*`, `module:*` e `*:level`. Toda rota de
módulo usa `read` em GET/HEAD e `write` para os demais métodos; rotas
administrativas do core exigem `admin`.

CSRF: `GET /api/auth/me` devolve `csrf_token`; toda mutação (exceto login)
exige `X-CSRF-Token` igual ao token da sessão.

Branding (`/etc/nas/branding.json`, assets em `/etc/nas/branding/`): `name`,
`tagline`, `logos.{light,dark,favicon}`, `colors`, `typography`,
`defaultTheme`, `loginMessage`. Escrita atômica (`temp → fsync → rename`) e
validação de extensão/realpath dos assets.

Eventos: módulos publicam linhas JSON em `/run/nas-core/events.sock`
(`{"type":"storage.alert","module":"storage","permission":"storage:read",
"data":{...}}`). `nas-core` mantém histórico curto, filtra por permissão e
serve `GET /api/events/stream` (SSE) e `GET /api/ws`.

## Modelo de ameaças (resumo)

| Ameaça | Controle |
|---|---|
| Path traversal / symlink escape | `EvalSymlinks` + verificação de raiz, recusa `..` |
| Escalada de privilégio | default-deny, permissão por rota, headers só no socket |
| Sessão roubada/expirada | hash no servidor, TTL, revogação, CSRF, `Secure` |
| Força bruta | PAM `pam_faillock deny=3` preservado |
| Serviço interno exposto | sockets Unix `0660`; só core em TCP localhost |
| Comando injetado (rsync/rclone) | `exec.Command` sem shell, raízes validadas |
| Branding malicioso | validação de JSON, assets com extensão e realpath |
| SQL injection | queries parametrizadas |
| Cross-user access | owner checks em files/transfers/activity |

Riscos aceitos: `nas-auth-helper` roda root (superfície mínima, socket
`0660`, validação estrita); nginx/OMV gerencia TLS; sem migração de senhas
legadas (PAM continua autoritativo).

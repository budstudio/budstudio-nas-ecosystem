# Inventário legado (Fase 1)

Fonte: `webapps-export-20261226-1428/` (export do servidor OMV em 26/12/2026).
Nada deste diretório é executado pelo novo stack; ele é referência read-only.

## Aplicações

| App | Unit | Porta | Rota nginx | Auth | Dados |
|---|---|---|---|---|---|
| nas-status | `webapp-nas-status.service` | 8080 | `/nas-status` (+ `/api/status`, `/api/history`, `/api/events`, `/api/users/history`) | PAM `relieve` + JWT HS256 | `data/nasstatus.db` (8 tabelas, ~17K linhas) |
| transfer | `webapp-transfer.service` | 8092 | `/transfer` | idem | `jobs.json`, `history.json` |
| explorer | `webapp-explorer.service` | 8094 | `/explorer` (WebSocket, timeouts 3600s) | idem | `explorer.db` (links, 0 linhas) + `netmounts.json` |
| gdrive-backup-tool | `webapp-gdrive.service` | 8090 | `/gdrive-backup-tool`, legado `/dl` (301) | idem | `jobs.json`, `history.json` |
| apps | `webapp-apps.service` | 8091 | `/apps` | idem | estático |

Todas as units legadas rodam como `root`, `Restart=always`, sem hardening.
Sinergia: `nas-status` importa `/usr/local/bin/monitor-clients` e usa a chain
iptables própria `NAS-WEB`; `cache-pinner` mantém o hot set de mídia.

## Autenticação legada

- `common/auth.py`: PAM via `pamela` com `PAM_SERVICE=relieve`
  (`@include openmediavault-common-auth` + `common-auth/account/session`),
  JWT HS256, cookie `session` HttpOnly, `Secure=false`, `SameSite=Lax`, TTL 24h,
  secret por app em `.env`.
- Identidade: `/etc/passwd` + grupos (`users`, `openmediavault-admin`).
- Sem autorização além de "autenticado"; sem NSS; sem revogação.

## Dados e coleta

`nasstatus.db`: `samples` (60s, 14d), `samples_hourly` (180d),
`samples_daily` (5a), `vol_samples`, `ip_hourly`, `user_hourly`, `user_daily`,
`events` (365d), `mc_samples`. Coleta: `/proc/net/dev`, `/proc/diskstats`,
`statfs/df`, `mdadm --detail`, `smartctl`, `smbstatus --json`, `vmtouch`.

## Drifts / gotchas conhecidos

1. Prefixos nginx inconsistentes (`/apps/` com strip; demais sem strip).
2. Rotas `/api/status` e `/api/history` expostas na raiz do webgui.
3. `/dl` legado redireciona para `/gdrive-backup-tool`.
4. CSP do OMV sem `media-src blob:`; apps redeclaram headers.
5. Branding fixo (`amz-logo.png`, design.css) não configurável.
6. Sem HTTPS imposto; cookie nunca `Secure`.
7. Serviços root com acesso total a `/srv`, mounts, iptables e PAM.
8. Sessões JWT sem revogação; secret por app.
9. SQLite sem migrações versionadas.
10. Endpoints destrutivos (unmount/eject) sem confirmação/CSRF.
11. `explorer` e `transfer` compartilham código de finder por cópia.
12. Per-IP accounting depende de iptables/root.
13. `smbstatus --json` tem dois esquemas (clássico e 4.22 aninhado).
14. Retenção/rollups só no `nas-status`; transfer/gdrive guardam JSON crescente.
15. Webapps não têm health checks no nginx.

## Mapa de migração

| Legado | Novo |
|---|---|
| `common/auth.py` (PAM+JWT) | `nas-auth-helper` (PAM) + sessões opacas em `nas-core` |
| `/apps` | shell SPA + manifesto de módulos |
| `/nas-status` | `nas-network` (rede/SMB) + `nas-storage` (volumes/RAID) |
| `/transfer` | `nas-transfers` (rsync com `--bwlimit`, ionice/nice) |
| `/explorer` (links) | `nas-files` (links com owner/expiração/revogação) |
| `/gdrive-backup-tool` | `nas-integrations` (rclone) |
| `/dl` | 301 para `/files` (nginx) |
| `nasstatus.db` | `nas-migrate` → `network.db`/`storage.db` (read-only, dry-run) |

Usuários e links **não** são migrados (ADR-006): identidade vem do NSS/OMV.

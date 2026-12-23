# baiherdr (backend.ai-session-herdr-connector): design

Status: drafted 2026-12-08; spike run on devlab 2026-12-14 (results below); v1 CLI and mod
written the same day.

## Decisions (2026-12-14, Kyujin)

| Question | Decision |
|---|---|
| What "automatic" means | A picker: one click on a running session opens it (attach + space). No auto-attach of every session, no session creation from Herdr |
| Auth for v1 | Keypair (HMAC) only; webserver login later |
| Architectures | Sessions run on aarch64 and x86_64 agents; nothing may assume the Mac's architecture |

## Spike results (devlab, 26.10.0 manager, session `baiherdr-spike-1214`, x86_64, Ubuntu 24.04)

| Check | Result |
|---|---|
| ssh over `tcpproxy?app=sshd` with `id_container` | Works; connect ≈ 0.9 s |
| `hc machine add --via 'ssh -F cfg host' --install` | Installs Linux x86_64 hc 0.1.23 from an arm64 Mac in ≈ 4 s |
| herdr-core after the tunnel is killed | `herdr-core serve` is a child of PID 1 and keeps running; hc reconnects through a new tunnel by itself; terminals keep running |
| Herdr window | **`--temp` machines are hidden from Herdr** (no spaces). v1 adds machines without `--temp` |
| Herdr window after `machine rm` + `add` of the same core | Kept treating it as temporary until the machine was renamed (window caches by core id). Not hit when `--temp` is never used |
| Space on the machine | Opens a shell in `/home/work` |
| Long connection | One tunnel stayed up 08:36–08:47 (11 min); hc traffic flowed, 25 s WebSocket pings cover quiet links |
| Session terminated | hc marks the machine `unreachable`; Herdr status shows the tunnel's message ("not reachable (terminated, or not RUNNING)"); `gc` removes machine, key and pinned host key |
| Old connection after a tunnel kill | The container-side dropbear connection stays until dropbear's keepalive (`-K 15`) closes it |

Open after the spike:
- aarch64 sessions: not tested (no aarch64 agent used).
- Offline clusters: the container had internet access, so it is unknown whether `--install`
  needs the container (or only the Mac) to reach the hc release download.
- `/execute` and the pty stream were not re-checked; the connector does not use them.

## Goal

Open a running Backend.AI compute session in Herdr as a normal Herdr **machine**: spaces, tabs,
splits, agents and kept terminals live inside the container, driven by the container's own
herdr-core (`hc`). No terminal protocol of our own.

## Why this shape

- Backend.AI's own pty stream (`/stream/session/{id}/pty`) does not work today: the manager's
  ZMQ PUB/SUB sockets don't match the kernel runner's PULL/PUSH, the pty wrapper
  (`kernel/terminal.py`) is never started, and resize is never applied. `/execute` has no TTY.
- Every session runs dropbear sshd on container port 2200 (service port `sshd`, protocol `tcp`).
  `GET /stream/session/{id}/tcpproxy?app=sshd` is a raw byte pipe (binary WS frames ↔ TCP to the
  kernel's host port). The official CLI (`backend.ai ssh`) and the WebUI desktop app use it.
- Herdr already reaches remote machines over ssh, and `hc machine add --via <cmd> --name <n>`
  accepts any command that runs a shell line remotely with byte-clean stdio.

So the connector only has to (1) find sessions, (2) provide an ssh `ProxyCommand` that pipes stdio
over the tunnel, (3) fetch the container key, and (4) register/unregister Herdr machines.

```
Herdr app ──hc──▶ ssh -F <our cfg> bai-<name>
                     └─ ProxyCommand: bai-herdr tunnel <session-uuid>
                          └─ WSS /stream/session/<uuid>/tcpproxy?app=sshd (HMAC-signed upgrade)
                               └─ manager ─TCP─▶ agent host port ─▶ container :2200 (dropbear)
                                                                      └─ hc (herdr-core) in /home/work
```

## Components

### 1. `bai-herdr` CLI (Go, one static binary)

Go because the `ProxyCommand` runs on every connect (fast start, no Python env), it cross-compiles
for macOS and Linux, and `~/Projects/lablup/bai-helm/internal/bai/sign.go` already implements the
manager's HMAC signing in Go (copy it; it's an internal package).

| Command | Does |
|---|---|
| `bai-herdr profile add <name> --endpoint URL` | Stores endpoint + access key; secret key goes to the macOS Keychain (`BACKEND_*` env vars override). Never printed. |
| `bai-herdr ls [--json]` | Running sessions owned by this access key: legacy GQL `compute_session_list(status:"RUNNING")` → `id name image type cluster_size service_ports created_at`, filtered by `access_key` (admins otherwise see the whole domain). Marks sessions without an `sshd` service port as not connectable. |
| `bai-herdr tunnel <uuid>` | `ProxyCommand`. Signed WS upgrade to `/stream/session/<uuid>/tcpproxy?app=sshd`; copies stdin → binary frames, binary frames → stdout; answers pings; exits on either side closing. Errors to stderr only (stdout belongs to ssh). |
| `bai-herdr key <uuid>` | `POST /session/<uuid>/download_single?file=/home/work/id_container` → strip bytes before the first `-----` → `~/.cache/bai-herdr/keys/<uuid>` (0600). Empty file = user registered only a public key → fall back to the profile's own private key. |
| `bai-herdr attach <session>` | key → write ssh config → `hc machine add --via 'ssh -F <cfg>' --name bai-<name> --session bai-<id12> --install` → print the machine name. Idempotent. `--session` keeps each container's core in its own `~/.local/state/herdr-core/<session>/`, because `~/.local` can be a vfolder shared by all of the user's sessions. |
| `bai-herdr detach <session>` / `gc` | `hc machine rm` for the session; `gc` removes machines, keys and config entries for sessions no longer RUNNING. |
| `bai-herdr ssh <session> [-- cmd]` | Ssh through the same config (debugging, scp/rsync). With no `cmd`, `ssh -t <machine> /opt/kernel/tmux attach`, so each new connection joins the kernel's tmux session; `ssh_config` itself carries no `RemoteCommand`, since `hc` runs its own commands through it. |

Generated `~/.cache/bai-herdr/ssh_config` (our own file, passed with `-F`; the user's
`~/.ssh/config` is not touched):

```
Host bai-<name>
  HostName <uuid>
  HostKeyAlias bai-<uuid>
  User work
  IdentityFile ~/.cache/bai-herdr/keys/<uuid>
  IdentitiesOnly yes
  ProxyCommand bai-herdr tunnel --profile <p> %h
  UserKnownHostsFile ~/.cache/bai-herdr/known_hosts
  StrictHostKeyChecking accept-new
  ServerAliveInterval 30
```

Per-session `HostKeyAlias` because every container generates a new host key; `accept-new` pins it
for that session's life.

### 2. Herdr mod `bai-sessions`

A dialog mod (modelled on the shipped `machine-add`): `exec("bai-herdr", ["ls","--json"])`, one row
per session (name, image, age, connectable or why not), **Open** → `exec bai-herdr attach`, then
`space.new {machine: "bai-<name>"}`. A "Clean up" action runs `bai-herdr gc`. Opened from the
palette; optional sidebar entry later. Errors from the CLI show as a toast with its stderr.

Attached machines hc is not connected to are listed first, with **Force close** (`bai-herdr detach`):
`space.close` goes through the machine's own core, so it cannot work once the session is gone. That
list comes from `bai-herdr attached`, which asks no manager, and `gc` does not hold the state lock
while it waits for one, so a dead manager delays neither.

## Decisions to confirm (Kyujin)

1. **Idle timeout.** Every open tcpproxy connection is tracked as an active connection, so a
   connected Herdr machine keeps the session from being reclaimed by idle timeout. Accept, or have
   the mod detach on Herdr quit / after N hours?
2. **Auth scope for v1.** Keypair (HMAC) only, or also webserver login (`/server/login` +
   `X-BackendAI-SessionID`, routes under `/func/`) for SSO/OTP users? Proposal: keypair now,
   webserver login in v2.
3. **`--install` into containers.** hc copies itself to `/home/work` (scratch, gone with the
   session). Fine for `--temp` machines; a shared vfolder cache could avoid re-copying.
4. Name: `bai-herdr` for the CLI, `bai-sessions` for the mod.

## Known limits

- Stream endpoints need status exactly `RUNNING`, the caller must own the session, and only the
  main kernel of a cluster session is reachable.
- The manager must reach agent host ports. Clusters where it can't need the app-proxy TCP path
  (`start-service` → `/v2/proxy/{token}/{id}/add?app=sshd&protocol=tcp` → `gateway=tcp://host:port`);
  out of scope for v1.
- Images without `/bin/sh` or with a non-glibc/non-matching userland may not run hc (see spike).

## Spike first (before writing the CLI properly)

Needs one throwaway CPU session on a test cluster (devlab), with Kyujin's ok:

1. Tunnel: a ~50-line `tunnel` + `ssh -o ProxyCommand=...` gets a shell; resize and long idle
   (>10 min) work.
2. `hc machine add --via ... --install --temp` from macOS installs a **Linux** hc into the
   container (arch/libc), and the core survives ssh disconnect (no systemd/logind in containers).
3. Herdr shows the machine; a space there opens a shell in `/home/work`; reconnect after a
   Wi-Fi drop.
4. Session terminated → what Herdr shows; `gc` cleans up.

Results decide whether v1 is just CLI + mod as above or needs workarounds (e.g. shipping the
Linux hc ourselves).

## Sources

- backend.ai: `manager/api/rest/stream/handler.py` (`stream_proxy`, `/pty` handler),
  `manager/api/wsproxy.py` (`TCPProxy`), `client/cli/app.py` (`WSProxy`), `client/cli/session/ssh.py`,
  `kernel/intrinsic.py` (dropbear, id_container), `common/auth/utils.py` (signing),
  `common/dto/manager/stream/request.py` (`app`, `port`, `envs`, `arguments`).
- webui: `src/wsproxy/` (Electron local proxy, per-connection WS tunnel),
  `src/components/backend-ai-app-launcher.ts` (`_open_wsproxy`, sshd dialog, `download_single`).
- Herdr: `hc machine add --help`, `~/.config/herdr-app/mods/machine-add/main.js`.

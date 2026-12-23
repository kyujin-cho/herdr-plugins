# baiherdr

Open a running Backend.AI compute session in Herdr as a machine. Spaces, tabs, terminals, and
agents then run inside the container, kept alive by the container's own `herdr-core`, and come back
after your laptop sleeps or the network drops.

| Part | What it is |
| --- | --- |
| `bai-herdr` | Go CLI: manages Backend.AI profiles, lists running sessions, attaches/detaches Herdr machines, cleans up ended sessions, and acts as the OpenSSH `ProxyCommand` |
| `bai-sessions` | Herdr mod: a command-palette dialog (**Backend.AI sessions**) listing running sessions with one-click **Open** |

## Set up using Agents

If you use a coding agent (Claude Code, Codex, Antigravity `agy`, or an agent inside Herdr), paste
this prompt to install and verify baiherdr:

```text
Clone or open this repository (baiherdr) and read README.md first.
Before installing, inspect install.sh, cmd/bai-herdr/main.go, internal/, and mod/bai-sessions/,
then tell me what programs it runs, which network endpoints it contacts, which local files and
credentials it reads or writes, and which existing files it may overwrite. Wait for my confirmation.
Once I confirm:
1. Check prerequisites (Go 1.26+, hc, herdr-app, ssh) and run `./install.sh`.
2. Run `go test ./...` and `herdr-app check ~/.config/herdr-app/mods/bai-sessions`.
3. Run `bai-herdr profile ls` and `bai-herdr ls` (if no profile exists yet, print the
   `bai-herdr profile add` command for me to run myself so my secret key does not enter chat),
   and tell me if anything needs my action.
```

### Before installing

Following Herdr's rule for third-party mods (`~/.config/herdr-app/AGENTS.md`, *Layouts and mods
other people made*), the agent should inspect the files and tell you:

- **Programs it runs:**
  - The `bai-sessions` mod runs `~/.local/bin/bai-herdr` (`attached --json`, `gc --json`, `ls --json`,
    `attach --profile <p> <id> --json`, `detach <machine> --json`).
  - `bai-herdr` runs `hc` (`machine ls`, `machine add --via ... --install`, `machine rm`),
    `/usr/bin/security` on macOS (to store, read, and delete profile secret keys in the Keychain),
    `ssh-keygen` (to remove a session's host key from `bai-herdr`'s own `known_hosts` on detach),
    and `ssh` (on `bai-herdr ssh`).
  - `hc` connects via `ssh -F ~/.local/state/bai-herdr/ssh_config <machine>`, whose `ProxyCommand`
    runs `bai-herdr tunnel --profile <p> %h`.
- **Network endpoints it contacts:** only the Backend.AI manager endpoint(s) you configure in your
  profiles (all requests HMAC-SHA256-signed with your keypair):
  - `POST /admin/gql` (legacy GraphQL: `compute_session_list` for listing and `compute_session` for
    status checks in `gc`).
  - `POST /session/<id>/download_single?file=/home/work/id_container` (downloads the session's
    generated SSH private key once per session).
  - WebSocket (`wss://` or `ws://`) `GET /stream/session/<id>/tcpproxy?app=sshd` (raw TCP pipe to
    the container's dropbear `:2200`).
  - Plain `http://` endpoints other than loopback (`localhost`, `127.0.0.1`, `::1`) are refused
    unless `--allow-http` is explicitly passed, because the session's private key crosses that
    connection.
  - `hc machine add --install` (run by `attach`) puts a Linux herdr-core build into the container;
    where `hc` fetches that build from is `hc`'s own behaviour and has not been checked (see
    *Limits* for clusters without internet access).
- **Local files and credentials it reads or writes:**
  - Reads/writes `~/.config/bai-herdr/profiles.json` (`0600`) for endpoints, access keys,
    `allow_http`, and the current profile name.
  - Stores secret keys in the macOS Keychain under service `bai-herdr` (account `<profile>`, passed
    to `security -i` over stdin), or in `~/.config/bai-herdr/secrets/<profile>` (`0600`) on Linux.
    `profile add --from-env` reads `BACKEND_ENDPOINT`, `BACKEND_ACCESS_KEY`, and
    `BACKEND_SECRET_KEY`.
  - Reads/writes `~/.local/state/bai-herdr/` (`attached.json`, `ssh_config`, `known_hosts`,
    `keys/<session-id>`, and `.lock`).
  - Does not read or modify `~/.ssh/config`, `~/.ssh/known_hosts`, `~/.config/herdr-app/keys.json`,
    or any Herdr layout.
- **Existing files it may overwrite:** check whether `~/.local/bin/bai-herdr` or
  `~/.config/herdr-app/mods/bai-sessions` already exists. `./install.sh` atomically replaces
  `~/.local/bin/bai-herdr` (or `$BAI_HERDR_BIN_DIR/bai-herdr`) and overwrites `main.js` and
  `mod.json` in `~/.config/herdr-app/mods/bai-sessions/` (or `$HERDR_APP_HOME/mods/bai-sessions/`).

### Verifying a working setup

- **Build and mod check:** `go test ./...` passes, `bai-herdr version` runs,
  `herdr-app check ~/.config/herdr-app/mods/bai-sessions` passes, and `herdr-app status` reports no
  errors.
- **CLI:** `bai-herdr profile ls` lists your profile(s); `bai-herdr ls` (or `bai-herdr ls --json`)
  lists running sessions owned by your access key without errors, showing attached machine names
  and flagging sessions without an `sshd` service port.
- **Herdr:** open the command palette → **Backend.AI sessions**. The dialog lists each profile and
  its running sessions (or shows the `bai-herdr profile add` command with a **Copy** button if no
  profile is configured). Clicking **Open** on a connectable session attaches it and opens or
  selects its space.

### What the agent can fix vs. leave to you

| Agent can handle | Leave to the person |
| --- | --- |
| Checking prerequisites (`go version`, `hc`, `herdr-app`, `ssh`), running `go test ./...`, and running `herdr-app check ~/.config/herdr-app/mods/bai-sessions`. | Adding profiles and entering secret keys: run `bai-herdr profile add` yourself (prompted, piped on stdin, or `--from-env`) so the secret key does not enter chat; approve any macOS Keychain prompt. |
| Re-running `./install.sh` (`all`, `cli`, or `mod`) to rebuild `bai-herdr` or refresh the installed mod, and ensuring `~/.local/bin` is on `PATH`. | Deciding whether to pass `--allow-http` for a non-loopback plain-`http` manager endpoint on a trusted network. |
| Inspecting read-only status (`bai-herdr profile ls`, `bai-herdr ls`, `hc machine ls`) and diagnosing errors (missing `sshd` port, empty `id_container`, unreachable manager). | Attaching, detaching, or opening specific sessions, supplying `--identity <key>` when a session uses your own registered public key, and detaching sessions you are done with so idle timeouts can reclaim them. |
| Fixing build or path issues in this repo when asked. | Any change to `~/.config/herdr-app/keys.json` (this mod needs no keybindings) or Herdr's shipped layouts and mods — do not modify those. |

## Install

Requires Go 1.26+ (`go.mod` targets Go 1.26.0; an older `go` downloads that toolchain itself unless
`GOTOOLCHAIN=local`), `hc` and `herdr-app` on `PATH`, and OpenSSH (`ssh`, `ssh-keygen`).

```sh
./install.sh          # build ~/.local/bin/bai-herdr and install ~/.config/herdr-app/mods/bai-sessions
./install.sh cli      # build and install the CLI only
./install.sh mod      # copy the Herdr mod only (runs `herdr-app check` if herdr-app is on PATH)
```

`install.sh` builds to `bai-herdr.new` and renames it into place in one step so any running
`ProxyCommand` keeps its old binary. The `bai-sessions` mod invokes `~/.local/bin/bai-herdr`
directly; if you change `BAI_HERDR_BIN_DIR`, the mod will not find the binary unless updated.

Add a Backend.AI profile:

```sh
bai-herdr profile add work --endpoint https://api.example.com --access-key AKIA...
# Secret key: (prompted without echo, or read as one line from stdin; stored in macOS Keychain item "bai-herdr")
```

Or import from an existing `BACKEND_*` environment (`BACKEND_ENDPOINT`, `BACKEND_ACCESS_KEY`,
`BACKEND_SECRET_KEY`):

```sh
bai-herdr profile add devlab --from-env
```

`profile add` verifies the keypair against the manager (`compute_session_list`) before saving. A
plain-`http` endpoint other than loopback (`localhost`, `127.0.0.1`, `::1`) requires
`--allow-http`, because the session's SSH private key is downloaded over that connection.

## Herdr usage

Open the command palette and choose **Backend.AI sessions** (no layout edit or keybinding needed).

- **On open:** the dialog runs `bai-herdr attached --json` to find machines that do not answer, then
  `bai-herdr gc --json` to detach sessions that have ended
  (`TERMINATING`, `TERMINATED`, `ERROR`, `CANCELLED`, or gone) while keeping sessions whose manager
  does not answer, then runs `bai-herdr ls --json`.
- **Open** (or clicking a connectable row): on first open, runs `bai-herdr attach` (downloads the
  session key, writes `ssh_config`, and runs `hc machine add --install`, taking a few seconds),
  waits for the machine to appear in Herdr, and opens a new space named after the session (or
  selects its existing space on later opens).
- **Detach:** shown on attached sessions; runs `bai-herdr detach` and refreshes.
- **Force close:** shown under **Not responding** for attached machines Herdr is not connected to.
  Use it when closing a space fails with "space.close failed … cannot reach": Herdr can only close a
  space through its machine. Force close runs `bai-herdr detach`, which removes the machine and all
  its spaces from Herdr without contacting the session or its manager. A session that is still
  running keeps running, and **Open** attaches it again. Typing "force close" in the palette finds
  this dialog.
- **Clean up ended:** runs `bai-herdr gc --json`, reports removed or skipped machines, and
  refreshes.
- **Refresh / Esc:** reloads the session list / closes the dialog.

### How it connects

```text
Herdr ── hc ── ssh -F ~/.local/state/bai-herdr/ssh_config bai-<session>
                 └ ProxyCommand: bai-herdr tunnel --profile P <session-id>
                     └ WS /stream/session/<id>/tcpproxy?app=sshd   (keypair HMAC-signed)
                         └ manager ─TCP─▶ agent host port ─▶ container :2200 (dropbear)
                                                               └ herdr-core in /home/work
```

- **Session key:** downloaded once per session from `/home/work/id_container` via
  `POST /session/<id>/download_single`, extracted to its PEM/OpenSSH private key block, and saved
  as `~/.local/state/bai-herdr/keys/<session-id>` (`0600`).
- **Host key pinning:** each container's host key is pinned under `HostKeyAlias bai-<session-id>`
  in `~/.local/state/bai-herdr/known_hosts` (`StrictHostKeyChecking accept-new`). Your
  `~/.ssh/config` and `~/.ssh/known_hosts` are untouched.
- **Herdr registration:** `attach` runs
  `hc machine add --via 'ssh -F <ssh_config> <machine>' --name <machine> --session bai-<id12> --install --json`,
  intentionally **without `--temp`** because Herdr hides temporary machines from its window.
  `--install` places a Linux `herdr-core` build into `/home/work/.local/bin` for the container's
  architecture; it disappears when the session ends, unless `~/.local` is an automount vfolder.
- **One hc core per session:** `--session bai-<first 12 hex digits of the session UUID>` gives each
  session's core its own state directory, `~/.local/state/herdr-core/bai-<id12>/` (identity,
  sockets, terminals). Backend.AI can mount `~/.local` as an automount vfolder shared by all your
  sessions; under hc's default session every container would find the first one's core, and
  `hc machine add` refuses the second as "a copy". On a shared `~/.local` these directories outlive
  their sessions; remove them by hand when you want the space back.
- **Keepalive:** `bai-herdr tunnel` sends WebSocket pings every 25 s (20 s timeout) and OpenSSH
  uses `ServerAliveInterval 30` / `ServerAliveCountMax 4`.

## CLI reference

Flags may appear before or after positional arguments (except after `--`). With `--json`, errors
are printed both to stderr and as `{"error": "..."}` on stdout.

### Commands

| Command | Does |
| --- | --- |
| `bai-herdr profile add <name> --endpoint URL --access-key KEY [--allow-http] [--from-env]` | Validate keypair against the manager, store secret key in Keychain (`bai-herdr`) or `0600` file on Linux, and save profile (`name`: `[A-Za-z0-9][A-Za-z0-9_.-]{0,31}`) |
| `bai-herdr profile ls` (alias `list`) | List profiles (`*` marks the default); also runs when `bai-herdr profile` has no subcommand |
| `bai-herdr profile use <name>` | Set the default profile |
| `bai-herdr profile rm <name>` (alias `remove`) | Delete a profile and its secret key (refuses while an attached machine still uses it) |
| `bai-herdr ls [--profile P] [--json]` (alias `list`) | List `RUNNING` sessions owned by each profile's access key (or only `P`) via legacy GraphQL `/admin/gql`, with attached machine names and `sshd` availability |
| `bai-herdr attach [--profile P] [--identity KEY] [--json] <session>` | Attach a running session (matched by full UUID, unique 8+ char UUID prefix, or name) as Herdr machine `bai-<name>` (without `--temp`); idempotent; prints the machine name |
| `bai-herdr attached [--json]` | List attached machines with hc's state for each (`connected`, `connecting`, `unreachable`, or `removed`) and why; asks only the local hc |
| `bai-herdr detach [--json] <machine\|session>` | Works on machines that do not answer. Run `hc machine rm`, delete the downloaded key (leaves `--identity` keys intact), remove the pinned host key, and update state |
| `bai-herdr gc [--json]` | Query each attached session via `/admin/gql` (`compute_session`); detach only ended sessions (`TERMINATING`, `TERMINATED`, `ERROR`, `CANCELLED`, or gone); keep active/restarting sessions and any whose manager does not answer |
| `bai-herdr ssh <session\|machine> [-- cmd...]` | Run `ssh -F ~/.local/state/bai-herdr/ssh_config <machine>` for an attached session; with no `cmd` it runs `ssh -t … /opt/kernel/tmux attach` to join the kernel's tmux session (use the same `-F` flag with `scp` or `rsync`) |
| `bai-herdr tunnel --profile P [--app sshd] <session-id>` | Internal `ProxyCommand`: pipes stdio to keypair HMAC-signed WS `/stream/session/<id>/tcpproxy?app=<app>` |
| `bai-herdr version` (`--version`) / `help` (`-h`, `--help`) | Print version or usage |

### Environment variables

| Variable | Default | Meaning |
| --- | --- | --- |
| `BACKEND_ENDPOINT`, `BACKEND_ACCESS_KEY`, `BACKEND_SECRET_KEY` | — | Read by `bai-herdr profile add --from-env` |
| `BAI_HERDR_PROFILE` | `current` in `profiles.json` | Default profile when `--profile` is omitted |
| `BAI_HERDR_CONFIG` | `~/.config/bai-herdr` | Directory for `profiles.json` and Linux `secrets/` |
| `BAI_HERDR_STATE` | `$XDG_STATE_HOME/bai-herdr`, else `~/.local/state/bai-herdr` | Directory for `attached.json`, `ssh_config`, `known_hosts`, and `keys/` |
| `BAI_HERDR_EXE` | Running `bai-herdr` binary path | Executable path written into `ssh_config`'s `ProxyCommand` |
| `BAI_HERDR_BIN_DIR` | `~/.local/bin` | CLI install directory for `install.sh` (the `bai-sessions` mod still looks in `~/.local/bin/bai-herdr`) |
| `HERDR_APP_HOME` | `~/.config/herdr-app` | Herdr home directory used by `install.sh` |

## Files

| Path | Holds |
| --- | --- |
| `~/.config/bai-herdr/profiles.json` | Profile endpoints, access keys, `allow_http`, and default profile (`0600`) |
| macOS Keychain item `bai-herdr` / `~/.config/bai-herdr/secrets/<profile>` | Profile secret keys (Keychain generic password on macOS; `0600` file on Linux) |
| `~/.local/state/bai-herdr/attached.json` | Attached session-to-machine records (`0600`) |
| `~/.local/state/bai-herdr/ssh_config` | Generated OpenSSH config passed via `-F`, rewritten on attach/detach/gc (`0600`) |
| `~/.local/state/bai-herdr/known_hosts` | Per-session pinned container host keys (`bai-<session-id>`) |
| `~/.local/state/bai-herdr/keys/<session-id>` | Downloaded `/home/work/id_container` private keys (`0600`), removed on detach/gc |
| `~/.local/state/bai-herdr/.lock` | File lock serializing state updates (`0600`) |
| `~/.config/herdr-app/mods/bai-sessions/` | Installed `main.js` and `mod.json` for the Herdr dialog |

## Limits

- **Keypair auth only:** HMAC-SHA256 keypair authentication only. Webserver login (SSO, OTP) is not
  supported.
- **Session requirements:** only sessions owned by the profile's access key, in status `RUNNING`,
  that publish a `tcp` service port named `sshd`. Cluster sessions connect through the main kernel.
- **Network topology:** the Backend.AI manager must be able to reach the agents' host ports (the
  same requirement as `backend.ai ssh`).
- **Architectures:** sessions run on both `x86_64` and `aarch64` agents, and nothing assumes the
  local machine's architecture, but only `x86_64` sessions have been tested so far.
- **Clusters without internet access:** untested. The tested container could reach the internet,
  so it is not known whether `hc machine add --install` works when it cannot.
- **Idle timeout:** an attached machine holds an active connection, which keeps the session from
  idling out while Herdr is connected. Detach sessions you are finished with.
- **User-registered SSH public keys:** if a session was started with your own registered public
  key, `/home/work/id_container` is empty; attach from the CLI with
  `bai-herdr attach --identity ~/.ssh/<your-key> <session>`.

## Development

```sh
go test ./...
./install.sh            # rebuild and reinstall; Herdr reloads the mod
herdr-app check ~/.config/herdr-app/mods/bai-sessions
```

`spike/` holds the throwaway program used to verify the connection path end to end before writing
the CLI; see [DESIGN.md](DESIGN.md) for the spike results and design notes.

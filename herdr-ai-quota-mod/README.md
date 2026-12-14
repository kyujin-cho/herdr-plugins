# ai-quota

See how much of your AI subscription limits you have used: Claude, Codex and Antigravity (agy),
in a Herdr mod, a Rex add-on, or the terminal.

Each limit window gets a bar with the percentage used and when it resets. A tick shows how much
of the window has passed, and a note says when you are ahead of or under pace.

## Set up using Agents

If you use a coding agent (Claude Code, Codex, Antigravity `agy`, or an agent inside Herdr), paste
this prompt to install and verify ai-quota:

```text
Clone or open this repository, cd into herdr-ai-quota-mod/ (ai-quota), and read its README.md first.
Before installing, check the files and tell me what programs the mod runs, what network endpoints
it contacts, and what local files or sign-in tokens it reads, then wait for my confirmation.
Once I confirm:
1. Run `./install.sh herdr` (or `./install.sh rex` for Rex).
2. For Herdr, run `herdr-app check ~/.config/herdr-app/mods/ai-quota` and switch to the
   "Herdr + AI Quota" layout with `herdr-app do layout.switch '{"name":"main-quota"}'`.
3. Confirm with `ai-quota line` (and `ai-quota json` / `herdr-app status`) that each provider
   reports usage, and tell me if anything needs my action.
```

### Before installing

Following Herdr's rule for third-party mods (`~/.config/herdr-app/AGENTS.md`, *Layouts and mods
other people made*), the agent should inspect the files and tell you:

- **Programs it runs:** the Herdr mod and Rex add-on run `~/.local/bin/ai-quota`; `ai-quota` runs
  `security` on macOS (to read Claude Code's keychain item) and `agy` (`agy usage --json`, plus a
  once-a-day start-up banner check in an already-trusted folder).
- **Network access:** `api.anthropic.com/api/oauth/usage`,
  `chatgpt.com/backend-api/wham/usage`, and `raw.githubusercontent.com` (LiteLLM's price list, at
  most once a day), in addition to `agy usage --json`.
- **Files and sign-ins:** reads OAuth tokens that Claude Code and Codex already store, per request,
  without storing or rewriting them; reads local session logs for token cost (`~/.claude/projects`,
  `~/.codex/sessions`, `~/.gemini/antigravity*/conversations`) and
  `~/.gemini/antigravity-cli/settings.json` (for an `agy` trusted folder); caches results under
  `~/.cache/ai-quota/`.
- **Existing files:** check whether `~/.config/herdr-app/mods/ai-quota` or
  `~/.config/herdr-app/layouts/main-quota.json` already exist. `install.sh` overwrites the mod
  files on reinstall and leaves an existing `main-quota.json` untouched.

### Verifying a working setup

- **Herdr:** the right sidebar shows a card per provider (bars, reset times, plan name, and
  API-equivalent cost); `herdr-app check ~/.config/herdr-app/mods/ai-quota` passes;
  `herdr-app status` shows no errors.
- **CLI:** `ai-quota line` prints usage for each provider; `ai-quota json` lists each provider with
  `"status": "ok"`, or a clear status and message (for example `"expired"` when a sign-in needs
  refreshing, or `"missing"` when a CLI is not signed in).
- **Rex:** `rex config check` succeeds and *AI Quota: Toggle Dashboard* (`cmd+shift+u`) opens the
  floating dashboard.

### What the agent can fix vs. leave to you

| Agent can handle | Leave to the person |
| --- | --- |
| Re-running `./install.sh herdr` or `./install.sh rex` to repair a missing symlink or stale mod copy, and ensuring `~/.local/bin` is on `PATH`. | Expired or missing sign-ins: run `claude` or `codex` once so that CLI refreshes its own token, or sign in to `agy`. |
| Setting environment variables when asked (`AI_QUOTA_PROVIDERS` to limit providers, `AI_QUOTA_COST=0`, `AI_QUOTA_WEEK_START=sunday`). | Trusting at least one folder in `agy` so the Antigravity plan name can be detected from its start-up banner (or setting `AI_QUOTA_AGY_PLAN`). |
| Adding the `quota-sidebar` block from `herdr/layouts/main-quota.json` to a personal or cloned Herdr layout instead of switching to `main-quota`. | Any change to `~/.config/herdr-app/keys.json` (this mod needs no keybindings) or Herdr's shipped layouts (`main`, `terminals`, `win98`) and shipped mods — do not modify those. |

## Install

```sh
./install.sh          # Herdr mod, plus the Rex module if rex is installed
./install.sh herdr    # Herdr only
./install.sh rex      # Rex only
```

The CLI is linked into `~/.local/bin/ai-quota`. The Herdr mod is copied into
`~/.config/herdr-app/mods/ai-quota`, because Herdr hot-reloads files saved there. After editing
`herdr/ai-quota/`, run `./install.sh herdr` again. `herdr/layouts/main-quota.json` is copied to
`~/.config/herdr-app/layouts/main-quota.json` only when absent. For Rex, `rex/ai-quota.lua` is
linked into `~/.config/rex/ai-quota.lua` and required from `~/.config/rex/init.lua`.

## Herdr

The mod is in `herdr/ai-quota/`. Open it from the command palette:

- **AI Quota**: a dialog. **Pin** turns it into a floating window that you can drag around and
  that comes back after a restart.
- **AI Quota as pane**: a pane beside your terminals.
- **Right sidebar**: the *Herdr + AI Quota* layout (`herdr/layouts/main-quota.json`) is Herdr's
  `main` layout with a full-height quota sidebar on the right, 300 px wide; drag its edge to
  resize it (220–520 px). Switch layouts with `ctrl-shift-l` or Settings > Look. *Toggle AI Quota
  sidebar* in the palette shows or hides it. The clone doesn't follow future updates to Herdr's
  `main` layout; to pick them up, clone `main` again and re-add the `quota-sidebar` block.

It refreshes every 5 minutes, skips refreshes while the window is hidden, and `↻` refreshes now.
Every copy shares one result, which is kept in Herdr's shared state under `ai-quota.data`.

Card titles use Herdr's own Claude Code and Antigravity icons. The OpenAI icon
(`herdr/ai-quota/openai.svg`) is from [lobe-icons](https://github.com/lobehub/lobe-icons) (MIT).

## Rex

`rex/ai-quota.lua` adds *AI Quota: Toggle Dashboard* (`cmd+shift+u`), a floating pane running the
terminal dashboard, and *AI Quota: Glance*, a list in the command palette.

## Providers

| Provider | Sign-in it reads | Source |
| --- | --- | --- |
| Claude (Pro/Max) | Claude Code's OAuth token: macOS keychain item `Claude Code-credentials`, else `~/.claude/.credentials.json` | `api.anthropic.com/api/oauth/usage` |
| Codex (ChatGPT plans) | `~/.codex/auth.json` | `chatgpt.com/backend-api/wham/usage` |
| Antigravity | agy's own sign-in | `agy usage --json` |

### Plan names

Each card shows the active plan, named as the provider sells it (checked 2026-12-07):

| Provider | Plans | Where the plan comes from |
| --- | --- | --- |
| Claude | Free, Pro, Max (formerly Max 5x), Ultra (formerly Max 20x), Team (Premium seats shown as *Team · Premium*), Enterprise | `subscriptionType` and `rateLimitTier` in Claude Code's sign-in |
| Codex | ChatGPT Free, Go, Plus, Pro, Business, Edu, Enterprise | `plan_type` in the usage response |
| Antigravity | Free, Google AI Pro, Google AI Ultra, or a Workspace / Gemini Enterprise license | agy's start-up banner |

agy has no command that prints the plan; only its interactive start-up banner shows it. Once a
day ai-quota starts `agy` in a pseudo-terminal in a folder agy already trusts, reads the plan
from the banner and stops it without typing anything, so no turn runs and no quota is used. The
answer is cached in `~/.cache/ai-quota/agy-plan.json`. If agy trusts no folder yet, the card says
*Google AI (paid)* (it has a 5-hour window) or *Free* (weekly only). Set `AI_QUOTA_AGY_PLAN` to
override it.

Tokens are read for each request and never stored. Only percentages and reset times are cached,
in `~/.cache/ai-quota/usage.json`. ai-quota never refreshes or rewrites a sign-in. When one has
expired, it says so: run `claude` or `codex` once and that CLI refreshes its own token.
The Claude and Codex endpoints are undocumented and may change.

## Token cost (month to date and this week)

Each card ends with what this month's and this week's tokens would cost at API list prices, and
the panel adds them up across providers. It's computed from the local logs with
[ccusage](https://github.com/ryoppippi/ccusage)'s method, so it is the API-equivalent value of
your usage, not your subscription bill. The code is in `bin/ai_quota_cost.py`.

| Source | Logs read | How each request is counted |
| --- | --- | --- |
| Claude Code | `~/.claude/projects/**/*.jsonl`, `~/.config/claude/projects` (or `CLAUDE_CONFIG_DIR`) | Assistant records, deduplicated by `(message.id, requestId)`. A main-thread copy beats a side-chain replay, then the copy with more tokens wins. Cache writes are split into 5-minute and 1-hour rates; `speed: "fast"` multiplies by the model's fast multiplier. Advisor turns are billed at their own model. `costUSD` is used when a record has one. |
| Codex | `~/.codex/sessions`, `archived_sessions` (or `CODEX_HOME`), `.jsonl` and `.jsonl.zst` (zst needs Python 3.14) | `token_count` events: the event's own usage when the running total moved, deduplicated across files. Cached input is subtracted from input and billed at the cache-read rate. |
| Antigravity | `~/.gemini/antigravity*/conversations/*.db` (or `ANTIGRAVITY_DATA_DIR`) | Usage protobufs from generations and steps, merged by response id counter by counter. Output is the larger of total and visible + reasoning. |

Prices come from [LiteLLM's price list](https://github.com/BerriAI/litellm/blob/main/model_prices_and_context_window.json),
fetched at most once a day into `~/.cache/ai-quota/litellm-prices.json`, with an embedded table
for when it can't be fetched:
- Missing cache rates use ccusage's per-family multiples of the input rate.
- Long-context tiers apply to the whole request: above 200k where LiteLLM lists them, 100k for
  Claude Haiku 5.5, and 272k for the GPT models that have one.
- Models that have no price count as $0 and are listed under the card.

Months start on the 1st and weeks on Monday, in local time; set `AI_QUOTA_WEEK_START=sunday` to
start weeks on Sunday. Parsed records are cached per file in `~/.cache/ai-quota/cost-index.json`,
so a refresh only re-reads files that changed. Files untouched since the month or week began are
skipped.

On this machine, Claude's December total ($2,108) matched `ccusage daily` 18.0.5 ($2,052) to
within $0.12 once 1-hour cache writes are billed at the 5-minute rate, as that older ccusage
does. Current ccusage bills them at 2× input, like this tool.

Not carried over from ccusage:
- time-based price schedules (the live price list already has current prices)
- models.dev as a second price source
- Codex flex and priority tier multipliers
- Codex fork-replay filtering
- model aliases

Set `AI_QUOTA_COST=0` to turn the cost off and `AI_QUOTA_COST_MODE=calculate` to ignore stored
`costUSD`.

## CLI

```sh
ai-quota              # live terminal dashboard (r refreshes, q quits)
ai-quota line         # Claude 7d 5.8%  |  Codex expired  |  Antigravity ...  |  API cost $2,118 MTD · $36.17 wk
ai-quota json         # normalized JSON (cached up to 120 s; --refresh to bypass)
```

| Variable | Default | Meaning |
| --- | --- | --- |
| `AI_QUOTA_PROVIDERS` | `claude,codex,agy` | Which providers to show |
| `AI_QUOTA_REFRESH` | `300` | Terminal dashboard refresh interval, seconds |
| `AI_QUOTA_MAX_AGE` | `120` | Cache age that `json`/`line` accept, seconds |
| `AI_QUOTA_AGY_PLAN` | (detected) | Antigravity plan to show, instead of reading agy's banner |
| `AI_QUOTA_COST` | `1` | `0` turns the token cost off |
| `AI_QUOTA_COST_MODE` | `auto` | `calculate` ignores Claude's stored `costUSD` |
| `AI_QUOTA_WEEK_START` | `monday` | `sunday` starts the cost week on Sunday |

## Limits

- Gemini CLI quota (as opposed to Antigravity) isn't supported.
- Spaces on another machine still show this computer's quota: the mod runs `ai-quota` locally.

# Hand-off: write README.md for ai-quota

You are writing `README.md` for this repository. Edit only `README.md`. Do not change any other
file, do not run `install.sh`, and do not run `ai-quota` with `--refresh` (it calls provider APIs).
Reading files is fine; `bin/ai-quota --help` and `herdr-app --help` are fine to run.

## What the project is

ai-quota shows how much of your AI subscription limits you have used (Claude, Codex,
Antigravity), and what this month's and this week's tokens would cost at API list prices. It has
three front ends:

- a Herdr mod (`herdr/ai-quota/`) plus a Herdr layout with it as a right sidebar
  (`herdr/layouts/main-quota.json`) — the main way it is used;
- a Rex add-on (`rex/ai-quota.lua`);
- a CLI with a terminal dashboard (`bin/ai-quota`; cost engine in `bin/ai_quota_cost.py`).

The current `README.md` is accurate as of today: keep every fact in it. You may reorganize,
tighten and fix wording, but every claim must stay true to the code. When in doubt, read the code
(`bin/ai-quota`, `bin/ai_quota_cost.py`, `herdr/ai-quota/main.js`, `herdr/ai-quota/mod.json`,
`install.sh`, `rex/ai-quota.lua`) and write what it does. Don't invent features, flags, screenshots,
badges, or numbers.

## Required new section: "Set up using Agents"

Add a section titled exactly **Set up using Agents**, placed right after the introduction and
before the manual install section. It is for people who want a coding agent (Claude Code, Codex,
Antigravity `agy`, or the agent inside Herdr) to install and configure ai-quota for them.

It must contain:

1. A short copy-paste prompt the reader can give their agent, in a fenced block. The prompt should
   tell the agent to: clone or open this repository; read `README.md` first; run
   `./install.sh herdr` (or `./install.sh rex` for Rex); run
   `herdr-app check ~/.config/herdr-app/mods/ai-quota`; switch to the "Herdr + AI Quota" layout
   with `herdr-app do layout.switch '{"name":"main-quota"}'` (Herdr users); and confirm with
   `ai-quota line` that each provider reports usage.
2. What the agent should check and tell the person before installing, following Herdr's own rule
   for third-party mods (see `~/.config/herdr-app/AGENTS.md`, section "Layouts and mods other
   people made"): that this mod runs programs (`ai-quota`, `security`, `agy`) and reaches the
   network (Anthropic and ChatGPT usage endpoints, GitHub for the LiteLLM price list), and that it
   reads sign-in tokens that Claude Code and Codex already store, without storing them.
3. What a working setup looks like and how the agent can verify it (the sidebar shows a card per
   provider; `herdr-app status` shows no errors; `ai-quota json` lists providers with
   `"status": "ok"` or a clear message such as an expired sign-in).
4. Common fixes an agent can apply on its own versus things it must leave to the person (for
   example: an expired Codex or Claude sign-in needs the person to run `codex` or `claude` once;
   `agy` must already trust at least one folder for the plan name to be detected; it must not
   change the person's `keys.json` or shipped Herdr layouts).

Keep it short: a reader should be able to paste the prompt and go. Facts in this section must
match the code and `install.sh` exactly.

## Style

- Plain, direct sentences. No marketing language, no emoji, no "simply"/"just"/"seamlessly".
- No closing summary, no "Conclusion", no "Contributing"/"License" sections (there is no license
  file), no badges.
- Prefer tables and short lists for reference material, as the current README does.
- Keep the existing technical detail on how token cost is calculated; it is accurate.

When you are done, reply with a short list of what you changed.

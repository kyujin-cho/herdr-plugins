"""API-equivalent token cost for Claude Code, Codex and Antigravity, month to date and this week.

The steps follow ccusage (github.com/ryoppippi/ccusage, read at commit 6ba68ce, 2026-12-06):

* Prices: LiteLLM's model_prices_and_context_window.json, fetched at most once a day and
  cached; an embedded table when offline. Missing cache rates come from per-family
  multipliers of the input rate. Long-context tiers apply to the whole request.
* Claude Code: assistant records in ~/.claude/projects/**/*.jsonl (and CLAUDE_CONFIG_DIR),
  deduplicated by (message.id, requestId); a non-sidechain copy beats a sidechain replay,
  then the copy with more tokens wins. costUSD is used when present ("auto" mode).
  Cache writes are split into 5-minute and 1-hour rates; speed "fast" multiplies the cost.
* Codex: token_count events in ~/.codex/sessions; each event's own usage when the running
  total moved, deduplicated across files. Cached input is billed at the cache-read rate and
  subtracted from input; reasoning is already part of output.
* Antigravity: usage protobufs in agy's conversation databases, merged across steps and
  generations by response id; output is max(total, visible + reasoning).

Not carried over from ccusage: price schedules (the live LiteLLM list already carries
current prices), models.dev as a second source, Codex flex/priority tier multipliers,
Codex fork replay filtering, and user model aliases.

The numbers are what the tokens would cost at API list prices, not what a subscription
costs. Everything here only reads the logs; nothing is sent anywhere except the price list
request to GitHub.
"""

import glob
import json
import os
import re
import sqlite3
import time
import urllib.request
from datetime import datetime, timedelta

PRICES_URL = "https://raw.githubusercontent.com/BerriAI/litellm/main/model_prices_and_context_window.json"
PRICES_TTL = 24 * 3600
INDEX_VERSION = 4
M = 1e-6  # per-million to per-token

# ---------------------------------------------------------------- prices

# $ per million tokens: input, output, cache write 5m, cache write 1h, cache read.
# Used only when LiteLLM can't be fetched and nothing is cached (from ccusage's frozen data).
EMBEDDED = {
    "claude-opus-5-5": (4, 20, 5, 8, 0.2),
    "claude-sonnet-5-5": (2, 10, 2.5, 4, 0.1),
    "claude-fable-5-2": (8, 40, 10, 16, 0.2),
    "claude-fable-5-1": (10, 50, 12.5, 20, 0.25),
    "claude-haiku-5-5": (0.1, 0.5, 0.125, 0.2, 0.01),
    "claude-opus-5": (5, 25, 6.25, 10, 0.5),
    "claude-sonnet-5": (2, 10, 2.5, 4, 0.2),
    "claude-opus-4-8": (5, 25, 6.25, 10, 0.5),
    "claude-opus-4-7": (5, 25, 6.25, 10, 0.5),
    "claude-opus-4-6": (5, 25, 6.25, 10, 0.5),
    "claude-sonnet-4-6": (3, 15, 3.75, 6, 0.3),
    "claude-sonnet-4-5": (3, 15, 3.75, 6, 0.3),
    "claude-haiku-4-5": (1, 5, 1.25, 2, 0.1),
    "gpt-6-astra": (10, 50, 12.5, None, 1),
    "gpt-6-sol": (2, 10, 2.5, None, 0.2),
    "gpt-6-luna": (0.1, 0.5, 0.125, None, 0.01),
    "gpt-6.1-sol": (2, 10, 2.5, None, 0.1),
    "gpt-6.1-terra": (1, 5, 1.25, None, 0.05),
    "gpt-6.2-astra": (8, 40, 10, None, 0.4),
    "gpt-6.2-sol": (2, 10, 2.5, None, 0.1),
    "gpt-5.6-sol": (5, 30, 6.25, None, 0.5),
    "gpt-5.6-terra": (2, 12, 2.5, None, 0.2),
    "gpt-5.6-luna": (0.2, 1.2, 0.25, None, 0.02),
    "gpt-5.5": (5, 30, None, None, 0.5),
    "gpt-5.4": (2.5, 15, None, None, 0.25),
    "gpt-5.3-codex": (1.75, 14, None, None, 0.175),
    "gpt-5-codex": (1.25, 10, None, None, 0.125),
    "gemini/gemini-4-neon": (3, 15, None, None, 0.15),
    "gemini/gemini-4-carbon": (4, 20, None, None, 0.2),
    "gemini/gemini-4-argon": (4, 20, None, None, 0.2),
    "gemini/gemini-4-hydrogen": (1.5, 7.5, None, None, 0.075),
    "gemini/gemini-3.8-flash": (0.75, 3.75, None, None, 0.075),
    "gemini/gemini-3.7-flash": (0.75, 3.75, None, None, 0.075),
    "gemini/gemini-3.6-flash": (0.75, 3.75, None, None, 0.075),
    "gemini/gemini-3.5-flash": (1.5, 9, None, None, 0.15),
    "gemini/gemini-3.1-pro-preview": (2, 12, None, None, 0.2),
}

# Missing cache rates as multiples of the input rate: (write 5m, write 1h, read).
# Longest matching prefix of the model's last name segment wins (ccusage data.rs).
CACHE_MULTIPLIERS = [
    ("claude-fable-5-", (1.25, 2.0, 0.025)),
    ("claude-mythos-5-", (1.25, 2.0, 0.025)),
    ("claude-opus-5-5", (1.25, 2.0, 0.05)),
    ("claude-sonnet-5-5", (1.25, 2.0, 0.05)),
    ("claude-", (1.25, 2.0, 0.1)),
    ("gpt-6-2-astra", (1.25, 2.5, 0.05)),
    ("gpt-6-2-sol", (1.25, 2.5, 0.05)),
    ("gpt-6-1-sol", (1.25, 2.5, 0.05)),
    ("gpt-6-1-terra", (1.25, 2.5, 0.05)),
    ("gpt-6", (1.25, 2.5, 0.1)),
    ("gpt-5-6", (1.25, 2.5, 0.1)),
    ("gpt-5-7", (1.25, 2.5, 0.1)),
    ("gpt-5-8", (1.25, 2.5, 0.1)),
    ("gpt-5-9", (1.25, 2.5, 0.1)),
    ("gpt-", (1.0, 1.0, 0.1)),
    ("codex-", (1.0, 1.0, 0.1)),
    ("o", (1.0, 1.0, 0.1)),
    ("gemini-4", (1.0, 1.0, 0.05)),
    ("gemini-", (1.0, 1.0, 0.1)),
]

# Long-context tiers ccusage curates itself: whole request above the threshold.
CURATED_TIERS = {
    "claude-haiku-5-5": (100_000, (0.5, 2.5, 0.625, 1.0, 0.05)),
}

# OpenAI's 272k tiers come from models.dev in ccusage (not in LiteLLM's fields it reads).
OPENAI_TIERS_272K = {
    "gpt-5.5": (10, 45, None, None, 1),
    "gpt-5.4": (5, 22.5, None, None, 0.5),
    "gpt-5.6-sol": (10, 45, 12.5, None, 1),
    "gpt-5.6-terra": (4, 18, 5, None, 0.4),
    "gpt-5.6-luna": (0.4, 1.8, 0.5, None, 0.04),
    "gpt-6-astra": (20, 75, 25, None, 2),
    "gpt-6-sol": (4, 15, 5, None, 0.4),
    "gpt-6-luna": (0.2, 0.75, 0.25, None, 0.02),
    "gpt-6.1-sol": (4, 15, 5, None, 0.2),
    "gpt-6.1-terra": (2, 7.5, 2.5, None, 0.1),
    "gpt-6.2-astra": (16, 60, 20, None, 0.8),
    "gpt-6.2-sol": (4, 15, 5, None, 0.2),
}

# Words after a model name that don't change its price (ccusage keys.rs / data.rs).
NEUTRAL = re.compile(
    r"(?:\[[^\]]*\]|-\d{8}|-\d{4}-\d{2}-\d{2}|-v\d+(?::\d+)?|"
    r"[-_ ](?:minimal|low|medium|high|xhigh|extra-low|extra-high|latest|default|beta|thinking|fast))$",
    re.I,
)


def norm(name):
    return name.replace(".", "-").replace("@", "-").lower()


class Pricing:
    def __init__(self, cache_dir, offline=False):
        self.rows, self.source = self._load(cache_dir, offline)
        self.by_norm = {}
        self.by_last = {}
        for key in self.rows:
            self.by_norm.setdefault(norm(key), key)
            self.by_last.setdefault(norm(key.rsplit("/", 1)[-1]), []).append(key)
        self._memo = {}

    def _load(self, cache_dir, offline):
        path = os.path.join(cache_dir, "litellm-prices.json")
        fresh = os.path.exists(path) and time.time() - os.path.getmtime(path) < PRICES_TTL
        if not fresh and not offline:
            try:
                body = _http_get(PRICES_URL)
                json.loads(body)  # only keep a file that parses
                os.makedirs(cache_dir, mode=0o700, exist_ok=True)
                tmp = path + ".tmp"
                with open(tmp, "wb") as f:
                    f.write(body)
                os.replace(tmp, path)
            except Exception:
                pass  # keep the cached copy, or fall back to the embedded table
        try:
            with open(path) as f:
                raw = json.load(f)
            when = datetime.fromtimestamp(os.path.getmtime(path)).strftime("%Y-%m-%d")
            return self._from_litellm(raw), f"LiteLLM ({when})"
        except (OSError, ValueError):
            rows = {k: {"input": v[0] * M, "output": v[1] * M,
                        "cache_write": None if v[2] is None else v[2] * M,
                        "cache_write_1h": None if v[3] is None else v[3] * M,
                        "cache_read": None if v[4] is None else v[4] * M}
                    for k, v in EMBEDDED.items()}
            return rows, "embedded prices (offline)"

    @staticmethod
    def _from_litellm(raw):
        rows = {}
        for key, r in raw.items():
            if not isinstance(r, dict):
                continue
            inp, out = r.get("input_cost_per_token"), r.get("output_cost_per_token")
            if inp is None or out is None:
                continue
            if inp == 0 and out == 0 and ("/" not in key or r.get("litellm_provider") == "gemini"):
                continue  # free placeholder rows
            rows[key] = {
                "input": inp, "output": out,
                "cache_write": r.get("cache_creation_input_token_cost"),
                "cache_write_1h": r.get("cache_creation_input_token_cost_above_1hr"),
                "cache_read": r.get("cache_read_input_token_cost"),
                "above_200k": {
                    "input": r.get("input_cost_per_token_above_200k_tokens"),
                    "output": r.get("output_cost_per_token_above_200k_tokens"),
                    "cache_write": r.get("cache_creation_input_token_cost_above_200k_tokens"),
                    "cache_write_1h": r.get("cache_creation_input_token_cost_above_1hr_above_200k_tokens"),
                    "cache_read": r.get("cache_read_input_token_cost_above_200k_tokens"),
                },
                "fast": (r.get("provider_specific_entry") or {}).get("fast"),
                "provider": r.get("litellm_provider"),
            }
        return rows

    # -- resolution: literal, normalized, without provider/, then without price-neutral suffixes
    def _find_key(self, model, candidates=()):
        for name in (model, *candidates):
            if name in self.rows:
                return name
            k = self.by_norm.get(norm(name))
            if k:
                return k
        bare = model.rsplit("/", 1)[-1]
        stripped = bare
        while True:
            for name in (stripped, *[c.rsplit("/", 1)[0] + "/" + stripped for c in candidates if "/" in c]):
                k = self.by_norm.get(norm(name))
                if k:
                    return k
            keys = self.by_last.get(norm(stripped))
            if keys:
                same = {json.dumps({x: self.rows[k][x] for x in ("input", "output", "cache_read")}) for k in keys}
                if len(same) == 1 or len(keys) == 1:
                    return sorted(keys, key=lambda k: (k.count("/"), k))[0]
            nxt = NEUTRAL.sub("", stripped)
            if nxt == stripped:
                return None
            stripped = nxt

    def rates(self, model, candidates=()):
        memo_key = (model, tuple(candidates))
        if memo_key in self._memo:
            return self._memo[memo_key]
        key = self._find_key(model, candidates) if model else None
        if key is None:
            self._memo[memo_key] = None
            return None
        row = self.rows[key]
        last = norm(key.rsplit("/", 1)[-1])
        mult = next((m for prefix, m in CACHE_MULTIPLIERS if last.startswith(prefix)), (1.0, 1.0, 0.1))
        inp = row["input"]
        r = {
            "key": key,
            "input": inp,
            "output": row["output"],
            "cache_write": row["cache_write"] if row["cache_write"] is not None else inp * mult[0],
            "cache_write_1h": row["cache_write_1h"] if row["cache_write_1h"] is not None else inp * mult[1],
            "cache_read": row["cache_read"] if row["cache_read"] is not None else inp * mult[2],
            "fast": row.get("fast") or 1.0,
            "tier": None,
        }
        tier = None
        a = row.get("above_200k") or {}
        if a.get("input") is not None and a.get("output") is not None:
            t_in = a["input"]
            tier = (200_000, {
                "input": t_in, "output": a["output"],
                "cache_write": max(a["cache_write"] if a.get("cache_write") is not None else t_in * mult[0], r["cache_write"]),
                "cache_write_1h": max(a["cache_write_1h"] if a.get("cache_write_1h") is not None else t_in * mult[1], r["cache_write_1h"]),
                "cache_read": max(a["cache_read"] if a.get("cache_read") is not None else t_in * mult[2], r["cache_read"]),
            })
        bare = norm(key.rsplit("/", 1)[-1])
        for name, (threshold, v) in CURATED_TIERS.items():
            if bare == norm(name):
                tier = (threshold, dict(zip(("input", "output", "cache_write", "cache_write_1h", "cache_read"), [x * M for x in v])))
        for name, v in OPENAI_TIERS_272K.items():
            if bare == norm(name) and tier is None:
                t_in = v[0] * M
                tier = (272_000, {
                    "input": t_in, "output": v[1] * M,
                    "cache_write": v[2] * M if v[2] is not None else t_in * mult[0],
                    "cache_write_1h": t_in * mult[1],
                    "cache_read": v[4] * M if v[4] is not None else t_in * mult[2],
                })
        r["tier"] = tier
        self._memo[memo_key] = r
        return r


def _http_get(url):
    try:
        import ssl
        ctx = ssl.create_default_context()
        for bundle in ("/etc/ssl/cert.pem", "/etc/ssl/certs/ca-certificates.crt"):
            if os.path.exists(bundle):
                try:
                    ctx.load_verify_locations(bundle)
                except Exception:
                    pass
    except ImportError:
        ctx = None
    req = urllib.request.Request(url, headers={"User-Agent": "ai-quota"})
    with urllib.request.urlopen(req, timeout=30, context=ctx) as resp:
        return resp.read()


# ---------------------------------------------------------------- entries
# An entry: [ts, model, input, output, cache_write_5m, cache_write_1h, cache_read, speed,
#            stored_cost, dedupe_key, rank]   (rank orders duplicate copies: higher wins)

TS_RE = re.compile(r"^\d{4}-\d{2}-\d{2}T")


def parse_ts(value):
    if not isinstance(value, str) or not TS_RE.match(value):
        return None
    try:
        return datetime.fromisoformat(value.replace("Z", "+00:00")).timestamp()
    except ValueError:
        return None


def claude_dirs():
    env = os.environ.get("CLAUDE_CONFIG_DIR")
    if env:
        dirs = []
        for d in env.split(","):
            d = os.path.expanduser(d.strip())
            dirs.append(os.path.dirname(d) if os.path.basename(d.rstrip("/")) == "projects" else d)
    else:
        xdg = os.environ.get("XDG_CONFIG_HOME", os.path.expanduser("~/.config"))
        dirs = [os.path.join(xdg, "claude"), os.path.expanduser("~/.claude")]
    out = []
    for d in dirs:
        p = os.path.join(d, "projects")
        if os.path.isdir(p) and os.path.realpath(p) not in [os.path.realpath(x) for x in out]:
            out.append(p)
    return out


def _int(v):
    return v if isinstance(v, int) and v > 0 else 0


def claude_file_entries(path, since):
    entries = []
    with open(path, "rb") as f:
        for line in f:
            if b'"usage":{' not in line and b'"usage": {' not in line:
                continue
            try:
                o = json.loads(line)
            except ValueError:
                continue
            msg = o.get("message")
            # sub-agent progress records nest the message one level deeper
            if not (isinstance(msg, dict) and isinstance(msg.get("usage"), dict)):
                inner = ((o.get("data") or {}).get("message") or {}) if isinstance(o.get("data"), dict) else {}
                msg = inner.get("message") if isinstance(inner, dict) else None
                if not (isinstance(msg, dict) and isinstance(msg.get("usage"), dict)):
                    continue
                o = {**inner, **{k: o[k] for k in ("timestamp", "sessionId") if k in o}, "message": msg}
            ts = parse_ts(o.get("timestamp"))
            if ts is None or ts < since:
                continue
            u = msg["usage"]
            if not isinstance(u.get("input_tokens"), int) or not isinstance(u.get("output_tokens"), int):
                continue
            model = msg.get("model")
            if not model:
                continue
            split = u.get("cache_creation") if isinstance(u.get("cache_creation"), dict) else None
            iters = u.get("iterations") if isinstance(u.get("iterations"), list) else []
            msg_iters = [i for i in iters if isinstance(i, dict) and i.get("type") == "message"]
            if msg_iters and all(isinstance(i.get("cache_creation"), dict) for i in msg_iters):
                split = {
                    "ephemeral_5m_input_tokens": sum(_int(i["cache_creation"].get("ephemeral_5m_input_tokens")) for i in msg_iters),
                    "ephemeral_1h_input_tokens": sum(_int(i["cache_creation"].get("ephemeral_1h_input_tokens")) for i in msg_iters),
                }
            if split is not None:
                c5, c1 = _int(split.get("ephemeral_5m_input_tokens")), _int(split.get("ephemeral_1h_input_tokens"))
            else:
                c5, c1 = _int(u.get("cache_creation_input_tokens")), 0
            cr = _int(u.get("cache_read_input_tokens"))
            inp, out = _int(u.get("input_tokens")), _int(u.get("output_tokens"))
            speed = u.get("speed") if u.get("speed") in ("fast", "standard") else None
            cost = o.get("costUSD") if isinstance(o.get("costUSD"), (int, float)) else None
            mid, rid, sid = msg.get("id"), o.get("requestId"), o.get("sessionId")
            if mid and rid:
                key = f"c:{mid}:{rid}"
            elif mid:
                key = f"c:{mid}:{sid}:{o.get('timestamp')}"
            else:
                key = None
            side = bool(o.get("isSidechain"))
            total = inp + out + c5 + c1 + cr
            detail = (2 if speed == "fast" else 1 if speed else 0) * 4 + (2 if split is not None else 0) + (1 if cost is not None else 0)
            rank = [0 if side else 1, total, detail]
            if model != "<synthetic>" or total:
                entries.append([ts, model, inp, out, c5, c1, cr, speed, cost, key, rank])
            # advisor turns inside the response are billed at their own model
            for it in iters:
                if isinstance(it, dict) and it.get("type") == "advisor_message" and it.get("model"):
                    acc = it.get("cache_creation") if isinstance(it.get("cache_creation"), dict) else None
                    a5 = _int(acc.get("ephemeral_5m_input_tokens")) if acc else _int(it.get("cache_creation_input_tokens"))
                    a1 = _int(acc.get("ephemeral_1h_input_tokens")) if acc else 0
                    entries.append([ts, it["model"], _int(it.get("input_tokens")), _int(it.get("output_tokens")),
                                    a5, a1, _int(it.get("cache_read_input_tokens")), None, None,
                                    f"{key}:advisor" if key else None, rank])
    return entries


def codex_homes():
    env = os.environ.get("CODEX_HOME")
    homes = [os.path.expanduser(h.strip()) for h in env.split(",")] if env else [os.path.expanduser("~/.codex")]
    return [h for h in homes if os.path.isdir(h)]


def _codex_usage(u):
    if not isinstance(u, dict):
        return None

    def first(*names):
        for n in names:
            if isinstance(u.get(n), int):
                return u[n]
        return 0
    inp = first("input_tokens", "prompt_tokens", "input")
    return {
        "input": inp,
        "cached": min(first("cached_input_tokens", "cache_read_input_tokens", "cached_tokens"), inp),
        "write": first("cache_write_input_tokens", "cache_creation_input_tokens"),
        "output": first("output_tokens", "completion_tokens", "output"),
        "reasoning": first("reasoning_output_tokens", "reasoning_tokens"),
        "total": first("total_tokens"),
    }


def _open_text(path):
    if path.endswith(".zst"):
        try:
            from compression import zstd  # Python 3.14+
        except ImportError:
            return None
        return zstd.open(path, "rt", encoding="utf-8", errors="replace")
    return open(path, encoding="utf-8", errors="replace")


def codex_file_entries(path, since):
    f = _open_text(path)
    if f is None:
        return []
    entries, model, prev_total, seen = [], None, None, {}
    with f:
        for line in f:
            if '"token_count"' not in line and '"turn_context"' not in line:
                continue
            try:
                o = json.loads(line)
            except ValueError:
                continue
            p = o.get("payload") or {}
            if o.get("type") == "turn_context" and isinstance(p, dict) and p.get("model"):
                model = p["model"]
                continue
            if not (o.get("type") == "event_msg" and isinstance(p, dict) and p.get("type") == "token_count"):
                continue
            info = p.get("info") or {}
            ev_model = (p.get("model") or p.get("model_name") or (p.get("metadata") or {}).get("model")
                        or info.get("model") or info.get("model_name") or (info.get("metadata") or {}).get("model"))
            if ev_model:
                model = ev_model
            total = _codex_usage(info.get("total_token_usage"))
            last = _codex_usage(info.get("last_token_usage"))
            if total is not None:
                if prev_total is not None and total == prev_total:
                    continue
                if last is None:
                    base = prev_total or {k: 0 for k in total}
                    last = {k: max(0, total[k] - base[k]) for k in total}
                prev_total = total
            if last is None or not any(last[k] for k in ("input", "cached", "write", "output", "reasoning")):
                continue
            ts = parse_ts(o.get("timestamp"))
            if ts is None or ts < since:
                continue
            m = model or "gpt-5"
            sig = (o.get("timestamp"), m, last["input"], last["cached"], last["write"], last["output"], last["reasoning"], last["total"])
            seen[sig] = seen.get(sig, 0) + 1
            key = "x:" + json.dumps([*sig, seen[sig]])
            # input here includes cached input; pricing subtracts it again
            entries.append([ts, m, last["input"], last["output"], last["write"], 0, last["cached"], "codex", None, key, [1, 0, 0]])
    return entries


AGY_DIRS = [".gemini/antigravity", ".gemini/antigravity-cli", ".gemini/antigravity-ide",
            ".gemini/antigravity-backup", ".gemini/antigravity-acp", ".config/antigravity"]


def agy_dirs():
    env = os.environ.get("ANTIGRAVITY_DATA_DIR")
    if env:
        out = []
        for d in env.split(","):
            d = os.path.expanduser(d.strip())
            out.append(os.path.join(d, "conversations") if os.path.isdir(os.path.join(d, "conversations")) else d)
        return [d for d in out if os.path.isdir(d)]
    home = os.path.expanduser("~")
    return [p for p in (os.path.join(home, d, "conversations") for d in AGY_DIRS) if os.path.isdir(p)]


def _varint(b, i):
    r = s = 0
    while True:
        c = b[i]
        i += 1
        r |= (c & 0x7F) << s
        s += 7
        if c < 0x80:
            return r, i


def _pb(b):
    out, i = [], 0
    try:
        while i < len(b):
            k, i = _varint(b, i)
            f, w = k >> 3, k & 7
            if w == 0:
                v, i = _varint(b, i)
            elif w == 1:
                v, i = b[i:i + 8], i + 8
            elif w == 2:
                n, i = _varint(b, i)
                v, i = b[i:i + n], i + n
            elif w == 5:
                v, i = b[i:i + 4], i + 4
            else:
                break
            out.append((f, w, v))
    except IndexError:
        pass
    return out


def _pb_get(b, field, wire=None):
    return [v for f, w, v in _pb(b) if f == field and (wire is None or w == wire)]


def _pb_ts(b):
    secs = nanos = 0
    for f, w, v in _pb(b):
        if f == 1 and w == 0:
            secs = v
        elif f == 2 and w == 0:
            nanos = v
    return secs + nanos / 1e9 if secs else None


def _pb_str(b):
    try:
        return b.decode("utf-8")
    except (UnicodeDecodeError, AttributeError):
        return None


def _agy_model_name(name):
    """'Gemini 4 Neon (High)' or 'gemini-4-neon' -> 'gemini-4-neon-high' style id."""
    if not name:
        return None
    s = name.strip().lower()
    s = re.sub(r"[()]", " ", s)
    s = re.sub(r"[\s_]+", "-", s.strip())
    return s.strip("-") or None


def _agy_usage(mu):
    d = {"model_id": None, "input": 0, "total_out": 0, "write": 0, "read": 0, "reasoning": 0, "visible": 0, "ids": []}
    for f, w, v in _pb(mu):
        if w == 0:
            if f == 1:
                d["model_id"] = v
            elif f == 2:
                d["input"] = v
            elif f == 3:
                d["total_out"] = v
            elif f == 4:
                d["write"] = v
            elif f == 5:
                d["read"] = v
            elif f == 9:
                d["reasoning"] = v
            elif f == 10:
                d["visible"] = v
        elif w == 2 and f in (11, 12, 7):
            s = _pb_str(v)
            if s:
                d["ids"].append(({11: "response", 12: "provider", 7: "message"}[f], s))
    return d


def agy_file_entries(path, since):
    try:
        db = sqlite3.connect(f"file:{path}?mode=ro", uri=True, timeout=2)
    except sqlite3.Error:
        return []
    session = os.path.splitext(os.path.basename(path))[0]
    recs = []
    try:
        traj_ts = None
        try:
            for (blob,) in db.execute("select data from trajectory_metadata_blob"):
                for f, w, v in _pb(blob or b""):
                    if w == 2:
                        t = _pb_ts(v)
                        if t and 1.5e9 < t < 4e9:
                            traj_ts = traj_ts or t
        except sqlite3.Error:
            pass
        try:
            for idx, data in db.execute("select idx, data from gen_metadata"):
                for cm in _pb_get(data or b"", 1, 2):
                    names = [_pb_str(x) for x in _pb_get(cm, 19, 2) + _pb_get(cm, 21, 2)]
                    ts = None
                    for t9 in _pb_get(cm, 9, 2):
                        for t in _pb_get(t9, 4, 2):
                            ts = _pb_ts(t)
                    for i, mu in enumerate(_pb_get(cm, 4, 2) + [r for ri in _pb_get(cm, 17, 2) for r in _pb_get(ri, 2, 2)]):
                        recs.append((ts, names, _agy_usage(mu), f"gen:{session}:{idx}:{i}"))
        except sqlite3.Error:
            pass
        try:
            for idx, meta in db.execute("select idx, metadata from steps"):
                meta = meta or b""
                names = []
                for mi in _pb_get(meta, 24, 2):
                    names += [_pb_str(x) for x in _pb_get(mi, 12, 2) + _pb_get(mi, 8, 2) + _pb_get(mi, 1, 2)]
                ts = None
                for fld in (8, 1):
                    for t in _pb_get(meta, fld, 2):
                        ts = ts or _pb_ts(t)
                for i, mu in enumerate(_pb_get(meta, 9, 2) + [r for ri in _pb_get(meta, 28, 2) for r in _pb_get(ri, 2, 2)]):
                    recs.append((ts, names, _agy_usage(mu), f"step:{session}:{idx}:{i}"))
        except sqlite3.Error:
            pass
    finally:
        db.close()

    entries = []
    for ts, names, u, fallback in recs:
        if not any(u[k] for k in ("input", "total_out", "write", "read", "reasoning", "visible")):
            continue
        ts = ts if ts and 1.5e9 < ts < 4e9 else traj_ts
        if ts is None or ts < since:
            continue
        model = next((n for n in names if n and re.match(r"^[a-z0-9][a-z0-9.\-]+$", n)), None)
        model = model or next((_agy_model_name(n) for n in names if n), None)
        if model is None and u["model_id"] and u["model_id"] >= 1000:
            model = f"model_placeholder_m{u['model_id'] - 1000}"
        out = max(u["total_out"], u["visible"] + u["reasoning"])
        ident = next((f"{kind}:{v}" for kind, v in u["ids"] if kind == "response"), None) \
            or next((f"{kind}:{v}" for kind, v in u["ids"]), None) or fallback
        # copies of one response merge: a real model name beats a placeholder (ccusage loader.rs)
        named = 2 if model and not model.startswith("model_placeholder_") else 1 if model else 0
        entries.append([ts, model or "gemini-internal-model", u["input"], out, u["write"], 0, u["read"],
                        "agy", None, "a:" + ident, [1, named, 0]])
    return entries


SOURCES = {
    "claude": (lambda: [p for d in claude_dirs() for p in glob.glob(os.path.join(d, "**", "*.jsonl"), recursive=True)],
               claude_file_entries),
    "codex": (lambda: [p for h in codex_homes()
                       for sub in (["sessions", "archived_sessions"] if any(os.path.isdir(os.path.join(h, s)) for s in ("sessions", "archived_sessions")) else [""])
                       for pat in ("*.jsonl", "*.jsonl.zst")
                       for p in glob.glob(os.path.join(h, sub, "**", pat), recursive=True)],
              codex_file_entries),
    "agy": (lambda: [p for d in agy_dirs() for p in glob.glob(os.path.join(d, "**", "*.db"), recursive=True)],
            agy_file_entries),
}


# ---------------------------------------------------------------- cost


def entry_cost(e, pricing, source):
    ts, model, inp, out, c5, c1, cr, speed, stored, _key, _rank = e
    if source == "claude" and stored is not None and os.environ.get("AI_QUOTA_COST_MODE", "auto") == "auto":
        return stored, None
    candidates = ()
    if source == "agy":
        base = re.sub(r"-(?:minimal|low|medium|high|xhigh)$", "", model)
        candidates = (f"gemini/{model}", base, f"gemini/{base}")
    r = pricing.rates(model, candidates)
    if r is None:
        return 0.0, model
    if source == "codex":
        long_ctx = r["tier"] is not None and inp > r["tier"][0]
        rate = r["tier"][1] if long_ctx else r
        non_cached = max(0, inp - cr - c5)
        return non_cached * rate["input"] + cr * rate["cache_read"] + c5 * rate["cache_write"] + out * rate["output"], None
    rate = r
    if r["tier"] is not None and inp + cr + c5 + c1 > r["tier"][0]:
        rate = r["tier"][1]
    cost = inp * rate["input"] + out * rate["output"] + c5 * rate["cache_write"] + c1 * rate["cache_write_1h"] + cr * rate["cache_read"]
    if speed == "fast":
        cost *= r["fast"]
    return cost, None


def windows(now=None):
    now = datetime.fromtimestamp(now or time.time())
    month = now.replace(day=1, hour=0, minute=0, second=0, microsecond=0)
    first = 6 if os.environ.get("AI_QUOTA_WEEK_START", "monday").lower().startswith("sun") else 0
    day = now.replace(hour=0, minute=0, second=0, microsecond=0)
    week = day - timedelta(days=(day.weekday() - first) % 7)
    return month.timestamp(), week.timestamp()


def compute(cache_dir, providers=("claude", "codex", "agy"), offline=False):
    """{"month_start", "week_start", "pricing", "providers": {id: {"month", "week", "missing", "tokens"}}}"""
    month_start, week_start = windows()
    since = min(month_start, week_start)
    index_path = os.path.join(cache_dir, "cost-index.json")
    try:
        with open(index_path) as f:
            index = json.load(f)
        if index.get("version") != INDEX_VERSION or index.get("since", 0) > since:
            index = {}
    except (OSError, ValueError):
        index = {}
    files = index.get("files", {})
    new_files = {}
    entries_by_source = {}
    for pid in providers:
        lister, parser = SOURCES[pid]
        got = []
        for path in lister():
            try:
                st = os.stat(path)
            except OSError:
                continue
            if st.st_mtime < since:
                continue  # nothing in it can be this month or week
            stamp = [st.st_size, st.st_mtime_ns]
            old = files.get(path)
            if old and old["stamp"] == stamp:
                ents = old["entries"]
            else:
                try:
                    ents = parser(path, since)
                except Exception:
                    ents = []
            ents = [e for e in ents if e[0] >= since]
            new_files[path] = {"stamp": stamp, "entries": ents, "source": pid}
            got.extend(ents)
        entries_by_source[pid] = got
    try:
        os.makedirs(cache_dir, mode=0o700, exist_ok=True)
        tmp = index_path + ".tmp"
        with open(tmp, "w") as f:
            json.dump({"version": INDEX_VERSION, "since": since, "files": new_files}, f, separators=(",", ":"))
        os.replace(tmp, index_path)
    except OSError:
        pass

    pricing = Pricing(cache_dir, offline=offline)
    result = {"month_start": month_start, "week_start": week_start, "pricing": pricing.source,
              "currency": "USD", "providers": {}}
    for pid, ents in entries_by_source.items():
        best = {}
        loose = []
        for e in ents:
            k = e[9]
            if k is None:
                loose.append(e)
            elif k not in best:
                best[k] = e
            else:
                keep, other = (e, best[k]) if e[10] > best[k][10] else (best[k], e)
                if pid == "agy":  # ccusage merges Antigravity copies counter by counter
                    keep = keep[:2] + [max(keep[i], other[i]) for i in range(2, 7)] + keep[7:]
                best[k] = keep
        month = week = 0.0
        missing = {}
        tokens = 0
        for e in list(best.values()) + loose:
            cost, miss = entry_cost(e, pricing, pid)
            if miss:
                missing[miss] = missing.get(miss, 0) + 1
            if e[0] >= month_start:
                month += cost
                tokens += e[2] + e[3] + e[4] + e[5] + (e[6] if pid != "codex" else 0)
            if e[0] >= week_start:
                week += cost
        result["providers"][pid] = {"month": round(month, 4), "week": round(week, 4), "tokens_month": tokens,
                                    "missing": sorted(missing)}
    return result

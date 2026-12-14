// AI Quota: how much of your Claude, Codex and Antigravity (agy) subscription
// limits you have used. Data comes from the `ai-quota` CLI (`ai-quota json`),
// which reads the sign-ins those tools already keep and never stores tokens.
//
// Opens as a dialog (palette: "AI Quota"), as a pane ("AI Quota as pane"),
// as a kept floating window (the pin button), or in any layout block.
// Props: { sidebar: true } draws it as a sidebar (chrome background, a 46 px
// header level with the tab bar), as in layouts/main-quota.json.

import { View, div, svg, image } from "gpui-kit";
import { v_flex, h_flex } from "gpui-base";
import { exec, home, theme, checking, props, openOverlay, closeOverlay, setShared, shared, window } from "herdr";

const KEY = "ai-quota.data";
const REFRESH_MS = 5 * 60 * 1000;
const SPINNER = "mods/workspace-chrome/spinner.svg";
// Full-color logos are drawn with image(); one-color ones are tinted with the text color.
// Claude and Antigravity use Herdr's own program icons; OpenAI's is shipped with this mod
// (from lobe-icons, MIT).
const LOGOS = {
  claude: { path: "icons/claude.svg" },
  codex: { path: "mods/ai-quota/openai.svg", tint: true },
  agy: { path: "icons/antigravity.svg" },
};

function bin() {
  return `${home()}/.local/bin/ai-quota`;
}

function duration(seconds) {
  const s = Math.max(0, Math.floor(seconds));
  const d = Math.floor(s / 86400), h = Math.floor((s % 86400) / 3600), m = Math.floor((s % 3600) / 60);
  if (d) return `${d}d ${h}h`;
  if (h) return `${h}h ${String(m).padStart(2, "0")}m`;
  return `${m}m`;
}

function usd(x) {
  if (x == null) return "—";
  // QuickJS has no locale data, so toLocaleString doesn't group digits.
  if (x >= 1000) return `$${String(Math.round(x)).replace(/\B(?=(\d{3})+(?!\d))/g, ",")}`;
  return `$${x.toFixed(2)}`;
}

function pct(p) {
  if (p == null) return "—";
  return p >= 10 || p === Math.floor(p) ? `${p.toFixed(0)}%` : `${p.toFixed(1)}%`;
}

function elapsed(l, now) {
  if (!l.window_seconds || !l.resets_at) return null;
  return Math.min(1, Math.max(0, (now - (l.resets_at - l.window_seconds)) / l.window_seconds));
}

function resetText(l, now) {
  if (!l.resets_at) return "";
  const left = l.resets_at - now;
  if (left <= 0) return "resetting";
  // The countdown is zone-free (epoch seconds). The wall-clock part comes from the CLI,
  // a fresh process each refresh, so a time zone change shows up at the next refresh
  // even if this long-lived JS runtime still has the zone it started with.
  let clock = l.resets_clock, dayName = l.resets_day;
  if (!clock) {
    const when = new Date(l.resets_at * 1000);
    clock = `${String(when.getHours()).padStart(2, "0")}:${String(when.getMinutes()).padStart(2, "0")}`;
    dayName = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"][when.getDay()];
  }
  const day = left >= 86400 && dayName ? `${dayName} ` : "";
  return `resets in ${duration(left)} (${day}${clock})`;
}

export default class AiQuota extends View {
  init(_props, cx) {
    this.fetching = false;
    this.error = null;
    this.paused = false;
    if (checking()) return;
    // Data refresh: only when stale, so several copies share one fetch.
    cx.timer.every(30 * 1000, (cx) => {
      if (window()?.visible === false) { this.paused = true; return; }
      this.paused = false;
      this.refresh(cx, false);
    });
    // Countdowns ("resets in 3h 12m") move once a minute.
    cx.timer.every(60 * 1000, (cx) => cx.notify());
    this.refresh(cx, false);
  }

  data() {
    return shared(KEY) ?? null;
  }

  refresh(cx, force) {
    const d = this.data();
    const age = d ? Date.now() - d.fetched_at * 1000 : Infinity;
    if (this.fetching || (!force && age < REFRESH_MS)) return;
    this.fetching = true;
    cx.notify();
    cx.spawn(async (cx) => {
      try {
        const args = force ? ["json", "--refresh"] : ["json"];
        const r = await exec(bin(), args, { timeout: 90000 });
        if (r.code !== 0) throw new Error(r.stderr.trim().split("\n").pop() || `exit ${r.code}`);
        setShared(KEY, JSON.parse(r.stdout));
        this.error = null;
      } catch (e) {
        this.error = String(e?.message ?? e).slice(0, 200);
      }
      this.fetching = false;
      cx.notify();
    });
  }

  color(t, p, pace) {
    if (p == null) return t.dim;
    if (p >= 90) return t.ansi1;
    if (p >= 70 || (pace != null && p > pace * 100 + 15)) return t.ansi3;
    return t.ansi2;
  }

  limitRow(t, l, now, key) {
    const pace = elapsed(l, now);
    const c = this.color(t, l.percent, pace);
    const inactive = l.note === "inactive" || l.note === "not started";
    const details = [];
    if (l.note) details.push(l.note);
    const reset = resetText(l, now);
    if (reset) details.push(reset);
    if (pace != null && l.percent != null && !inactive) {
      const diff = l.percent - pace * 100;
      if (Math.abs(diff) >= 5) details.push(`${diff > 0 ? "ahead of" : "under"} pace by ${Math.abs(diff).toFixed(0)}%`);
    }
    const fill = Math.min(100, Math.max(0, l.percent ?? 0));
    return v_flex().id(key).gap(4).py(5)
      .child(h_flex().items_center().gap(8)
        .child(div().flex_1().min_w(0).truncate().text_size(12.5).text_color(inactive ? t.muted : t.foreground).child(l.label))
        .child(div().flex_none().text_size(12.5).font_semibold().text_color(l.percent == null ? t.dim : c).child(pct(l.percent))))
      .when(l.percent != null, (el) => el.child(
        div().relative().w_full().h(6).rounded(3).bg(t.raised)
          .child(div().absolute().top(0).left(0).h(6).rounded(3).w(`${fill}%`).bg(c))
          .when(pace != null, (b) => b.child(
            div().absolute().top(-2).h(10).w(2).rounded(1).left(`${Math.min(99.5, pace * 100)}%`).bg(t.muted)
              .tooltip(`${Math.round(pace * 100)}% of the window has passed`)))))
      .when(details.length > 0, (el) => el.child(div().text_size(11).text_color(t.dim).child(details.join(" · "))));
  }

  providerCard(t, p, now) {
    const warn = p.status !== "ok";
    return v_flex().id(`p-${p.id}`).gap(2).p(12).rounded(8).bg(t.surface).border(1).border_color(t.border)
      .child(h_flex().items_center().gap(8).pb(4)
        .when(Boolean(LOGOS[p.id]), (el) => el.child(LOGOS[p.id].tint
          ? svg(LOGOS[p.id].path).size(16).flex_none().text_color(t.foreground)
          : image(LOGOS[p.id].path).w(16).h(16).flex_none()))
        .child(div().text_size(13.5).font_semibold().text_color(t.foreground).child(p.name))
        .when(Boolean(p.plan), (el) => el.child(div().px(6).py(1).rounded(4).bg(t.raised).text_size(11).text_color(t.muted).child(p.plan)))
        .child(div().flex_1())
        .when(warn, (el) => el.child(div().size(7).rounded(4).bg(p.status === "error" ? t.blocked : t.working))))
      .when(warn && Boolean(p.message), (el) => el.child(div().text_size(12).text_color(t.muted).child(p.message)))
      .when(Boolean(p.stale_since), (el) => el.child(div().text_size(11).text_color(t.dim).child(`showing data from ${duration(now - p.stale_since)} ago`)))
      .children((p.limits ?? []).map((l, i) => this.limitRow(t, l, now, `l-${p.id}-${i}`)))
      .when(Boolean(p.cost), (el) => el.child(this.costRow(t, p.cost, `c-${p.id}`)));
  }

  // API-equivalent token cost from the local logs (ai_quota_cost.py, ccusage's method).
  costRow(t, c, key) {
    const cell = (label, value) => v_flex().flex_1().gap(1)
      .child(div().text_size(10.5).text_color(t.dim).child(label))
      .child(div().text_size(13).font_semibold().text_color(t.foreground).child(usd(value)));
    return v_flex().id(key).gap(4).mt(6).pt(8).border_t(1).border_color(t.border)
      .child(h_flex().gap(8)
        .child(cell("API cost this month", c.month))
        .child(cell("this week", c.week)))
      .when((c.missing ?? []).length > 0, (el) => el.child(div().text_size(10.5).text_color(t.dim)
        .child(`no price for ${c.missing.slice(0, 3).join(", ")}`)));
  }

  button(t, id, child, onClick) {
    return div().id(id).flex_none().px(7).py(3).rounded(5).text_size(12).text_color(t.muted).cursor_pointer()
      .hover((s) => s.bg(t.hover).text_color(t.foreground))
      .on_mouse_down("left", (_e, cx) => cx.stop_propagation())
      .on_click((_e, cx) => { cx.stop_propagation(); onClick(cx); })
      .child(child);
  }

  render(cx) {
    const t = theme();
    const p = props() ?? {};
    const d = this.data();
    const now = Date.now() / 1000;
    const age = d ? now - d.fetched_at : null;
    const status = this.fetching ? "refreshing…"
      : this.error ? "refresh failed"
      : age == null ? "" : age < 60 ? "updated just now" : `updated ${duration(age)} ago`;

    const sidebar = Boolean(p.sidebar);
    const costs = (d?.providers ?? []).map((prov) => prov.cost).filter(Boolean);
    const total = { month: costs.reduce((a, c) => a + (c.month ?? 0), 0), week: costs.reduce((a, c) => a + (c.week ?? 0), 0) };
    const header = h_flex().items_center().gap(6).px(14)
      .when(sidebar, (el) => el.h(46).flex_none())
      .when(!sidebar, (el) => el.pt(12).pb(8))
      .child(div().text_size(14).font_semibold().text_color(t.foreground).child("AI Quota"))
      .child(div().flex_1())
      .child(this.fetching
        ? svg(SPINNER).size(12).text_color(t.working).spin(900)
        : div().text_size(11).text_color(this.error ? t.blocked : t.dim).child(status))
      .child(this.button(t, "refresh", "↻", (cx) => this.refresh(cx, true)))
      .when(Boolean(p.overlay) && !p.window, (el) => el.child(this.button(t, "pin", "Pin", () => {
        closeOverlay(p.overlay);
        openOverlay({ mod: "ai-quota", kind: "window", key: "ai-quota", keep: true, width: 380, props: { window: true } });
      })))
      .when(Boolean(p.overlay), (el) => el.child(this.button(t, "close", "✕", () => closeOverlay(p.overlay))));

    const body = v_flex().id("ai-quota-list").flex_1().min_h(0).overflow_y_scrollbar().px(12).pb(12).gap(10)
      .when(Boolean(this.error), (el) => el.child(div().text_size(12).text_color(t.blocked).child(this.error)))
      .when(!d && !this.error, (el) => el.child(div().p(12).text_size(12).text_color(t.dim).child("Loading…")))
      .children((d?.providers ?? []).map((prov) => this.providerCard(t, prov, now)))
      .when(costs.length > 0, (el) => el.child(h_flex().id("cost-total").px(2).gap(8).items_center().text_size(12)
        .child(div().text_color(t.muted).child("All providers"))
        .child(div().flex_1())
        .child(div().font_semibold().text_color(t.foreground).child(`${usd(total.month)} MTD`))
        .child(div().text_color(t.dim).child("·"))
        .child(div().font_semibold().text_color(t.foreground).child(`${usd(total.week)} wk`))))
      .child(v_flex().gap(3).px(2).text_size(10.5).text_color(t.dim)
        .child(h_flex().gap(6).items_center()
          .child(div().w(2).h(10).rounded(1).bg(t.muted))
          .child("time elapsed in the window"))
        );

    return v_flex().id("ai-quota-root").size_full().bg(sidebar ? t.chrome : t.background).child(header).child(body);
  }
}

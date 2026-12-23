// Backend.AI sessions: the running compute sessions of each bai-herdr profile. Open registers one
// as a Herdr machine (`bai-herdr attach`: ssh over the manager's tcpproxy stream) and opens a space
// on it, or shows the space it already has. Attached machines that stopped answering are listed on
// top with Force close, which removes the machine and its spaces without contacting it.
// Opened as a dialog (`mod.open bai-sessions`, palette).

import { View, div, svg } from "gpui-kit";
import { v_flex, h_flex, TextView } from "gpui-base";
import { exec, home, theme, props, closeOverlay, run, spaces, machines, checking, notify } from "herdr";

const I = (name) => `mods/workspace-chrome/${name}.svg`;
const bai = () => `${home()}/.local/bin/bai-herdr`;
const esc = (s) => String(s).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");

function age(iso) {
  const t = Date.parse(iso);
  if (!t) return "";
  const m = Math.max(0, Math.round((Date.now() - t) / 60000));
  if (m < 60) return `${m}m`;
  if (m < 48 * 60) return `${Math.round(m / 60)}h`;
  return `${Math.round(m / 1440)}d`;
}

// Image reference without the registry: "bai/python:3.12-cuda13.4".
const shortImage = (img) => (img ?? "").replace(/^[^/]+\.[^/]+\/|^[^/]+:\d+\//, "");

// Runs bai-herdr with --json; resolves with the parsed answer or rejects with its error text.
async function baiJSON(args, timeout) {
  const r = await exec(bai(), [...args, "--json"], { timeout }).catch((e) => ({ code: 127, stdout: "", stderr: String(e) }));
  let out = null;
  try { out = JSON.parse(r.stdout); } catch { /* not JSON */ }
  if (r.code === 0 && out) return out;
  if (r.code === 127 && !out) throw new Error(`bai-herdr is not installed at ${bai()} (run ./install.sh in the baiherdr repo)`);
  throw new Error(out?.error ?? (r.stderr || r.stdout || "bai-herdr failed").trim().replace(/^bai-herdr: /, ""));
}

export default class BaiSessions extends View {
  init(_props, cx) {
    this.profiles = null; // [{name, endpoint, current, error, sessions}]
    this.error = null;
    this.dead = []; // attached machines hc is not connected to: [{machine, session, session_id, profile, state, why}]
    this.closing = {}; // machine -> "closing" | error text
    this.state = {}; // session id -> "opening" | "detaching" | error text
    this.note = null;
    this.loading = false;
    this.handle = cx.focus_handle();
    this.handle.focus();
    if (checking()) { this.profiles = []; return; }
    this.reload(cx, true);
  }

  // first: also detach machines of sessions that have ended (gc keeps any its manager can't confirm).
  reload(cx, first = false) {
    if (this.loading) return;
    this.loading = true;
    cx.notify();
    cx.spawn(async (cx) => {
      try {
        // Before anything that waits on a manager, so a dead one doesn't delay Force close.
        await this.findDead(cx);
        if (first) {
          const g = await baiJSON(["gc"], 60000).catch(() => null);
          if (g?.detached?.length) this.note = `Removed ended: ${g.detached.join(", ")}`;
        }
        const r = await baiJSON(["ls"], 60000);
        this.profiles = r.profiles ?? [];
        this.error = null;
        await this.findDead(cx);
      } catch (e) {
        this.error = e.message;
        this.profiles = this.profiles ?? [];
      } finally {
        this.loading = false;
        cx.notify();
      }
    });
  }

  async findDead(cx) {
    const r = await baiJSON(["attached"], 15000).catch(() => null);
    if (!r) return;
    this.dead = r.machines.filter((m) => m.state === "unreachable" || m.state === "connecting");
    cx.notify();
  }

  // Local only: hc forgets the machine and its spaces leave the window, whatever the session does.
  forceClose(m, cx) {
    if (this.closing[m.machine] === "closing") return;
    this.closing[m.machine] = "closing";
    cx.notify();
    cx.spawn(async (cx) => {
      try {
        await baiJSON(["detach", m.machine], 60000);
        delete this.closing[m.machine];
        this.dead = this.dead.filter((d) => d.machine !== m.machine);
        for (const p of this.profiles ?? []) for (const s of p.sessions) if (s.machine === m.machine) delete s.machine;
        this.note = `Closed ${m.machine}`;
      } catch (e) {
        this.closing[m.machine] = e.message;
      }
      cx.notify();
    });
  }

  close() { closeOverlay(props().overlay); }

  key(e, cx) {
    if (e.key === "escape") { this.close(); cx.stop_propagation(); }
  }

  // Show the machine's space, or make one; the window learns of a new machine shortly after hc does.
  async show(machine, session, cx) {
    for (let i = 0; i < 40 && !machines().some((m) => m.name === machine); i++) {
      await cx.sleep(250);
    }
    const sp = spaces().find((s) => s.machine === machine);
    if (sp) run("space.select", { id: sp.id });
    else run("space.new", { machine, name: session.name });
  }

  open(session, cx) {
    if (this.state[session.id] === "opening") return;
    this.state[session.id] = "opening";
    cx.notify();
    cx.spawn(async (cx) => {
      try {
        let machine = session.machine;
        if (!machine) {
          const r = await baiJSON(["attach", "--profile", session.profile, session.id], 300000);
          machine = r.machine;
        }
        await this.show(machine, session, cx);
        delete this.state[session.id];
        this.close();
      } catch (e) {
        this.state[session.id] = e.message;
        cx.notify();
      }
    });
  }

  detach(session, cx) {
    this.state[session.id] = "detaching";
    cx.notify();
    cx.spawn(async (cx) => {
      try {
        await baiJSON(["detach", session.machine], 60000);
        delete this.state[session.id];
      } catch (e) {
        this.state[session.id] = e.message;
      }
      this.loading = false;
      this.reload(cx);
    });
  }

  gc(cx) {
    this.note = "Cleaning up…";
    cx.notify();
    cx.spawn(async (cx) => {
      try {
        const r = await baiJSON(["gc"], 120000);
        const n = r.detached?.length ?? 0;
        this.note = n ? `Removed ${n} ended session${n > 1 ? "s" : ""}: ${r.detached.join(", ")}` : "Nothing to clean up.";
        if (r.skipped?.length) this.note += ` Kept ${r.skipped.join(", ")}: its manager did not answer.`;
        if (n) notify({ title: "Backend.AI", body: this.note, level: "info" });
      } catch (e) {
        this.note = e.message;
      }
      this.reload(cx);
    });
  }

  button(t, id, label, onClick, solid = false) {
    return div().id(id).px(10).h(26).flex().items_center().rounded(7)
      .when(solid, (el) => el.bg(t.solid).text_color(t.solid_foreground))
      .when(!solid, (el) => el.border_1().border_color(t.input).bg(t.raised).text_color(t.foreground))
      .text_size(12).font_medium().cursor_pointer()
      .hover((s) => (solid ? s.opacity(0.88) : s.bg(t.hover)))
      .on_click((_e, cx) => { onClick(cx); cx.stop_propagation(); })
      .child(label);
  }

  row(t, s) {
    const st = this.state[s.id];
    const busy = st === "opening" || st === "detaching";
    const sub = [shortImage(s.image), s.architecture, s.cluster_size > 1 ? `cluster ×${s.cluster_size} (main kernel)` : null, age(s.created_at)]
      .filter(Boolean).join(" · ");
    const right = busy
      ? h_flex().gap(6).items_center().text_size(12).text_color(t.muted)
        .child(svg(I("spinner")).size(12).text_color(t.working).spin(900))
        .child(st === "opening" ? (s.machine ? "Opening" : "Connecting") : "Detaching")
      : !s.connectable
        ? div().text_size(12).text_color(t.dim).child("no sshd")
        : h_flex().gap(6).items_center()
          .when(Boolean(s.machine), (el) => el.child(this.button(t, `bs-detach-${s.id}`, "Detach", (cx) => this.detach(s, cx))))
          .child(this.button(t, `bs-open-${s.id}`, "Open", (cx) => this.open(s, cx), true));
    return v_flex().flex_none()
      .child(h_flex().id(`bs-row-${s.id}`).h(44).px(10).gap(10).items_center().rounded(8)
        .hover((x) => x.bg(t.hover))
        .when(s.connectable && !busy, (el) => el.cursor_pointer().on_click((_e, cx) => this.open(s, cx)))
        .child(svg(I(s.machine ? "monitor" : "server")).size(15).text_color(s.machine ? t.ansi2 : t.muted))
        .child(v_flex().flex_1().min_w(0)
          .child(h_flex().gap(6).items_center()
            .child(div().text_size(13).text_color(t.foreground).truncate().child(s.name))
            .when(Boolean(s.machine), (el) => el.child(div().text_size(11).text_color(t.ansi2).child(s.machine))))
          .child(div().text_size(11.5).text_color(t.dim).truncate().child(sub)))
        .child(right))
      .when(typeof st === "string" && !busy, (el) => el.child(div().px(35).pb(6).text_size(12).text_color(t.blocked)
        .child(TextView.html(`bs-err-${s.id}`, `<span>${esc(st)}</span>`).selectable(true))));
  }

  deadRow(t, m) {
    const st = this.closing[m.machine];
    const names = spaces().filter((s) => s.machine === m.machine).map((s) => s.name).join(", ");
    return v_flex().flex_none()
      .child(h_flex().px(10).py(5).gap(10).items_center()
        .child(svg(I("monitor")).size(15).flex_none().text_color(t.blocked))
        .child(v_flex().flex_1().min_w(0)
          .child(div().text_size(13).text_color(t.foreground).truncate().child(names || m.session))
          .child(div().text_size(11.5).text_color(t.dim).truncate().child(`${m.machine} · ${m.why || m.state}`)))
        .child(st === "closing"
          ? div().text_size(12).text_color(t.muted).child("Closing")
          : this.button(t, `bs-force-${m.machine}`, "Force close", (cx) => this.forceClose(m, cx))))
      .when(Boolean(st) && st !== "closing", (el) => el.child(div().px(35).pb(6).text_size(12).text_color(t.blocked)
        .child(TextView.html(`bs-force-err-${m.machine}`, `<span>${esc(st)}</span>`).selectable(true))));
  }

  deadSection(t) {
    return v_flex().flex_none()
      .child(div().pt(12).pb(2).px(2).text_size(11.5).font_medium().text_color(t.blocked).child("Not responding"))
      .child(div().px(2).pb(4).text_size(11.5).text_color(t.dim)
        .child("Force close removes the workspace from Herdr only. A session that is still running keeps running."))
      .children(this.dead.map((m) => this.deadRow(t, m)));
  }

  section(t, p) {
    return v_flex().flex_none()
      .child(h_flex().pt(12).pb(4).px(2).gap(6).items_center()
        .child(div().text_size(11.5).font_medium().text_color(t.dim).child(p.name))
        .child(div().flex_1().min_w(0).truncate().text_size(11).text_color(t.dim).child(p.endpoint)))
      .when(Boolean(p.error), (el) => el.child(div().px(10).py(4).text_size(12).text_color(t.blocked)
        .child(TextView.html(`bs-perr-${p.name}`, `<span>${esc(p.error)}</span>`).selectable(true))))
      .when(!p.error && p.sessions.length === 0, (el) => el.child(div().px(10).py(6).text_size(12.5).text_color(t.dim).child("No running sessions.")))
      .children(p.sessions.map((s) => this.row(t, s)));
  }

  empty(t) {
    const cmd = "bai-herdr profile add <name> --endpoint https://… --access-key AKIA…";
    return v_flex().gap(8).pt(14)
      .child(div().text_size(12.8).text_color(t.muted).child("No Backend.AI profile yet. Add one in a terminal (the secret key is asked for and kept in the Keychain):"))
      .child(h_flex().gap(8).items_center()
        .child(div().flex_1().min_w(0).px(8).py(5).rounded(6).bg(t.background).border_1().border_color(t.border).text_size(12).text_color(t.foreground).child(cmd))
        .child(this.button(t, "bs-copy", this.copied ? "Copied" : "Copy", (cx) => { cx.write_to_clipboard(cmd); this.copied = true; cx.notify(); })));
  }

  render() {
    const t = theme();
    const ps = this.profiles;
    return v_flex().id("bai-sessions").track_focus(this.handle).on_key_down((e, cx) => this.key(e, cx))
      .w_full().min_h(0).p(18).bg(t.popover).text_color(t.foreground)
      .child(h_flex().items_center().gap(8)
        .child(div().flex_1().text_size(15).font_semibold().child("Backend.AI sessions"))
        .when(this.loading, (el) => el.child(svg(I("spinner")).size(13).text_color(t.working).spin(900)))
        .child(div().id("bs-esc").px(6).py(2).rounded(5).text_size(11).text_color(t.dim).cursor_pointer()
          .hover((s) => s.bg(t.hover).text_color(t.foreground)).on_click(() => this.close()).child("Esc")))
      .child(div().pt(6).text_size(12.8).line_height("19px").text_color(t.muted)
        .child("Open a running session as a machine: its terminals and agents run inside the container and keep running while your laptop sleeps."))
      .when(Boolean(this.error), (el) => el.child(div().pt(10).text_size(12).text_color(t.blocked)
        .child(TextView.html("bs-error", `<span>${esc(this.error)}</span>`).selectable(true))))
      .when(this.dead.length > 0, (el) => el.child(v_flex().id("bs-dead").flex_none().max_h(200).overflow_y_scroll().child(this.deadSection(t))))
      .when(ps === null, (el) => el.child(div().px(10).py(10).text_size(12.5).text_color(t.dim).child("Asking the managers…")))
      .when(ps !== null && ps.length === 0 && !this.error, (el) => el.child(this.empty(t)))
      .when(ps !== null && ps.length > 0, (el) => el.child(v_flex().id("bs-list").max_h(420).min_h(0).flex_shrink(1).overflow_y_scroll()
        .children(ps.map((p) => this.section(t, p)))))
      .child(h_flex().pt(14).gap(8).items_center()
        .child(div().flex_1().min_w(0).text_size(12).text_color(t.dim).child(this.note ?? ""))
        .child(this.button(t, "bs-gc", "Clean up ended", (cx) => this.gc(cx)))
        .child(this.button(t, "bs-reload", "Refresh", (cx) => this.reload(cx))));
  }
}

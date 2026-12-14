-- ai-quota for Rex: AI subscription quota in a floating pane and in the palette.
--
-- Load it from ~/.config/rex/init.lua with:
--   require("ai-quota")
-- then run `rex config reload`.
--
-- Actions (command palette, or bind them yourself):
--   ai_quota         AI Quota: Toggle Dashboard   (cmd+shift+u by default)
--   ai_quota_glance  AI Quota: Glance             (a list in the palette)

local M = {}

local HOME = os.getenv("HOME") or ""
M.bin = os.getenv("AI_QUOTA_BIN") or (HOME .. "/.local/bin/ai-quota")
M.label = "ai-quota"
M.bounds = { 0.52, 0.04, 0.46, 0.56 } -- x, y, w, h as fractions of the window
M.key = "cmd+shift+u"

local function find_dashboard(session_id)
  local res = rex.session.list_blocks{ session_id = session_id }
  if not res then return nil end
  for _, b in ipairs(res.blocks or {}) do
    if b.label == M.label and b.placement ~= "detached" then
      return b
    end
  end
end

local function open_dashboard(ctx)
  local existing = find_dashboard(ctx.session_id)
  if existing then
    rex.call("block.close", { session_id = ctx.session_id, block_id = existing.block_id })
    return { closed = existing.block_id }
  end
  local res, err = rex.session.new_layer{
    session_id = ctx.session_id,
    bounds = M.bounds,
    focus = true,
    layout = {
      block = {
        flavor = "com.superlogical.terminal.shell",
        label = M.label,
        options = { command = { M.bin } },
      },
    },
  }
  if not res then error("ai-quota: could not open the dashboard: " .. tostring(err)) end
  return res
end

local function pct(p)
  if p == nil then return "—" end
  if p >= 10 or p == math.floor(p) then return string.format("%.0f%%", p) end
  return string.format("%.1f%%", p)
end

local function duration(s)
  s = math.max(0, math.floor(s))
  local d, h, m = math.floor(s / 86400), math.floor(s % 86400 / 3600), math.floor(s % 3600 / 60)
  if d > 0 then return string.format("%dd %dh", d, h) end
  if h > 0 then return string.format("%dh %02dm", h, m) end
  return string.format("%dm", m)
end

local function meter(p)
  local filled = math.floor(math.min(100, p or 0) / 10 + 0.5)
  return string.rep("■", filled) .. string.rep("□", 10 - filled)
end

local function glance(ctx)
  local r, err = rex.exec({ M.bin, "json" }, { timeout = 40 })
  if not r then error("ai-quota: " .. tostring(err)) end
  if not r.ok then error("ai-quota failed: " .. (r.stderr ~= "" and r.stderr or ("exit " .. r.code))) end
  local data = rex.json.decode(r.stdout)
  if not data then error("ai-quota: unreadable output") end

  local now, items = os.time(), {}
  for _, p in ipairs(data.providers or {}) do
    local head = p.name .. (p.plan and (" " .. p.plan) or "")
    if p.message and p.status ~= "ok" then
      table.insert(items, { id = p.id .. ":status", title = head, subtitle = p.message, icon = "person", detail = p.status })
    end
    for i, l in ipairs(p.limits or {}) do
      local sub = {}
      if l.resets_at then table.insert(sub, "resets in " .. duration(l.resets_at - now)) end
      if l.note then table.insert(sub, l.note) end
      if l.window_seconds and l.resets_at and l.percent then
        local elapsed = math.min(1, math.max(0, (now - (l.resets_at - l.window_seconds)) / l.window_seconds))
        table.insert(sub, string.format("%d%% of window elapsed", math.floor(elapsed * 100 + 0.5)))
      end
      table.insert(items, {
        id = p.id .. ":" .. i,
        title = head .. " · " .. l.label,
        subtitle = (l.percent and (meter(l.percent) .. "  ") or "") .. table.concat(sub, " · "),
        icon = "clock",
        detail = pct(l.percent),
      })
    end
  end
  if #items == 0 then
    table.insert(items, { id = "none", title = "No providers found", subtitle = "Sign in to Claude Code or Codex" })
  end
  table.insert(items, { id = "dashboard", title = "Open dashboard", icon = "terminal", detail = M.key })

  local choice = rex.ui.pick{ title = "AI subscription quota", placeholder = "Filter limits", items = items }
  if choice and choice ~= "none" then open_dashboard(ctx) end
end

rex.action{
  name = "ai_quota",
  title = "AI Quota: Toggle Dashboard",
  description = "Show how much of your Claude and Codex subscription limits you have used, in a floating pane.",
  category = "AI Quota",
  keywords = "usage limit claude codex subscription rate",
  run = function(ctx) return open_dashboard(ctx) end,
}

rex.action{
  name = "ai_quota_glance",
  title = "AI Quota: Glance",
  description = "List your AI subscription limits in the command palette.",
  category = "AI Quota",
  keywords = "usage limit claude codex subscription rate",
  run = function(ctx) return glance(ctx) end,
}

if M.key then rex.bind(M.key, "ai_quota") end

return M

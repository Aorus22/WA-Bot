-- Webhook: Muse Events
-- Path: /api/webhooks/muse-events
-- Description: Forward Muse2API outbound webhook events to mapped WhatsApp chats with interactive approve/deny buttons (approval.requested falls back to DEFAULT_CRON_GROUP; unmapped message.created ignored)

local DEFAULT_CRON_GROUP = "YOUR_GROUP_JID@g.us"

local body = req.body
if type(body) ~= "table" then
  response = { status = 400, error = "invalid json body" }
  return
end

local ev = tostring(body.event or "")
if ev == "webhook.test" then
  response = { status = 200, ok = true, event = ev }
  return
end

local thread_id = tostring(body.thread_id or "")
if thread_id == "" and type(body.approval) == "table" then
  thread_id = tostring(body.approval.thread_id or "")
end

local target = ""
local is_fallback = false

if thread_id ~= "" then
  local rows, qerr = db_query("SELECT key FROM lua_kv WHERE key LIKE 'muse_thread:%' AND value = ? LIMIT 1", thread_id)
  if not qerr and type(rows) == "table" and #rows > 0 and rows[1].key then
    target = tostring(rows[1].key):gsub("^muse_thread:", "")
  end
end

local function trim_text(text, max_len)
  if not text then return "" end
  local s = tostring(text):gsub("^%s+", ""):gsub("%s+$", "")
  if max_len and #s > max_len then
    s = s:sub(1, max_len):gsub("%s+$", "") .. "..."
  end
  return s
end

local function md_to_wa(text)
  if not text or text == "" then return "" end
  local s = tostring(text)
  s = s:gsub("%[([^%]]+)%]%((https?://[^%)]+)%)", "%1 (%2)")
  s = s:gsub("%*%*(.-)%*%*", "*%1*")
  s = s:gsub("\n%- ", "\n• ")
  s = s:gsub("^%- ", "• ")
  s = s:gsub("\n\n\n+", "\n\n")
  return s:gsub("^%s+", ""):gsub("%s+$", "")
end

if ev == "message.created" then
  if thread_id == "" or target == "" then
    response = { status = 200, ok = true, skipped = "unmapped thread" }
    return
  end
  local content = md_to_wa(body.content or "")
  if content == "" then
    response = { status = 200, ok = true, skipped = "empty content" }
    return
  end

  local is_group = target:match("@g%.us$") ~= nil
  local cmd_prefix = is_group and "@your-bot muse" or "muse"

  local buttons = {}
  if type(body.widgets) == "table" then
    for _, w in ipairs(body.widgets) do
      if type(w) == "table" and type(w.options) == "table" then
        for _, opt in ipairs(w.options) do
          local opt_text = trim_text(opt)
          if opt_text ~= "" and #buttons < 3 then
            table.insert(buttons, {
              id = cmd_prefix .. " " .. opt_text,
              text = trim_text(opt_text, 48),
            })
          end
        end
      end
    end
  end

  if #buttons > 0 then
    local berr = send_buttons(target, content, buttons, "Muse Pilihan")
    if not berr then
      response = { status = 200, ok = true, delivered_to = target, fallback = false, interactive = true, buttons = #buttons }
      return
    end
    send_text(target, content)
    response = { status = 200, ok = true, delivered_to = target, fallback = false, button_error = tostring(berr) }
    return
  end

  send_text(target, content)
  response = { status = 200, ok = true, delivered_to = target, fallback = false }
  return
elseif ev == "approval.requested" then
  if target == "" then
    target = DEFAULT_CRON_GROUP
    is_fallback = true
  end

  local app = type(body.approval) == "table" and body.approval or {}
  local name = trim_text(app.display_name or "Muse Action")
  if name == "" then name = "Muse Action" end
  local action = trim_text(app.action_label or "")
  local expl = trim_text(app.rich_explanation or "")
  local preview = trim_text(app.payload_preview or "", 400):gsub("```", "'''")
  local msg = "🔐 *Pending Approval Muse*\n*" .. name .. "*"
  if action ~= "" then msg = msg .. " — " .. action end
  if expl ~= "" then msg = msg .. "\n" .. expl end
  if preview ~= "" then msg = msg .. "\n\n```" .. preview .. "```" end

  local is_group = target:match("@g%.us$") ~= nil
  local approve_cmd = is_group and "@your-bot muse approve" or "muse approve"
  local deny_cmd = is_group and "@your-bot muse deny" or "muse deny"

  local buttons = {
    { id = approve_cmd, text = "✅ Approve" },
    { id = deny_cmd, text = "❌ Deny" },
  }
  local berr = send_buttons(target, msg, buttons, "Muse Approval")
  if berr then
    send_text(target, msg .. "\n\nBalas `" .. approve_cmd .. "` atau `" .. deny_cmd .. "`.")
    response = { status = 200, ok = true, delivered_to = target, fallback = is_fallback, button_error = tostring(berr) }
    return
  end
  response = { status = 200, ok = true, delivered_to = target, fallback = is_fallback, interactive = true }
  return
end

response = { status = 200, ok = true, ignored = ev }

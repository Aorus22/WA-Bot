-- Trigger: Muse AI
-- Pattern: (?i)^(@(?:your-bot|YOUR_BOT_NUMBER|YOUR_BOT_LID)\s+)?muse(?:\s+([\s\S]*))?$|^(✅ Approve|❌ Deny)$
-- Priority: 10
-- Description: Grup: wajib tag (@your-bot muse <prompt>). Private chat: langsung muse <prompt>. Lanjut thread per chat via SQLite (muse reset/new untuk reset), edit bubble status, & kirim gambar otomatis.

local MUSE_URL = "http://muse2api-go:18610/v1/chat/completions"
local MUSE_BASE = MUSE_URL:gsub("/v1/chat/completions$", "")
local MUSE_KEY = "YOUR_MUSE_API_KEY"
local MAX_IMAGES = 5
local MAX_CAPTION_LEN = 950

local WA_PORT = ((os and os.getenv and os.getenv("PORT")) or "3090"):gsub("^:+", "")
local WA_SECRET = (os and os.getenv and os.getenv("API_SECRET")) or ""
local WA_API = "http://127.0.0.1:" .. tostring(WA_PORT) .. "/api"

-- WhatsApp can send the visible button label as a quoted text reply.
if matches[3] and matches[3] ~= "" then
  local q = msg.quoted
  if not q or q.sender ~= "me" or not (q.content or ""):find("^🔐 %*Pending Approval Muse%*") then
    return
  end
  matches[1] = "@bot"
  matches[2] = matches[3] == "✅ Approve" and "approve" or "deny"
end

local tag = (matches[1] or ""):gsub("^%s+", ""):gsub("%s+$", "")
if msg.is_group and tag == "" then
  return
end

local target = msg.chat_id
if not target or target == "" then
  target = msg.sender
end

local cmd_prefix = msg.is_group and "@your-bot muse" or "muse"

local att_media_url = ""
local att_file_name = ""
local att_type = ""
local att_source = ""
local quoted_text = ""

if type(msg.quoted) == "table" then
  quoted_text = tostring(msg.quoted.content or ""):gsub("^%s+", ""):gsub("%s+$", "")
end

if msg.media_url and tostring(msg.media_url) ~= "" then
  att_media_url = tostring(msg.media_url)
  att_file_name = tostring(msg.file_name or "")
  att_type = tostring(msg.type or "")
  att_source = "current"
elseif type(msg.quoted) == "table" and msg.quoted.media_url and tostring(msg.quoted.media_url) ~= "" then
  att_media_url = tostring(msg.quoted.media_url)
  att_file_name = tostring(msg.quoted.file_name or "")
  att_type = tostring(msg.quoted.type or "")
  att_source = "quoted"
end

local prompt = (matches[2] or ""):gsub("^%s+", ""):gsub("%s+$", "")
if prompt == "" and att_media_url ~= "" then
  prompt = "Tolong analisis lampiran ini."
end
if prompt == "" then
  send_text(
    target,
    "Gunakan format: `" .. cmd_prefix .. " <prompt>`\n"
      .. "• `" .. cmd_prefix .. " reset` — mulai sesi baru\n"
      .. "• `" .. cmd_prefix .. " list approval` — lihat pending approval\n"
      .. "• `" .. cmd_prefix .. " approve [nomor]` — approve semua / item tertentu\n"
      .. "• `" .. cmd_prefix .. " deny [nomor]` — tolak semua / item tertentu"
  )
  return
end

local thread_key = "muse_thread:" .. tostring(target)
local lower_prompt = prompt:lower()
if lower_prompt == "reset" or lower_prompt == "new" then
  db_del(thread_key)
  send_text(target, "🔄 Sesi Muse untuk chat ini direset. Prompt berikutnya akan memulai thread baru.")
  return
end

local function url_encode_seg(s)
  return (tostring(s or ""):gsub("([^%w%-_%.~@])", function(c)
    return string.format("%%%02X", string.byte(c))
  end))
end

local function md_to_wa(text)
  if not text or text == "" then return "" end
  local s = tostring(text)
  -- Markdown links: [label](url) -> label (url)
  s = s:gsub("%[([^%]]+)%]%((https?://[^%)]+)%)", "%1 (%2)")
  -- Bold: **text** -> *text*
  s = s:gsub("%*%*(.-)%*%*", "*%1*")
  -- Bullet list lines: - item -> • item
  s = s:gsub("\n%- ", "\n• ")
  s = s:gsub("^%- ", "• ")
  -- Collapse excessive blank lines
  s = s:gsub("\n\n\n+", "\n\n")
  return s:gsub("^%s+", ""):gsub("%s+$", "")
end

local function extract_markdown_images(text)
  local urls = {}
  local seen = {}
  if not text or text == "" then
    return urls, ""
  end
  for _, url in text:gmatch("!%[([^%]]*)%]%((https?://[^%s%)]+)%)") do
    if url and url ~= "" and not seen[url] then
      seen[url] = true
      table.insert(urls, url)
    end
  end
  local cleaned = text:gsub("!%[[^%]]*%]%(https?://[^%s%)]+%)", "")
  return urls, cleaned
end

local function cleanup_file(name)
  if name and storage_exists(name) then
    storage_delete(name)
  end
end

-- Kirim pesan status awal via API lokal agar dapat message ID untuk di-edit nanti.
-- Jika gagal (misal secret/API bermasalah), fallback ke send_text biasa.
local status_msg_id = nil
local function send_status_message(text)
  local ok_req, resp = pcall(fetch, WA_API .. "/send-message", {
    method = "POST",
    headers = { ["Content-Type"] = "application/json" },
    body = json_encode({
      secret = WA_SECRET,
      target = target,
      message = text,
      noLinkPreview = true
    })
  })
  if ok_req and resp and resp.status == 200 and resp.body then
    local parsed = json_decode(resp.body)
    if type(parsed) == "table" and parsed.id and tostring(parsed.id) ~= "" then
      status_msg_id = tostring(parsed.id)
      return
    end
  end
  send_text(target, text)
end

-- Edit pesan status menjadi teks final; fallback kirim pesan baru jika edit gagal / race condition.
local function deliver_text(text)
  if status_msg_id and status_msg_id ~= "" then
    local edit_url = WA_API .. "/chats/" .. url_encode_seg(target) .. "/messages/" .. url_encode_seg(status_msg_id) .. "/edit"
    local ok_edit, resp = pcall(fetch, edit_url, {
      method = "POST",
      headers = { ["Content-Type"] = "application/json" },
      body = json_encode({ content = text })
    })
    status_msg_id = nil
    if ok_edit and resp and resp.status and resp.status >= 200 and resp.status < 300 then
      return true
    end
    print("[LUA][Muse AI] Edit pesan status gagal, fallback ke send_text (status=" .. tostring(resp and resp.status or "nil") .. ")")
  end
  send_text(target, text)
  return false
end

local function clear_status_message(fallback_text)
  if not status_msg_id or status_msg_id == "" then
    return
  end
  local del_url = WA_API .. "/chats/" .. url_encode_seg(target) .. "/messages/" .. url_encode_seg(status_msg_id) .. "/delete"
  local ok_del, resp = pcall(fetch, del_url, {
    method = "POST",
    headers = { ["Content-Type"] = "application/json" },
    body = "{}"
  })
  if ok_del and resp and resp.status and resp.status >= 200 and resp.status < 300 then
    status_msg_id = nil
    return
  end
  if fallback_text and fallback_text ~= "" then
    deliver_text(fallback_text)
  end
end

local function muse_api_get(path, max_time)
  local cmd = string.format(
    'curl -sS --max-time %d -H "Authorization: Bearer %s" "%s%s"',
    tonumber(max_time) or 45, MUSE_KEY, MUSE_BASE, path
  )
  local res = sh(cmd)
  if not res or not res.success then
    local err_msg = (res and (res.stderr ~= "" and res.stderr or res.error)) or "unknown error"
    return nil, "", err_msg
  end
  local raw = (res.stdout or ""):gsub("^%s+", ""):gsub("%s+$", "")
  if raw == "" then
    return nil, "", "respons kosong"
  end
  local data = json_decode(raw)
  return data, raw, nil
end

local function muse_api_post(path, body_tbl, max_time)
  local payload = json_encode(body_tbl)
  local req_file = "/tmp/muse_req_" .. tostring(os.time()) .. "_" .. tostring(math.random(100000, 999999)) .. ".json"
  local f, ferr = io.open(req_file, "w")
  if not f then
    return nil, "", "gagal menulis request sementara: " .. tostring(ferr)
  end
  f:write(payload)
  f:close()

  local extra_hdr = ""
  if path == "/v1/chat/completions" then
    extra_hdr = ' -H "X-Skip-Message-Webhook: true"'
  end
  local cmd = string.format(
    'curl -sS --max-time %d -X POST "%s%s" -H "Authorization: Bearer %s" -H "Content-Type: application/json"%s --data-binary "@%s"',
    tonumber(max_time) or 180, MUSE_BASE, path, MUSE_KEY, extra_hdr, req_file
  )
  local res = sh(cmd)
  os.remove(req_file)

  if not res or not res.success then
    local err_msg = (res and (res.stderr ~= "" and res.stderr or res.error)) or "unknown error"
    return nil, "", err_msg
  end
  local raw = (res.stdout or ""):gsub("^%s+", ""):gsub("%s+$", "")
  if raw == "" then
    return nil, "", "respons kosong"
  end
  local data = json_decode(raw)
  return data, raw, nil
end

local function extract_api_error(data)
  if type(data) ~= "table" then return nil end
  if type(data.error) == "table" and data.error.message then
    return tostring(data.error.message)
  elseif type(data.error) == "string" then
    return data.error
  elseif data.detail then
    return tostring(data.detail)
  end
  return nil
end

local function trim_text(s, max_len)
  local t = tostring(s or ""):gsub("^%s+", ""):gsub("%s+$", "")
  if max_len and #t > max_len then
    return t:sub(1, max_len) .. "..."
  end
  return t
end

local function format_approvals_body(pending, header)
  local lines = {}
  table.insert(lines, header or ("🔐 *Pending Approval Muse (" .. tostring(#pending) .. ")*"))
  for i, item in ipairs(pending) do
    local name = trim_text(item.display_name, 80)
    if name == "" then name = "Muse Action" end
    local action = trim_text(item.action_label, 100)
    local title = string.format("%d. *%s*", i, name)
    if action ~= "" then
      title = title .. " — " .. action
    end
    table.insert(lines, "\n" .. title)

    local expl = trim_text(item.rich_explanation, 220)
    if expl ~= "" then
      table.insert(lines, "   " .. expl)
    end

    local preview = trim_text(item.payload_preview, 320)
    if preview ~= "" then
      local indented = preview:gsub("\n", "\n   ")
      table.insert(lines, "   " .. indented)
    end
  end
  return table.concat(lines, "\n")
end

local function format_approvals_list(pending, header)
  if type(pending) ~= "table" or #pending == 0 then
    return "✅ Tidak ada pending approval di Muse saat ini."
  end
  return format_approvals_body(pending, header)
    .. "\n\nBalas untuk memproses:\n"
    .. "• `" .. cmd_prefix .. " approve` — approve semua\n"
    .. "• `" .. cmd_prefix .. " approve <nomor>` — approve item tertentu\n"
    .. "• `" .. cmd_prefix .. " deny [nomor]` — tolak semua / item tertentu"
end

local function deliver_approvals(pending, header, prefix_text)
  if type(pending) ~= "table" or #pending == 0 then
    deliver_text("✅ Tidak ada pending approval di Muse saat ini.")
    return
  end
  local prefix = prefix_text or ""
  if type(send_buttons) == "function" then
    local body = prefix .. format_approvals_body(pending, header)
    if #pending > 1 then
      body = body .. "\n\n_(Untuk item tertentu, balas `" .. cmd_prefix .. " approve <nomor>` atau `" .. cmd_prefix .. " deny <nomor>`)_"
    end
    local buttons = {
      { id = cmd_prefix .. " approve", text = #pending > 1 and "✅ Approve Semua" or "✅ Approve" },
      { id = cmd_prefix .. " deny", text = #pending > 1 and "❌ Deny Semua" or "❌ Deny" },
    }
    local berr = send_buttons(target, body, buttons, "Muse Approval")
    if not berr then
      clear_status_message()
      return
    end
    print("[LUA][Muse AI] send_buttons approval gagal, fallback ke teks: " .. tostring(berr))
  end
  deliver_text(prefix .. format_approvals_list(pending, header))
end

-- Command: muse list approval / muse approvals
if lower_prompt == "list approval"
  or lower_prompt == "list approvals"
  or lower_prompt == "approvals"
  or lower_prompt == "approval"
  or lower_prompt == "cek approval"
then
  send_status_message("⏳ Mengambil daftar pending approval Muse...")
  local data, raw, err = muse_api_get("/v1/approvals", 45)
  if err then
    deliver_text("❌ Gagal mengambil pending approval: " .. tostring(err))
    return
  end
  if not data then
    deliver_text("❌ Respons tidak valid dari Muse2API:\n" .. raw:sub(1, 500))
    return
  end
  local api_err = extract_api_error(data)
  if api_err then
    deliver_text("⚠️ Muse2API error: " .. api_err)
    return
  end
  deliver_approvals(data.pending)
  return
end

-- Command: muse approve / muse allow / muse deny / muse reject
local action_verb, action_rest = lower_prompt:match("^(approve)%s*(.*)$")
if not action_verb then
  action_verb, action_rest = lower_prompt:match("^(allow)%s*(.*)$")
end
if not action_verb then
  action_verb, action_rest = lower_prompt:match("^(deny)%s*(.*)$")
end
if not action_verb then
  action_verb, action_rest = lower_prompt:match("^(reject)%s*(.*)$")
end

if action_verb then
  local is_deny = (action_verb == "deny" or action_verb == "reject")
  local rest = (action_rest or ""):gsub("^%s+", ""):gsub("%s+$", "")
  local decision = is_deny and "deny" or "allow_once"

  -- Support optional "session" modifier: e.g. "muse approve session" or "muse approve session 1"
  if not is_deny and rest:find("^session") then
    decision = "allow_session"
    rest = rest:gsub("^session%s*", "")
  end

  local idx = tonumber(rest)
  local decide_all = (rest == "" or rest == "all" or rest == "semua")
  if not decide_all and not idx then
    send_text(
      target,
      "Format perintah:\n"
        .. "• `" .. cmd_prefix .. " approve` — approve semua pending approval\n"
        .. "• `" .. cmd_prefix .. " approve <nomor>` — approve nomor tertentu\n"
        .. "• `" .. cmd_prefix .. " deny [nomor]` — tolak semua / nomor tertentu"
    )
    return
  end

  send_status_message(is_deny and "⏳ Menolak pending approval di Muse..." or "⏳ Menyetujui pending approval di Muse...")

  local req_body = { decision = decision }
  if decide_all then
    req_body.all = true
  else
    local list_data, list_raw, list_err = muse_api_get("/v1/approvals", 45)
    if list_err then
      deliver_text("❌ Gagal mengambil daftar approval: " .. tostring(list_err))
      return
    end
    if not list_data or type(list_data.pending) ~= "table" then
      deliver_text("❌ Respons daftar approval tidak valid:\n" .. list_raw:sub(1, 500))
      return
    end
    local pending = list_data.pending
    if #pending == 0 then
      deliver_text("✅ Tidak ada pending approval di Muse saat ini.")
      return
    end
    local chosen = pending[idx]
    if not chosen then
      deliver_text("⚠️ Nomor approval *" .. tostring(idx) .. "* tidak ditemukan.\n\n" .. format_approvals_list(pending))
      return
    end
    req_body.approval_id = chosen.approval_id
    if chosen.message_revision ~= nil then
      req_body.expected_message_revision = chosen.message_revision
    end
  end

  local data, raw, err = muse_api_post("/v1/approvals/decide", req_body, 60)
  if err then
    deliver_text("❌ Gagal memproses approval: " .. tostring(err))
    return
  end
  if not data then
    deliver_text("❌ Respons tidak valid dari Muse2API:\n" .. raw:sub(1, 500))
    return
  end
  local api_err = extract_api_error(data)
  if api_err then
    deliver_text("⚠️ Muse2API error: " .. api_err)
    return
  end

  local decided = type(data.decided) == "table" and data.decided or {}
  local errors = type(data.errors) == "table" and data.errors or {}
  if #decided == 0 and #errors == 0 then
    deliver_text("✅ Tidak ada pending approval di Muse saat ini.")
    return
  end

  local lines = {}
  if #decided > 0 then
    local label = is_deny and "🚫 *Ditolak" or "✅ *Di-approve"
    table.insert(lines, label .. " (" .. tostring(#decided) .. ")*")
    for i, item in ipairs(decided) do
      local name = trim_text(item.display_name, 80)
      if name == "" then name = item.approval_id or "Muse Action" end
      local expl = trim_text(item.rich_explanation, 160)
      local line = string.format("%d. *%s*", i, name)
      if expl ~= "" then
        line = line .. " — " .. expl
      end
      table.insert(lines, line)
    end
  end
  if #errors > 0 then
    table.insert(lines, "\n⚠️ *Gagal (" .. tostring(#errors) .. ")*:")
    for _, e in ipairs(errors) do
      table.insert(lines, "• " .. tostring(e.display_name or e.approval_id) .. ": " .. tostring(e.error))
    end
  end
  deliver_text(table.concat(lines, "\n"))
  return
end

local function send_image_url(chat_target, url, caption, idx)
  local uid = tostring(os.time()) .. "_" .. tostring(math.random(100000, 999999)) .. "_" .. tostring(idx)
  local raw_name = "muse_img_" .. uid
  local jpg_name = "muse_img_" .. uid .. ".jpg"

  local ok_dl, res, ferr = pcall(fetch_to_file, url, raw_name, {
    headers = { ["User-Agent"] = "Mozilla/5.0" }
  })
  if not ok_dl or not res or (res.status and res.status >= 400) or not storage_exists(raw_name) then
    cleanup_file(raw_name)
    return false, tostring(ferr or (res and ("HTTP " .. tostring(res.status))) or "gagal unduh")
  end

  local mime = ""
  local ok_mime, mval = pcall(get_mime_type, raw_name)
  if ok_mime and mval then
    mime = tostring(mval):lower()
  end

  if mime ~= "" and (not mime:find("^image/") or mime:find("svg", 1, true)) then
    cleanup_file(raw_name)
    return false, "bukan gambar valid (" .. mime .. ")"
  end

  local send_name = raw_name
  -- WhatsApp SendImage sets image/jpeg mimetype; convert webp/avif/gif to jpg for reliable rendering
  if mime ~= "" and not mime:find("jpeg", 1, true) and not mime:find("jpg", 1, true) and not mime:find("png", 1, true) then
    local ok_ff, _, ff_err = pcall(ffmpeg, {
      "-y", "-i", storage_path(raw_name), "-frames:v", "1", "-q:v", "2", storage_path(jpg_name)
    })
    if ok_ff and not ff_err and storage_exists(jpg_name) then
      cleanup_file(raw_name)
      send_name = jpg_name
    end
  end

  local ok_send, send_err = pcall(send_media, chat_target, send_name, "image", caption or "")
  cleanup_file(raw_name)
  cleanup_file(jpg_name)

  if not ok_send then
    return false, tostring(send_err)
  end
  if send_err and send_err ~= "" then
    return false, tostring(send_err)
  end
  return true, nil
end

local NATIVE_IMAGE_EXT = {
  jpg = true, jpeg = true, png = true, gif = true, webp = true,
  heic = true, heif = true, avif = true
}
local NATIVE_FILE_EXT = {
  mp4 = true, mov = true, webm = true, ["3gp"] = true,
  mp3 = true, wav = true, m4a = true, ogg = true, flac = true, aac = true, opus = true,
  pdf = true, doc = true, docx = true
}

local function extract_ext(name, url)
  local cand = tostring(name or ""):match("%.([%w]+)$")
  if not cand then
    cand = tostring(url or ""):gsub("%?.*$", ""):match("%.([%w]+)$")
  end
  return cand and cand:lower() or ""
end

local function build_user_content(user_prompt)
  local final_prompt = user_prompt
  if att_source == "quoted" and quoted_text ~= "" and quoted_text ~= att_file_name then
    final_prompt = final_prompt .. "\n\n[Caption/pesan yang di-reply]: " .. quoted_text
  elseif att_source == "" and quoted_text ~= "" then
    final_prompt = final_prompt .. "\n\n[Pesan yang di-reply]: " .. quoted_text
  end

  if att_media_url == "" or type(sign_media_url) ~= "function" then
    return final_prompt, nil
  end

  local signed_url, sign_err = sign_media_url(att_media_url, 600)
  if not signed_url or signed_url == "" then
    return final_prompt, sign_err
  end

  local ext = extract_ext(att_file_name, att_media_url)
  local display_name = att_file_name ~= "" and att_file_name or (att_media_url:match("([^/]+)$") or "lampiran")
  local kind_label = att_type ~= "" and att_type or (ext ~= "" and ext or "file")

  if NATIVE_IMAGE_EXT[ext] then
    local text_part = final_prompt
      .. "\n\n[Lampiran gambar: " .. display_name .. "]"
      .. "\nURL publik (berlaku 10 menit): " .. signed_url
    return {
      { type = "text", text = text_part },
      { type = "image_url", image_url = { url = signed_url } }
    }, nil
  elseif NATIVE_FILE_EXT[ext] then
    local text_part = final_prompt
      .. "\n\n[Lampiran " .. kind_label .. ": " .. display_name .. "]"
      .. "\nURL publik (berlaku 10 menit): " .. signed_url
    return {
      { type = "text", text = text_part },
      { type = "file_url", file_url = { url = signed_url } }
    }, nil
  else
    local text_part = final_prompt
      .. "\n\n[Lampiran file: " .. display_name .. " (" .. kind_label .. ")]"
      .. "\nDownload URL publik (berlaku 10 menit, bisa langsung diakses/curl): " .. signed_url
    return text_part, nil
  end
end

local user_content, att_err = build_user_content(prompt)
if att_err then
  send_status_message("⏳ Memproses prompt ke Muse... (gagal sign media: " .. tostring(att_err) .. ")")
elseif att_media_url ~= "" then
  send_status_message("⏳ Memproses prompt + lampiran ke Muse...")
else
  send_status_message("⏳ Memproses prompt ke Muse...")
end

local saved_tid = db_get(thread_key)
local body_tbl = {
  model = "gpt-4o",
  stream = false,
  skip_webhook = true,
  messages = {
    { role = "user", content = user_content }
  }
}
if saved_tid and tostring(saved_tid) ~= "" then
  body_tbl.thread_id = tostring(saved_tid)
end

local data, raw, err = muse_api_post("/v1/chat/completions", body_tbl, 180)
if err then
  deliver_text("❌ Gagal menghubungi Muse2API: " .. tostring(err))
  return
end

-- Fallback: jika respons non-JSON (mis. Cloudflare 502 karena timeout), cek apakah ada pending approval
if not data then
  local ap_data = muse_api_get("/v1/approvals", 30)
  if type(ap_data) == "table" and type(ap_data.pending) == "table" and #ap_data.pending > 0 then
    deliver_approvals(
      ap_data.pending,
      "⏸️ *Muse menunggu approval (" .. tostring(#ap_data.pending) .. ")*"
    )
    return
  end
  deliver_text("❌ Respons tidak valid dari Muse2API:\n" .. raw:sub(1, 500))
  return
end

if data.thread_id and tostring(data.thread_id) ~= "" and tostring(data.thread_id) ~= tostring(saved_tid or "") then
  db_set(thread_key, tostring(data.thread_id))
end

-- Jika Muse2API mendeteksi pending approval blocker, langsung tampilkan daftar approval!
if type(data.pending_approvals) == "table" and #data.pending_approvals > 0 then
  local prefix_text = ""
  if data.choices and data.choices[1] and data.choices[1].message and data.choices[1].message.content then
    local c = trim_text(md_to_wa(data.choices[1].message.content))
    if c ~= "" and c ~= "Menunggu approval user di Muse." then
      prefix_text = c .. "\n\n"
    end
  end
  deliver_approvals(
    data.pending_approvals,
    "⏸️ *Muse menunggu approval (" .. tostring(#data.pending_approvals) .. ")*",
    prefix_text
  )
  return
end

if data.choices and data.choices[1] and data.choices[1].message and data.choices[1].message.content then
  local raw_content = tostring(data.choices[1].message.content)
  local image_urls, text_without_imgs = extract_markdown_images(raw_content)
  local reply = md_to_wa(text_without_imgs)

  if #image_urls == 0 then
    if reply == "" then
      reply = "(Jawaban kosong dari Muse)"
    end
    deliver_text(reply)
    return
  end

  if #image_urls == 1 and reply ~= "" and #reply <= MAX_CAPTION_LEN and not status_msg_id then
    local ok, img_err = send_image_url(target, image_urls[1], reply, 1)
    if not ok then
      print("[LUA][Muse AI] Gagal kirim gambar tunggal: " .. tostring(img_err))
      send_text(target, reply .. "\n\n⚠️ Gambar gagal dikirim: " .. image_urls[1])
    end
    return
  end

  if reply ~= "" then
    deliver_text(reply)
  else
    clear_status_message("🖼️ Hasil gambar dari Muse:")
  end

  local failed = {}
  local limit = math.min(#image_urls, MAX_IMAGES)
  for i = 1, limit do
    local ok, img_err = send_image_url(target, image_urls[i], "", i)
    if not ok then
      print("[LUA][Muse AI] Gagal kirim gambar #" .. tostring(i) .. ": " .. tostring(img_err))
      table.insert(failed, image_urls[i])
    end
  end

  if #failed > 0 then
    send_text(target, "⚠️ Sebagian gambar gagal dikirim:\n" .. table.concat(failed, "\n"))
  end
  return
end

local api_err = extract_api_error(data)
if api_err then
  -- Cek juga apakah error timeout disebabkan oleh pending approval
  local ap_data = muse_api_get("/v1/approvals", 30)
  if type(ap_data) == "table" and type(ap_data.pending) == "table" and #ap_data.pending > 0 then
    deliver_approvals(
      ap_data.pending,
      "⏸️ *Muse menunggu approval (" .. tostring(#ap_data.pending) .. ")*"
    )
    return
  end
  deliver_text("⚠️ Muse2API error: " .. tostring(api_err))
else
  deliver_text("⚠️ Format respons Muse2API tidak dikenali:\n" .. raw:sub(1, 500))
end

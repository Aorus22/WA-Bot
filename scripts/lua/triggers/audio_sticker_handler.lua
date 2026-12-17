-- Trigger: Audio Sticker External Audio Handler
-- Pattern: ^(?:https?://\S+|!cancel|)$
-- Priority: 1
-- Description: Checks Redis stage awaiting_audio_sticker_voice and builds audio sticker from audio/VN/URL

local state_key = 'bot_state:' .. msg.chat_id .. ':' .. msg.sender
local raw, gerr = redis_get(state_key)
if not raw or raw == '' then
  return
end
local state = json_decode(raw)
if not state or state.stage ~= 'awaiting_audio_sticker_voice' or not state.webp_path then
  return
end

local text = (msg.content or ''):match('^%s*(.-)%s*$')
if text:lower() == '!cancel' then
  if storage_exists(state.webp_path) then storage_delete(state.webp_path) end
  redis_del(state_key)
  send_text(msg.chat_id, 'Pembuatan audio sticker dibatalkan.')
  return
end

local uid = msg.id:gsub('[^%w]', '')
local raw_audio = 'sa_raw_aud_' .. uid
local raw_audio_path = nil

if msg.type == 'audio' or msg.type == 'ptt' or msg.type == 'voice' then
  send_text(msg.chat_id, 'Memproses audio dan membuat audio sticker...')
  local p, err = download_media(raw_audio)
  if not p then
    send_text(msg.chat_id, 'Gagal download audio: ' .. tostring(err))
    return
  end
  raw_audio_path = storage_path(raw_audio)
elseif text:match('^https?://') then
  send_text(msg.chat_id, 'Mengunduh audio dan membuat audio sticker...')
  local url = text:match('^(https?://%S+)')
  local lower_url = url:lower()
  if lower_url:match('%.mp3') or lower_url:match('%.ogg') or lower_url:match('%.wav') or lower_url:match('%.m4a') or lower_url:match('%.opus') then
    local res, ferr = fetch_to_file(url, raw_audio, { headers = { ['User-Agent'] = 'Mozilla/5.0' } })
    if not res or not res.path then
      send_text(msg.chat_id, 'Gagal download link audio: ' .. tostring(ferr))
      return
    end
    raw_audio_path = storage_path(raw_audio)
  else
    local yt_out = raw_audio .. '.m4a'
    local _, yerr = yt_dlp({'-f', 'bestaudio/best', '-x', '--audio-format', 'opus', '-o', raw_audio .. '.%(ext)s', url})
    if yerr then
      send_text(msg.chat_id, 'Gagal ambil audio dari link: ' .. tostring(yerr))
      return
    end
    if storage_exists(raw_audio .. '.opus') then
      raw_audio = raw_audio .. '.opus'
      raw_audio_path = storage_path(raw_audio)
    elseif storage_exists(yt_out) then
      raw_audio = yt_out
      raw_audio_path = storage_path(raw_audio)
    else
      send_text(msg.chat_id, 'Audio berhasil diunduh tapi file tidak ditemukan.')
      return
    end
  end
else
  return
end

local out_ogg = 'sa_final_aud_' .. uid .. '.ogg'
local out_ogg_path = storage_path(out_ogg)
local _, ferr = ffmpeg({'-y', '-i', raw_audio_path, '-t', '10', '-vn', '-c:a', 'libopus', '-b:a', '64k', '-ac', '1', '-ar', '48000', out_ogg_path})
if ferr then
  if storage_exists(raw_audio) then storage_delete(raw_audio) end
  send_text(msg.chat_id, 'Gagal konversi audio ke Opus: ' .. tostring(ferr))
  return
end

local serr = send_sticker(msg.chat_id, state.webp_path, out_ogg)
if serr then
  send_text(msg.chat_id, 'Gagal kirim audio sticker: ' .. tostring(serr))
end

redis_del(state_key)
if storage_exists(raw_audio) then storage_delete(raw_audio) end

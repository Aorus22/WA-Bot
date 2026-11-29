# Audio Sticker Support Plan

**Date:** 2026-11-29  
**Scope:** Go backend (`cmd/`, `internal/`), Desktop GPUI (`desktop-gpui/`), Web client (`web/`), and `docs/PARITY.md` (with optional follow-up for `desktop-cli/`).

## Background & Protocol Summary

WhatsApp began rolling out sound stickers (audio stickers) in Android beta `2.26.47.1` in late November 2026 ([WABetaInfo](https://wabetainfo.com/whatsapp-is-rolling-out-new-sound-sticker-messages-on-android/), [9to5Mac](https://9to5mac.com/2026/11/25/whatsapp-testing-stickers-with-audio-including-make-your-own-option/)). Each sound sticker combines a static or animated sticker (`.webp`) with a short audio clip that plays only on user tap (no autoplay).

At the protobuf layer, `go.mau.fi/whatsmeow/proto/waE2E` (Nov 16, 2026, commit `19d6135`, see [`pkg.go.dev/go.mau.fi/whatsmeow/proto/waE2E`](https://pkg.go.dev/go.mau.fi/whatsmeow/proto/waE2E)) already exposes the required definitions:

- `waE2E.Message.GetAudioStickerMessage() *FutureProofMessage` (field 134 wrapper; see also [`crmne/zapfast#1166`](https://github.com/crmne/zapfast/issues/1166))
- `waE2E.StickerMessage.GetAudioMessage() *AudioMessage` (and `GetAudio()` / `StickerMessage_AudioMessage`)

Currently, `wa-bot/go.mod` pins `go.mau.fi/whatsmeow v0.0.0-20260816113502-fb386f152837` (Aug 16, 2026), which predates these protobuf fields. Incoming `audioStickerMessage` payloads are therefore unrecognized and dropped by the empty-message filter in `internal/delivery/whatsapp/event_handler.go`.

## Design Goals

1. **Non-breaking message type:** Keep `msg_type = "sticker"` so existing filters, history-media settings (`sticker` kind), search, and chat snippet rendering remain intact.
2. **Strict GPUI / Web 1:1 parity:** Every UI indicator, interaction, setting, and wording must ship together in `desktop-gpui/` and `web/` and be recorded in `docs/PARITY.md`.
3. **Phased rollout:** Ship receive + tap-to-play first (Phase 1), then favorites/forwarding/backup (Phase 2), and hold authoring/sending (Phase 3) until cross-platform WhatsApp support stabilizes.

## Phase 1: Receive, Store, and Tap-to-Play (Core)

### 1.1 Dependency Upgrade (`go.mod`)

- Bump `go.mau.fi/whatsmeow` to latest (`go get go.mau.fi/whatsmeow@latest && go mod tidy`) to pull `Message.GetAudioStickerMessage()` and `StickerMessage.GetAudioMessage()`.
- Verify existing `go build ./...` and `go test ./internal/...` pass with no breaking changes from the `whatsmeow` update.

### 1.2 Protocol Unwrapping & Media Download (Go Backend)

- **Unwrap helper:** Add `AudioStickerMessage` unwrapping (`msg.GetAudioStickerMessage().GetMessage()`) everywhere `FutureProofMessage` wrappers (e.g., `ViewOnceMessage`, `LottieStickerMessage`, `DocumentWithCaptionMessage`) are unpacked:
  - `internal/delivery/whatsapp/event_handler.go` (incoming message classification, `hasPayload` check, `showMessage`, context info extraction)
  - `internal/delivery/whatsapp/history_sync.go` (history import classification & metadata extraction)
  - `internal/infrastructure/whatsapp/historical_media.go` (on-demand historical media download)
  - `internal/infrastructure/whatsapp/client.go` (media download & `ContextInfo` helpers)
- **Dual media download:** When handling a `StickerMessage`:
  - Download the `.webp` sticker payload as today (`sticker_<ts>_<sender>.webp`).
  - If `sticker.GetAudioMessage() != nil`, download the attached `AudioMessage` via `w.client.Download(ctx, audioMsg)` and save it alongside local media / object storage (e.g., `sticker_audio_<ts>_<sender>.ogg`, respecting `audioMsg.GetMimetype()`).
  - Extract `audioDuration` from `audioMsg.GetSeconds()`.
  - Ensure historical media downloader (`historical_media.go`) also downloads both the sticker image and attached audio if present.

### 1.3 Persistence & API / WebSocket Contract

- **Messages storage (`internal/domain/repository/message_store.go`):**
  - Store `stickerAudioUrl` (string, relative `/media/...` or object-storage URL) and `stickerAudioDuration` (uint32, seconds) inside the existing `extra_meta` JSON column on `messages` (avoiding disruptive schema changes to `messages` and keeping `internal/infrastructure/backup/merge.go` compatible).
  - Expose `audioUrl` (optional string) and `audioDuration` (optional number) on serialized message DTOs returned by HTTP endpoints and pushed over WebSocket events.
- **Client DTOs:**
  - `desktop-gpui/crates/backend-client/src/dto/message.rs`: Add `#[serde(default, rename = "audioUrl")] pub audio_url: Option<String>` and `audio_duration: Option<u32>`.
  - `web/src/lib/api.ts` & `web/src/stores/chatStore.ts`: Add optional `audioUrl?: string` and `audioDuration?: number` to the message type.

### 1.4 Client UX — 1:1 Parity (`desktop-gpui/` & `web/`)

- **No autoplay:** Match official WhatsApp behavior — audio stickers never autoplay on arrival or scroll.
- **Visual indicator:** When `audio_url` / `audioUrl` is present on a sticker message:
  - Render a compact speaker/sound badge in the corner of the 160x160 sticker frame (using monochrome `lucide-react` / GPUI icons, no emojis).
  - Reflect active playback state (e.g., speaker-playing icon / subtle active ring while playing).
- **Tap behavior:**
  - **Regular sticker (`audioUrl` absent):** Keep current behavior — left-click opens the full-screen image viewer (`open_preview` in `desktop-gpui/crates/app/src/views/chat/conversation/message_bubble.rs`; `onImageClick` in `web/src/pages/chat/ChatMessageItem.tsx`).
  - **Audio sticker (`audioUrl` present):** Left-click toggles audio play/stop. Playing a new audio sticker (or voice note) automatically stops any currently playing audio so only one clip plays at a time.
  - Viewing full-screen / saving / favoriting remains accessible from the sticker context menu (`desktop-gpui/crates/app/src/views/chat/messages/context_menu.rs` and `web/src/pages/chat/ChatMessageItem.tsx`).
- **Audio playback pipeline:**
  - **Web (`web/`):** Reuse the shared audio playback controller / HTML5 `<audio>` mechanism used by `WAAudioPlayer.tsx` so play/stop coordination with voice notes works cleanly.
  - **GPUI (`desktop-gpui/`):** Reuse the existing audio playback backend/state (`views/chat/state/media.rs`) so sticker audio playback stops cleanly on chat switch, window close, or starting another audio item.
- **Parity doc:** Update `docs/PARITY.md` with the audio sticker row covering both `desktop-gpui/` and `web/`.

## Phase 2: Favorites, Forwarding, and Backup

- **Favorite stickers schema (`internal/domain/repository/message_store.go`):**
  - Run an idempotent migration: `ALTER TABLE favorite_stickers ADD COLUMN audio_url TEXT DEFAULT ''`.
  - Update `SaveFavoriteSticker` / `GetFavoriteStickers` and backup merge (`internal/infrastructure/backup/merge.go`) to preserve `audio_url`.
- **Sticker picker & sending saved audio stickers:**
  - `desktop-gpui/crates/backend-client/src/dto/contact.rs` & `web/src/pages/chat/ChatStickerPickerPopover.tsx`: Display a small sound badge on favorite stickers that carry `audioUrl`.
  - Pass `audioUrl` through `/stickers/favorite` and `/send-sticker` so favoriting and resending a received audio sticker preserves its audio track.
- **Forwarding:**
  - When forwarding a stored audio sticker (via `fwd_proto` or media re-upload), preserve both the `StickerMessage` and its nested `AudioMessage` (wrapped in `AudioStickerMessage` if required by WhatsApp servers).

## Phase 3: Create & Send Custom Audio Stickers (Deferred / Experimental)

Hold implementation until WhatsApp's cross-platform (Android, iOS, Web) audio sticker send format stabilizes:

- **Conversion pipeline:** Reuse bundled `bin/ffmpeg` to convert a short uploaded video (or image + audio file) into:
  1. Animated/static `.webp` (512x512, within WhatsApp sticker size limits)
  2. Audio track encoded as `.ogg` (Opus, `audio/ogg; codecs=opus`)
- **Upload & send (`internal/infrastructure/whatsapp/client.go`):**
  - Upload `.webp` with `whatsmeow.MediaImage` and `.ogg` with `whatsmeow.MediaAudio`.
  - Construct `waProto.StickerMessage` with `Audio: &waProto.StickerMessage_AudioMessage{AudioMessage: ...}` wrapped in `AudioStickerMessage` (`FutureProofMessage`) as verified against live WhatsApp clients.
- **UI / Bot integration:** Optionally expose a sticker creator option in both `web/` and `desktop-gpui/` (1:1 parity), plus Lua converter support detailed below.

### 3.1 Lua Converter Integration (`!sticker audio`)

#### Runtime & API Additions (`internal/infrastructure/lua/lua_service.go`, `database/docs/api-reference.md`)

- **Audio media detection:** Include `"audio"`, `"ptt"`, and `"voice"` in `isMedia` inside `runScript` so audio/voice-note messages set `msg.is_media = true`.
- **Quoted media support (optional convenience):** Expose `msg.quoted` (`id`, `type`, `is_media`) and `download_quoted_media(filename)` so users can also run `!sticker audio` as a reply to an existing visual message.
- **Audio sticker send API:** Extend `send_sticker(target, webp_path, [audio_path])` with an optional 3rd argument for the `.ogg` Opus audio path (keeping 2-argument calls backward-compatible for standard stickers). Update `database/docs/api-reference.md` to document the new parameter and audio `msg.type` values.

#### Command Interface & Redis State Flow

- **Command:** `!sticker audio [--audio-source=external|video]`
  - Default: `--audio-source=external`.
- **Mode 1 — `--audio-source=video` (single-step):**
  1. Download the attached (or quoted) video via `download_media`.
  2. Probe with `ffprobe_json` to confirm an audio stream exists (`-select_streams a`); if absent, reply with a short error.
  3. Convert visual to 512x512 animated `.webp` via `ffmpeg` and attach EXIF metadata via `whatsapp_exif` + `webpmux`.
  4. Extract and transcode the audio track to `.ogg` Opus (`-vn -c:a libopus -b:a 64k -ac 1 -ar 48000`, clamped to sticker duration with `-t`).
  5. Send via `send_sticker(msg.chat_id, webp_path, ogg_path)` and clean up temporary files.
- **Mode 2 — `--audio-source=external` (default, 2-step with Redis state):**
  1. Download and convert the visual (image, GIF, video, or existing sticker) to `.webp` (512x512 + EXIF) and save it to bot storage.
  2. Persist pending state in Redis via `redis_set(key, json_encode(state), ttl)` using key `sticker_audio:<chat_id>:<sender>` and a short TTL (e.g., `180` seconds), storing `{ webp_path, created_at }`.
  3. Reply prompting the user to send an audio file, voice note, or audio link (and support `!cancel` to clear the state).
  4. On the user's next message in the same chat, check `redis_exists("sticker_audio:<chat_id>:<sender>")`:
     - If the message is an audio/voice note (`audio`, `ptt`, `voice`): fetch via `download_media`.
     - If the message contains an audio URL: download via `fetch_to_file` (direct audio URL) or `yt_dlp` (supported platforms).
     - Transcode the audio to `.ogg` Opus via `ffmpeg`, send via `send_sticker(msg.chat_id, state.webp_path, ogg_path)`, call `redis_del(key)`, and remove temporary files.

## Optional Follow-up: Terminal Client (`desktop-cli/`)

Per `docs/PARITY.md`, `desktop-cli/` is exempt from 1:1 parity, but once Phase 1 lands:
- Show a `[Sound Sticker]` tag or small audio indicator next to sticker thumbnails in `desktop-cli/src/stickers.rs`.

## Verification Plan

- **Go Backend:**
  - Unit tests for unwrapping `AudioStickerMessage` -> `StickerMessage` + `AudioMessage` in `event_handler` and `history_sync`.
  - Unit tests for `message_store` `extra_meta` round-trip (`audioUrl`, `audioDuration`) and `favorite_stickers` migration.
  - Run `go build ./... && go test ./internal/...`.
- **Web Client:**
  - Run `cd web && npx tsc -b` and verify tap-to-play, stop-on-other-play, and non-audio sticker lightbox behavior in browser.
- **Desktop GPUI:**
  - Per `AGENTS.md`, do **not** run heavy Cargo builds/tests locally; validate via CI dispatch: `gh workflow run "Desktop GPUI" --ref develop`.
  - Verify 1:1 visual and behavioral parity against `web/` and update `docs/PARITY.md` in the same commit.

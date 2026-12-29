# Muse ("hatch") Metadata Channel

Reference for WhatsApp's Muse metadata channel, derived from WhatsApp Web's public scripts on 2026-12-29 and verified against live events where marked **LIVE**. Treat unverified sections as evolving and handle malformed/unknown payloads tolerantly.

## Transport

- Container: `protocolMessage.type = AI_METADATA_OPERATION` with `aiMetadataOperation.hatchMetadataSync = { data, requestID, timestampMS }`.
- `data` is UTF-8 JSON with `version: 1`.
- Event (**LIVE**):
  ```json
  {"version":1,"type":"event","payload":{"event":"<name>","seq":1,"ts_ms":123,"payload":{...}}}
  ```
- Request:
  ```json
  {"version":1,"type":"req","payload":{"method":"...","params":{...}}}
  ```
- Response:
  ```json
  {"version":1,"type":"res","status":"ok","payload":{"method":"channel.bootstrap","body":{"accepted":["agent.status","identity.updated"]}}}
  ```
  or on error:
  ```json
  {"version":1,"type":"res","status":"error","payload":{"method":"channel.bootstrap","error_code":"...","error_message":"..."}}
  ```
  `status` lives on the envelope (`"ok"` or `"error"`). `body_encoding` (gzip+base64, only sent if a request offers `accepts_encoding`) lives inside `payload`, not on the envelope. Error fields (`error_code`, `error_message`) may appear in `payload` or `payload.body`. WA-Bot accepts a bootstrap response only when `status == "ok"`, `payload.method == "channel.bootstrap"`, `payload.body_encoding` is empty, and `body.accepted` contains both requested sections. Never log `error_message`.
- Sender check: WhatsApp Web rejects hatch metadata events unless the chat is the Muse JID (`UNEXPECTED_SENDER`). Accept `event` and `res` only when `!IsGroup`, `!IsFromMe`, and both `Chat` and `Sender` (without device) equal `types.MuseJID`.
- Deduplication: last-write-wins per `(bot_jid, event_name)`. Drop an event when `ts_ms < last_ts_ms` or `ts_ms == last_ts_ms && seq <= last_seq`. WhatsApp Web exempts `agent.status`, `hitl.approval_record`, `identity.updated`, and `notification`.

## `agent.status` (**LIVE**)

Payload fields: `activity_code`, `activity_text`, optional `activity_emoji`, `agent_id`, `is_thread`, `session_id`, optional `message_id`.

- Live codes: `working`, `responding`, `online`.
- Additional known codes (display `activity_text` for any non-empty code without dropping them): `composing`, `compacting`, `waiting_for_subagents`, `making_something`, `needs_approval`, `out_of_credits`.
- `needs_approval` must **not** count as typing (the backend stops synthetic typing dots when it arrives while keeping `activity_text` visible).
- Clear status when `activity_code` is missing, equals `online`, or `activity_text` is empty.
- Otherwise show `[emoji ]text`, expiring after 5 minutes without an update.
- Observed timing: `working` updates -> `responding` -> first answer message -> `MESSAGE_EDIT` chunks ~0.25 s apart -> `online` -> final edit. **`online` can arrive before the last text edits**, so never treat `online` as the end of an answer.
- Never log `activity_text`, `activity_emoji`, names, or URLs.

## `identity.updated` (**LIVE**)

Payload fields: `name`, `avatar.secure_image`, `avatar.secure_video_variants[] { variant, media }`.

- Media fields: `media_type` (`image`|`video`), `direct_path`, `media_key_b64`, `file_enc_sha256_b64`, `file_sha256_b64`, optional `mime_type` (image default `image/webp`), `file_length`, `sidecar_b64`, `url` (accept only `https://*.whatsapp.net/`).
- Images are standard encrypted WhatsApp media (`whatsmeow.MediaImage`).
- Ignore payloads with no name, no `secure_image`, and no video variants. A blank name falls back to the default name.
- Video variants are currently ignored.

## `channel.bootstrap` (**LIVE**)

Request payload sent to `types.MuseJID` as a hidden `AI_METADATA_OPERATION` with a new UUID `requestID` and a 32-byte `MessageContextInfo.MessageSecret`:

```json
{"version":1,"type":"req","payload":{"method":"channel.bootstrap","params":{"sections":["agent.status","identity.updated","hitl.snapshot"]}}}
```

- Ack body is `{"accepted":[sections]}`; state arrives via the events above.
- If `hitl.snapshot` is omitted from `accepted`, log it but do not treat bootstrap as failed when `agent.status` and `identity.updated` were accepted.
- Send only when the account has a Muse chat, after connecting and when the Muse chat is opened.
- Rate limit: at most once per 5 minutes after an ack, 5-minute pending timeout, and exponential backoff after failures. One cooldown-bypassing snapshot refresh is allowed per approval decision on timeout or `message_revision_conflict`.
- Never persist as a message/preview/history and never start the synthetic typing wait.

## `hitl.approval_record` / `hitl.approval.decide` (not yet seen live)

Read from WhatsApp Web's scripts on 2026-12-29; NOT yet observed live. Decode tolerantly and keep approvals strictly in memory per account (never write approval content to SQLite or forward to automation).

- Event `hitl.approval_record` (exempt from last-write-wins):
  - Payload contains `lifecycle`, `secure_media`, and the record under `record`, else `approval_record`, else `approval`, else the payload itself.
  - Record fields: `approval_id` (required), `decision`, `status`, `is_exclusive`, `scope.thread_id`, `requested_at_ms`, `request_expires_at_ms`, `editable_message_available`, `message_revision`, `footer`.
  - Options: `decision_options[] { kind, label_text, label: { scope } }`. Kinds: `allow_once`, `allow_session`, `allow_today`, `allow_always`, `auto_allow`, `deny`, `deny_always`.
  - Payload types: `connector`, `network`, `device`, `browser_action`, `outgoing_media`, `browser_task_confirmation`, `purchase_preapproval`, `browser_checkout`, `stripe_link_checkout`, `shopify_checkout`, `reservation_checkout`, `flight_checkout`, `delivery_checkout`.
  - `display.request_preview_document`: `version` 1..3, `truncated`, `blocks[]` (`fields`, `text`, `list`, `links`, `attachments`), capped at 16 KiB, 8 blocks, 32 items.
- Decide request:
  ```json
  {"version":1,"type":"req","payload":{"method":"hitl.approval.decide","params":{"approval_id":"...","decision":"...","always_scope":"...","expected_message_revision":0}}}
  ```
  - Success: `res` with matching `requestID`, envelope `status: "ok"`, `payload.method: "hitl.approval.decide"`.
  - `error_code: "message_revision_conflict"` means the content changed; refresh one snapshot.
  - Never auto-resend a decision. Never log question text, details, previews, approval IDs, URLs, or `error_message`.

## Default Name and Photo (A/B prop `26190`, **LIVE**)

- Prop `26190` (`ai_hatch_integration_bot_profile`): JSON string `{"name":"...","profile_thumb":"https://..."}`.
- Prop `26189` (`ai_hatch_integration_enabled`): bool.
- Fallback name is `"Muse"`. `profile_thumb` is accepted only on `https://*.whatsapp.net/`.
- Query: `<iq type="get" xmlns="abt" to="s.whatsapp.net"><props protocol="1"/></iq>` (optional `hash`, `refresh_id`).
- Response layout (**LIVE**): `iq > props > prop` with attributes `config_code` and `config_value`. Log only node names, attribute names, and whether code `26190` is present (never other prop values).
- The normal WhatsApp profile picture query for `types.MuseJID` returns `ErrProfilePictureNotSet` (**LIVE**).

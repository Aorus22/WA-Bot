# gpui / web parity

The desktop app (`desktop-gpui/`) and the web app (`web/`) are two clients of the
same Go backend. **They must behave the same.** A change to one needs the matching
change in the other, in the same commit or the same PR.

## The rule

- A feature, setting, label, default or behavior that exists in one client exists in
  the other, with the same wording and the same options.
- Backend changes (`internal/`, `cmd/`) reach both clients: check that both still
  work, and that both read any new field or endpoint.
- A bug fix counts too. If the bug is in logic both clients share (a tick, an unread
  count, a typing line), look for the same bug in the other one.
- Layout may follow each toolkit (a dropdown is a `Select` in the web and a popover in
  gpui), but the information, options and order stay the same.

## Checklist before you commit

1. Which client did I touch? Open the equivalent screen in the other one.
2. New or changed setting key? Both settings pages read and write it.
3. New endpoint or WebSocket event? Both clients handle it (`backend-client` for gpui,
   `web/src/lib/api.ts` and `ws-bus` for the web).
4. Copy: same title, same hint text, same button labels.
5. Update the table below if you add a feature or an intentional difference.

## Where the same thing lives

gpui paths are relative to `desktop-gpui/crates/`; see "Crates" in
[`GPUI-COMPONENTS.md`](GPUI-COMPONENTS.md) for what each crate holds.

| Feature | gpui | web |
| --- | --- | --- |
| Settings page | `view-settings/src/` | `src/pages/settings/SettingsPage.tsx` |
| Chat history and media rows | `view-settings/src/history.rs`, `history_media.rs` | `SettingsPage.tsx`, `HistoryMediaSection.tsx` |
| Backup (back up now, per-backup Restore that merges: adds only what is missing, replaces nothing) | `view-settings/src/backup.rs` | `BackupSection.tsx` |
| AI provider | `view-settings/src/ai.rs` | `SettingsPage.tsx` (AI) |
| Theme picker | `settings.rs` (modal) | `SettingsPage.tsx` (dialog) |
| WinUI / Fluent style | `core/src/theme/shape.rs` (`WINUI`), `SurfaceTokens::apply_fluent` in `core/src/theme/surface.rs`, setting `winui_style` | `--winui-*` vars and `:root[data-style="winui"]` rules in `index.css`, key `wa-bot-winui-style` |
| GTK style (shape tokens) | `core/src/theme/shape.rs`, `ThemeManager::apply_gtk_style`, setting `gtk_style` | `--shape-*` vars in `index.css`, `data-style="adwaita"` set by `AppThemeProvider.tsx`, key `wa-bot-gtk-style` |
| Typing indicator | `state/src/chat.rs`, `chat_list.rs`, `conversation/typing.rs` | `stores/typingStore.ts`, `ChatSidebar.tsx`, `ChatArea.tsx` |
| Calls page | `app/src/views/calls/mod.rs` | `src/pages/calls/CallHistoryPage.tsx` |
| Message ticks | `state/src/chat.rs` (`MessageStatus`), `message_bubble.rs` | chat store, message bubble |
| Unread and read receipts | `chat_actions.rs`, `data/loading.rs` | `ChatSidebar.tsx` |
| Audio stickers (sound badge, tap-to-play, single-active audio, favorite/recent badge & resend) | `conversation/message_bubble.rs`, `media/sticker_audio.rs`, `composer/attach_panel.rs`, `composer/send.rs` | `ChatMessageItem.tsx`, `ChatStickerPickerPopover.tsx`, `ChatArea.tsx` |
| Communities (list grouping, community info, create, add / create / remove groups, members) | `view-chat/src/community.rs`, `dialogs/community.rs`, `sidebar/chat_list.rs`, setting `collapsed_communities` | `pages/chat/communityList.ts`, `CommunityPanels.tsx`, `ChatSidebar.tsx` |
| Group settings (name, description, photo, permissions, invite link, join requests, member roles) | `view-chat/src/group_settings.rs`, `sheets/info_main.rs` | `GroupPanels.tsx`, `ChatInfoSheetModal.tsx` |
| Meta AI / Muse rich responses (ordered markdown, code, table, LaTeX, local images, on-demand Muse audio, sources without favicons, streaming status; hides calls and disappearing timer via backend `chat.bot` (`"muse"` / `"meta_ai"` / `"other"`), zero bot JIDs in clients) | `view-chat/src/conversation/ai_bubble.rs`, `chat_header.rs`, `header_menu.rs`, `sheets/info_main.rs` | `pages/chat/AIResponseBubble.tsx`, `aiReveal.ts`, `renderMd.tsx`, `ChatArea.tsx`, `ChatInfoSheetModal.tsx` |
| Muse identity, setting (`muse_custom_identity`), neutral glyph fallback, and floating Muse / Meta AI shortcut buttons (`GET /api/bots`, `bots_changed`, `bot_status`, zero bot JIDs in clients) | `view-chat/src/sidebar/chat_list.rs`, `view-chat/src/helpers.rs`, `view-settings/src/ui.rs`, `state/src/chat.rs` | `pages/chat/ChatSidebar.tsx`, `ChatArea.tsx`, `ChatInfoSheetModal.tsx`, `pages/settings/SettingsPage.tsx`, `stores/typingStore.ts` |
| Muse human-in-the-loop approvals (`GET /api/approvals`, `POST /api/approvals/{id}/decide`, `bot_approval`, strictly in memory per account, deny-only guard, 500 ms click guard, plain text only, `"Approval needed"` preview/dot/notification) | `backend-client/src/dto/approval.rs`, `state/src/chat.rs`, `platform/src/notifications/mod.rs`, `view-chat/src/conversation/approval_card.rs`, `view-chat/src/sidebar/chat_list.rs` | `src/lib/api.ts`, `stores/chatStore.ts`, `contexts/AuthContext.tsx`, `pages/chat/ApprovalCard.tsx`, `pages/chat/approvalHelpers.ts`, `pages/chat/ChatArea.tsx`, `pages/chat/ChatSidebar.tsx` |
| Muse floating header and dedicated info screen (only `chat.bot === "muse"`; Meta AI, normal chats, and groups keep the standard header and info sheet) | `view-chat/src/conversation/muse_header.rs`, `view-chat/src/sheets/muse_info.rs`, `view-chat/src/conversation/pane.rs`, `view-chat/src/conversation/message_list.rs`, `view-chat/src/conversation/message_row.rs`, `view-chat/src/conversation/scroll.rs` | `pages/chat/museProfile.ts`, `pages/chat/MuseHeader.tsx`, `pages/chat/MuseInfoSheet.tsx`, `pages/chat/ChatArea.tsx`, `pages/chat/ChatInfoSheetModal.tsx` |
| Group inline `@Meta AI` mention (backend `group.mentionBots`, text-only inline invocation via `InlineBotJID`) | `view-chat/src/composer/input.rs`, `composer/composer_bar.rs`, `helpers.rs` | `pages/chat/ChatArea.tsx`, `ChatMessageItem.tsx` |
| API client | `backend-client/src/client.rs`, `dto/` | `src/lib/api.ts` |

## Intentional differences

These exist because of the platform, not by accident. Keep this list short.

| Difference | Why |
| --- | --- |
| Window transparency, backdrop blur, interface and chat text size, chat layout | A native window has them; a browser tab does not. |
| Window controls (minimize, maximize, close) sit in the chat headers, after a separator, and the empty header space drags the window, in sheet headers (contact/group info, starred, search, message info), the image and video viewers and the attachment preview too | The web page has no window of its own. The title bar row is gone on the chat page; other pages keep it. |
| When the window is too narrow for the rail, the list and a 560 px conversation, `Auto` layout shows the chat list and the conversation as separate pages | Lets the window be tiled to half of a small screen. The web follows its own breakpoints. |
| OS notifications, autostart, resident daemon | Desktop only. |
| In-app updater, beta channel | The web is served, not installed. Beta builds hide the update buttons. |
| Backup folder: native folder picker (gpui), typed absolute path (web) | A browser cannot return an absolute path. Both talk to `/api/backup/*`. |
| Community info: modal (gpui), side sheet (web) | gpui docks drawers to an open conversation; a community has none. |
| Removing a member or a community group: second click (gpui), `window.confirm` (web). Member actions: click the row (gpui), hover it (web) | Each toolkit's own pattern, as with "Exit group". |
| Settings layout details (popover vs `Select`, modal vs dialog) | Each toolkit's own control. |

## Terminal client (`desktop-cli/`)

A third, smaller client: a ratatui chat view (sidebar and conversation) that reuses
`desktop-gpui/crates/backend-client`. It is **not** a full mirror and is exempt from the
1:1 rule for now. It shows chats, text and media tags, reactions, ticks, day pills,
typing lines, unread badges, and can send text and mark a chat read. Pictures: image,
sticker and video-preview thumbnails in bubbles, profile photos in the chat list (initial
tile until loaded or when there is none), and a full-screen viewer (`o` or click, `h/l`
to step through the chat's pictures). Needs a terminal with kitty, sixel or iTerm2
graphics for sharp images; others get a half-block approximation (`--images` picks the
mode, `--images off` turns pictures off). Videos show their preview only, no playback.
Colours follow the terminal theme by default: `--theme auto` asks for the background
colour (OSC 11), leaves it unpainted, and takes the accents from the terminal's own
ANSI palette; a terminal that does not answer, or piped output, keeps Tokyo Night.
`--theme dark|light|tokyo|catppuccin|gruvbox|nord` pins a palette, and every palette
draws text on a filled accent (pill, badge, avatar tile) in a colour that contrasts
with that accent, never in the canvas colour.
Context menus (right-click, or `J`/`K` then `.` on a message, `.` on a chat) carry the same
items as gpui: reply, react, message info, forward, pin, star, copy, copy image, add to
favourites, edit, delete (for me / for everyone); and for chats: mark as read, archive, mute,
pin, exit group. The info and search sheets are a right-hand drawer like gpui and the web
(`I`, `f`, or the header buttons). `Ctrl-v` pastes a picture from the clipboard (or a dropped
file path) into a preview box with a caption; nothing is sent until Enter.
The "+" button beside the message field (or `+` / `A`) opens the same attach menu as gpui:
sticker, photo / video, document, audio, GIF, poll, location, contact, and paste picture.
Files are chosen in a small in-terminal browser (mouse or keyboard, `~` home, `.` hidden);
the sticker picker has Recent and Favourites tabs and a click sends. Every attachment goes
through a box with Send / Cancel buttons (a caption for everything but audio).
Text is picked by dragging over it (the terminal's own selection is off while the mouse
is captured); it stays highlighted and `Ctrl+Shift+C` (or `Ctrl+C`, or `y`) copies it. Web addresses (`http://`, `https://`, `www.`) are
underlined and open in the browser on click. A reply's quoted line goes to the original
message when clicked (it is fetched when not loaded). Forward lists every chat and has a
search field: typing narrows the list.
Still missing against gpui/web: communities, multi-select, starred sheet, group editing, settings, calls,
statuses, channels, the emoji picker, voice recording, and playing or saving received
audio, video and documents. It does not start the backend; it reads `~/.wa-bot/run/core.json`.
Wording that is shared (day pills, typing line, "Mark as read" semantics, read receipts
off means opening a chat does not clear unread) must stay the same as the other clients.

## Behavior both clients share

- Only the avatar and name in a conversation header open the info sheet. The rest of
  the header does nothing. In gpui, pressing and dragging that block moves the window,
  so a narrow window can still be moved.
- Read receipts off: opening a chat does not clear its unread state, anywhere. Only an
  explicit "Mark as read" (`POST /chats/{id}/read?explicit=1`) does.
- Typing indicators need the account online. Opening any chat, group or private, calls
  `presence-subscribe`. While waiting for Muse or Meta AI to reply (to a bot DM, an inline
  `@Meta AI` group mention, or a reply to a bot in a group), the backend sends synthetic
  `chat_presence` (`composing`, renewed every 4s, up to 120s) and stops with `paused` as
  soon as the bot's reply or placeholder `"Thinking..."` bubble arrives (reactions do not
  stop it; real bot `<chatstate>` takes priority).
- The Muse chat (identified only by `chat.bot === "muse"`, never by a hardcoded JID) uses a floating profile header (~176 px tall with a vertical fade to transparent into the visible opaque chat/window background, or messages clipped strictly below the header when the background is transparent; centered 88 px round photo with 1 px outline, overlapping rounded pill showing name and optional live status line, left nav pill matching the normal header — back in narrow/pages mode, Hide/Show chats in gpui wide mode — and search/menu pill on the right clearing window controls, click/scroll passthrough on empty space on web and in the fading strip on desktop (empty solid Muse header space moves the window on desktop), `"{name}, profile"` / `"{name}, profile, {status}"` label, matching message list top inset, sticky date pill at `154 px` = `142 + 12 px` or `162 px` with floating panels, and a 64 px compact layout with `68 px` inset / `76 px` sticky date when pane height `< 420 px` or in gpui when conversation pane width `< 2 * side_guard + 120 px`, dropping only the name if even compact photo + name would not fit). Selection mode replaces the header, pinned banners sit above it, and approval cards stay pinned above the composer. Meta AI, normal chats, and groups keep the standard header and info screen. The floating sticky date pill is opaque in every design (light and dark).
- In-app toasts sit top-center and follow the active design (Default: popover card with `radius_lg`; Adwaita/GTK: `#505053` grey pill with white text and no shadow; WinUI: Fluent flyout popover with 8 px radius, flyout stroke, and shadow; Tahoe in gpui: opaque glass pill capped at 20 px radius with rim border and shadow). In gpui, toasts clear the chat header bottom by 8 px and reserve an inline 24 px close (X) button shown on hover or keyboard focus; web's sonner toast has no close (X) button.
- Opening the Muse photo or name opens the dedicated `"Muse info"` screen built from modular sections: centered 112 px photo (click opens the image viewer when a photo exists), name, live status (hidden when empty), the `"Show Muse's custom name and photo"` switch (`muse_custom_identity`, same state/setting as Settings), `"Library"` (existing Media/Docs/Links views with a 4-thumbnail strip), and existing applicable rows (`Search`, `Starred messages`, `Notifications`, `Pin chat`, `Archive chat`). Phone number, common groups, business info, encryption code, save contact, disappearing messages, and unsupported/future rows are omitted.
- Known Muse `agent.status` codes (`working`, `responding`, `composing`, `compacting`, `waiting_for_subagents`, `making_something`, `needs_approval`, `out_of_credits`, `online`) display `activity_text` without dropping unknown codes; `needs_approval` does not count as typing (stops synthetic typing dots).
- Muse's live `agent.status` progress (`bot_status` WS event, `[emoji ]text`, 5-minute expiry)
  replaces `"typing…"` in the chat list and conversation header without flicker while
  keeping the typing dots visible until the first content arrives; `working` without a user
  send shows the status line with no dots, and `online` clears only the status line (never
  ending streamed text edits).
- Muse's custom name and photo come from `AI_METADATA_OPERATION` (`identity.updated`,
  requested via rate-limited `channel.bootstrap` for `agent.status` and `identity.updated`
  only, never stored as a message or triggering typing), with default name `"Muse"` and
  optional default photo from A/B prop `26190` (otherwise a neutral sparkles glyph). The
  shared setting `"Show Muse's custom name and photo"` (`muse_custom_identity`, default off)
  switches immediately across chat list, header, info sheet, group labels, reply quotes,
  search, forward list, notifications, and typing label; a saved address-book contact name
  keeps priority, and searching `"Muse"` still finds the chat when a custom name is shown.
- Muse HITL approvals (`hitl.approval_record` / `hitl.approval.decide` / `hitl.snapshot`) are kept strictly in memory per account (never stored in SQLite, never forwarded to webhooks, triggers, cron, commands, or automation). Both clients pin an approval card directly above the composer (`"1 of N"` prev/next when multiple), wrap full titles/questions (showing both `card_title` and `permission_question.text` when they differ), render plain text only (no markdown/HTML, no `icon_url` or remote images, full `https://` links shown as text only), show a scroll fade and `"Scroll to read more"` hint when content overflows, order buttons as one-time allow, other allows, neutral/unknown option kinds, then denies (destructive), replace `{assistant}` with the currently shown Muse name, guard clicks for 500 ms using a full-content guard key (excluding `state`/`error`/`decision`/`outcomeLabel`) and re-arm the guard timer on every swap, disable buttons while sending, ignore the HTTP POST body on success so `bot_approval` WS events drive state, show the deny-only note (`"This request can't be approved here because some details can't be shown. Open WhatsApp on your phone to approve it."`) when `denyOnly` is set, show pending records without options with `"Open WhatsApp on your phone to answer this request."`, reload `GET /api/approvals` on start and WS reconnect, show `"Approval needed"` in the chat list preview and a red dot on the floating Muse button while pending, and raise one `"Approval needed"` notification per approval ID (no approve button, muted/archived/focused respected, silent when `attentionMode` is `"background"`). Settled cards stay visible briefly (5 s) before auto-removal; expired cards auto-remove after 60 s and still accept late terminal records.
- Floating round Muse and Meta AI buttons sit over the bottom-right corner of the chat list
  when their respective chat exists (hidden during selection mode), driven entirely by
  `GET /api/bots`, with scroll clearance so the last chat row is never covered.
- Streaming AI answers reveal new text word by word (50 ms per step), capping lag to roughly
  one edit, flushing on final, never replaying already-shown text, closing unclosed markdown
  fences/inline markers while partial, respecting reduced motion, showing finished/history
  messages immediately, and following the bottom only when the reader is already at the bottom.
- Day separators ('TODAY', '28 SEPTEMBER 2026') are small content-sized pills; digits are tabular so dates of one length match.
- Day separators ('TODAY', '28 SEPTEMBER 2026') are pills of one fixed width.
- The window controls sit over the top right corner of the chat page in gpui, so anything
  full-width up there (image viewer, video viewer, sheet headers) leaves `controls_room` free.
- Call history rows show the contact's name and profile picture (the backend adds
  `peer_id` and `peer_name`), and no total count.
- Groups of a community sit under one heading in the chat list, at the place of the group
  with the newest message, "Announcements" first. Pinned chats, search results and the
  archive stay flat; there a group shows its community's name above its own.
- Where only admins can send, other members see "Only admins can send messages." instead of
  the composer. In an announcement group a reply opens the composer for a text comment
  (the backend sends it as an encrypted comment).
- Announcement groups have no invite link, permission switches, "Add members" or leave action;
  those belong to the community.
- Progress bars show only while something runs; afterwards one summary line.
- Touchpad scrolling coasts after the fingers lift. On web the browser does this; in gpui on
  Wayland it comes from `desktop-gpui/vendor/gpui_platform_linux` (see its `PATCHES.md`),
  because GPUI has no touchpad momentum on Linux. X11 still stops at once. In gpui, zoom in
  the image viewer ignores momentum.
- Inline code in markdown and formatted messages uses `bg-primary/10`, a `1px` `border-primary/20` border, `4px` corner radius, and inherited text color (so it stays legible across all dark and light presets and both incoming and outgoing bubbles; `primary` / `primary-foreground` failed contrast on most presets). gpui binds the bundled `JetBrains Mono` as `mono_font_family` so inline code boxes match real cap height. The documentation page keeps its borderless transparent inline code look.

## Shape and surface tokens (GTK style)

The "GTK style" switch is a visual layer, not a colour theme: it preserves the active
palette while applying Adwaita shapes, controls, surfaces, typography, and motion. With
the switch off, both clients retain their existing styling.

- gpui: add shape values to `ShapeTokens` (`theme/shape.rs`) with `DEFAULT` and `ADWAITA`
  values, and read them via `cx.shape()`. Toggle groups use a 9px container, 6px selected
  segment and palette-aware raised selection in Adwaita mode. Boxed-list row height,
  padding, separator, flat corners and overlay scrims are also tokens. Text roles are
  `cx.shape().typography`.
  Palette-derived surfaces live in `SurfaceTokens` (`theme/surface.rs`) and are read
  with `cx.surface()`; this includes the pinned-banner color, applied only when Adwaita
  is enabled. Desktop (GTK) palette overrides are used only when that preset is active.
  `gpui-component` widget overrides are gated by `Theme::adwaita` and documented
  in `desktop-gpui/vendor/gpui-component/PATCHES.md`.
- web: `--shape-*`, `--adw-*` (including `--adw-pinned-banner`), and `--adw-title-*`
  variables live in `web/src/index.css`; the shared `BoxedList` component (`components/ui/boxed-list.tsx`)
  provides boxed rows for call history, backup history, group members and message lists.
  Adwaita overrides are scoped to
  `:root[data-style="adwaita"]`.
  `AppThemeProvider` sets that attribute from the shared `wa-bot-gtk-style` setting and
  tracks window focus.

Use a token instead of a literal radius, surface colour, or control/header height in a
view. Adwaita reference values include 9px control radii, 12px cards and message bubbles,
15px popovers/windows, 34px controls, and a 46px headerbar. They are based on
`ricewind012/discord-gnome-theme` (`libadwaita-other.scss`, `controls.scss`).

## WinUI / Fluent style

The Fluent profile copies the Windows 11 WinUI templates: values come from
microsoft-ui-xaml (`Common_themeresources_any.xaml` and the per-control theme
resources), not from the active palette. Only the accent comes from the palette; the
surface and text colors are neutral. Both clients use the same values.

- Layers: the window, navigation pane and title bar are the base layer (`#202020` /
  `#f3f3f3`, no border). The content area is a sheet above it (`#282828` / `#f9f9f9`)
  with a 1px stroke on its left and top edges and an 8px top-left radius. Cards are a
  5% white (dark) / 70% white (light) overlay with a 1px stroke; flyouts `#2c2c2c` /
  `#fcfcfc`. Text is white / 90% black, secondary 77% / 62%.
- Controls: buttons 4px radius, padding 11/5, regular weight, fill 6% / 8% / 3% ink.
  Switch 40x20 with a 12px knob (outline when off). Checkbox and radio 20px. Slider
  4px track with an 18px thumb and a 12px accent dot. Text box 32px with a 2px accent
  line while focused. Scrollbar thumb 6px in gpui, 2px growing to 6px on web.
- Accent: darker shade on light, lighter shade on dark, with 90% / 80% on hover / press.
  gpui lightens the palette primary and picks black or white text by contrast; web uses
  the palette accent and its own on-accent color.
- Selected nav and list items: 3x16 accent pill on the leading edge, subtle fill.
- Settings: each row is its own card (68px minimum, 4px radius, 4px apart); section
  headings are 14px semibold sentence case. gpui renders this with `SettingsGroup`
  (`components/ui/card.rs`); sections that are one card (backup, history, update) stay
  one card.
- Flyouts and dialogs use the Fluent two-layer shadows; cards have none.
- Font: Segoe UI Variable on Windows, bundled Selawik (Microsoft's open Segoe UI
  stand-in, OFL) elsewhere. gpui bundles `assets/fonts/Selawik-*.ttf`; web serves
  `public/fonts/selawik-*.woff2`.
- gpui caption buttons are 46px wide with a `#c42b1c` close hover and no separator.

Intentional differences: Mica / acrylic blur is not implemented in either client. The
gpui button has one border color, so the brighter-top (dark) / darker-bottom (light)
control stroke is a web-only detail. gpui hover states do not animate, so the 167ms
transition is web-only. The navigation pane stays icon-only at 68px instead of WinUI's
labelled 320px pane.

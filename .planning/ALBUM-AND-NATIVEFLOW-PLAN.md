# WA-Bot: Album Message & Interactive NativeFlow (Backend, Lua, Web, GPUI)

Status: RENCANA (pondasi awal `SendButtons` `quick_reply` + ekstraksi button reply sudah ada di `main` commit `2c99a96`).
Cakupan: backend Go (`whatsmeow` + HTTP API + `MessageExtra`), Lua engine, Web frontend (`web/`), dan Desktop GPUI (`desktop-gpui/`).

## 1. Konteks & Latar Belakang

Di commit `2c99a96`, kita sudah membuktikan bahwa pengiriman `InteractiveMessage` + `NativeFlowMessage` (`quick_reply`) dengan tambahan XMPP node `<biz>` berhasil dirender dan diklik di WhatsApp (Android/iOS/Web) dari akun WA-Bot, dan balasannya (`TemplateButtonReplyMessage` / `ButtonsResponseMessage` / `InteractiveResponseMessage`) sudah diekstrak menjadi `messageText` di `internal/delivery/whatsapp/event_handler.go`.

Tahap ini memperluas dukungan pesan kaya di dalam chat menjadi lengkap untuk dua fitur utama:
1. **Media Album (`AlbumMessage`)**: mengirim & merender beberapa gambar/video sekaligus dalam satu bubble album.
2. **Interactive NativeFlow lengkap (selain `cta_call`)**:
   - `quick_reply` (balasan cepat, maks 10 tombol)
   - `cta_url` (buka tautan URL)
   - `cta_copy` (salin teks/kode ke clipboard)
   - `single_select` (menu list pilihan ber-section)
   - `carousel` (`CarouselMessage`: kartu geser horizontal dengan media + teks + tombol)

### Keputusan Desain
- [x] **Tanpa `cta_call`**: hanya dukung `quick_reply`, `cta_url`, `cta_copy`, `single_select`, dan `carousel`.
- [x] **API Eksplisit per Tipe (tanpa API generik `send_interactive` / `/interactive`)**:
  - Quick Reply (pertahankan): `send_buttons` → `POST /api/chats/{chatId}/buttons`
  - CTA URL: `send_cta_url` → `POST /api/chats/{chatId}/cta-url`
  - CTA Copy: `send_cta_copy` → `POST /api/chats/{chatId}/cta-copy`
  - Gabungan CTA (URL + Copy dalam 1 bubble, maks 3 tombol): `send_cta` → `POST /api/chats/{chatId}/cta`
  - List Menu (`single_select`): `send_list` → `POST /api/chats/{chatId}/list`
  - Carousel: `send_carousel` → `POST /api/chats/{chatId}/carousel`
  - Album Message: `send_album` → `POST /api/chats/{chatId}/album`
- [x] **Satu helper private bersama di `client.go`**: semua method kirim `InteractiveMessage` (`SendButtons`, `SendCTAURL`, `SendCTACopy`, `SendCTA`, `SendList`, `SendCarousel`) memakai 1 helper private bersama (`sendInteractiveMessage`) untuk `<biz>` node (`native_flow v="9" name="mixed"`), `InteractiveMessage`, dan `stampExpiration` agar tidak duplikat kode.
- [x] **Satu schema `MessageExtra`**: metadata `Album` dan `Interactive` disimpan terstruktur di `internal/domain/repository/message_store.go` (`MessageExtra`) dan di-broadcast lewat WebSocket, sehingga **Web** dan **GPUI** merender dari JSON yang sama tanpa parsing proto di client.
- [x] **Aturan protokol WhatsApp**:
  - Satu pesan `NativeFlowMessage` **tidak boleh mencampur** `quick_reply` dengan `cta_*` (`cta_url`/`cta_copy`). Validasi di backend & pisahkan lewat mode di UI composer.
  - Batas tombol: `quick_reply` maks 10, `cta_*` maks 3, `single_select` maks 10 row total, `carousel` 2–10 kartu.
  - Wajib menyertakan `<biz><interactive type="native_flow" v="1"><native_flow v="9" name="mixed"/></interactive></biz>` via `whatsmeow.SendRequestExtra{AdditionalNodes: &additional}`.
- [x] **Bangun GPUI tetap lewat CI** sesuai `AGENTS.md` (jangan jalankan `cargo build`/`cargo test` berat secara lokal jika tidak diminta).

---

## 2. Schema Data (`MessageExtra`)

Tambahkan field baru pada `MessageExtra` di `internal/domain/repository/message_store.go` (dan mirror struct-nya di Rust `desktop-gpui/` serta TypeScript `web/`):

```go
type AlbumItemMeta struct {
	MsgID     string `json:"msgId"`
	MediaURL  string `json:"mediaUrl"`
	MediaType string `json:"mediaType"` // "image" | "video"
	Thumbnail string `json:"thumbnail,omitempty"`
	Caption   string `json:"caption,omitempty"`
}

type AlbumMeta struct {
	Items []AlbumItemMeta `json:"items"`
}

type InteractiveButtonMeta struct {
	Type     string                   `json:"type"` // "quick_reply" | "cta_url" | "cta_copy" | "single_select"
	ID       string                   `json:"id,omitempty"`
	Text     string                   `json:"text"`
	URL      string                   `json:"url,omitempty"`
	CopyCode string                   `json:"copyCode,omitempty"`
	Sections []InteractiveSectionMeta `json:"sections,omitempty"` // untuk single_select
}

type InteractiveSectionMeta struct {
	Title string               `json:"title,omitempty"`
	Rows  []InteractiveRowMeta `json:"rows"`
}

type InteractiveRowMeta struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
}

type InteractiveCardMeta struct {
	HeaderMediaURL  string                  `json:"headerMediaUrl,omitempty"`
	HeaderMediaType string                  `json:"headerMediaType,omitempty"` // "image" | "video"
	Title           string                  `json:"title,omitempty"`
	Body            string                  `json:"body,omitempty"`
	Footer          string                  `json:"footer,omitempty"`
	Buttons         []InteractiveButtonMeta `json:"buttons"`
}

type InteractiveMeta struct {
	Kind            string                  `json:"kind"` // "buttons" | "list" | "carousel"
	HeaderTitle     string                  `json:"headerTitle,omitempty"`
	HeaderMediaURL  string                  `json:"headerMediaURL,omitempty"` // json: "headerMediaUrl,omitempty"
	HeaderMediaType string                  `json:"headerMediaType,omitempty"`
	Body            string                  `json:"body"`
	Footer          string                  `json:"footer,omitempty"`
	Buttons         []InteractiveButtonMeta `json:"buttons,omitempty"`
	Cards           []InteractiveCardMeta   `json:"cards,omitempty"`
}
```

Message `type` yang disimpan di tabel `messages`:
- `"album"` → dengan `extra.album`
- `"interactive"` → dengan `extra.interactive`

---

## 3. Tahap 1 — Backend Go (`whatsmeow` + Event Handler + HTTP API)

### 3.1 WhatsApp Client (`internal/infrastructure/whatsapp/client.go`)
1. **`SendAlbum(ctx, to, items []AlbumMediaInput, caption string, isAutomatic bool) (string, []AlbumItemResult, error)`**:
   - Validasi minimal 2 item (image/video). Jika hanya 1 item, fallback ke `SendImage`/`SendVideo`.
   - Kirim parent `waProto.AlbumMessage` (`ExpectedImageCount`, `ExpectedVideoCount`) untuk mendapatkan `parentMsgID` & `messageSecret`.
   - Upload dan kirim tiap child media (`ImageMessage` / `VideoMessage`, caption di item pertama jika ada) dengan `MessageContextInfo.MessageAssociation` (`AssociationType: MEDIA_ALBUM`, `ParentMessageKey` menunjuk ke `parentMsgID`).
2. **Helper private bersama `sendInteractiveMessage(ctx, to string, interactive *waProto.InteractiveMessage, isAutomatic bool) (string, error)`**:
   - Membungkus `waProto.Message{InteractiveMessage: interactive}`, memanggil `stampExpiration`, dan mengirim dengan `<biz><interactive type="native_flow" v="1"><native_flow v="9" name="mixed"/></interactive></biz>` via `SendRequestExtra{AdditionalNodes: &additional}`.
3. **Method publik eksplisit per tipe** (semuanya memanggil `sendInteractiveMessage`):
   - `SendButtons(ctx, to, body, footer string, buttons []QuickReplyButton, isAutomatic bool) (string, error)` (pertahankan)
   - `SendCTAURL(ctx, to, body, footer, displayText, url string, isAutomatic bool) (string, error)`
   - `SendCTACopy(ctx, to, body, footer, displayText, copyCode string, isAutomatic bool) (string, error)`
   - `SendCTA(ctx, to, body, footer string, buttons []CTAButton, isAutomatic bool) (string, error)` (gabung `cta_url` + `cta_copy`, maks 3 tombol)
   - `SendList(ctx, to, body, footer, buttonText string, sections []InteractiveSectionInput, isAutomatic bool) (string, error)` (`single_select`, maks 10 row total)
   - `SendCarousel(ctx, to, body, footer string, cards []InteractiveCardInput, isAutomatic bool) (string, error)` (2–10 kartu, masing-masing upload optional media header + body + tombol)

### 3.2 Incoming Message Handler (`internal/delivery/whatsapp/event_handler.go`)
- **Incoming `AlbumMessage`**: simpan row parent dengan `type = "album"`, lalu saat child media dengan `MessageAssociation` (`MEDIA_ALBUM`) masuk, append item ke `extra.album.items` pada parent row & broadcast update lewat WebSocket (tidak bikin bubble terpisah).
- **Incoming `InteractiveMessage`**: parse `NativeFlowMessage` (`quick_reply`, `cta_url`, `cta_copy`, `single_select`) dan `CarouselMessage` ke `extra.interactive`, simpan sebagai `type = "interactive"`.
- **Incoming reply (`single_select`)**: pastikan `extractButtonReplyText` juga membaca `selectedRowId` / `id` dari `NativeFlowResponseMessage.ParamsJSON` (sudah mendukung `id`, tambahkan cek `selectedRowId` jika perlu).

### 3.3 HTTP API (`internal/delivery/http/`)
- `POST /api/chats/{chatId}/album` — multipart atau JSON daftar URL/file storage + optional `caption`.
- `POST /api/chats/{chatId}/buttons` — JSON `SendButtonsRequest` (pertahankan).
- `POST /api/chats/{chatId}/cta-url` — JSON `SendCTAURLRequest`.
- `POST /api/chats/{chatId}/cta-copy` — JSON `SendCTACopyRequest`.
- `POST /api/chats/{chatId}/cta` — JSON `SendCTARequest` (gabung `cta_url` + `cta_copy`).
- `POST /api/chats/{chatId}/list` — JSON `SendListRequest`.
- `POST /api/chats/{chatId}/carousel` — JSON `SendCarouselRequest`.
- Simpan `MessageExtra` (`album` / `interactive`) lewat `mth.saveSentRow(...)` agar langsung muncul di Web & GPUI.

---

## 4. Tahap 2 — Expose ke Lua (`internal/infrastructure/lua/lua_service.go`)

Tambahkan fungsi global Lua eksplisit (plus mock-nya di `TestScript` dan dokumentasi di `internal/delivery/http/handlers/docs/api-reference.md`):

1. **`send_album(target, items [, caption])`**
2. **`send_cta_url(target, body, display_text, url [, footer])`**
3. **`send_cta_copy(target, body, display_text, copy_code [, footer])`**
4. **`send_cta(target, body, buttons [, footer])`** — tabel `buttons` berisi `{ { type = "cta_url", text = "...", url = "..." }, { type = "cta_copy", text = "...", copy_code = "..." } }`
5. **`send_list(target, body, button_text, sections [, footer])`** — `sections` berisi `{ { title = "...", rows = { { id = "...", title = "...", description = "..." } } } }`
6. **`send_carousel(target, body, cards [, footer])`** — `cards` berisi `{ { title = "...", body = "...", footer = "...", media = "...", buttons = { ... } } }`
7. Pertahankan **`send_buttons(target, body, buttons [, footer])`** agar script existing (seperti webhook `Muse Events`) tetap kompatibel 100%.

---

## 5. Tahap 3 — UI Web (`web/`) & Desktop GPUI (`desktop-gpui/`)

### 5.1 Tampilan Bubble Pesan (Render)
1. **Bubble Album (`type == "album"`):**
   - Grid otomatis berdasarkan `extra.album.items.length`:
     - `2`: 2 kolom sejajar (`1x2`).
     - `3`: 1 besar di kiri/atas + 2 kecil.
     - `4+`: grid `2x2` dengan overlay **`+N`** pada tile ke-4.
   - Caption tampil di bawah grid.
   - Klik tile mana pun membuka **lightbox** dengan navigasi prev/next antar item dalam album.
2. **Bubble Interactive (`type == "interactive"`):**
   - Layout bubble: Header opsional (teks atau gambar/video) → `body` → `footer` (teks kecil/muted) → divider tipis → area aksi di bawah:
     - **`quick_reply`**: tombol full-width bertumpuk; klik → kirim balasan teks/ID ke chat.
     - **`cta_url`**: tombol dengan ikon tautan (↗); klik → buka URL di browser eksternal.
     - **`cta_copy`**: tombol dengan ikon salin (📋); klik → salin `copyCode` ke clipboard + feedback *"Copied"*.
     - **`single_select`**: satu tombol dengan ikon list (☰); klik → buka modal/popover berisi section & row (`title` + `description`), klik row → kirim balasan.
     - **`carousel`**: strip horizontal scrollable (lebar kartu ~240–260px), tiap kartu punya media header, judul/body singkat, dan tombol aksi di bawah kartu.

### 5.2 Composer (Cara Kirim)
1. **Album (otomatis di composer):**
   - Tidak perlu menu terpisah. Saat user memilih/drag-drop **>= 2 gambar/video** sekaligus di composer, tampilkan preview strip horizontal (bisa hapus item / tambah lagi) + 1 input caption.
   - Klik Send otomatis memanggil `POST /api/chats/{chatId}/album`.
2. **Interactive (modal dari menu `+` attachment):**
   - Tambahkan satu item **"Interactive"** di menu `+` composer (sejajar dengan Poll, Location, Contact).
   - Modal ringan dengan 3 tab:
     - **Buttons**: toggle mode *Quick Reply* (maks 10, `POST .../buttons`) vs *CTA* (`cta_url` / `cta_copy`, maks 3, `POST .../cta` / `/cta-url` / `/cta-copy`) agar tidak bisa mencampur keduanya.
     - **List Menu (`single_select`)**: input body, label tombol menu, dan builder section + row (`title`, `description`, `id`) → `POST .../list`.
     - **Carousel**: tambah/hapus kartu (2–10 kartu; tiap kartu berisi media + body + 1–2 tombol) dengan urutan preview ringkas → `POST .../carousel`.

---

## 6. Urutan Eksekusi & Verifikasi

- [x] **Step 1 (Backend Core):** Tambah `AlbumMeta` & `InteractiveMeta` ke `MessageExtra`, implementasi `SendAlbum` + helper `sendInteractiveMessage` + `SendCTAURL`/`SendCTACopy`/`SendCTA`/`SendList`/`SendCarousel` di `client.go`, incoming handler di `event_handler.go`, dan endpoint `/album`, `/cta-url`, `/cta-copy`, `/cta`, `/list`, `/carousel`. Verifikasi dengan `go test ./...` & `go build ./...`.
- [x] **Step 2 (Lua Engine):** Expose `send_album`, `send_cta_url`, `send_cta_copy`, `send_cta`, `send_list`, `send_carousel` di `lua_service.go`, tambah mock di `TestScript`, update `api-reference.md`.
- [x] **Step 3 (Web UI):** Tambah render bubble `album` (grid + lightbox) & `interactive` (buttons/list modal/carousel) serta composer multi-media album + modal Interactive di `web/`. Verifikasi dengan `npm run build` di `web/`.
- [x] **Step 4 (Desktop GPUI):** Mirror struct `AlbumMeta`/`InteractiveMeta` di crate Rust client, tambah render bubble + composer di `desktop-gpui/crates/app/src/views/chat/`. Verifikasi lewat CI workflow `Desktop GPUI`.

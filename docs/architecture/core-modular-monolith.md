# Arsitektur Modular Monolith — `core/` (WA-Bot Go Backend)

Refactor ini mengadaptasi pola modular monolith dari backend ERP (`/home/programmer/Projects/Dua Naga/ERP/backend`) ke dalam `core/` Go WA-Bot dengan tetap menjaga kompatibilitas REST, WebSocket, SQLite lama, klien GPUI, account switching, CLI (`storage`, `backup`), `Makefile`, `.air.toml`, dan Dockerfiles.

## Struktur Direktori

```text
core/
├── cmd/                    # main.go memilih command
├── internal/
│   ├── bootstrap/           # Inisialisasi aplikasi, database, storage, server, job, dan modul
│   ├── cli/                 # serve.go, backup.go, storage.go
│   ├── config/              # EnvConfig, path/DSN database, konfigurasi object storage
│   ├── platform/            # Infrastruktur lintas fitur (tanpa logika domain)
│   │   ├── database/        # AppDB (wa-bot-app.db), SwapDB, helper DSN/PRAGMA WAL
│   │   ├── msgstore/        # Handle SQLite per-akun hot-swappable (wa-bot-messages.db) + registry migrasi OnInit
│   │   ├── httpx/           # Helper JSON/multipart & middleware CORS/Recovery/Logging/SecretAuth
│   │   ├── ws/              # Hub WebSocket, QR cache, pump read/write
│   │   ├── logging/         # Tee stdout/stderr ke backend.log
│   │   ├── util/            # Pencarian binary (ffmpeg, yt-dlp, dll.)
│   │   ├── objectstorage/   # Driver SQLite/S3, staging, SigV4, S3 gateway
│   │   ├── storage/         # ObjectMediaStorage, InMemoryUserState, LuaDB
│   │   ├── redis/           # RedisService
│   │   ├── media/           # Downloader, converter, signed URL
│   │   └── whatsapp/        # Client whatsmeow, wake retry, link preview, groups/communities/channels/status adapters
│   └── modules/             # 18 modul fitur kohesif
│       ├── ai/              # Gemini, TextRouter, AIClient, /api/docs, /api/ai/assistant
│       ├── apikey/          # model, migration, repository, middleware (scope/hash), handler, module.go
│       ├── auth/            # Account Manager (switching/logout), SessionService, handler (/api/qr-code, /api/status, /api/logout)
│       ├── automation/      # Triggers (model, dto, migration, repository, handler), Lua runtime service
│       ├── backup/          # Engine chunk/merge/manifest, Service, Handler, module.go
│       ├── call/            # model, migration, repository, service (TTS Edge/Fish & media bridge), handler (internal/ext/WS)
│       ├── channel/         # Newsletter handlers & routes
│       ├── chat/            # model, dto, migration, repository (dipecah), service, handler, event (dipecah), module.go
│       ├── community/       # model, repository, handler, module.go
│       ├── contact/         # Handler & route /api/contacts
│       ├── cron/            # model, migration, repository, service (scheduler), handler, module.go
│       ├── group/           # migration, repository (group_cache), handler, module.go
│       ├── history/         # service (sync, media, retry), handler, module.go
│       ├── media/           # Route /api/media/* dan /public/media/* (signed URL + fallback on-demand)
│       ├── settings/        # model, migration, repository + Seed, handler, module.go
│       ├── status/          # model, migration, repository, handler, module.go
│       ├── system/          # /api/health, /api/avatar/{jid}, /api/storage/usage
│       └── webhook/         # model, migration, repository, handler (/api/webhooks* + /webhook/{path:.+}), module.go
└── tests/
    ├── testkit/             # Helper DB SQLite sementara untuk tes integrasi/fitur
    ├── unit/                # Mirror modul & platform (external package *_test)
    ├── integration/         # Tes SQLite, backup, event handler, history sync/media
    ├── feature/             # Tes HTTP handler & kontrak rute
    └── benchmark/           # Benchmark objectstorage dan chat
```

## Pemecahan File Besar

- `message_store.go` (2.450 baris) dipecah menjadi:
  - `chat/model/message.go`
  - `chat/migration/migration.go`
  - `chat/repository/store.go`
  - `chat/repository/message_repo.go`
  - `chat/repository/chat_repo.go`
  - `chat/repository/contact_repo.go`
  - `chat/repository/receipt_repo.go`
  - `chat/repository/media_repo.go`
  - (bersama `mentions.go`, `message_flags.go`, `history_store.go`, `history_media_store.go`)
- `event_handler.go` (2.767 baris) dipecah menjadi 12 file di `chat/event/`:
  - `dispatcher.go`, `message_events.go`, `interactive_events.go`, `chat_events.go`, `receipt_events.go`, `contact_events.go`, `group_events.go`, `presence_events.go`, `appstate_events.go`, `status_events.go`, `channel_events.go`, `command_events.go` (bersama `community_events.go` dan `poll_message.go`).
- `app_store.go` (817 baris) dipecah ke migrasi dan repository per modul (`settings`, `apikey`, `automation`, `cron`, `webhook`, `call`) yang semuanya berbagi `platform/database.AppDB`.
- God-container `handlers.Handler` (517 baris, 20+ dependensi) disusutkan menjadi `chat/handler.Handler` khusus chat/pesan/flag/stiker; modul lain memakai DI sempit masing-masing.

## Audit Dependensi & Dead Code yang Dihapus

- Dihapus karena nol pemakaian:
  - `internal/domain/valueobject/jid.go`
  - `internal/usecase/message_usecase.go`
  - `internal/usecase/handler_usecase.go` (`HandlerUseCase` & `WhatsAppService` — tidak pernah dipanggil di `event_handler.go`)
  - `WhatsAppService` duplikat di `delivery/whatsapp/event_handler.go`
  - Interface tak terpakai: `APIRepository`, `WhatsAppRepository`, `AIRepository`, `MediaRepository`
  - Struct tak terpakai: `entity.User`
  - Middleware tak terpakai: `OptionalAuth`, `RequireAuth`
  - `internal/delivery/http/routes/context.go` (nol pemakaian)
  - 3 DTO trigger duplikat di `chat/dto/request.go` (sudah dimiliki `automation/dto`)
- Seluruh struktur lama (`internal/delivery`, `internal/domain`, `internal/infrastructure`, `internal/usecase`) dihapus.

## Bug Nyata yang Ditemukan & Diperbaiki Saat Refactor

1. `cron/repository/Store.DeleteCron` (sebelumnya `app_store.go:256`) tidak mengirimkan parameter `id` pada `ExecContext(ctx, query)` — sudah diperbaiki dan dilengkapi regression test (`tests/integration/cron/cron_repo_test.go`).
2. `chat/event/message_events.go` memiliki dua pemanggilan `h.waClient.GetProfilePictureInfo` tanpa guard `h.waClient != nil` di goroutine latar — sudah dijaga.
3. Kompatibilitas `history_sync_handler.go` dan `history_media_handler.go` sempat disederhanakan terlalu agresif lalu dipulihkan penuh ke pemetaan status code & validasi `sinceDays` asli (diverifikasi lewat `tests/feature/history`).

## Kompatibilitas & Catatan Risiko

- Seluruh endpoint REST, `/ws`, `/ws/calls/{id}/media`, `/api/media/*`, `/public/media/*`, dan `/webhook/{path:.+}` dipertahankan identik dan diuji oleh `tests/feature/routes/route_contract_test.go`.
- PRAGMA SQLite (`WAL`, `synchronous=NORMAL`, `busy_timeout=5000`), indeks parsial, pagination cursor tie-break, cache avatar, mention preview, dan wake-reconnect dari commit `cc7ecec` dipertahankan utuh.
- **Catatan risiko**:
  - `core/tests/unit/platform/objectstorage/hardening_test.go` menggunakan opsi `SQLiteOptions.MaxPages` baru (juga berguna sebagai kuota batas ukuran SQLite) menggantikan akses langsung ke field privat `s.db`.
  - Beberapa helper statis/konstanta dan konstruktor DI (`NewHistorySyncServiceWithDeps`, `NewHistoryMediaServiceWithDeps`, `NewWhatsAppClientWithCore`, `SetRetryDelay`, `SetMediaPartSize`) diekspor agar seluruh tes tetap berada di `core/tests/` dengan external package tanpa membuka field struct privat.
  - Tes integrasi WhatsApp penuh ke server live dan build/run aplikasi desktop GPUI tidak dijalankan karena di luar cakupan (dan tidak menyentuh DB pengguna / desktop).

## Kepemilikan tipe lintas modul

Model bersama berada di modul pemiliknya. `chat/model.IncomingMessage` membawa data dari WhatsApp, sedangkan `chat/model.Message` mewakili pesan tersimpan. Tipe media, grup, kontak, dan status pengguna masing-masing berada di `media/model`, `group/model`, `contact/model`, dan `automation/model`.

Interface penyimpanan media dan broadcast berada di `platform/storage` dan `platform/ws`. Modul settings dan automation memiliki interface repository masing-masing. Handler automation mendefinisikan `LuaRunner` sesuai kebutuhan pengujian skrip. Adaptor platform boleh mengimpor model data yang diperlukan tanpa bergantung pada handler atau service fitur.

//! WA Bot desktop shell (GPUI) - Main Entry Point.

use std::borrow::Cow;
use std::rc::Rc;
use std::sync::Arc;
use gpui::{
    point, px, size, App, AppContext, Application, BorrowAppContext, Bounds, Styled, TitlebarOptions,
    WindowBounds, WindowDecorations, WindowKind, WindowOptions,
};
mod asset_http;
use wabot_app::{
    components::{connection_banner::ConnectionState, toast::ToastBus},
    backend, popover, window_material,
    router::Router,
    state::auth::{AuthState, AuthStatus},
    state::call::CallManager,
    state::chat::ChatStore,
    theme::manager::ThemeManager,
    views::root::RootGateView,
    runtime,
};
use wabot_backend_client::client::HttpClient;
use wabot_backend_client::ws::WsClient;
use wabot_settings::DesktopSettings;

#[global_allocator]
static ALLOC: mimalloc::MiMalloc = mimalloc::MiMalloc;

fn main() {
    // `--toggle` / `--popover`: resident panel-popover instance (see popover.rs).
    // A plain launch is resident too: closing its window leaves it in the tray
    // (see tray.rs), and launching again just brings that instance back up.
    let args: Vec<String> = std::env::args().collect();
    let want_toggle = args.iter().any(|a| a == "--toggle");
    let popover_mode = want_toggle
        || args.iter().any(|a| a == "--popover" || a == "--background");
    // An explicit backend (`--url`, `--port`) is a development run that must
    // not be folded into the instance already running.
    let standalone = args.iter().any(|a| {
        matches!(a.as_str(), "--url" | "--backend-url" | "--port" | "-p")
            || a.starts_with("--url=")
            || a.starts_with("--port=")
    });
    if !standalone {
        let signal = if want_toggle { popover::Signal::Toggle } else { popover::Signal::Open };
        if popover::signal_running(signal) {
            return;
        }
    }
    let signal_rx = if standalone {
        None
    } else {
        match popover::listen() {
            Some(rx) => Some(rx),
            None => {
                eprintln!("[app] another instance is already running");
                return;
            }
        }
    };

    let _tokio_guard = runtime::enter();

    let http_client = Arc::new(asset_http::AssetClient::new().expect("Failed to create HTTP client"));

    Application::with_platform(gpui_platform::current_platform(false))
        .with_http_client(http_client)
        .with_assets(gpui_kit_assets::Assets)
        .run(move |cx: &mut App| {
            // Register bundled monospace font asset
            let font_bytes: &'static [u8] =
                include_bytes!("../assets/fonts/JetBrainsMono-Regular.ttf");
            let _ = cx.text_system().add_fonts(vec![Cow::Borrowed(font_bytes)]);

            // Selawik (Microsoft's open Segoe UI stand-in) is the Fluent profile's font
            // off Windows, where Segoe UI Variable is not available.
            let _ = cx.text_system().add_fonts(vec![
                Cow::Borrowed(include_bytes!("../assets/fonts/Selawik-Regular.ttf") as &'static [u8]),
                Cow::Borrowed(include_bytes!("../assets/fonts/Selawik-Semibold.ttf") as &'static [u8]),
                Cow::Borrowed(include_bytes!("../assets/fonts/Selawik-Bold.ttf") as &'static [u8]),
            ]);

            // Color emoji: gpui's Linux text stack (swash) rasterizes CBDT bitmap
            // emoji but not the COLRv1 font most distros ship, which renders as
            // blank glyphs. Bundle the CBDT build of Noto Color Emoji.
            if let Err(e) = cx.text_system().add_fonts(vec![Cow::Borrowed(
                include_bytes!("../assets/fonts/NotoColorEmoji-CBDT.ttf") as &'static [u8],
            )]) {
                eprintln!("[fonts] bundled emoji font failed to load: {e:?}");
            }

            // Initialize gpui-component subsystem
            gpui_component::init(cx);

            // Load persisted settings or fallback defaults
            let settings = DesktopSettings::load().unwrap_or_default();

            // Initialize and register global ThemeManager
            let theme_manager = ThemeManager::init_from_settings(&settings);
            let is_dark = theme_manager.is_dark();
            cx.set_global(theme_manager);
            cx.set_global(wabot_app::views::chat::layout_pref::ChatLayoutPref(settings.chat_layout));
            cx.set_global(wabot_app::notifications::NotificationPref(
                settings.notifications_enabled,
            ));
            cx.set_global(wabot_app::text_format::FormatPref(settings.format_messages));

            // Stop the bundled backend (if this process started it) on quit.
            cx.on_app_quit(|_| async {
                let _ = runtime::spawn(backend::shutdown()).await;
            })
            .detach();

            // Follow the desktop theme live: poll the GTK config for changes.
            cx.spawn(async move |cx| loop {
                cx.background_executor()
                    .timer(std::time::Duration::from_secs(2))
                    .await;
                cx.update(|cx| ThemeManager::sync_gtk(cx));
            })
            .detach();

            let gpui_mode = if is_dark {
                gpui_component::ThemeMode::Dark
            } else {
                gpui_component::ThemeMode::Light
            };
            gpui_component::Theme::change(gpui_mode, None, cx);
            cx.update_global::<ThemeManager, _>(|theme, cx| theme.sync_font_size(cx));

            // Toasts appear top-center like the web app's
            // `<Toaster position="top-center" />` (sonner).
            gpui_component::Theme::global_mut(cx).notification.placement =
                gpui::Anchor::TopCenter;

            // Global toast bus so any view/task can raise toasts with just `&mut App`.
            cx.set_global(ToastBus::default());

            // Initialize globals
            cx.set_global(Router::default());
            cx.set_global(ConnectionState::default());
            cx.set_global(ChatStore::new());
            cx.set_global(CallManager::new());

            let mut auth_state = AuthState::default();
            let base_url = detect_backend_url();
            backend::set_api_url(&base_url);
            eprintln!("[GPUI] Connecting to backend at: {base_url}");
            auth_state.base_url = base_url.clone();
            cx.set_global(auth_state);

            // Tray icon: where a backgrounded app can be reopened or quit from.
            let tray_rx = if signal_rx.is_some() { wabot_app::tray::spawn() } else { None };

            if popover_mode {
                cx.set_global(popover::PopoverMode);
            }
            // The app outlives its windows (popover: hidden; normal: closed to
            // the tray). Without a tray there would be no way back to a closed
            // window, so then the last window closing quits as usual.
            // Hoped-for: the tray host is normally there. If it is not, `Available(false)`
            // follows within moments and this is taken back.
            if wabot_app::tray::keep_running_without_window(popover_mode, tray_rx.is_some()) {
                cx.set_quit_mode(gpui::QuitMode::Explicit);
            }

            // Configure window bounds
            let window_bounds = settings
                .window_state
                .and_then(|w| w.normalized())
                .map(|w| {
                    let x = w.x.unwrap_or(100) as f32;
                    let y = w.y.unwrap_or(100) as f32;
                    let width = w.width.unwrap_or(1100) as f32;
                    let height = w.height.unwrap_or(720) as f32;
                    WindowBounds::Windowed(Bounds {
                        origin: point(px(x), px(y)),
                        size: size(px(width), px(height)),
                    })
                })
                .unwrap_or_else(|| {
                    WindowBounds::Windowed(Bounds {
                        origin: point(px(100.), px(100.)),
                        size: size(px(1100.), px(720.)),
                    })
                });

            // Opens the UI window: a normal window, or (popover mode) a
            // layer-shell surface next to the panel button.
            let open_ui = move |cx: &mut App, placement: Option<popover::Placement>| {
                let session = placement.as_ref().map(|_| popover::generation(cx));
                let window_options = if let Some(placement) = placement {
                    WindowOptions {
                        window_bounds: Some(WindowBounds::Windowed(Bounds {
                            origin: point(px(0.), px(0.)),
                            size: size(px(popover::POPOVER_WIDTH), px(popover::POPOVER_HEIGHT)),
                        })),
                        titlebar: None,
                        app_id: Some("dev.wabot.popover".to_string()),
                        window_background: window_material::background_appearance(
                            ThemeManager::global(cx).effective_window_blur_enabled(),
                        ),
                        kind: WindowKind::LayerShell(popover::card_layer_options(&placement)),
                        ..Default::default()
                    }
                } else {
                    WindowOptions {
                        window_bounds: Some(window_bounds),
                        // Small enough for GNOME to tile the window to half of a laptop screen.
                        window_min_size: Some(size(px(480.0), px(420.0))),
                        app_id: Some("wa-bot".to_string()),
                        window_background: window_material::background_appearance(
                            ThemeManager::global(cx).effective_window_blur_enabled(),
                        ),
                        window_decorations: Some(WindowDecorations::Client),
                        titlebar: Some(TitlebarOptions {
                            title: Some(if cfg!(feature = "hot-reload") { "WA Bot Desktop · Dev" } else { "WA Bot Desktop" }.into()),
                            appears_transparent: true,
                            ..Default::default()
                        }),
                        ..Default::default()
                    }
                };

                let window_res = cx.open_window(window_options, move |window, cx| {
                #[cfg(target_os = "windows")]
                {
                    use raw_window_handle::{HasWindowHandle, RawWindowHandle};
                    if let Ok(handle) = HasWindowHandle::window_handle(window) {
                        if let RawWindowHandle::Win32(h) = handle.as_raw() {
                            let hwnd = h.hwnd.get();
                            extern "system" {
                                fn DwmSetWindowAttribute(
                                    hwnd: isize,
                                    dwAttribute: u32,
                                    pvAttribute: *const std::ffi::c_void,
                                    cbAttribute: u32,
                                ) -> i32;
                                fn ShowWindow(hwnd: isize, nCmdShow: i32) -> i32;
                                fn BringWindowToTop(hwnd: isize) -> i32;
                                fn SetForegroundWindow(hwnd: isize) -> i32;
                            }
                            let dark: i32 = 1;
                            unsafe {
                                DwmSetWindowAttribute(hwnd, 20, &dark as *const _ as _, 4);
                                DwmSetWindowAttribute(hwnd, 19, &dark as *const _ as _, 4);
                                ShowWindow(hwnd, 5);
                                BringWindowToTop(hwnd);
                                SetForegroundWindow(hwnd);
                            }
                        }
                    }
                }

                let popover_ui = placement.is_some();
                let gate_view = cx.new(|cx| {
                    let view = RootGateView::new(cx);
                    if popover_ui {
                        // Close when focus moves elsewhere, but only after the
                        // surface has actually been focused once.
                        let was_active = Rc::new(std::cell::Cell::new(false));
                        cx.observe_window_activation(window, move |_, window, cx| {
                            cx.refresh_windows();
                            if window.is_window_active() {
                                was_active.set(true);
                            } else if was_active.get() {
                                window.defer(cx, |_, cx| popover::close_all(cx));
                            }
                        })
                        .detach();
                    } else {
                        cx.observe_window_activation(window, |_, _, cx| cx.refresh_windows())
                            .detach();
                    }
                    view
                });
                if popover_ui {
                    // The popover draws its own rounded frame on a transparent
                    // surface; no CSD border/shadow inset and no root fill.
                    let framed = cx.new(|_| popover::PopoverFrame { child: gate_view.into() });
                    cx.new(|cx| {
                        let mut root = gpui_component::Root::new(framed, window, cx)
                            .bg(gpui::transparent_black());
                        root.text_style().font_fallbacks = Some(emoji_fallbacks());
                        root
                    })
                } else {
                    cx.new(|cx| {
                        let mut root = gpui_component::Root::new(gate_view, window, cx)
                            .bg(gpui::transparent_black());
                        root.text_style().font_fallbacks = Some(emoji_fallbacks());
                        root
                    })
                }
                });

                cx.spawn(async move |cx| {
                    let result = window_res.await;
                    cx.update(|cx| {
                        if session.is_some_and(|id| id != popover::generation(cx)) {
                            if let Ok(window) = result {
                                let _ = window.update(cx, |_, window, _| window.remove_window());
                            }
                            return;
                        }
                        match result {
                            Ok(window) => {
                                cx.global_mut::<ToastBus>().set_window(window.into());
                                if session.is_some() {
                                    popover::set_card(cx, window.into());
                                }
                            }
                            Err(e) => {
                                eprintln!("[UI ERROR] Failed to open window: {e:?}");
                                if session.is_some() {
                                    popover::close_all(cx);
                                } else {
                                    cx.quit();
                                }
                            }
                        }
                    });
                }).detach();
            };

            let open_ui = Rc::new(open_ui);

            // Popover: show/hide the panel card. Without layer-shell support
            // (some compositors) the card can never appear, so drop to a
            // regular window instead of leaving the launch with no effect.
            let toggle_popover = {
                let open_ui = open_ui.clone();
                move |cx: &mut App| {
                    if popover::is_open(cx) {
                        popover::close_all(cx);
                        return;
                    }
                    let card_ui = open_ui.clone();
                    let fallback = open_ui.clone();
                    popover::open(
                        cx,
                        Rc::new(move |cx, placement| card_ui(cx, Some(placement))),
                        move |cx| fallback(cx, None),
                    );
                }
            };

            // Bring the app up: the popover card, or the window (raised when it
            // exists, recreated after it was closed to the tray).
            let show = {
                let open_ui = open_ui.clone();
                let toggle_popover = toggle_popover.clone();
                move |cx: &mut App, toggle: bool| {
                    if popover::is_popover(cx) {
                        if toggle || !popover::is_open(cx) {
                            toggle_popover(cx);
                        }
                    } else if let Some(handle) = cx.windows().first().copied() {
                        let _ = handle.update(cx, |_, window, _| window.activate_window());
                    } else {
                        open_ui(cx, None);
                    }
                }
            };

            if popover_mode {
                if want_toggle {
                    toggle_popover(cx);
                }
            } else {
                open_ui(cx, None);
            }

            if let Some(rx) = signal_rx {
                let show = show.clone();
                cx.spawn(async move |cx| {
                    while let Ok(signal) = rx.recv_async().await {
                        let _ = cx.update(|cx| show(cx, signal == popover::Signal::Toggle));
                    }
                })
                .detach();
            }

            if let Some(rx) = tray_rx {
                cx.spawn(async move |cx| {
                    while let Ok(command) = rx.recv_async().await {
                        let _ = cx.update(|cx| match command {
                            wabot_app::tray::Command::Open => show(cx, false),
                            wabot_app::tray::Command::Quit => cx.quit(),
                            // The icon appeared (late, at login) or went away: only hide the
                            // app into a tray that is really there.
                            wabot_app::tray::Command::Available(up) => {
                                cx.set_quit_mode(if wabot_app::tray::keep_running_without_window(popover_mode, up) {
                                    gpui::QuitMode::Explicit
                                } else {
                                    gpui::QuitMode::LastWindowClosed
                                });
                            }
                        });
                    }
                })
                .detach();
            }

            // WebSocket client for live updates (QR codes, auth success, messages)
            // Resolved on every (re)connect, so a restarted backend on a new
            // port is followed without restarting the app.
            let ws_client = WsClient::new(Arc::new(backend::ws_url), None);
            ws_client.start();
            let ws_rx = ws_client.subscribe();

            cx.spawn(async move |cx| {
                let mut ws_has_connected = false;
                while let Ok(event) = ws_rx.recv_async().await {
                    let _ = cx.update(|cx| {
                        let mut needs_refresh = false;
                        // After a disconnect/sleep-wake, pull chats and the open
                        // conversation again so nothing missed while offline stays stale.
                        if matches!(event, wabot_backend_client::ws::WsEvent::Connected) {
                            if cx.has_global::<ChatStore>() {
                                let store = ChatStore::global_mut(cx);
                                store.approvals_stale = true;
                                if ws_has_connected {
                                    store.chats_stale = true;
                                    store.messages_stale = true;
                                }
                                needs_refresh = true;
                            }
                            ws_has_connected = true;
                        }
                        let chat_is_visible = wabot_app::notifications::chat_is_visible(cx);
                        if let wabot_backend_client::ws::WsEvent::BotApproval { approval, removed } = &event {
                            if !removed {
                                wabot_app::notifications::notify_new_approval(approval, cx);
                            }
                        }
                        // Before the store applies it, so a repeat is still recognisable.
                        if let wabot_backend_client::ws::WsEvent::NewMessage(msg) = &event {
                            wabot_app::notifications::notify_new_message(msg, cx);
                            // Only a visible conversation counts as read. The
                            // resident daemon keeps its selection after hiding.
                            let is_reading = chat_is_visible
                                && cx.try_global::<ChatStore>().is_some_and(|store| {
                                    store.active_chat_id.as_deref() == Some(&msg.chat_id)
                                });
                            if is_reading && msg.status == "received" {
                                let client = HttpClient::new(&AuthState::global(cx).base_url);
                                let chat_id = msg.chat_id.clone();
                                runtime::spawn(async move { let _ = client.mark_as_read(&chat_id).await; });
                            }
                        }
                        if cx.has_global::<AuthState>() {
                            if AuthState::global_mut(cx).handle_ws_event(&event) {
                                needs_refresh = true;
                            }
                        }
                        if cx.has_global::<ChatStore>() {
                            if ChatStore::global_mut(cx).handle_ws_event_with_visibility(&event, chat_is_visible) {
                                needs_refresh = true;
                            }
                        }
                        // call.* events drive the full-screen call overlay
                        if cx.has_global::<CallManager>() {
                            if CallManager::global_mut(cx).handle_ws_event(&event) {
                                needs_refresh = true;
                            }
                        }
                        // A typing indicator ends by itself when no renewal comes; make
                        // sure the window redraws then.
                        if matches!(&event, wabot_backend_client::ws::WsEvent::Typing { composing: true, .. }) {
                            cx.spawn(async move |cx| {
                                cx.background_executor()
                                    .timer(wabot_app::state::chat::TYPING_TTL + std::time::Duration::from_millis(300))
                                    .await;
                                let _ = cx.update(|cx| cx.refresh_windows());
                            })
                            .detach();
                        }
                        if needs_refresh {
                            cx.refresh_windows();
                        }
                    });
                }
            })
            .detach();

            // Pick up a call that was already running (started by the API or a
            // previous session) so the overlay shows up on launch.
            let active_call_url = base_url.clone();
            cx.spawn(async move |cx| {
                let res = runtime::spawn(async move {
                        let client = HttpClient::new(&active_call_url);
                        client.get_active_call().await
                    })
                    .await;

                let _ = cx.update(|cx| {
                    if let Ok(Ok(Some(call))) = res {
                        if cx.has_global::<CallManager>() {
                            CallManager::global_mut(cx).adopt(call);
                            cx.refresh_windows();
                        }
                    }
                });
            })
            .detach();

            // Spawn initial background check for login status and QR code
            let check_url = base_url.clone();
            cx.spawn(async move |cx| {
                let res = runtime::spawn(async move {
                        let client = HttpClient::new(&check_url);
                        let status = client.get_status().await;
                        let qr = if let Ok(ref s) = status {
                            if !s.is_logged_in {
                                client.get_qr_code().await.ok()
                            } else {
                                None
                            }
                        } else {
                            client.get_qr_code().await.ok()
                        };
                        (status, qr)
                    })
                    .await;

                let (status_res, qr_res) = match res {
                    Ok(pair) => pair,
                    _ => (
                        Err(wabot_backend_client::ClientError::Custom("failed".into())),
                        None,
                    ),
                };

                let _ = cx.update(|cx| {
                    if cx.has_global::<AuthState>() {
                        let auth = AuthState::global_mut(cx);
                        match status_res {
                            Ok(status) => {
                                if status.is_logged_in {
                                    auth.set_status(AuthStatus::Authenticated);
                                    auth.phone = status.phone.clone().filter(|p| !p.is_empty());
                                } else {
                                    auth.set_status(AuthStatus::Unauthenticated);
                                    if let Some(qr) = qr_res {
                                        if !qr.code.is_empty() {
                                            auth.set_qr_code(Some(qr.code));
                                        }
                                    }
                                }
                            }
                            Err(_) => {
                                auth.set_status(AuthStatus::Unauthenticated);
                                if let Some(qr) = qr_res {
                                    if !qr.code.is_empty() {
                                        auth.set_qr_code(Some(qr.code));
                                    }
                                }
                            }
                        }
                        cx.refresh_windows();
                    }
                });
            })
            .detach();
        });
}

/// Text-style fallback so any glyph missing from the UI font (emoji in message
/// text, the compose box, reaction chips) renders from the bundled color-emoji
/// font instead of a COLRv1 system font gpui cannot rasterize.
fn emoji_fallbacks() -> gpui::FontFallbacks {
    gpui::FontFallbacks::from_fonts(vec![
        wabot_app::components::emoji_picker::EMOJI_FONT_FAMILY.to_string(),
    ])
}

/// Detects the backend URL: CLI flags, then env vars (neither touches the
/// `core.json` registry), then the recorded or freshly started bundled backend,
/// then `.env` as a last resort.
fn detect_backend_url() -> String {
    let args: Vec<String> = std::env::args().collect();
    for i in 0..args.len() {
        if (args[i] == "--url" || args[i] == "--backend-url") && i + 1 < args.len() {
            return args[i + 1].clone();
        }
        if args[i].starts_with("--url=") {
            return args[i].trim_start_matches("--url=").to_string();
        }
        if (args[i] == "--port" || args[i] == "-p") && i + 1 < args.len() {
            return format!("http://127.0.0.1:{}/api", args[i + 1]);
        }
        if args[i].starts_with("--port=") {
            return format!("http://127.0.0.1:{}/api", args[i].trim_start_matches("--port="));
        }
    }

    if let Ok(url) = std::env::var("BACKEND_URL") {
        if !url.trim().is_empty() {
            return url.trim().to_string();
        }
    }
    if let Ok(port) = std::env::var("BACKEND_PORT") {
        let p = port.trim().trim_start_matches(':');
        if !p.is_empty() {
            return format!("http://127.0.0.1:{p}/api");
        }
    }

    // Reconnect to the backend recorded in <data>/run/core.json (validated),
    // else start the bundled one with its data in ~/.wa-bot.
    match backend::connect_or_start() {
        Ok(url) => return url,
        Err(e) => eprintln!("[backend] no backend available: {e}"),
    }

    for env_path in &[std::path::Path::new(".env"), std::path::Path::new("../.env"), std::path::Path::new("../../.env")] {
        if let Ok(content) = std::fs::read_to_string(env_path) {
            for line in content.lines() {
                if let Some(val) = line.strip_prefix("PORT=") {
                    let p = val.trim().trim_matches('"').trim_matches('\'').trim_start_matches(':');
                    if !p.is_empty() {
                        return format!("http://127.0.0.1:{p}/api");
                    }
                }
            }
        }
    }

    "http://127.0.0.1:3090/api".to_string()
}

#[cfg(test)]
mod tests {
    use std::borrow::Cow;
    use gpui::{px, BorrowAppContext, Font, FontFeatures, FontStyle, FontWeight};
    use wabot_core::theme::manager::{ThemeManager, MONO_FONT_FAMILY};
    use wabot_settings::{DesktopSettings, ThemeMode as SettingsThemeMode};

    fn read_ttf_family_and_cap_height(bytes: &[u8]) -> (String, Option<i16>, u16) {
        let u16_be = |off: usize| u16::from_be_bytes([bytes[off], bytes[off + 1]]);
        let u32_be = |off: usize| u32::from_be_bytes([bytes[off], bytes[off + 1], bytes[off + 2], bytes[off + 3]]);
        let i16_be = |off: usize| i16::from_be_bytes([bytes[off], bytes[off + 1]]);

        let num_tables = u16_be(4) as usize;
        let mut os2 = None;
        let mut head = None;
        let mut name = None;
        for i in 0..num_tables {
            let rec = 12 + i * 16;
            let tag = &bytes[rec..rec + 4];
            let offset = u32_be(rec + 8) as usize;
            let length = u32_be(rec + 12) as usize;
            match tag {
                b"OS/2" => os2 = Some((offset, length)),
                b"head" => head = Some(offset),
                b"name" => name = Some(offset),
                _ => {}
            }
        }
        let upm = u16_be(head.expect("head table") + 18);
        let cap_height = os2.and_then(|(off, len)| {
            let ver = u16_be(off);
            (ver >= 2 && len >= 90).then(|| i16_be(off + 88))
        });
        let name_off = name.expect("name table");
        let count = u16_be(name_off + 2) as usize;
        let storage = name_off + u16_be(name_off + 4) as usize;
        let mut family = String::new();
        for i in 0..count {
            let rec = name_off + 6 + i * 12;
            let pid = u16_be(rec);
            let lid = u16_be(rec + 4);
            let nid = u16_be(rec + 6);
            let slen = u16_be(rec + 8) as usize;
            let soff = u16_be(rec + 10) as usize;
            if nid == 1 && (pid == 3 && lid == 0x0409 || family.is_empty()) {
                let raw = &bytes[storage + soff..storage + soff + slen];
                if pid == 0 || pid == 3 {
                    let units: Vec<u16> = raw.chunks_exact(2).map(|c| u16::from_be_bytes([c[0], c[1]])).collect();
                    family = String::from_utf16_lossy(&units);
                } else {
                    family = String::from_utf8_lossy(raw).into_owned();
                }
            }
        }
        (family, cap_height, upm)
    }

    #[test]
    fn bundled_jetbrains_mono_has_nonzero_cap_height_and_survives_theme_switch() {
        let font_bytes: &'static [u8] = include_bytes!("../assets/fonts/JetBrainsMono-Regular.ttf");
        let (family, cap_height, upm) = read_ttf_family_and_cap_height(font_bytes);
        assert_eq!(family, MONO_FONT_FAMILY);
        assert_eq!(upm, 1000);
        assert_eq!(cap_height, Some(730), "JetBrains Mono must expose OS/2 sCapHeight > 0");

        let platform = gpui_platform::current_platform(true);
        let text_system = platform.text_system();
        text_system
            .add_fonts(vec![Cow::Borrowed(font_bytes)])
            .expect("add bundled JetBrains Mono");
        let font_id = text_system
            .font_id(&Font {
                family: MONO_FONT_FAMILY.into(),
                features: FontFeatures::default(),
                weight: FontWeight::NORMAL,
                style: FontStyle::Normal,
                fallbacks: None,
            })
            .expect("resolve JetBrains Mono font id");
        let measured = text_system.font_metrics(font_id).cap_height(px(14.0));
        let dejavu_measured = text_system
            .font_id(&Font {
                family: "DejaVu Sans Mono".into(),
                features: FontFeatures::default(),
                weight: FontWeight::NORMAL,
                style: FontStyle::Normal,
                fallbacks: None,
            })
            .ok()
            .map(|id| text_system.font_metrics(id).cap_height(px(14.0)));
        eprintln!(
            "JetBrains Mono cap_height@14px = {measured:?}; DejaVu Sans Mono cap_height@14px = {dejavu_measured:?}"
        );
        assert!(
            measured > px(0.0),
            "resolved JetBrains Mono cap_height must be > 0, got {measured:?}"
        );

        let checked = std::rc::Rc::new(std::cell::Cell::new(false));
        let checked_cb = checked.clone();
        gpui::Application::with_platform(platform).run(move |cx| {
            gpui_component::init(cx);
            let mut settings = DesktopSettings::default();
            settings.theme_preset = "lavender-dark".to_string();
            settings.theme_mode = SettingsThemeMode::Dark;
            cx.set_global(ThemeManager::init_from_settings(&settings));
            cx.update_global::<ThemeManager, _>(|m, cx| m.sync_font_size(cx));

            // Simulate preset/mode switches without writing DesktopSettings on disk.
            for mode in [gpui_component::ThemeMode::Light, gpui_component::ThemeMode::Dark] {
                gpui_component::Theme::change(mode, None, cx);
                cx.update_global::<ThemeManager, _>(|m, cx| m.sync_font_size(cx));
                assert_eq!(
                    gpui_component::Theme::global(cx).mono_font_family.as_ref(),
                    MONO_FONT_FAMILY
                );
                let want_primary = ThemeManager::global(cx).tokens.primary;
                assert_eq!(
                    gpui_component::Theme::global(cx).inline_code_accent,
                    Some(want_primary)
                );
            }
            checked_cb.set(true);
            cx.spawn(async move |cx| {
                cx.background_executor()
                    .timer(std::time::Duration::from_millis(10))
                    .await;
                let _ = cx.update(|cx| cx.quit());
            })
            .detach();
        });
        assert!(checked.get(), "headless theme-switch check must execute");
    }
}

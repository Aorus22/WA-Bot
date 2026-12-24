//! Browser WASM entrypoint for the real WA Bot GPUI desktop UI (`wabot_app`).
//!
//! Connects directly to an already-running backend on the same origin (`/api` and `/ws`).
//! Never spawns or manages any backend OS process.

use std::borrow::Cow;

use gpui::{App, AppContext, BorrowAppContext, Styled, WindowOptions};
use wasm_bindgen::prelude::wasm_bindgen;
use wabot_app::{
    components::{connection_banner::ConnectionState, toast::ToastBus},
    router::Router,
    runtime,
    state::auth::{AuthState, AuthStatus},
    state::call::CallManager,
    state::chat::ChatStore,
    theme::manager::ThemeManager,
    views::root::RootGateView,
};
use wabot_backend_client::{client::HttpClient, ws::WsClient};
use wabot_settings::DesktopSettings;

fn origin_url() -> String {
    web_sys::window()
        .and_then(|w| w.location().origin().ok())
        .filter(|s| !s.is_empty() && s != "null")
        .unwrap_or_else(|| "http://127.0.0.1:8787".to_string())
}

fn origin_urls() -> (String, String) {
    let origin = origin_url();
    let api_url = format!("{origin}/api");
    let ws_url = if let Some(rest) = origin.strip_prefix("https://") {
        format!("wss://{rest}/ws")
    } else if let Some(rest) = origin.strip_prefix("http://") {
        format!("ws://{rest}/ws")
    } else {
        format!("ws://{origin}/ws")
    };
    (api_url, ws_url)
}

#[wasm_bindgen(start)]
pub fn start() {
    gpui_platform::web_init();
    // Prevent wgpu/naga shader compilation debug spam from freezing WebGL2 tabs.
    log::set_max_level(log::LevelFilter::Info);

    let origin = origin_url();
    gpui_platform::single_threaded_web()
        .with_assets(gpui_kit_assets::Assets::new(origin))
        .run(|cx: &mut App| {
            let _ = cx.text_system().add_fonts(vec![
                Cow::Borrowed(include_bytes!("/usr/share/fonts/noto/NotoSans-Regular.ttf") as &'static [u8]),
                Cow::Borrowed(include_bytes!(
                    "../../desktop-gpui/crates/app/assets/fonts/JetBrainsMono-Regular.ttf"
                ) as &'static [u8]),
                Cow::Borrowed(include_bytes!(
                    "../../desktop-gpui/crates/app/assets/fonts/Selawik-Regular.ttf"
                ) as &'static [u8]),
                Cow::Borrowed(include_bytes!(
                    "../../desktop-gpui/crates/app/assets/fonts/Selawik-Semibold.ttf"
                ) as &'static [u8]),
                Cow::Borrowed(include_bytes!(
                    "../../desktop-gpui/crates/app/assets/fonts/Selawik-Bold.ttf"
                ) as &'static [u8]),
            ]);

            gpui_component::init(cx);

            let settings = DesktopSettings::load().unwrap_or_default();
            let theme_manager = ThemeManager::init_from_settings(&settings);
            let is_dark = theme_manager.is_dark();
            cx.set_global(theme_manager);
            cx.set_global(wabot_app::views::chat::layout_pref::ChatLayoutPref(
                settings.chat_layout,
            ));
            cx.set_global(wabot_app::notifications::NotificationPref(
                settings.notifications_enabled,
            ));
            cx.set_global(wabot_app::text_format::FormatPref(settings.format_messages));

            let gpui_mode = if is_dark {
                gpui_component::ThemeMode::Dark
            } else {
                gpui_component::ThemeMode::Light
            };
            gpui_component::Theme::change(gpui_mode, None, cx);
            cx.update_global::<ThemeManager, _>(|theme, cx| theme.sync_font_size(cx));
            gpui_component::Theme::global_mut(cx).font_family = "Selawik".into();
            gpui_component::Theme::global_mut(cx).mono_font_family = "JetBrains Mono".into();
            gpui_component::Theme::global_mut(cx).notification.placement =
                gpui::Anchor::TopCenter;

            cx.set_global(ToastBus::default());
            cx.set_global(Router::default());
            cx.set_global(ConnectionState::default());
            cx.set_global(ChatStore::new());
            cx.set_global(CallManager::new());

            let (base_url, ws_url) = origin_urls();
            let mut auth_state = AuthState::default();
            auth_state.base_url = base_url.clone();
            cx.set_global(auth_state);

            let window_res = cx.open_window(WindowOptions::default(), |window, cx| {
                let gate_view = cx.new(RootGateView::new);
                cx.new(|cx| {
                    let mut root = gpui_component::Root::new(gate_view, window, cx)
                        .bg(gpui::transparent_black());
                    root.text_style().font_family = Some("Selawik".into());
                    root
                })
            });

            cx.spawn(async move |cx| {
                if let Ok(window) = window_res.await {
                    let _ = cx.update(|cx| {
                        cx.global_mut::<ToastBus>().set_window(window.into());
                    });
                }
            })
            .detach();

            // Repaint once async SVG icons finish loading from /assets/icons/.
            cx.spawn(async move |cx| {
                for delay_ms in [300_u64, 900, 2000] {
                    runtime::sleep(std::time::Duration::from_millis(delay_ms)).await;
                    let _ = cx.update(|cx| cx.refresh_windows());
                }
            })
            .detach();

            // Connect WebSocket directly to the already-running backend.
            let ws_client = WsClient::from_static_url(ws_url, None);
            ws_client.start();
            let ws_rx = ws_client.subscribe();
            cx.spawn(async move |cx| {
                while let Ok(event) = ws_rx.recv_async().await {
                    let _ = cx.update(|cx| {
                        let mut needs_refresh = false;
                        if cx.has_global::<AuthState>()
                            && AuthState::global_mut(cx).handle_ws_event(&event)
                        {
                            needs_refresh = true;
                        }
                        if cx.has_global::<ChatStore>()
                            && ChatStore::global_mut(cx)
                                .handle_ws_event_with_visibility(&event, true)
                        {
                            needs_refresh = true;
                        }
                        if cx.has_global::<CallManager>()
                            && CallManager::global_mut(cx).handle_ws_event(&event)
                        {
                            needs_refresh = true;
                        }
                        if needs_refresh {
                            cx.refresh_windows();
                        }
                    });
                }
            })
            .detach();

            // Initial auth status check against the running backend.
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

                let _ = cx.update(|cx| {
                    if cx.has_global::<AuthState>() {
                        let auth = AuthState::global_mut(cx);
                        match res {
                            Ok((Ok(status), qr_res)) => {
                                if status.is_logged_in {
                                    auth.set_status(AuthStatus::Authenticated);
                                    auth.phone = status.phone.filter(|p| !p.is_empty());
                                } else {
                                    auth.set_status(AuthStatus::Unauthenticated);
                                    if let Some(qr) = qr_res {
                                        if !qr.code.is_empty() {
                                            auth.set_qr_code(Some(qr.code));
                                        }
                                    }
                                }
                            }
                            Ok((Err(_), qr_res)) => {
                                auth.set_status(AuthStatus::Unauthenticated);
                                if let Some(qr) = qr_res {
                                    if !qr.code.is_empty() {
                                        auth.set_qr_code(Some(qr.code));
                                    }
                                }
                            }
                            Err(_) => {
                                auth.set_status(AuthStatus::Unauthenticated);
                            }
                        }
                        cx.refresh_windows();
                    }
                });
            })
            .detach();
        });
}

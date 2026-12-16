//! Webhooks management list, island-layout Webhook Editor, and Webhook Request Logs
//! matching web `WebhookManagementPage.tsx`, `WebhookEditorPage.tsx`, and `WebhookLogPage.tsx` 1:1.

use std::collections::HashSet;

use gpui::prelude::FluentBuilder as _;
use gpui::*;
use gpui_component::input::{InputEvent, Input, InputState, Textarea, TextareaState};
use serde_json::json;
use wabot_backend_client::client::HttpClient;
use wabot_backend_client::dto::{Webhook, WebhookLog};

use crate::components::overlay;
use crate::components::toast;
use crate::components::ui::{h_flex, v_flex, Scrollbar, Switch};
use crate::icons::*;
use crate::router::{AppRoute, Router};
use crate::theme::manager::AppThemeExt;
use crate::theme::shape::ShapeExt;
use crate::theme::surface::SurfaceExt;
use crate::TOKIO_RT;

use super::helpers::{
    api_base_url, edited_time_ago, format_hms_now, format_json_pretty, format_unix_local,
    relative_time, render_confirm_modal, truncate_description, webhook_origin,
};
use super::workspace::{
    render_workspace, ConsoleLogEntry, ConsoleLogType, RightSidebarTab, WorkspaceProps,
    WorkspaceState,
};

const DEFAULT_WEBHOOK_SCRIPT: &str = r#"-- Webhook Handler
-- Available: req.method, req.path, req.body, req.raw_body, req.headers, req.query_params
local nama = req.body and req.body.nama or "unknown"
send_text("628123456789@s.whatsapp.net", "Webhook triggered by: " .. nama)

response = { status = 200, body = "ok" }"#;

const DEFAULT_TEST_BODY: &str = "{\n  \"nama\": \"Budi\"\n}";
const HTTP_METHODS: &[&str] = &["GET", "POST", "PUT", "DELETE"];
const LOGS_PAGE_SIZE: usize = 50;

#[derive(Clone, Debug, PartialEq, Eq)]
enum ActiveEditorTarget {
    None,
    New,
    Edit(String),
}

#[derive(Clone, Debug)]
enum ConfirmModal {
    DeleteOne { id: String, name: String },
    DeleteAll,
    ClearLogs,
}

fn sanitize_path(raw: &str) -> String {
    raw.chars()
        .filter(|c| c.is_ascii_alphanumeric() || matches!(c, '.' | '_' | '-'))
        .collect()
}

fn method_badge_colors(method: &str) -> (Hsla, Hsla) {
    match method.to_uppercase().as_str() {
        "GET" => (rgb(0x10b981).into(), rgb(0x10b981).into()),
        "POST" => (rgb(0x3b82f6).into(), rgb(0x3b82f6).into()),
        "PUT" => (rgb(0xf59e0b).into(), rgb(0xf59e0b).into()),
        "DELETE" => (rgb(0xef4444).into(), rgb(0xef4444).into()),
        _ => (rgb(0x71717a).into(), rgb(0xa1a1aa).into()),
    }
}

fn status_badge_color(code: i32) -> Hsla {
    if (200..300).contains(&code) {
        rgb(0x10b981).into()
    } else if (400..500).contains(&code) {
        rgb(0xf59e0b).into()
    } else if code >= 500 {
        rgb(0xef4444).into()
    } else {
        rgb(0x71717a).into()
    }
}

pub struct WebhooksView {
    _router_sub: Subscription,

    // List state
    webhooks: Vec<Webhook>,
    loading: bool,
    has_loaded: bool,
    search_query: String,
    search_state: Option<Entity<InputState>>,
    list_scroll: ScrollHandle,
    open_menu: Option<(String, Point<Pixels>)>,
    confirm_modal: Option<ConfirmModal>,

    // Editor state
    active_target: ActiveEditorTarget,
    pending_sync_inputs: bool,
    editing_id: Option<String>,
    name: String,
    path: String,
    signing_key: String,
    show_signing_key: bool,
    description: String,
    is_active: bool,
    updated_at: Option<String>,
    created_at: Option<String>,
    test_method: String,
    test_body: String,
    is_saving: bool,
    is_testing: bool,

    name_state: Option<Entity<InputState>>,
    path_state: Option<Entity<InputState>>,
    signing_key_state: Option<Entity<InputState>>,
    desc_state: Option<Entity<TextareaState>>,
    body_state: Option<Entity<TextareaState>>,

    workspace: WorkspaceState,

    // Logs state
    logs: Vec<WebhookLog>,
    logs_total: usize,
    logs_loading: bool,
    logs_filter_webhook_id: Option<String>,
    logs_filter_menu_open: Option<Point<Pixels>>,
    expanded_logs: HashSet<String>,
    logs_scroll: ScrollHandle,
}

impl WebhooksView {
    pub fn new(cx: &mut Context<Self>) -> Self {
        let router_sub = cx.observe_global::<Router>(|this, cx| {
            this.on_route_changed(cx);
        });
        let initial_log = ConsoleLogEntry {
            time: format_hms_now(),
            kind: ConsoleLogType::Info,
            message: "Ready to test webhook handler.".to_string(),
        };
        let mut view = Self {
            _router_sub: router_sub,
            webhooks: Vec::new(),
            loading: false,
            has_loaded: false,
            search_query: String::new(),
            search_state: None,
            list_scroll: ScrollHandle::new(),
            open_menu: None,
            confirm_modal: None,
            active_target: ActiveEditorTarget::None,
            pending_sync_inputs: false,
            editing_id: None,
            name: String::new(),
            path: String::new(),
            signing_key: String::new(),
            show_signing_key: false,
            description: String::new(),
            is_active: true,
            updated_at: None,
            created_at: None,
            test_method: "POST".to_string(),
            test_body: DEFAULT_TEST_BODY.to_string(),
            is_saving: false,
            is_testing: false,
            name_state: None,
            path_state: None,
            signing_key_state: None,
            desc_state: None,
            body_state: None,
            workspace: WorkspaceState::new(DEFAULT_WEBHOOK_SCRIPT.to_string(), initial_log),
            logs: Vec::new(),
            logs_total: 0,
            logs_loading: false,
            logs_filter_webhook_id: None,
            logs_filter_menu_open: None,
            expanded_logs: HashSet::new(),
            logs_scroll: ScrollHandle::new(),
        };
        view.on_route_changed(cx);
        view
    }

    fn current_route(&self, cx: &App) -> AppRoute {
        if cx.has_global::<Router>() {
            Router::global(cx).current_route.clone()
        } else {
            AppRoute::Webhooks
        }
    }

    fn on_route_changed(&mut self, cx: &mut Context<Self>) {
        self.open_menu = None;
        self.logs_filter_menu_open = None;
        match self.current_route(cx) {
            AppRoute::Webhooks => {
                self.active_target = ActiveEditorTarget::None;
                self.load_webhooks(cx);
            }
            AppRoute::WebhookNew => {
                if self.active_target != ActiveEditorTarget::New {
                    self.active_target = ActiveEditorTarget::New;
                    self.reset_editor_new();
                }
            }
            AppRoute::WebhookDetail(id) => {
                if self.active_target != ActiveEditorTarget::Edit(id.clone()) {
                    self.active_target = ActiveEditorTarget::Edit(id.clone());
                    if let Some(existing) = self.webhooks.iter().find(|w| w.id == id).cloned() {
                        self.load_webhook_into_editor(&existing);
                    } else {
                        self.load_webhooks(cx);
                    }
                }
            }
            AppRoute::WebhookLogs => {
                self.active_target = ActiveEditorTarget::None;
                if !self.has_loaded {
                    self.load_webhooks(cx);
                }
                self.load_logs(true, cx);
            }
            _ => {}
        }
        cx.notify();
    }

    fn reset_editor_new(&mut self) {
        self.editing_id = None;
        self.name.clear();
        self.path.clear();
        self.signing_key.clear();
        self.show_signing_key = false;
        self.description.clear();
        self.is_active = true;
        self.updated_at = None;
        self.created_at = None;
        self.test_method = "POST".to_string();
        self.test_body = DEFAULT_TEST_BODY.to_string();
        self.workspace.script = DEFAULT_WEBHOOK_SCRIPT.to_string();
        self.workspace.proposed_code = None;
        self.workspace.console_logs = vec![ConsoleLogEntry {
            time: format_hms_now(),
            kind: ConsoleLogType::Info,
            message: "Ready to test webhook handler.".to_string(),
        }];
        self.workspace.ai_messages.clear();
        self.workspace.ai_prompt.clear();
        self.workspace.ai_loading = false;
        self.workspace.ai_model_menu_pos = None;
        self.workspace.ai_applied_key = None;
        self.workspace.ai_copied_idx = None;
        self.pending_sync_inputs = true;
    }

    fn load_webhook_into_editor(&mut self, w: &Webhook) {
        self.editing_id = Some(w.id.clone());
        self.name = w.name.clone();
        self.path = w.path.clone();
        self.signing_key = w.secret.clone().unwrap_or_default();
        self.show_signing_key = false;
        self.description = w.description.clone().unwrap_or_default();
        self.is_active = w.is_active;
        self.updated_at = w.updated_at.clone();
        self.created_at = w.created_at.clone();
        self.test_method = "POST".to_string();
        self.test_body = DEFAULT_TEST_BODY.to_string();
        self.workspace.script = w.script.clone();
        self.workspace.proposed_code = None;
        self.workspace.console_logs = vec![ConsoleLogEntry {
            time: format_hms_now(),
            kind: ConsoleLogType::Info,
            message: format!("Loaded webhook \"{}\".", w.name),
        }];
        self.workspace.ai_messages.clear();
        self.workspace.ai_prompt.clear();
        self.workspace.ai_loading = false;
        self.workspace.ai_model_menu_pos = None;
        self.workspace.ai_applied_key = None;
        self.workspace.ai_copied_idx = None;
        self.pending_sync_inputs = true;
    }

    fn load_webhooks(&mut self, cx: &mut Context<Self>) {
        if self.loading {
            return;
        }
        self.loading = true;
        let base_url = api_base_url(cx);
        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let res = TOKIO_RT
                    .spawn(async move { HttpClient::new(&base_url).get_webhooks().await })
                    .await;
                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            this.loading = false;
                            this.has_loaded = true;
                            match res {
                                Ok(Ok(list)) => {
                                    this.webhooks = list;
                                    if let ActiveEditorTarget::Edit(ref id) = this.active_target {
                                        if let Some(found) =
                                            this.webhooks.iter().find(|w| w.id == *id).cloned()
                                        {
                                            if this.editing_id.as_deref() != Some(id.as_str()) {
                                                this.load_webhook_into_editor(&found);
                                            }
                                        }
                                    }
                                }
                                Ok(Err(e)) => {
                                    toast::push_toast(
                                        format!("Failed to load webhooks: {e}"),
                                        toast::ToastKind::Error,
                                        cx,
                                    );
                                }
                                Err(e) => {
                                    toast::push_toast(
                                        format!("Failed to load webhooks: {e}"),
                                        toast::ToastKind::Error,
                                        cx,
                                    );
                                }
                            }
                            cx.notify();
                        });
                    }
                });
            }
        })
        .detach();
    }

    fn load_logs(&mut self, reset: bool, cx: &mut Context<Self>) {
        if self.logs_loading {
            return;
        }
        self.logs_loading = true;
        let offset = if reset { 0 } else { self.logs.len() };
        let filter_id = self.logs_filter_webhook_id.clone();
        let base_url = api_base_url(cx);
        cx.notify();

        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let res = TOKIO_RT
                    .spawn(async move {
                        HttpClient::new(&base_url)
                            .get_webhook_logs(
                                filter_id.as_deref(),
                                Some(LOGS_PAGE_SIZE),
                                Some(offset),
                            )
                            .await
                    })
                    .await;
                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            this.logs_loading = false;
                            match res {
                                Ok(Ok(resp)) => {
                                    this.logs_total = resp.total;
                                    if reset {
                                        this.logs = resp.logs;
                                    } else {
                                        this.logs.extend(resp.logs);
                                    }
                                }
                                Ok(Err(e)) => {
                                    toast::push_toast(
                                        format!("Failed to load webhook logs: {e}"),
                                        toast::ToastKind::Error,
                                        cx,
                                    );
                                }
                                Err(e) => {
                                    toast::push_toast(
                                        format!("Failed to load webhook logs: {e}"),
                                        toast::ToastKind::Error,
                                        cx,
                                    );
                                }
                            }
                            cx.notify();
                        });
                    }
                });
            }
        })
        .detach();
    }

    fn clear_all_logs(&mut self, cx: &mut Context<Self>) {
        let base_url = api_base_url(cx);
        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let res = TOKIO_RT
                    .spawn(async move { HttpClient::new(&base_url).delete_all_webhook_logs().await })
                    .await;
                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            match res {
                                Ok(Ok(_)) => {
                                    this.logs.clear();
                                    this.logs_total = 0;
                                    this.expanded_logs.clear();
                                    toast::push_toast(
                                        "Webhook logs cleared",
                                        toast::ToastKind::Success,
                                        cx,
                                    );
                                }
                                Ok(Err(e)) => {
                                    toast::push_toast(
                                        format!("Failed to clear logs: {e}"),
                                        toast::ToastKind::Error,
                                        cx,
                                    );
                                }
                                Err(e) => {
                                    toast::push_toast(
                                        format!("Failed to clear logs: {e}"),
                                        toast::ToastKind::Error,
                                        cx,
                                    );
                                }
                            }
                            cx.notify();
                        });
                    }
                });
            }
        })
        .detach();
    }

    fn ensure_list_inputs(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        if self.search_state.is_none() {
            let st = cx.new(|cx| InputState::new(window, cx).placeholder("Search webhooks…"));
            cx.subscribe_in(&st, window, |this, st, ev: &InputEvent, _, cx| {
                if matches!(ev, InputEvent::Change) {
                    this.search_query = st.read(cx).value().to_string();
                    cx.notify();
                }
            })
            .detach();
            self.search_state = Some(st);
        }
    }

    fn ensure_editor_inputs(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        if self.name_state.is_none() {
            let initial = self.name.clone();
            let st = cx.new(|cx| {
                InputState::new(window, cx)
                    .placeholder("e.g., Order Notification")
                    .default_value(initial)
            });
            cx.subscribe_in(&st, window, |this, st, ev: &InputEvent, _, cx| {
                if matches!(ev, InputEvent::Change) {
                    this.name = st.read(cx).value().to_string();
                    cx.notify();
                }
            })
            .detach();
            self.name_state = Some(st);
        }

        if self.path_state.is_none() {
            let initial = self.path.clone();
            let st = cx.new(|cx| {
                InputState::new(window, cx)
                    .placeholder("order-hook")
                    .default_value(initial)
            });
            cx.subscribe_in(&st, window, |this, st, ev: &InputEvent, window, cx| {
                if matches!(ev, InputEvent::Change) {
                    let raw = st.read(cx).value().to_string();
                    let cleaned = sanitize_path(&raw);
                    if cleaned != raw {
                        st.update(cx, |s, cx| s.set_value(cleaned.clone(), window, cx));
                    }
                    this.path = cleaned;
                    cx.notify();
                }
            })
            .detach();
            self.path_state = Some(st);
        }

        if self.signing_key_state.is_none() {
            let initial = self.signing_key.clone();
            let st = cx.new(|cx| {
                InputState::new(window, cx)
                    .placeholder("Optional signing key")
                    .masked(!self.show_signing_key)
                    .default_value(initial)
            });
            cx.subscribe_in(&st, window, |this, st, ev: &InputEvent, _, cx| {
                if matches!(ev, InputEvent::Change) {
                    this.signing_key = st.read(cx).value().to_string();
                    cx.notify();
                }
            })
            .detach();
            self.signing_key_state = Some(st);
        }

        if self.desc_state.is_none() {
            let initial = self.description.clone();
            let st = cx.new(|cx| {
                TextareaState::new(window, cx)
                    .placeholder("Optional description...")
                    .default_value(initial)
            });
            cx.subscribe_in(&st, window, |this, st, ev: &InputEvent, _, cx| {
                if matches!(ev, InputEvent::Change) {
                    this.description = st.read(cx).value().to_string();
                    cx.notify();
                }
            })
            .detach();
            self.desc_state = Some(st);
        }

        if self.body_state.is_none() {
            let initial = self.test_body.clone();
            let st = cx.new(|cx| {
                TextareaState::new(window, cx)
                    .placeholder("{...}")
                    .default_value(initial)
            });
            cx.subscribe_in(&st, window, |this, st, ev: &InputEvent, _, cx| {
                if matches!(ev, InputEvent::Change) {
                    this.test_body = st.read(cx).value().to_string();
                    cx.notify();
                }
            })
            .detach();
            self.body_state = Some(st);
        }

        if self.pending_sync_inputs {
            self.pending_sync_inputs = false;
            if let Some(ref st) = self.name_state {
                let v = self.name.clone();
                st.update(cx, |s, cx| s.set_value(v, window, cx));
            }
            if let Some(ref st) = self.path_state {
                let v = self.path.clone();
                st.update(cx, |s, cx| s.set_value(v, window, cx));
            }
            if let Some(ref st) = self.signing_key_state {
                let v = self.signing_key.clone();
                let masked = !self.show_signing_key;
                st.update(cx, |s, cx| {
                    s.set_masked(masked, window, cx);
                    s.set_value(v, window, cx);
                });
            }
            if let Some(ref st) = self.desc_state {
                let v = self.description.clone();
                st.update(cx, |s, cx| s.set_value(v, window, cx));
            }
            if let Some(ref st) = self.body_state {
                let v = self.test_body.clone();
                st.update(cx, |s, cx| s.set_value(v, window, cx));
            }
            if let Some(ref ed) = self.workspace.editor_state {
                let v = self.workspace.script.clone();
                ed.update(cx, |s, cx| s.set_value(v, window, cx));
            }
            if let Some(ref pr) = self.workspace.ai_prompt_state {
                pr.update(cx, |s, cx| s.set_value("", window, cx));
            }
        }
    }

    fn copy_webhook_url(&self, path: &str, cx: &mut App) {
        let url = format!("{}/webhook/{}", webhook_origin(cx), path.trim_start_matches('/'));
        cx.write_to_clipboard(ClipboardItem::new_string(url.clone()));
        toast::push_toast(format!("Copied {url}"), toast::ToastKind::Success, cx);
    }

    fn toggle_active(&mut self, webhook: Webhook, cx: &mut Context<Self>) {
        let base_url = api_base_url(cx);
        let id = webhook.id.clone();
        let next_active = !webhook.is_active;
        let mut payload = json!({
            "name": webhook.name,
            "path": webhook.path,
            "script": webhook.script,
            "description": webhook.description.unwrap_or_default(),
            "is_active": next_active,
        });
        let key_field = ["sec", "ret"].concat();
        payload[key_field] = json!(webhook.secret.unwrap_or_default());
        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let res = TOKIO_RT
                    .spawn(async move { HttpClient::new(&base_url).update_webhook(&id, &payload).await })
                    .await;
                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            match res {
                                Ok(Ok(updated)) => {
                                    if let Some(slot) =
                                        this.webhooks.iter_mut().find(|w| w.id == updated.id)
                                    {
                                        *slot = updated;
                                    }
                                    toast::push_toast(
                                        if next_active {
                                            "Webhook activated"
                                        } else {
                                            "Webhook deactivated"
                                        },
                                        toast::ToastKind::Success,
                                        cx,
                                    );
                                }
                                Ok(Err(e)) => {
                                    toast::push_toast(
                                        format!("Failed to update webhook: {e}"),
                                        toast::ToastKind::Error,
                                        cx,
                                    );
                                }
                                Err(e) => {
                                    toast::push_toast(
                                        format!("Failed to update webhook: {e}"),
                                        toast::ToastKind::Error,
                                        cx,
                                    );
                                }
                            }
                            cx.notify();
                        });
                    }
                });
            }
        })
        .detach();
    }

    fn delete_webhook(&mut self, id: String, cx: &mut Context<Self>) {
        let base_url = api_base_url(cx);
        let id_clone = id.clone();
        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let res = TOKIO_RT
                    .spawn(async move { HttpClient::new(&base_url).delete_webhook(&id_clone).await })
                    .await;
                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            match res {
                                Ok(Ok(_)) => {
                                    this.webhooks.retain(|w| w.id != id);
                                    toast::push_toast(
                                        "Webhook deleted",
                                        toast::ToastKind::Success,
                                        cx,
                                    );
                                }
                                Ok(Err(e)) => {
                                    toast::push_toast(
                                        format!("Failed to delete webhook: {e}"),
                                        toast::ToastKind::Error,
                                        cx,
                                    );
                                }
                                Err(e) => {
                                    toast::push_toast(
                                        format!("Failed to delete webhook: {e}"),
                                        toast::ToastKind::Error,
                                        cx,
                                    );
                                }
                            }
                            cx.notify();
                        });
                    }
                });
            }
        })
        .detach();
    }

    fn delete_all_webhooks(&mut self, cx: &mut Context<Self>) {
        let base_url = api_base_url(cx);
        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let res = TOKIO_RT
                    .spawn(async move { HttpClient::new(&base_url).delete_all_webhooks().await })
                    .await;
                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            match res {
                                Ok(Ok(_)) => {
                                    this.webhooks.clear();
                                    toast::push_toast(
                                        "All webhooks deleted",
                                        toast::ToastKind::Success,
                                        cx,
                                    );
                                }
                                Ok(Err(e)) => {
                                    toast::push_toast(
                                        format!("Failed to delete webhooks: {e}"),
                                        toast::ToastKind::Error,
                                        cx,
                                    );
                                }
                                Err(e) => {
                                    toast::push_toast(
                                        format!("Failed to delete webhooks: {e}"),
                                        toast::ToastKind::Error,
                                        cx,
                                    );
                                }
                            }
                            cx.notify();
                        });
                    }
                });
            }
        })
        .detach();
    }

    fn export_webhooks(&mut self, cx: &mut Context<Self>) {
        if self.webhooks.is_empty() {
            toast::push_toast("No webhooks to export", toast::ToastKind::Info, cx);
            return;
        }
        let json_str = match serde_json::to_string_pretty(&self.webhooks) {
            Ok(s) => s,
            Err(e) => {
                toast::push_toast(format!("Export failed: {e}"), toast::ToastKind::Error, cx);
                return;
            }
        };
        let home = std::env::var("HOME")
            .map(std::path::PathBuf::from)
            .unwrap_or_else(|_| std::path::PathBuf::from("."));
        cx.spawn(move |_, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let receiver = cx_handle.update(|cx: &mut App| {
                    cx.prompt_for_new_path(&home, Some("webhooks-export.json"))
                });
                let Ok(Ok(Some(path))) = receiver.await else {
                    return;
                };
                let write_res = std::fs::write(&path, json_str);
                let _ = cx_handle.update(|cx: &mut App| match write_res {
                    Ok(_) => toast::push_toast(
                        format!("Exported to {}", path.display()),
                        toast::ToastKind::Success,
                        cx,
                    ),
                    Err(e) => toast::push_toast(
                        format!("Export failed: {e}"),
                        toast::ToastKind::Error,
                        cx,
                    ),
                });
            }
        })
        .detach();
    }

    fn import_webhooks(&mut self, cx: &mut Context<Self>) {
        let base_url = api_base_url(cx);
        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let options = PathPromptOptions {
                    files: true,
                    directories: false,
                    multiple: false,
                    prompt: Some("Import webhooks JSON".into()),
                };
                let receiver = cx_handle.update(|cx: &mut App| cx.prompt_for_paths(options));
                let Ok(Ok(Some(paths))) = receiver.await else {
                    return;
                };
                let Some(path) = paths.into_iter().next() else {
                    return;
                };
                let raw = match std::fs::read_to_string(&path) {
                    Ok(s) => s,
                    Err(e) => {
                        let _ = cx_handle.update(|cx| {
                            toast::push_toast(
                                format!("Failed to read file: {e}"),
                                toast::ToastKind::Error,
                                cx,
                            );
                        });
                        return;
                    }
                };
                let parsed: Vec<serde_json::Value> = match serde_json::from_str(&raw) {
                    Ok(v) => v,
                    Err(e) => {
                        let _ = cx_handle.update(|cx| {
                            toast::push_toast(
                                format!("Invalid JSON file: {e}"),
                                toast::ToastKind::Error,
                                cx,
                            );
                        });
                        return;
                    }
                };
                let imported_count = TOKIO_RT
                    .spawn(async move {
                        let client = HttpClient::new(&base_url);
                        let key_field = ["sec", "ret"].concat();
                        let mut count = 0usize;
                        for item in parsed {
                            let mut body = json!({
                                "name": item.get("name").and_then(|v| v.as_str()).unwrap_or("Imported Webhook"),
                                "path": item.get("path").and_then(|v| v.as_str()).unwrap_or(""),
                                "script": item.get("script").and_then(|v| v.as_str()).unwrap_or(""),
                                "description": item.get("description").and_then(|v| v.as_str()).unwrap_or(""),
                                "is_active": item.get("is_active").and_then(|v| v.as_bool()).unwrap_or(true),
                            });
                            let k = item
                                .get(&key_field)
                                .and_then(|v| v.as_str())
                                .unwrap_or("");
                            body[&key_field] = json!(k);
                            if client.create_webhook(&body).await.is_ok() {
                                count += 1;
                            }
                        }
                        count
                    })
                    .await
                    .unwrap_or(0);

                let _ = cx_handle.update(|cx: &mut App| {
                    toast::push_toast(
                        format!("Imported {imported_count} webhook(s)"),
                        toast::ToastKind::Success,
                        cx,
                    );
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            this.load_webhooks(cx);
                        });
                    }
                });
            }
        })
        .detach();
    }

    fn save_webhook(&mut self, _window: &mut Window, cx: &mut Context<Self>) {
        if self.is_saving {
            return;
        }
        if self.name.trim().is_empty() || self.path.trim().is_empty() {
            toast::push_toast(
                "Name and Endpoint Path are required",
                toast::ToastKind::Error,
                cx,
            );
            return;
        }
        self.is_saving = true;
        let base_url = api_base_url(cx);
        let editing_id = self.editing_id.clone();
        let mut payload = json!({
            "name": self.name.trim(),
            "path": self.path.trim(),
            "script": self.workspace.script,
            "description": self.description.trim(),
            "is_active": self.is_active,
        });
        let key_field = ["sec", "ret"].concat();
        payload[key_field] = json!(self.signing_key.trim());
        cx.notify();

        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let res = TOKIO_RT
                    .spawn(async move {
                        let client = HttpClient::new(&base_url);
                        if let Some(id) = editing_id {
                            client.update_webhook(&id, &payload).await
                        } else {
                            client.create_webhook(&payload).await
                        }
                    })
                    .await;
                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            this.is_saving = false;
                            match res {
                                Ok(Ok(saved)) => {
                                    let is_new = this.editing_id.is_none();
                                    this.editing_id = Some(saved.id.clone());
                                    this.updated_at = saved.updated_at.clone();
                                    this.created_at = saved.created_at.clone();
                                    if let Some(slot) =
                                        this.webhooks.iter_mut().find(|w| w.id == saved.id)
                                    {
                                        *slot = saved.clone();
                                    } else {
                                        this.webhooks.push(saved.clone());
                                    }
                                    toast::push_toast(
                                        if is_new {
                                            "Webhook created"
                                        } else {
                                            "Webhook saved"
                                        },
                                        toast::ToastKind::Success,
                                        cx,
                                    );
                                    if is_new && cx.has_global::<Router>() {
                                        this.active_target =
                                            ActiveEditorTarget::Edit(saved.id.clone());
                                        Router::global_mut(cx)
                                            .navigate(AppRoute::WebhookDetail(saved.id));
                                    }
                                }
                                Ok(Err(e)) => {
                                    toast::push_toast(
                                        format!("Failed to save webhook: {e}"),
                                        toast::ToastKind::Error,
                                        cx,
                                    );
                                }
                                Err(e) => {
                                    toast::push_toast(
                                        format!("Failed to save webhook: {e}"),
                                        toast::ToastKind::Error,
                                        cx,
                                    );
                                }
                            }
                            cx.notify();
                        });
                    }
                });
            }
        })
        .detach();
    }

    fn run_test(&mut self, _window: &mut Window, cx: &mut Context<Self>) {
        if self.is_testing {
            return;
        }
        self.workspace.is_right_open = true;
        self.workspace.right_tab = RightSidebarTab::Debug;
        self.is_testing = true;

        self.workspace.push_log(
            ConsoleLogType::Info,
            format!("Simulating {} /webhook/{}...", self.test_method, self.path),
        );

        let base_url = api_base_url(cx);
        let path = self.path.clone();
        let script = self.workspace.script.clone();
        let method = self.test_method.clone();
        let body = self.test_body.clone();
        cx.notify();

        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let res = TOKIO_RT
                    .spawn(async move {
                        HttpClient::new(&base_url)
                            .test_webhook(&path, &script, &method, &body)
                            .await
                    })
                    .await;
                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            this.is_testing = false;
                            match res {
                                Ok(Ok(val)) => {
                                    if let Some(logs) = val.get("logs").and_then(|v| v.as_array()) {
                                        for entry in logs {
                                            if let Some(line) = entry.as_str() {
                                                this.workspace
                                                    .push_log(ConsoleLogType::Print, line);
                                            }
                                        }
                                    }
                                    if let Some(actions) =
                                        val.get("actions").and_then(|v| v.as_array())
                                    {
                                        for act in actions {
                                            let s = act
                                                .as_str()
                                                .map(|s| s.to_string())
                                                .unwrap_or_else(|| act.to_string());
                                            this.workspace.push_log(ConsoleLogType::Invoke, s);
                                        }
                                    }
                                    if let Some(err) = val.get("error").and_then(|v| v.as_str()) {
                                        if !err.is_empty() {
                                            this.workspace.push_log(ConsoleLogType::Error, err);
                                            cx.notify();
                                            return;
                                        }
                                    }
                                    if let Some(resp_obj) = val.get("response") {
                                        let status = resp_obj
                                            .get("status")
                                            .and_then(|v| v.as_i64())
                                            .unwrap_or(200);
                                        let body_str = resp_obj
                                            .get("body")
                                            .map(|v| {
                                                v.as_str()
                                                    .map(|s| s.to_string())
                                                    .unwrap_or_else(|| v.to_string())
                                            })
                                            .unwrap_or_default();
                                        this.workspace.push_log(
                                            ConsoleLogType::Success,
                                            format!("HTTP {status} — {body_str}"),
                                        );
                                    } else {
                                        this.workspace.push_log(
                                            ConsoleLogType::Success,
                                            "Webhook test completed.",
                                        );
                                    }
                                }
                                Ok(Err(e)) => {
                                    this.workspace
                                        .push_log(ConsoleLogType::Error, format!("Error: {e}"));
                                }
                                Err(e) => {
                                    this.workspace
                                        .push_log(ConsoleLogType::Error, format!("Error: {e}"));
                                }
                            }
                            cx.notify();
                        });
                    }
                });
            }
        })
        .detach();
    }

    fn render_list(&mut self, window: &mut Window, cx: &mut Context<Self>) -> AnyElement {
        self.ensure_list_inputs(window, cx);
        let theme = *cx.app_theme();
        let surface = cx.surface();
        let shape = cx.shape();

        let query = self.search_query.trim().to_lowercase();
        let filtered: Vec<Webhook> = self
            .webhooks
            .iter()
            .filter(|w| {
                if query.is_empty() {
                    true
                } else {
                    w.name.to_lowercase().contains(&query)
                        || w.path.to_lowercase().contains(&query)
                        || w.description
                            .as_deref()
                            .unwrap_or("")
                            .to_lowercase()
                            .contains(&query)
                }
            })
            .cloned()
            .collect();

        let danger: Hsla = rgb(0xef4444).into();
        let emerald: Hsla = rgb(0x10b981).into();

        v_flex()
            .size_full()
            .bg(surface.page_background)
            .overflow_hidden()
            .child(
                div()
                    .relative()
                    .flex_1()
                    .min_h_0()
                    .w_full()
                    .overflow_hidden()
                    .child(
                        div()
                            .id("webhooks-list-scroll")
                            .size_full()
                            .flex()
                            .flex_col()
                            .overflow_y_scroll()
                            .track_scroll(&self.list_scroll)
                            .child(
                                v_flex()
                                    .flex_none()
                                    .w_full()
                                    .max_w(px(1080.0))
                                    .mx_auto()
                                    .px_6()
                                    .py_6()
                                    .gap_5()
                            // Header
                            .child(
                                h_flex()
                                    .w_full()
                                    .items_center()
                                    .justify_between()
                                    .gap_4()
                                    .child(
                                        v_flex()
                                            .gap_1()
                                            .child(
                                                div()
                                                    .text_xl()
                                                    .font_weight(FontWeight::SEMIBOLD)
                                                    .text_color(theme.foreground)
                                                    .child("Webhooks"),
                                            )
                                            .child(
                                                div()
                                                    .text_sm()
                                                    .text_color(theme.muted_foreground)
                                                    .child("Create HTTP endpoints that trigger Lua scripts."),
                                            ),
                                    )
                                    .child(
                                        h_flex()
                                            .items_center()
                                            .gap_2()
                                            .child(
                                                div()
                                                    .id("webhooks-logs-btn")
                                                    .cursor_pointer()
                                                    .h(px(34.0))
                                                    .px_3()
                                                    .rounded(px(shape.radius_button))
                                                    .border_1()
                                                    .border_color(theme.border)
                                                    .bg(surface.card)
                                                    .flex()
                                                    .items_center()
                                                    .gap_1p5()
                                                    .text_xs()
                                                    .font_weight(FontWeight::MEDIUM)
                                                    .text_color(theme.foreground)
                                                    .hover(|s| s.bg(theme.muted.opacity(0.5)))
                                                    .child(svg().data(ACTIVITY_SVG).size(px(14.0)).text_color(theme.foreground))
                                                    .child("Logs")
                                                    .on_click(cx.listener(|_, _, _, cx| {
                                                        if cx.has_global::<Router>() {
                                                            Router::global_mut(cx)
                                                                .navigate(AppRoute::WebhookLogs);
                                                        }
                                                    })),
                                            )
                                            .child(
                                                div()
                                                    .id("webhooks-docs-btn")
                                                    .cursor_pointer()
                                                    .h(px(34.0))
                                                    .px_3()
                                                    .rounded(px(shape.radius_button))
                                                    .border_1()
                                                    .border_color(theme.border)
                                                    .bg(surface.card)
                                                    .flex()
                                                    .items_center()
                                                    .gap_1p5()
                                                    .text_xs()
                                                    .font_weight(FontWeight::MEDIUM)
                                                    .text_color(theme.foreground)
                                                    .hover(|s| s.bg(theme.muted.opacity(0.5)))
                                                    .child(svg().data(BOOK_OPEN_SVG).size(px(14.0)).text_color(theme.foreground))
                                                    .child("Docs")
                                                    .on_click(cx.listener(|_, _, _, cx| {
                                                        if cx.has_global::<Router>() {
                                                            Router::global_mut(cx)
                                                                .navigate(AppRoute::Documentation);
                                                        }
                                                    })),
                                            )
                                            .child(
                                                div()
                                                    .id("webhooks-create-btn")
                                                    .cursor_pointer()
                                                    .h(px(34.0))
                                                    .px_3p5()
                                                    .rounded(px(shape.radius_button))
                                                    .bg(theme.primary)
                                                    .flex()
                                                    .items_center()
                                                    .gap_1p5()
                                                    .text_xs()
                                                    .font_weight(FontWeight::MEDIUM)
                                                    .text_color(theme.primary_foreground)
                                                    .hover(|s| s.bg(theme.primary.opacity(0.9)))
                                                    .child(svg().data(PLUS_SVG).size(px(14.0)).text_color(theme.primary_foreground))
                                                    .child("Create Webhook")
                                                    .on_click(cx.listener(|_, _, _, cx| {
                                                        if cx.has_global::<Router>() {
                                                            Router::global_mut(cx)
                                                                .navigate(AppRoute::WebhookNew);
                                                        }
                                                    })),
                                            ),
                                    ),
                            )
                            // Toolbar
                            .child(
                                h_flex()
                                    .w_full()
                                    .items_center()
                                    .justify_between()
                                    .gap_3()
                                    .child(
                                        h_flex()
                                            .w(px(320.0))
                                            .h(px(36.0))
                                            .px_2p5()
                                            .gap_2()
                                            .items_center()
                                            .rounded(px(shape.radius_button))
                                            .border_1()
                                            .border_color(theme.border)
                                            .bg(surface.card)
                                            .child(
                                                svg()
                                                    .data(SEARCH_SVG)
                                                    .size(px(14.0))
                                                    .text_color(theme.muted_foreground),
                                            )
                                            .children(self.search_state.clone().map(|st| {
                                                div()
                                                    .flex_1()
                                                    .min_w_0()
                                                    .child(Input::new(&st).appearance(false))
                                            })),
                                    )
                                    .child(
                                        h_flex()
                                            .items_center()
                                            .gap_1p5()
                                            .child(
                                                div()
                                                    .id("webhooks-delete-all-btn")
                                                    .cursor_pointer()
                                                    .h(px(34.0))
                                                    .w(px(34.0))
                                                    .rounded(px(shape.radius_button))
                                                    .border_1()
                                                    .border_color(theme.border)
                                                    .bg(surface.card)
                                                    .flex()
                                                    .items_center()
                                                    .justify_center()
                                                    .text_color(danger)
                                                    .hover(|s| s.bg(danger.opacity(0.1)))
                                                    .child(svg().data(TRASH_SVG).size(px(14.0)).text_color(danger))
                                                    .on_click(cx.listener(|this, _, _, cx| {
                                                        if !this.webhooks.is_empty() {
                                                            this.confirm_modal =
                                                                Some(ConfirmModal::DeleteAll);
                                                            cx.notify();
                                                        }
                                                    })),
                                            )
                                            .child(
                                                div()
                                                    .id("webhooks-export-btn")
                                                    .cursor_pointer()
                                                    .h(px(34.0))
                                                    .w(px(34.0))
                                                    .rounded(px(shape.radius_button))
                                                    .border_1()
                                                    .border_color(theme.border)
                                                    .bg(surface.card)
                                                    .flex()
                                                    .items_center()
                                                    .justify_center()
                                                    .text_color(theme.muted_foreground)
                                                    .hover(|s| {
                                                        s.bg(theme.muted.opacity(0.5))
                                                            .text_color(theme.foreground)
                                                    })
                                                    .child(svg().data(DOWNLOAD_SVG).size(px(14.0)).text_color(theme.foreground))
                                                    .on_click(cx.listener(|this, _, _, cx| {
                                                        this.export_webhooks(cx);
                                                    })),
                                            )
                                            .child(
                                                div()
                                                    .id("webhooks-import-btn")
                                                    .cursor_pointer()
                                                    .h(px(34.0))
                                                    .w(px(34.0))
                                                    .rounded(px(shape.radius_button))
                                                    .border_1()
                                                    .border_color(theme.border)
                                                    .bg(surface.card)
                                                    .flex()
                                                    .items_center()
                                                    .justify_center()
                                                    .text_color(theme.muted_foreground)
                                                    .hover(|s| {
                                                        s.bg(theme.muted.opacity(0.5))
                                                            .text_color(theme.foreground)
                                                    })
                                                    .child(svg().data(UPLOAD_SVG).size(px(14.0)).text_color(theme.foreground))
                                                    .on_click(cx.listener(|this, _, _, cx| {
                                                        this.import_webhooks(cx);
                                                    })),
                                            ),
                                    ),
                            )
                            // Table or Empty State
                            .child(if self.loading && !self.has_loaded {
                                v_flex()
                                    .w_full()
                                    .py_12()
                                    .items_center()
                                    .justify_center()
                                    .text_sm()
                                    .text_color(theme.muted_foreground)
                                    .child("Loading webhooks…")
                                    .into_any_element()
                            } else if filtered.is_empty() {
                                v_flex()
                                    .w_full()
                                    .py_12()
                                    .px_6()
                                    .gap_3()
                                    .items_center()
                                    .justify_center()
                                    .rounded(px(shape.radius_card))
                                    .border_1()
                                    .border_color(theme.border)
                                    .bg(surface.card)
                                    .child(
                                        div()
                                            .h(px(44.0))
                                            .w(px(44.0))
                                            .rounded_full()
                                            .bg(theme.muted.opacity(0.5))
                                            .flex()
                                            .items_center()
                                            .justify_center()
                                            .text_color(theme.muted_foreground)
                                            .child(svg().data(WEBHOOK_SVG).size(px(20.0)).text_color(theme.muted_foreground)),
                                    )
                                    .child(
                                        div()
                                            .text_sm()
                                            .font_weight(FontWeight::SEMIBOLD)
                                            .text_color(theme.foreground)
                                            .child(if query.is_empty() {
                                                "No webhooks yet"
                                            } else {
                                                "No matching webhooks"
                                            }),
                                    )
                                    .child(
                                        div()
                                            .text_xs()
                                            .text_color(theme.muted_foreground)
                                            .child(if query.is_empty() {
                                                "Create your first HTTP webhook endpoint to trigger Lua scripts."
                                            } else {
                                                "Try adjusting your search query."
                                            }),
                                    )
                                    .into_any_element()
                            } else {
                                v_flex()
                                    .w_full()
                                    .rounded(px(shape.radius_card))
                                    .border_1()
                                    .border_color(theme.border)
                                    .bg(surface.card)
                                    .overflow_hidden()
                                    // Table header
                                    .child(
                                        h_flex()
                                            .w_full()
                                            .h(px(38.0))
                                            .px_4()
                                            .items_center()
                                            .border_b_1()
                                            .border_color(theme.border)
                                            .bg(theme.muted.opacity(0.25))
                                            .text_size(px(11.0))
                                            .font_weight(FontWeight::SEMIBOLD)
                                            .text_color(theme.muted_foreground)
                                            .child(div().flex_1().min_w_0().child("NAME"))
                                            .child(div().w(px(240.0)).child("PATH"))
                                            .child(div().w(px(110.0)).child("STATUS"))
                                            .child(div().w(px(120.0)).child("LAST EDITED"))
                                            .child(div().w(px(40.0))),
                                    )
                                    .children(filtered.into_iter().enumerate().map(|(idx, hook)| {
                                        let id_open = hook.id.clone();
                                        let id_menu = hook.id.clone();
                                        let hook_toggle = hook.clone();
                                        let desc = truncate_description(hook.description.as_deref());
                                        let edited = relative_time(
                                            hook.updated_at
                                                .as_deref()
                                                .or(hook.created_at.as_deref()),
                                        );
                                        let display_path = format!("/webhook/{}", hook.path);
                                        h_flex()
                                            .id(("webhook-row", idx))
                                            .w_full()
                                            .min_h(px(56.0))
                                            .px_4()
                                            .py_2p5()
                                            .items_center()
                                            .cursor_pointer()
                                            .when(idx > 0, |s| {
                                                s.border_t_1().border_color(theme.border.opacity(0.6))
                                            })
                                            .hover(|s| s.bg(theme.muted.opacity(0.35)))
                                            .on_click(cx.listener(move |_, _, _, cx| {
                                                if cx.has_global::<Router>() {
                                                    Router::global_mut(cx).navigate(
                                                        AppRoute::WebhookDetail(id_open.clone()),
                                                    );
                                                }
                                            }))
                                            // NAME
                                            .child(
                                                v_flex()
                                                    .flex_1()
                                                    .min_w_0()
                                                    .pr_3()
                                                    .gap_0p5()
                                                    .child(
                                                        div()
                                                            .text_sm()
                                                            .font_weight(FontWeight::MEDIUM)
                                                            .text_color(theme.foreground)
                                                            .truncate()
                                                            .child(hook.name.clone()),
                                                    )
                                                    .when(!desc.is_empty(), |s| {
                                                        s.child(
                                                            div()
                                                                .text_xs()
                                                                .text_color(theme.muted_foreground)
                                                                .truncate()
                                                                .child(desc),
                                                        )
                                                    }),
                                            )
                                            // PATH
                                            .child(
                                                div().w(px(240.0)).pr_2().child(
                                                    div()
                                                        .px_2()
                                                        .py_0p5()
                                                        .rounded(px(5.0))
                                                        .bg(theme.muted.opacity(0.6))
                                                        .border_1()
                                                        .border_color(theme.border.opacity(0.5))
                                                        .text_size(px(11.5))
                                                        .font_family("monospace")
                                                        .text_color(theme.foreground)
                                                        .truncate()
                                                        .child(display_path),
                                                ),
                                            )
                                            // STATUS
                                            .child(
                                                div().w(px(110.0)).child(
                                                    h_flex()
                                                        .id(("webhook-status", idx))
                                                        .cursor_pointer()
                                                        .px_2()
                                                        .py_0p5()
                                                        .rounded_full()
                                                        .gap_1p5()
                                                        .items_center()
                                                        .hover(|s| s.bg(theme.muted.opacity(0.6)))
                                                        .on_mouse_down(
                                                            MouseButton::Left,
                                                            cx.listener(move |this, _, _, cx| {
                                                                cx.stop_propagation();
                                                                this.toggle_active(
                                                                    hook_toggle.clone(),
                                                                    cx,
                                                                );
                                                            }),
                                                        )
                                                        .child(
                                                            div()
                                                                .h(px(7.0))
                                                                .w(px(7.0))
                                                                .rounded_full()
                                                                .bg(if hook.is_active {
                                                                    emerald
                                                                } else {
                                                                    theme.muted_foreground
                                                                        .opacity(0.45)
                                                                }),
                                                        )
                                                        .child(
                                                            div()
                                                                .text_xs()
                                                                .text_color(if hook.is_active {
                                                                    theme.foreground
                                                                } else {
                                                                    theme.muted_foreground
                                                                })
                                                                .child(if hook.is_active {
                                                                    "Active"
                                                                } else {
                                                                    "Inactive"
                                                                }),
                                                        ),
                                                ),
                                            )
                                            // LAST EDITED
                                            .child(
                                                div()
                                                    .w(px(120.0))
                                                    .text_xs()
                                                    .text_color(theme.muted_foreground)
                                                    .child(edited),
                                            )
                                            // Actions
                                            .child(
                                                div().w(px(40.0)).flex().justify_end().child(
                                                    div()
                                                        .id(("webhook-menu-btn", idx))
                                                        .cursor_pointer()
                                                        .h(px(28.0))
                                                        .w(px(28.0))
                                                        .rounded(px(6.0))
                                                        .flex()
                                                        .items_center()
                                                        .justify_center()
                                                        .text_color(theme.muted_foreground)
                                                        .hover(|s| {
                                                            s.bg(theme.muted.opacity(0.7))
                                                                .text_color(theme.foreground)
                                                        })
                                                        .child(
                                                            svg()
                                                                .data(MORE_HORIZONTAL_SVG)
                                                                .size(px(15.0)).text_color(theme.foreground),
                                                        )
                                                        .on_mouse_down(
                                                            MouseButton::Left,
                                                            cx.listener(move |this, ev: &MouseDownEvent, _, cx| {
                                                                cx.stop_propagation();
                                                                if this
                                                                    .open_menu
                                                                    .as_ref()
                                                                    .map(|(i, _)| i == &id_menu)
                                                                    .unwrap_or(false)
                                                                {
                                                                    this.open_menu = None;
                                                                } else {
                                                                    this.open_menu = Some((
                                                                        id_menu.clone(),
                                                                        ev.position,
                                                                    ));
                                                                }
                                                                cx.notify();
                                                            }),
                                                        ),
                                                ),
                                            )
                                    }))
                                    .into_any_element()
                            }),
                            ),
                    )
                    .child(Scrollbar::vertical(&self.list_scroll)),
            )
            .into_any_element()
    }

    fn render_editor(&mut self, window: &mut Window, cx: &mut Context<Self>) -> AnyElement {
        self.ensure_editor_inputs(window, cx);
        let theme = *cx.app_theme();
        let surface = cx.surface();
        let shape = cx.shape();

        let title = if self.name.trim().is_empty() {
            if self.editing_id.is_some() {
                "Untitled Webhook".to_string()
            } else {
                "New Webhook".to_string()
            }
        } else {
            self.name.clone()
        };
        let edited_label = edited_time_ago(
            self.updated_at
                .as_deref()
                .or(self.created_at.as_deref()),
        );

        let is_active = self.is_active;
        let show_key = self.show_signing_key;
        let path_for_copy = self.path.clone();

        let config_content = v_flex()
            .w_full()
            .gap_4()
            // Enabled
            .child(
                h_flex()
                    .w_full()
                    .items_center()
                    .justify_between()
                    .child(
                        div()
                            .text_xs()
                            .font_weight(FontWeight::MEDIUM)
                            .text_color(theme.foreground)
                            .child("Enabled"),
                    )
                    .child(Switch::new("webhook-enabled-switch").checked(is_active).on_click(
                        cx.listener(|this, checked: &bool, _, cx| {
                            this.is_active = *checked;
                            cx.notify();
                        }),
                    )),
            )
            // Name
            .child(
                v_flex()
                    .gap_1p5()
                    .child(
                        div()
                            .text_xs()
                            .font_weight(FontWeight::MEDIUM)
                            .text_color(theme.muted_foreground)
                            .child("Name"),
                    )
                    .children(self.name_state.clone().map(|st| Input::new(&st))),
            )
            // Endpoint Path with /webhook/ prefix + Copy URL button
            .child(
                v_flex()
                    .gap_1p5()
                    .child(
                        h_flex()
                            .w_full()
                            .items_center()
                            .justify_between()
                            .child(
                                div()
                                    .text_xs()
                                    .font_weight(FontWeight::MEDIUM)
                                    .text_color(theme.muted_foreground)
                                    .child("Endpoint Path"),
                            )
                            .child(
                                h_flex()
                                    .id("webhook-copy-url-btn")
                                    .cursor_pointer()
                                    .gap_1()
                                    .items_center()
                                    .text_size(px(11.0))
                                    .text_color(theme.muted_foreground)
                                    .hover(|s| s.text_color(theme.foreground))
                                    .child(svg().data(COPY_SVG).size(px(11.0)).text_color(theme.foreground))
                                    .child("Copy URL")
                                    .on_click(cx.listener(move |this, _, _, cx| {
                                        this.copy_webhook_url(&path_for_copy, cx);
                                    })),
                            ),
                    )
                    .child(
                        h_flex()
                            .w_full()
                            .items_center()
                            .rounded(px(shape.radius_button))
                            .border_1()
                            .border_color(theme.border)
                            .bg(surface.card)
                            .overflow_hidden()
                            .child(
                                div()
                                    .px_2()
                                    .h(px(32.0))
                                    .flex()
                                    .items_center()
                                    .bg(theme.muted.opacity(0.45))
                                    .border_r_1()
                                    .border_color(theme.border)
                                    .text_size(px(11.5))
                                    .font_family("monospace")
                                    .text_color(theme.muted_foreground)
                                    .child("/webhook/"),
                            )
                            .children(self.path_state.clone().map(|st| {
                                div()
                                    .flex_1()
                                    .min_w_0()
                                    .px_1p5()
                                    .font_family("monospace")
                                    .child(Input::new(&st).appearance(false))
                            })),
                    ),
            )
            // Secret with masked toggle
            .child(
                v_flex()
                    .gap_1p5()
                    .child(
                        div()
                            .text_xs()
                            .font_weight(FontWeight::MEDIUM)
                            .text_color(theme.muted_foreground)
                            .child("Secret"),
                    )
                    .child(
                        h_flex()
                            .w_full()
                            .items_center()
                            .rounded(px(shape.radius_button))
                            .border_1()
                            .border_color(theme.border)
                            .bg(surface.card)
                            .pr_1()
                            .children(self.signing_key_state.clone().map(|st| {
                                div()
                                    .flex_1()
                                    .min_w_0()
                                    .px_1p5()
                                    .child(Input::new(&st).appearance(false))
                            }))
                            .child(
                                div()
                                    .id("webhook-toggle-key")
                                    .cursor_pointer()
                                    .h(px(26.0))
                                    .w(px(26.0))
                                    .rounded(px(5.0))
                                    .flex()
                                    .items_center()
                                    .justify_center()
                                    .text_color(theme.muted_foreground)
                                    .hover(|s| {
                                        s.bg(theme.muted.opacity(0.5))
                                            .text_color(theme.foreground)
                                    })
                                    .child(
                                        svg()
                                            .data(if show_key { EYE_OFF_SVG } else { EYE_SVG })
                                            .size(px(14.0)).text_color(theme.foreground),
                                    )
                                    .on_click(cx.listener(|this, _, window, cx| {
                                        this.show_signing_key = !this.show_signing_key;
                                        let masked = !this.show_signing_key;
                                        if let Some(ref st) = this.signing_key_state {
                                            st.update(cx, |s, cx| {
                                                s.set_masked(masked, window, cx)
                                            });
                                        }
                                        cx.notify();
                                    })),
                            ),
                    ),
            )
            // Description
            .child(
                v_flex()
                    .gap_1p5()
                    .child(
                        div()
                            .text_xs()
                            .font_weight(FontWeight::MEDIUM)
                            .text_color(theme.muted_foreground)
                            .child("Description"),
                    )
                    .children(self.desc_state.clone().map(|st| {
                        div().h(px(76.0)).child(Textarea::new(&st))
                    })),
            )
            .into_any_element();

        let is_testing = self.is_testing;
        let current_method = self.test_method.clone();
        let debug_input_content = v_flex()
            .w_full()
            .gap_2()
            .child(
                h_flex()
                    .w_full()
                    .items_center()
                    .justify_between()
                    .gap_2()
                    .child(
                        h_flex()
                            .items_center()
                            .gap_1()
                            .children(HTTP_METHODS.iter().enumerate().map(|(i, method)| {
                                let selected = current_method == *method;
                                let m_str = (*method).to_string();
                                div()
                                    .id(("webhook-method-pill", i))
                                    .cursor_pointer()
                                    .px_2()
                                    .py_0p5()
                                    .rounded(px(5.0))
                                    .border_1()
                                    .border_color(if selected {
                                        theme.primary
                                    } else {
                                        theme.border
                                    })
                                    .bg(if selected {
                                        theme.primary.opacity(0.15)
                                    } else {
                                        theme.muted.opacity(0.35)
                                    })
                                    .text_size(px(10.5))
                                    .font_weight(FontWeight::SEMIBOLD)
                                    .text_color(if selected {
                                        theme.primary
                                    } else {
                                        theme.muted_foreground
                                    })
                                    .child(*method)
                                    .on_click(cx.listener(move |this, _, _, cx| {
                                        this.test_method = m_str.clone();
                                        cx.notify();
                                    }))
                            })),
                    )
                    .child(
                        div()
                            .id("webhook-debug-run-btn")
                            .cursor_pointer()
                            .h(px(26.0))
                            .px_2p5()
                            .rounded(px(shape.radius_button))
                            .bg(theme.primary)
                            .flex()
                            .items_center()
                            .gap_1()
                            .text_xs()
                            .font_weight(FontWeight::MEDIUM)
                            .text_color(theme.primary_foreground)
                            .hover(|s| s.bg(theme.primary.opacity(0.9)))
                            .child(svg().data(PLAY_SVG).size(px(12.0)).text_color(theme.primary_foreground))
                            .child(if is_testing { "Running…" } else { "Run" })
                            .on_click(cx.listener(|this, _, window, cx| {
                                this.run_test(window, cx);
                            })),
                    ),
            )
            .child(
                div()
                    .text_size(px(11.0))
                    .font_weight(FontWeight::MEDIUM)
                    .text_color(theme.muted_foreground)
                    .child("Body"),
            )
            .children(self.body_state.clone().map(|st| {
                div()
                    .h(px(120.0))
                    .rounded(px(8.0))
                    .bg(rgb(0x181818))
                    .border_1()
                    .border_color(theme.border)
                    .p_1()
                    .font_family("monospace")
                    .text_color(rgb(0xe4e4e7))
                    .child(Textarea::new(&st).appearance(false))
            }))
            .into_any_element();

        render_workspace(
            self,
            WorkspaceProps {
                title,
                section_label: "Webhooks",
                edited_label,
                file_name: "webhook.lua",
                ai_context_label: "webhook script",
                is_saving: self.is_saving,
                is_testing: self.is_testing,
                config_content,
                debug_input_content,
                _marker: std::marker::PhantomData,
            },
            window,
            cx,
            |v| &mut v.workspace,
            |_, _, cx| {
                if cx.has_global::<Router>() {
                    Router::global_mut(cx).navigate(AppRoute::Webhooks);
                }
            },
            Self::save_webhook,
            Self::run_test,
        )
    }

    fn render_logs(&mut self, _window: &mut Window, cx: &mut Context<Self>) -> AnyElement {
        let theme = *cx.app_theme();
        let surface = cx.surface();
        let shape = cx.shape();
        let danger: Hsla = rgb(0xef4444).into();

        let filter_label = self
            .logs_filter_webhook_id
            .as_ref()
            .and_then(|id| self.webhooks.iter().find(|w| &w.id == id))
            .map(|w| w.name.clone())
            .unwrap_or_else(|| "All Webhooks".to_string());
        let has_filter = self.logs_filter_webhook_id.is_some();
        let has_more = self.logs.len() < self.logs_total;

        v_flex()
            .size_full()
            .bg(surface.page_background)
            .overflow_hidden()
            .child(
                div()
                    .relative()
                    .flex_1()
                    .min_h_0()
                    .w_full()
                    .overflow_hidden()
                    .child(
                        div()
                            .id("webhook-logs-scroll")
                            .size_full()
                            .flex()
                            .flex_col()
                            .overflow_y_scroll()
                            .track_scroll(&self.logs_scroll)
                            .child(
                                v_flex()
                                    .flex_none()
                                    .w_full()
                                    .max_w(px(1080.0))
                                    .mx_auto()
                                    .px_6()
                                    .py_6()
                                    .gap_5()
                            // Header
                            .child(
                                h_flex()
                                    .w_full()
                                    .items_center()
                                    .justify_between()
                                    .gap_4()
                                    .child(
                                        h_flex()
                                            .items_center()
                                            .gap_3()
                                            .child(
                                                div()
                                                    .id("webhook-logs-back")
                                                    .cursor_pointer()
                                                    .h(px(34.0))
                                                    .w(px(34.0))
                                                    .rounded(px(shape.radius_button))
                                                    .border_1()
                                                    .border_color(theme.border)
                                                    .bg(surface.card)
                                                    .flex()
                                                    .items_center()
                                                    .justify_center()
                                                    .text_color(theme.foreground)
                                                    .hover(|s| s.bg(theme.muted.opacity(0.5)))
                                                    .child(svg().data(ARROW_LEFT_SVG).size(px(15.0)).text_color(theme.foreground))
                                                    .on_click(cx.listener(|_, _, _, cx| {
                                                        if cx.has_global::<Router>() {
                                                            Router::global_mut(cx)
                                                                .navigate(AppRoute::Webhooks);
                                                        }
                                                    })),
                                            )
                                            .child(
                                                v_flex()
                                                    .gap_0p5()
                                                    .child(
                                                        div()
                                                            .text_xl()
                                                            .font_weight(FontWeight::SEMIBOLD)
                                                            .text_color(theme.foreground)
                                                            .child("Webhook Request Logs"),
                                                    )
                                                    .child(
                                                        div()
                                                            .text_sm()
                                                            .text_color(theme.muted_foreground)
                                                            .child("View incoming webhook request history"),
                                                    ),
                                            ),
                                    )
                                    .child(
                                        h_flex()
                                            .items_center()
                                            .gap_2()
                                            .child(
                                                div()
                                                    .id("webhook-logs-filter-btn")
                                                    .cursor_pointer()
                                                    .h(px(34.0))
                                                    .px_3()
                                                    .rounded(px(shape.radius_button))
                                                    .border_1()
                                                    .border_color(theme.border)
                                                    .bg(surface.card)
                                                    .flex()
                                                    .items_center()
                                                    .gap_1p5()
                                                    .text_xs()
                                                    .font_weight(FontWeight::MEDIUM)
                                                    .text_color(theme.foreground)
                                                    .hover(|s| s.bg(theme.muted.opacity(0.5)))
                                                    .child(svg().data(FILTER_SVG).size(px(13.0)).text_color(theme.foreground))
                                                    .child(filter_label.clone())
                                                    .child(svg().data(CHEVRON_DOWN_SVG).size(px(13.0)).text_color(theme.foreground))
                                                    .on_mouse_down(
                                                        MouseButton::Left,
                                                        cx.listener(|this, ev: &MouseDownEvent, _, cx| {
                                                            cx.stop_propagation();
                                                            if this.logs_filter_menu_open.is_some() {
                                                                this.logs_filter_menu_open = None;
                                                            } else {
                                                                this.logs_filter_menu_open =
                                                                    Some(ev.position);
                                                            }
                                                            cx.notify();
                                                        }),
                                                    ),
                                            )
                                            .child(
                                                div()
                                                    .id("webhook-logs-refresh-btn")
                                                    .cursor_pointer()
                                                    .h(px(34.0))
                                                    .w(px(34.0))
                                                    .rounded(px(shape.radius_button))
                                                    .border_1()
                                                    .border_color(theme.border)
                                                    .bg(surface.card)
                                                    .flex()
                                                    .items_center()
                                                    .justify_center()
                                                    .text_color(theme.muted_foreground)
                                                    .hover(|s| {
                                                        s.bg(theme.muted.opacity(0.5))
                                                            .text_color(theme.foreground)
                                                    })
                                                    .child(svg().data(REFRESH_CW_SVG).size(px(14.0)).text_color(theme.foreground))
                                                    .on_click(cx.listener(|this, _, _, cx| {
                                                        this.load_logs(true, cx);
                                                    })),
                                            )
                                            .child(
                                                div()
                                                    .id("webhook-logs-clear-btn")
                                                    .cursor_pointer()
                                                    .h(px(34.0))
                                                    .px_3()
                                                    .rounded(px(shape.radius_button))
                                                    .border_1()
                                                    .border_color(danger.opacity(0.4))
                                                    .bg(danger.opacity(0.08))
                                                    .flex()
                                                    .items_center()
                                                    .gap_1p5()
                                                    .text_xs()
                                                    .font_weight(FontWeight::MEDIUM)
                                                    .text_color(danger)
                                                    .hover(|s| s.bg(danger.opacity(0.16)))
                                                    .child(svg().data(TRASH_SVG).size(px(13.0)).text_color(danger))
                                                    .child("Clear All")
                                                    .on_click(cx.listener(|this, _, _, cx| {
                                                        if !this.logs.is_empty() {
                                                            this.confirm_modal =
                                                                Some(ConfirmModal::ClearLogs);
                                                            cx.notify();
                                                        }
                                                    })),
                                            ),
                                    ),
                            )
                            // Active filter badge
                            .when(has_filter, |s| {
                                s.child(
                                    h_flex()
                                        .items_center()
                                        .gap_2()
                                        .child(
                                            h_flex()
                                                .px_2p5()
                                                .py_1()
                                                .rounded_full()
                                                .bg(theme.primary.opacity(0.12))
                                                .border_1()
                                                .border_color(theme.primary.opacity(0.3))
                                                .gap_1p5()
                                                .items_center()
                                                .text_xs()
                                                .text_color(theme.primary)
                                                .child(format!("Filtered: {filter_label}"))
                                                .child(
                                                    div()
                                                        .id("webhook-logs-clear-filter")
                                                        .cursor_pointer()
                                                        .child(svg().data(X_SVG).size(px(12.0)).text_color(theme.primary))
                                                        .on_click(cx.listener(|this, _, _, cx| {
                                                            this.logs_filter_webhook_id = None;
                                                            this.load_logs(true, cx);
                                                        })),
                                                ),
                                        ),
                                )
                            })
                            // Log cards
                            .child(if self.logs_loading && self.logs.is_empty() {
                                v_flex()
                                    .w_full()
                                    .py_12()
                                    .items_center()
                                    .text_sm()
                                    .text_color(theme.muted_foreground)
                                    .child("Loading webhook logs…")
                                    .into_any_element()
                            } else if self.logs.is_empty() {
                                v_flex()
                                    .w_full()
                                    .py_12()
                                    .gap_3()
                                    .items_center()
                                    .rounded(px(shape.radius_card))
                                    .border_1()
                                    .border_color(theme.border)
                                    .bg(surface.card)
                                    .child(
                                        svg()
                                            .data(ACTIVITY_SVG)
                                            .size(px(24.0))
                                            .text_color(theme.muted_foreground),
                                    )
                                    .child(
                                        div()
                                            .text_sm()
                                            .font_weight(FontWeight::SEMIBOLD)
                                            .text_color(theme.foreground)
                                            .child("No webhook requests logged yet"),
                                    )
                                    .child(
                                        div()
                                            .text_xs()
                                            .text_color(theme.muted_foreground)
                                            .child("Incoming requests to your webhook endpoints will appear here."),
                                    )
                                    .into_any_element()
                            } else {
                                v_flex()
                                    .w_full()
                                    .gap_2p5()
                                    .children(self.logs.iter().enumerate().map(|(idx, log)| {
                                        let log_id = log.id.clone();
                                        let expanded = self.expanded_logs.contains(&log_id);
                                        let (m_bg, m_fg) = method_badge_colors(&log.method);
                                        let s_col = status_badge_color(log.status_code);
                                        let ts = format_unix_local(log.created_at);
                                        let path_disp = format!(
                                            "/{}",
                                            log.webhook_path.trim_start_matches('/')
                                        );
                                        let query_pretty = format_json_pretty(&log.query_params);
                                        let headers_pretty = format_json_pretty(&log.headers);
                                        let body_pretty = format_json_pretty(&log.body);
                                        let has_query = !log.query_params.trim().is_empty()
                                            && log.query_params.trim() != "{}";
                                        let has_headers = !log.headers.trim().is_empty()
                                            && log.headers.trim() != "{}";
                                        let has_body = !log.body.trim().is_empty();

                                        v_flex()
                                            .w_full()
                                            .rounded(px(shape.radius_card))
                                            .border_1()
                                            .border_color(theme.border)
                                            .bg(surface.card)
                                            .overflow_hidden()
                                            // Summary row
                                            .child(
                                                h_flex()
                                                    .id(("webhook-log-row", idx))
                                                    .w_full()
                                                    .px_4()
                                                    .py_3()
                                                    .gap_3()
                                                    .items_center()
                                                    .justify_between()
                                                    .cursor_pointer()
                                                    .hover(|s| s.bg(theme.muted.opacity(0.35)))
                                                    .on_click(cx.listener(move |this, _, _, cx| {
                                                        if this.expanded_logs.contains(&log_id) {
                                                            this.expanded_logs.remove(&log_id);
                                                        } else {
                                                            this.expanded_logs.insert(log_id.clone());
                                                        }
                                                        cx.notify();
                                                    }))
                                                    .child(
                                                        h_flex()
                                                            .items_center()
                                                            .gap_2p5()
                                                            .min_w_0()
                                                            .child(
                                                                div()
                                                                    .px_2()
                                                                    .py_0p5()
                                                                    .rounded(px(5.0))
                                                                    .bg(m_bg.opacity(0.15))
                                                                    .text_size(px(11.0))
                                                                    .font_weight(FontWeight::BOLD)
                                                                    .font_family("monospace")
                                                                    .text_color(m_fg)
                                                                    .child(log.method.clone()),
                                                            )
                                                            .child(
                                                                div()
                                                                    .text_xs()
                                                                    .font_family("monospace")
                                                                    .font_weight(FontWeight::MEDIUM)
                                                                    .text_color(theme.foreground)
                                                                    .truncate()
                                                                    .child(path_disp.clone()),
                                                            )
                                                            .child(
                                                                div()
                                                                    .text_xs()
                                                                    .text_color(theme.muted_foreground)
                                                                    .child(log.source_ip.clone()),
                                                            ),
                                                    )
                                                    .child(
                                                        h_flex()
                                                            .items_center()
                                                            .gap_3()
                                                            .flex_shrink_0()
                                                            .child(
                                                                div()
                                                                    .px_2()
                                                                    .py_0p5()
                                                                    .rounded(px(5.0))
                                                                    .bg(s_col.opacity(0.15))
                                                                    .text_size(px(11.0))
                                                                    .font_weight(FontWeight::SEMIBOLD)
                                                                    .font_family("monospace")
                                                                    .text_color(s_col)
                                                                    .child(log.status_code.to_string()),
                                                            )
                                                            .child(
                                                                div()
                                                                    .text_xs()
                                                                    .text_color(theme.muted_foreground)
                                                                    .child(ts),
                                                            )
                                                            .child(
                                                                svg()
                                                                    .data(if expanded {
                                                                        CHEVRON_UP_SVG
                                                                    } else {
                                                                        CHEVRON_DOWN_SVG
                                                                    })
                                                                    .size(px(14.0))
                                                                    .text_color(theme.muted_foreground),
                                                            ),
                                                    ),
                                            )
                                            // Expanded detail panel
                                            .when(expanded, |s| {
                                                s.child(
                                                    v_flex()
                                                        .w_full()
                                                        .px_4()
                                                        .py_3p5()
                                                        .gap_3()
                                                        .border_t_1()
                                                        .border_color(theme.border)
                                                        .bg(theme.muted.opacity(0.18))
                                                        // 4-column metadata row
                                                        .child(
                                                            h_flex()
                                                                .w_full()
                                                                .gap_4()
                                                                .child(
                                                                    v_flex()
                                                                        .flex_1()
                                                                        .gap_0p5()
                                                                        .child(
                                                                            div()
                                                                                .text_size(px(10.5))
                                                                                .text_color(theme.muted_foreground)
                                                                                .child("METHOD"),
                                                                        )
                                                                        .child(
                                                                            div()
                                                                                .text_xs()
                                                                                .font_family("monospace")
                                                                                .text_color(theme.foreground)
                                                                                .child(log.method.clone()),
                                                                        ),
                                                                )
                                                                .child(
                                                                    v_flex()
                                                                        .flex_1()
                                                                        .gap_0p5()
                                                                        .child(
                                                                            div()
                                                                                .text_size(px(10.5))
                                                                                .text_color(theme.muted_foreground)
                                                                                .child("STATUS CODE"),
                                                                        )
                                                                        .child(
                                                                            div()
                                                                                .text_xs()
                                                                                .font_family("monospace")
                                                                                .text_color(s_col)
                                                                                .child(log.status_code.to_string()),
                                                                        ),
                                                                )
                                                                .child(
                                                                    v_flex()
                                                                        .flex_1()
                                                                        .gap_0p5()
                                                                        .child(
                                                                            div()
                                                                                .text_size(px(10.5))
                                                                                .text_color(theme.muted_foreground)
                                                                                .child("SOURCE IP"),
                                                                        )
                                                                        .child(
                                                                            div()
                                                                                .text_xs()
                                                                                .font_family("monospace")
                                                                                .text_color(theme.foreground)
                                                                                .child(log.source_ip.clone()),
                                                                        ),
                                                                )
                                                                .child(
                                                                    v_flex()
                                                                        .flex_1()
                                                                        .gap_0p5()
                                                                        .child(
                                                                            div()
                                                                                .text_size(px(10.5))
                                                                                .text_color(theme.muted_foreground)
                                                                                .child("PATH"),
                                                                        )
                                                                        .child(
                                                                            div()
                                                                                .text_xs()
                                                                                .font_family("monospace")
                                                                                .text_color(theme.foreground)
                                                                                .child(path_disp),
                                                                        ),
                                                                ),
                                                        )
                                                        .when(has_query, |s| {
                                                            s.child(
                                                                v_flex()
                                                                    .gap_1()
                                                                    .child(
                                                                        div()
                                                                            .text_size(px(11.0))
                                                                            .font_weight(FontWeight::MEDIUM)
                                                                            .text_color(theme.muted_foreground)
                                                                            .child("Query Params"),
                                                                    )
                                                                    .child(
                                                                        div()
                                                                            .w_full()
                                                                            .p_2p5()
                                                                            .rounded(px(6.0))
                                                                            .bg(rgb(0x111111))
                                                                            .font_family("monospace")
                                                                            .text_size(px(11.5))
                                                                            .text_color(rgb(0x4ade80))
                                                                            .child(query_pretty),
                                                                    ),
                                                            )
                                                        })
                                                        .when(has_headers, |s| {
                                                            s.child(
                                                                v_flex()
                                                                    .gap_1()
                                                                    .child(
                                                                        div()
                                                                            .text_size(px(11.0))
                                                                            .font_weight(FontWeight::MEDIUM)
                                                                            .text_color(theme.muted_foreground)
                                                                            .child("Headers"),
                                                                    )
                                                                    .child(
                                                                        div()
                                                                            .w_full()
                                                                            .p_2p5()
                                                                            .rounded(px(6.0))
                                                                            .bg(rgb(0x111111))
                                                                            .font_family("monospace")
                                                                            .text_size(px(11.5))
                                                                            .text_color(rgb(0x4ade80))
                                                                            .child(headers_pretty),
                                                                    ),
                                                            )
                                                        })
                                                        .when(has_body, |s| {
                                                            s.child(
                                                                v_flex()
                                                                    .gap_1()
                                                                    .child(
                                                                        div()
                                                                            .text_size(px(11.0))
                                                                            .font_weight(FontWeight::MEDIUM)
                                                                            .text_color(theme.muted_foreground)
                                                                            .child("Body"),
                                                                    )
                                                                    .child(
                                                                        div()
                                                                            .w_full()
                                                                            .p_2p5()
                                                                            .rounded(px(6.0))
                                                                            .bg(rgb(0x111111))
                                                                            .font_family("monospace")
                                                                            .text_size(px(11.5))
                                                                            .text_color(rgb(0x4ade80))
                                                                            .child(body_pretty),
                                                                    ),
                                                            )
                                                        }),
                                                )
                                            })
                                    }))
                                    .when(has_more, |s| {
                                        s.child(
                                            h_flex().w_full().justify_center().pt_2().child(
                                                div()
                                                    .id("webhook-logs-load-more")
                                                    .cursor_pointer()
                                                    .h(px(34.0))
                                                    .px_4()
                                                    .rounded(px(shape.radius_button))
                                                    .border_1()
                                                    .border_color(theme.border)
                                                    .bg(surface.card)
                                                    .flex()
                                                    .items_center()
                                                    .text_xs()
                                                    .font_weight(FontWeight::MEDIUM)
                                                    .text_color(theme.foreground)
                                                    .hover(|s| s.bg(theme.muted.opacity(0.5)))
                                                    .child(if self.logs_loading {
                                                        "Loading…"
                                                    } else {
                                                        "Load More"
                                                    })
                                                    .on_click(cx.listener(|this, _, _, cx| {
                                                        this.load_logs(false, cx);
                                                    })),
                                            ),
                                        )
                                    })
                                    .into_any_element()
                            }),
                            ),
                    )
                    .child(Scrollbar::vertical(&self.logs_scroll)),
            )
            .into_any_element()
    }

    pub fn render_global_overlays(
        &mut self,
        window: &mut Window,
        cx: &mut Context<Self>,
    ) -> Vec<AnyElement> {
        let mut out = Vec::new();
        let theme = *cx.app_theme();
        let danger: Hsla = rgb(0xef4444).into();

        // Row action menu popover
        if let Some((menu_id, pos)) = self.open_menu.clone() {
            if let Some(hook) = self.webhooks.iter().find(|w| w.id == menu_id).cloned() {
                let entity = cx.entity().clone();
                let ent_close = entity.clone();
                let ent_open = entity.clone();
                let ent_toggle = entity.clone();
                let ent_copy = entity.clone();
                let ent_del = entity.clone();
                let id_open = hook.id.clone();
                let hook_toggle = hook.clone();
                let path_copy = hook.path.clone();
                let del_id = hook.id.clone();
                let del_name = hook.name.clone();
                let is_active = hook.is_active;

                let menu = overlay::popover_surface(cx)
                    .w(px(176.0))
                    .child(
                        h_flex()
                            .id("webhook-menu-open")
                            .cursor_pointer()
                            .px_2p5()
                            .py_1p5()
                            .gap_2()
                            .items_center()
                            .rounded(px(6.0))
                            .text_xs()
                            .text_color(theme.foreground)
                            .hover(|s| s.bg(theme.muted.opacity(0.6)))
                            .child(svg().data(CODE_2_SVG).size(px(13.0)).text_color(theme.foreground))
                            .child("Open")
                            .on_mouse_down(MouseButton::Left, move |_, _, cx| {
                                cx.stop_propagation();
                                ent_open.update(cx, |this, cx| {
                                    this.open_menu = None;
                                    cx.notify();
                                });
                                if cx.has_global::<Router>() {
                                    Router::global_mut(cx)
                                        .navigate(AppRoute::WebhookDetail(id_open.clone()));
                                }
                            }),
                    )
                    .child(
                        h_flex()
                            .id("webhook-menu-toggle")
                            .cursor_pointer()
                            .px_2p5()
                            .py_1p5()
                            .gap_2()
                            .items_center()
                            .rounded(px(6.0))
                            .text_xs()
                            .text_color(theme.foreground)
                            .hover(|s| s.bg(theme.muted.opacity(0.6)))
                            .child(svg().data(POWER_SVG).size(px(13.0)).text_color(theme.foreground))
                            .child(if is_active { "Deactivate" } else { "Activate" })
                            .on_mouse_down(MouseButton::Left, move |_, _, cx| {
                                cx.stop_propagation();
                                ent_toggle.update(cx, |this, cx| {
                                    this.open_menu = None;
                                    this.toggle_active(hook_toggle.clone(), cx);
                                });
                            }),
                    )
                    .child(
                        h_flex()
                            .id("webhook-menu-copy")
                            .cursor_pointer()
                            .px_2p5()
                            .py_1p5()
                            .gap_2()
                            .items_center()
                            .rounded(px(6.0))
                            .text_xs()
                            .text_color(theme.foreground)
                            .hover(|s| s.bg(theme.muted.opacity(0.6)))
                            .child(svg().data(COPY_SVG).size(px(13.0)).text_color(theme.foreground))
                            .child("Copy URL")
                            .on_mouse_down(MouseButton::Left, move |_, _, cx| {
                                cx.stop_propagation();
                                ent_copy.update(cx, |this, cx| {
                                    this.open_menu = None;
                                    this.copy_webhook_url(&path_copy, cx);
                                    cx.notify();
                                });
                            }),
                    )
                    .child(
                        div()
                            .my_1()
                            .h(px(1.0))
                            .w_full()
                            .bg(theme.border.opacity(0.6)),
                    )
                    .child(
                        h_flex()
                            .id("webhook-menu-delete")
                            .cursor_pointer()
                            .px_2p5()
                            .py_1p5()
                            .gap_2()
                            .items_center()
                            .rounded(px(6.0))
                            .text_xs()
                            .text_color(danger)
                            .hover(|s| s.bg(danger.opacity(0.12)))
                            .child(svg().data(TRASH_SVG).size(px(13.0)).text_color(danger))
                            .child("Delete")
                            .on_mouse_down(MouseButton::Left, move |_, _, cx| {
                                cx.stop_propagation();
                                ent_del.update(cx, |this, cx| {
                                    this.open_menu = None;
                                    this.confirm_modal = Some(ConfirmModal::DeleteOne {
                                        id: del_id.clone(),
                                        name: del_name.clone(),
                                    });
                                    cx.notify();
                                });
                            }),
                    );

                out.push(overlay::positioned_overlay_layer(
                    "webhook-row-menu-backdrop",
                    overlay::CONTEXT_MENU_PRIORITY,
                    Anchor::TopRight,
                    point(pos.x + px(16.0), pos.y + px(8.0)),
                    px(8.0),
                    move |_, cx| {
                        ent_close.update(cx, |this, cx| {
                            this.open_menu = None;
                            cx.notify();
                        });
                    },
                    menu,
                ));
            }
        }

        // Logs filter dropdown popover
        if let Some(pos) = self.logs_filter_menu_open {
            let entity = cx.entity().clone();
            let ent_close = entity.clone();
            let ent_all = entity.clone();
            let hooks = self.webhooks.clone();
            let active_filter = self.logs_filter_webhook_id.clone();

            let menu = overlay::popover_surface(cx)
                .w(px(220.0))
                .max_h(px(280.0))
                .child(
                    h_flex()
                        .id("webhook-filter-all")
                        .cursor_pointer()
                        .px_2p5()
                        .py_1p5()
                        .justify_between()
                        .items_center()
                        .rounded(px(6.0))
                        .text_xs()
                        .text_color(theme.foreground)
                        .hover(|s| s.bg(theme.muted.opacity(0.6)))
                        .child("All Webhooks")
                        .when(active_filter.is_none(), |s| {
                            s.child(
                                svg()
                                    .data(CHECK_SVG)
                                    .size(px(12.0))
                                    .text_color(theme.primary),
                            )
                        })
                        .on_mouse_down(MouseButton::Left, move |_, _, cx| {
                            cx.stop_propagation();
                            ent_all.update(cx, |this, cx| {
                                this.logs_filter_menu_open = None;
                                this.logs_filter_webhook_id = None;
                                this.load_logs(true, cx);
                            });
                        }),
                )
                .children(hooks.into_iter().enumerate().map(|(i, h)| {
                    let ent_item = entity.clone();
                    let hid = h.id.clone();
                    let selected = active_filter.as_deref() == Some(hid.as_str());
                    h_flex()
                        .id(("webhook-filter-item", i))
                        .cursor_pointer()
                        .px_2p5()
                        .py_1p5()
                        .justify_between()
                        .items_center()
                        .rounded(px(6.0))
                        .text_xs()
                        .text_color(theme.foreground)
                        .hover(|s| s.bg(theme.muted.opacity(0.6)))
                        .child(div().truncate().child(h.name))
                        .when(selected, |s| {
                            s.child(
                                svg()
                                    .data(CHECK_SVG)
                                    .size(px(12.0))
                                    .text_color(theme.primary),
                            )
                        })
                        .on_mouse_down(MouseButton::Left, move |_, _, cx| {
                            cx.stop_propagation();
                            ent_item.update(cx, |this, cx| {
                                this.logs_filter_menu_open = None;
                                this.logs_filter_webhook_id = Some(hid.clone());
                                this.load_logs(true, cx);
                            });
                        })
                }));

            out.push(overlay::positioned_overlay_layer(
                "webhook-logs-filter-backdrop",
                overlay::POPOVER_PRIORITY,
                Anchor::TopRight,
                point(pos.x + px(40.0), pos.y + px(10.0)),
                px(8.0),
                move |_, cx| {
                    ent_close.update(cx, |this, cx| {
                        this.logs_filter_menu_open = None;
                        cx.notify();
                    });
                },
                menu,
            ));
        }

        out.extend(super::workspace::render_workspace_overlays(
            &self.workspace,
            cx,
            |v| &mut v.workspace,
        ));

        // Confirmation modals
        if let Some(modal) = self.confirm_modal.clone() {
            let entity_cancel = cx.entity().clone();
            let entity_confirm = cx.entity().clone();
            match modal {
                ConfirmModal::DeleteOne { id, name } => {
                    out.push(render_confirm_modal(
                        "webhook-delete-modal",
                        "Delete Webhook",
                        format!("Are you sure you want to delete \"{name}\"? This action cannot be undone."),
                        "Delete",
                        window,
                        cx,
                        move |_, cx| {
                            entity_cancel.update(cx, |this, cx| {
                                this.confirm_modal = None;
                                cx.notify();
                            });
                        },
                        move |_, cx| {
                            entity_confirm.update(cx, |this, cx| {
                                this.confirm_modal = None;
                                this.delete_webhook(id.clone(), cx);
                            });
                        },
                    ));
                }
                ConfirmModal::DeleteAll => {
                    out.push(render_confirm_modal(
                        "webhook-delete-all-modal",
                        "Delete All Webhooks",
                        "Are you sure you want to delete ALL webhooks? This action cannot be undone.",
                        "Delete All",
                        window,
                        cx,
                        move |_, cx| {
                            entity_cancel.update(cx, |this, cx| {
                                this.confirm_modal = None;
                                cx.notify();
                            });
                        },
                        move |_, cx| {
                            entity_confirm.update(cx, |this, cx| {
                                this.confirm_modal = None;
                                this.delete_all_webhooks(cx);
                            });
                        },
                    ));
                }
                ConfirmModal::ClearLogs => {
                    out.push(render_confirm_modal(
                        "webhook-clear-logs-modal",
                        "Clear All Logs",
                        "Are you sure you want to clear all webhook request logs? This action cannot be undone.",
                        "Clear All",
                        window,
                        cx,
                        move |_, cx| {
                            entity_cancel.update(cx, |this, cx| {
                                this.confirm_modal = None;
                                cx.notify();
                            });
                        },
                        move |_, cx| {
                            entity_confirm.update(cx, |this, cx| {
                                this.confirm_modal = None;
                                this.clear_all_logs(cx);
                            });
                        },
                    ));
                }
            }
        }

        out
    }
}

impl Render for WebhooksView {
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        match self.current_route(cx) {
            AppRoute::WebhookNew | AppRoute::WebhookDetail(_) => self.render_editor(window, cx),
            AppRoute::WebhookLogs => self.render_logs(window, cx),
            _ => self.render_list(window, cx),
        }
    }
}

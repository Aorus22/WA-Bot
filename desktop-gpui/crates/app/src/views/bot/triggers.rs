//! Triggers management list + island-layout Trigger Editor view
//! matching web `BotManagementPage.tsx` and `TriggerEditorPage.tsx` 1:1.

use chrono::Utc;
use gpui::*;
use gpui_component::input::{InputEvent, Input, InputState, Textarea, TextareaState};
use serde_json::json;
use wabot_backend_client::client::HttpClient;
use wabot_backend_client::dto::Trigger;

use crate::components::toast;
use crate::components::ui::{h_flex, v_flex, Switch};
use crate::icons::*;
use crate::router::{AppRoute, Router};
use crate::theme::manager::AppThemeExt;
use crate::theme::shape::ShapeExt;
use crate::theme::surface::SurfaceExt;
use crate::TOKIO_RT;

use super::helpers::{
    api_base_url, edited_time_ago, format_hms_now, relative_time, render_confirm_modal,
    truncate_description,
};
use super::list_chrome::{
    render_adw_empty_state, render_adw_grouped_list, render_adw_header_bar, render_adw_loading,
    render_adw_overflow_menu, render_adw_search_bar, AdwHeaderProps, AdwListRow,
    AdwOverflowActions,
};
use super::workspace::{
    render_workspace, ConsoleLogEntry, ConsoleLogType, RightSidebarTab, WorkspaceProps,
    WorkspaceState,
};

const DEFAULT_TRIGGER_SCRIPT: &str = r#"-- Available: sender, content, matches, send_text(), fetch()...
local param = matches[1]
print("Simulating response for: " .. (param or "none"))
send_text(sender, "You said: " .. (param or "nothing"))"#;

fn default_test_payload() -> String {
    let ts = Utc::now().timestamp();
    format!(
        "{{\n  \"event\": \"message.received\",\n  \"message\": {{\n    \"from\": \"6281234567890\",\n    \"body\": \"!test hello\",\n    \"timestamp\": {ts}\n  }}\n}}"
    )
}

#[derive(Clone, Debug, PartialEq, Eq)]
enum ActiveEditorTarget {
    None,
    New,
    Edit(String),
}

#[derive(Clone, Debug)]
enum ConfirmModal {
    #[allow(dead_code)]
    DeleteOne { id: String, name: String },
    DeleteAll,
}

pub struct TriggersView {
    _router_sub: Subscription,

    // List state
    triggers: Vec<Trigger>,
    loading: bool,
    has_loaded: bool,
    search_open: bool,
    search_query: String,
    search_state: Option<Entity<InputState>>,
    list_scroll: ScrollHandle,
    header_menu_pos: Option<Point<Pixels>>,
    confirm_modal: Option<ConfirmModal>,

    // Editor state
    active_target: ActiveEditorTarget,
    pending_sync_inputs: bool,
    editing_id: Option<String>,
    name: String,
    pattern: String,
    priority: String,
    description: String,
    is_active: bool,
    updated_at: Option<String>,
    created_at: Option<String>,
    test_payload: String,
    is_saving: bool,
    is_testing: bool,

    name_state: Option<Entity<InputState>>,
    pattern_state: Option<Entity<InputState>>,
    priority_state: Option<Entity<InputState>>,
    desc_state: Option<Entity<TextareaState>>,
    payload_state: Option<Entity<TextareaState>>,

    workspace: WorkspaceState,
}

impl TriggersView {
    pub fn new(cx: &mut Context<Self>) -> Self {
        let router_sub = cx.observe_global::<Router>(|this, cx| {
            this.on_route_changed(cx);
        });
        let initial_log = ConsoleLogEntry {
            time: format_hms_now(),
            kind: ConsoleLogType::Info,
            message: "Ready to test trigger script.".to_string(),
        };
        let mut view = Self {
            _router_sub: router_sub,
            triggers: Vec::new(),
            loading: false,
            has_loaded: false,
            search_open: false,
            search_query: String::new(),
            search_state: None,
            list_scroll: ScrollHandle::new(),
            header_menu_pos: None,
            confirm_modal: None,
            active_target: ActiveEditorTarget::None,
            pending_sync_inputs: false,
            editing_id: None,
            name: String::new(),
            pattern: String::new(),
            priority: "0".to_string(),
            description: String::new(),
            is_active: true,
            updated_at: None,
            created_at: None,
            test_payload: default_test_payload(),
            is_saving: false,
            is_testing: false,
            name_state: None,
            pattern_state: None,
            priority_state: None,
            desc_state: None,
            payload_state: None,
            workspace: WorkspaceState::new(DEFAULT_TRIGGER_SCRIPT.to_string(), initial_log),
        };
        view.on_route_changed(cx);
        view
    }

    fn current_route(&self, cx: &App) -> AppRoute {
        if cx.has_global::<Router>() {
            Router::global(cx).current_route.clone()
        } else {
            AppRoute::Triggers
        }
    }

    fn on_route_changed(&mut self, cx: &mut Context<Self>) {
        self.header_menu_pos = None;
        match self.current_route(cx) {
            AppRoute::Triggers => {
                self.active_target = ActiveEditorTarget::None;
                self.load_triggers(cx);
            }
            AppRoute::TriggerNew => {
                if self.active_target != ActiveEditorTarget::New {
                    self.active_target = ActiveEditorTarget::New;
                    self.reset_editor_new();
                }
            }
            AppRoute::TriggerDetail(id) => {
                if self.active_target != ActiveEditorTarget::Edit(id.clone()) {
                    self.active_target = ActiveEditorTarget::Edit(id.clone());
                    if let Some(existing) = self.triggers.iter().find(|t| t.id == id).cloned() {
                        self.load_trigger_into_editor(&existing);
                    } else {
                        self.load_triggers(cx);
                    }
                }
            }
            _ => {}
        }
        cx.notify();
    }

    fn reset_editor_new(&mut self) {
        self.editing_id = None;
        self.name.clear();
        self.pattern.clear();
        self.priority = "0".to_string();
        self.description.clear();
        self.is_active = true;
        self.updated_at = None;
        self.created_at = None;
        self.test_payload = default_test_payload();
        self.workspace.script = DEFAULT_TRIGGER_SCRIPT.to_string();
        self.workspace.proposed_code = None;
        self.workspace.console_logs = vec![ConsoleLogEntry {
            time: format_hms_now(),
            kind: ConsoleLogType::Info,
            message: "Ready to test trigger script.".to_string(),
        }];
        self.workspace.ai_messages.clear();
        self.workspace.ai_prompt.clear();
        self.workspace.ai_loading = false;
        self.workspace.ai_model_menu_pos = None;
        self.workspace.ai_applied_key = None;
        self.workspace.ai_copied_idx = None;
        self.pending_sync_inputs = true;
    }

    fn load_trigger_into_editor(&mut self, t: &Trigger) {
        self.editing_id = Some(t.id.clone());
        self.name = t.name.clone();
        self.pattern = t.pattern.clone();
        self.priority = t.priority.to_string();
        self.description = t.description.clone().unwrap_or_default();
        self.is_active = t.is_active;
        self.updated_at = t.updated_at.clone();
        self.created_at = t.created_at.clone();
        self.test_payload = default_test_payload();
        self.workspace.script = t.script.clone();
        self.workspace.proposed_code = None;
        self.workspace.console_logs = vec![ConsoleLogEntry {
            time: format_hms_now(),
            kind: ConsoleLogType::Info,
            message: format!("Loaded trigger \"{}\".", t.name),
        }];
        self.workspace.ai_messages.clear();
        self.workspace.ai_prompt.clear();
        self.workspace.ai_loading = false;
        self.workspace.ai_model_menu_pos = None;
        self.workspace.ai_applied_key = None;
        self.workspace.ai_copied_idx = None;
        self.pending_sync_inputs = true;
    }

    fn load_triggers(&mut self, cx: &mut Context<Self>) {
        if self.loading {
            return;
        }
        self.loading = true;
        let base_url = api_base_url(cx);
        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let res = TOKIO_RT
                    .spawn(async move { HttpClient::new(&base_url).get_triggers().await })
                    .await;
                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            this.loading = false;
                            this.has_loaded = true;
                            match res {
                                Ok(Ok(list)) => {
                                    this.triggers = list;
                                    if let ActiveEditorTarget::Edit(ref id) = this.active_target {
                                        if let Some(found) =
                                            this.triggers.iter().find(|t| t.id == *id).cloned()
                                        {
                                            if this.editing_id.as_deref() != Some(id.as_str()) {
                                                this.load_trigger_into_editor(&found);
                                            }
                                        }
                                    }
                                }
                                Ok(Err(e)) => {
                                    toast::push_toast(
                                        format!("Failed to load triggers: {e}"),
                                        toast::ToastKind::Error,
                                        cx,
                                    );
                                }
                                Err(e) => {
                                    toast::push_toast(
                                        format!("Failed to load triggers: {e}"),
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
            let state = cx.new(|cx| InputState::new(window, cx).placeholder("Search triggers…"));
            cx.subscribe_in(&state, window, |this, st, ev: &InputEvent, _, cx| {
                if matches!(ev, InputEvent::Change) {
                    this.search_query = st.read(cx).value().to_string();
                    cx.notify();
                }
            })
            .detach();
            self.search_state = Some(state);
        }
    }

    fn ensure_editor_inputs(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        if self.name_state.is_none() {
            let initial = self.name.clone();
            let st = cx.new(|cx| {
                InputState::new(window, cx)
                    .placeholder("e.g., Auto Reply Greeting")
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

        if self.pattern_state.is_none() {
            let initial = self.pattern.clone();
            let st = cx.new(|cx| {
                InputState::new(window, cx)
                    .placeholder("^!test\\s+(.*)")
                    .default_value(initial)
            });
            cx.subscribe_in(&st, window, |this, st, ev: &InputEvent, _, cx| {
                if matches!(ev, InputEvent::Change) {
                    this.pattern = st.read(cx).value().to_string();
                    cx.notify();
                }
            })
            .detach();
            self.pattern_state = Some(st);
        }

        if self.priority_state.is_none() {
            let initial = self.priority.clone();
            let st = cx.new(|cx| {
                InputState::new(window, cx)
                    .placeholder("0")
                    .default_value(initial)
            });
            cx.subscribe_in(&st, window, |this, st, ev: &InputEvent, _, cx| {
                if matches!(ev, InputEvent::Change) {
                    this.priority = st.read(cx).value().to_string();
                    cx.notify();
                }
            })
            .detach();
            self.priority_state = Some(st);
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

        if self.payload_state.is_none() {
            let initial = self.test_payload.clone();
            let st = cx.new(|cx| {
                TextareaState::new(window, cx)
                    .placeholder("{...}")
                    .default_value(initial)
            });
            cx.subscribe_in(&st, window, |this, st, ev: &InputEvent, _, cx| {
                if matches!(ev, InputEvent::Change) {
                    this.test_payload = st.read(cx).value().to_string();
                    cx.notify();
                }
            })
            .detach();
            self.payload_state = Some(st);
        }

        if self.pending_sync_inputs {
            self.pending_sync_inputs = false;
            if let Some(ref st) = self.name_state {
                let v = self.name.clone();
                st.update(cx, |s, cx| s.set_value(v, window, cx));
            }
            if let Some(ref st) = self.pattern_state {
                let v = self.pattern.clone();
                st.update(cx, |s, cx| s.set_value(v, window, cx));
            }
            if let Some(ref st) = self.priority_state {
                let v = self.priority.clone();
                st.update(cx, |s, cx| s.set_value(v, window, cx));
            }
            if let Some(ref st) = self.desc_state {
                let v = self.description.clone();
                st.update(cx, |s, cx| s.set_value(v, window, cx));
            }
            if let Some(ref st) = self.payload_state {
                let v = self.test_payload.clone();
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

    fn toggle_active(&mut self, trigger: Trigger, cx: &mut Context<Self>) {
        let base_url = api_base_url(cx);
        let id = trigger.id.clone();
        let next_active = !trigger.is_active;
        let payload = json!({
            "name": trigger.name,
            "pattern": trigger.pattern,
            "script": trigger.script,
            "priority": trigger.priority,
            "description": trigger.description.unwrap_or_default(),
            "is_active": next_active,
        });
        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let res = TOKIO_RT
                    .spawn(async move { HttpClient::new(&base_url).update_trigger(&id, &payload).await })
                    .await;
                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            match res {
                                Ok(Ok(updated)) => {
                                    if let Some(slot) =
                                        this.triggers.iter_mut().find(|t| t.id == updated.id)
                                    {
                                        *slot = updated;
                                    }
                                    toast::push_toast(
                                        if next_active {
                                            "Trigger activated"
                                        } else {
                                            "Trigger deactivated"
                                        },
                                        toast::ToastKind::Success,
                                        cx,
                                    );
                                }
                                Ok(Err(e)) => {
                                    toast::push_toast(
                                        format!("Failed to update trigger: {e}"),
                                        toast::ToastKind::Error,
                                        cx,
                                    );
                                }
                                Err(e) => {
                                    toast::push_toast(
                                        format!("Failed to update trigger: {e}"),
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

    fn delete_trigger(&mut self, id: String, cx: &mut Context<Self>) {
        let base_url = api_base_url(cx);
        let id_clone = id.clone();
        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let res = TOKIO_RT
                    .spawn(async move { HttpClient::new(&base_url).delete_trigger(&id_clone).await })
                    .await;
                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            match res {
                                Ok(Ok(_)) => {
                                    this.triggers.retain(|t| t.id != id);
                                    toast::push_toast(
                                        "Trigger deleted",
                                        toast::ToastKind::Success,
                                        cx,
                                    );
                                }
                                Ok(Err(e)) => {
                                    toast::push_toast(
                                        format!("Failed to delete trigger: {e}"),
                                        toast::ToastKind::Error,
                                        cx,
                                    );
                                }
                                Err(e) => {
                                    toast::push_toast(
                                        format!("Failed to delete trigger: {e}"),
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

    fn delete_all_triggers(&mut self, cx: &mut Context<Self>) {
        let base_url = api_base_url(cx);
        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let res = TOKIO_RT
                    .spawn(async move { HttpClient::new(&base_url).delete_all_triggers().await })
                    .await;
                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            match res {
                                Ok(Ok(_)) => {
                                    this.triggers.clear();
                                    toast::push_toast(
                                        "All triggers deleted",
                                        toast::ToastKind::Success,
                                        cx,
                                    );
                                }
                                Ok(Err(e)) => {
                                    toast::push_toast(
                                        format!("Failed to delete triggers: {e}"),
                                        toast::ToastKind::Error,
                                        cx,
                                    );
                                }
                                Err(e) => {
                                    toast::push_toast(
                                        format!("Failed to delete triggers: {e}"),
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

    fn export_triggers(&mut self, cx: &mut Context<Self>) {
        if self.triggers.is_empty() {
            toast::push_toast("No triggers to export", toast::ToastKind::Info, cx);
            return;
        }
        let json_str = match serde_json::to_string_pretty(&self.triggers) {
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
                    cx.prompt_for_new_path(&home, Some("triggers-export.json"))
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

    fn import_triggers(&mut self, cx: &mut Context<Self>) {
        let base_url = api_base_url(cx);
        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let options = PathPromptOptions {
                    files: true,
                    directories: false,
                    multiple: false,
                    prompt: Some("Import triggers JSON".into()),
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
                        let mut count = 0usize;
                        for item in parsed {
                            let body = json!({
                                "name": item.get("name").and_then(|v| v.as_str()).unwrap_or("Imported Trigger"),
                                "pattern": item.get("pattern").and_then(|v| v.as_str()).unwrap_or(""),
                                "script": item.get("script").and_then(|v| v.as_str()).unwrap_or(""),
                                "priority": item.get("priority").and_then(|v| v.as_i64()).unwrap_or(0),
                                "description": item.get("description").and_then(|v| v.as_str()).unwrap_or(""),
                                "is_active": item.get("is_active").and_then(|v| v.as_bool()).unwrap_or(true),
                            });
                            if client.create_trigger(&body).await.is_ok() {
                                count += 1;
                            }
                        }
                        count
                    })
                    .await
                    .unwrap_or(0);

                let _ = cx_handle.update(|cx: &mut App| {
                    toast::push_toast(
                        format!("Imported {imported_count} trigger(s)"),
                        toast::ToastKind::Success,
                        cx,
                    );
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            this.load_triggers(cx);
                        });
                    }
                });
            }
        })
        .detach();
    }

    fn save_trigger(&mut self, _window: &mut Window, cx: &mut Context<Self>) {
        if self.is_saving {
            return;
        }
        if self.name.trim().is_empty() || self.pattern.trim().is_empty() {
            toast::push_toast(
                "Name and Regex Pattern are required",
                toast::ToastKind::Error,
                cx,
            );
            return;
        }
        self.is_saving = true;
        let base_url = api_base_url(cx);
        let editing_id = self.editing_id.clone();
        let priority_val = self.priority.trim().parse::<i32>().unwrap_or(0);
        let payload = json!({
            "name": self.name.trim(),
            "pattern": self.pattern.trim(),
            "script": self.workspace.script,
            "priority": priority_val,
            "description": self.description.trim(),
            "is_active": self.is_active,
        });
        cx.notify();

        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let res = TOKIO_RT
                    .spawn(async move {
                        let client = HttpClient::new(&base_url);
                        if let Some(id) = editing_id {
                            client.update_trigger(&id, &payload).await
                        } else {
                            client.create_trigger(&payload).await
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
                                        this.triggers.iter_mut().find(|t| t.id == saved.id)
                                    {
                                        *slot = saved.clone();
                                    } else {
                                        this.triggers.push(saved.clone());
                                    }
                                    toast::push_toast(
                                        if is_new {
                                            "Trigger created"
                                        } else {
                                            "Trigger saved"
                                        },
                                        toast::ToastKind::Success,
                                        cx,
                                    );
                                    if is_new && cx.has_global::<Router>() {
                                        this.active_target =
                                            ActiveEditorTarget::Edit(saved.id.clone());
                                        Router::global_mut(cx)
                                            .navigate(AppRoute::TriggerDetail(saved.id));
                                    }
                                }
                                Ok(Err(e)) => {
                                    toast::push_toast(
                                        format!("Failed to save trigger: {e}"),
                                        toast::ToastKind::Error,
                                        cx,
                                    );
                                }
                                Err(e) => {
                                    toast::push_toast(
                                        format!("Failed to save trigger: {e}"),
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

        let message = serde_json::from_str::<serde_json::Value>(&self.test_payload)
            .ok()
            .and_then(|v| {
                v.get("message")
                    .and_then(|m| m.get("body"))
                    .and_then(|b| b.as_str())
                    .map(|s| s.to_string())
                    .or_else(|| {
                        v.get("body")
                            .and_then(|b| b.as_str())
                            .map(|s| s.to_string())
                    })
            })
            .unwrap_or_else(|| self.test_payload.clone());

        self.workspace.push_log(
            ConsoleLogType::Info,
            format!("Testing pattern \"{}\" with message \"{}\"...", self.pattern, message),
        );

        let base_url = api_base_url(cx);
        let pattern = self.pattern.clone();
        let script = self.workspace.script.clone();
        cx.notify();

        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let res = TOKIO_RT
                    .spawn(async move {
                        HttpClient::new(&base_url)
                            .test_trigger(&pattern, &script, &message)
                            .await
                    })
                    .await;
                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            this.is_testing = false;
                            match res {
                                Ok(Ok(val)) => {
                                    let matched = val
                                        .get("matched")
                                        .and_then(|v| v.as_bool())
                                        .unwrap_or(false);
                                    if !matched {
                                        this.workspace.push_log(
                                            ConsoleLogType::Info,
                                            "Pattern did not match test message.",
                                        );
                                    } else {
                                        this.workspace.push_log(
                                            ConsoleLogType::Success,
                                            "Pattern matched! Executing Lua script...",
                                        );
                                    }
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
                                        }
                                    } else if matched {
                                        this.workspace.push_log(
                                            ConsoleLogType::Success,
                                            "Execution finished.",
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
        let surface = cx.surface();

        let query = self.search_query.trim().to_lowercase();
        let filtered: Vec<Trigger> = self
            .triggers
            .iter()
            .filter(|t| {
                if query.is_empty() {
                    true
                } else {
                    t.name.to_lowercase().contains(&query)
                        || t.pattern.to_lowercase().contains(&query)
                        || t.description
                            .as_deref()
                            .unwrap_or("")
                            .to_lowercase()
                            .contains(&query)
                }
            })
            .cloned()
            .collect();

        let entity = cx.entity().clone();
        let ent_search_toggle = entity.clone();
        let ent_menu_toggle = entity.clone();
        let ent_search_clear = entity.clone();
        let ent_search_close = entity.clone();
        let ent_empty_clear = entity.clone();
        let ent_toggle_row = entity.clone();
        let ent_key = entity;

        let header = render_adw_header_bar(
            AdwHeaderProps {
                id_prefix: "triggers",
                title: "Triggers",
                new_label: "New Trigger",
                total_count: self.triggers.len(),
                search_open: self.search_open,
                menu_open: self.header_menu_pos.is_some(),
            },
            cx,
            |_, cx| {
                if cx.has_global::<Router>() {
                    Router::global_mut(cx).navigate(AppRoute::TriggerNew);
                }
            },
            move |window, cx| {
                ent_search_toggle.update(cx, |this, cx| {
                    this.search_open = !this.search_open;
                    if this.search_open {
                        if let Some(ref st) = this.search_state {
                            st.update(cx, |s, cx| s.focus(window, cx));
                        }
                    } else {
                        this.search_query.clear();
                        if let Some(ref st) = this.search_state {
                            st.update(cx, |s, cx| s.set_value("", window, cx));
                        }
                    }
                    cx.notify();
                });
            },
            move |pos, _, cx| {
                ent_menu_toggle.update(cx, |this, cx| {
                    if this.header_menu_pos.is_some() {
                        this.header_menu_pos = None;
                    } else {
                        this.header_menu_pos = Some(pos);
                    }
                    cx.notify();
                });
            },
        );

        let search_bar = if self.search_open {
            self.search_state.as_ref().map(|st| {
                render_adw_search_bar(
                    "triggers",
                    st,
                    !self.search_query.is_empty(),
                    cx,
                    move |window, cx| {
                        ent_search_clear.update(cx, |this, cx| {
                            this.search_query.clear();
                            if let Some(ref st) = this.search_state {
                                st.update(cx, |s, cx| {
                                    s.set_value("", window, cx);
                                    s.focus(window, cx);
                                });
                            }
                            cx.notify();
                        });
                    },
                    move |window, cx| {
                        ent_search_close.update(cx, |this, cx| {
                            this.search_open = false;
                            this.search_query.clear();
                            if let Some(ref st) = this.search_state {
                                st.update(cx, |s, cx| s.set_value("", window, cx));
                            }
                            cx.notify();
                        });
                    },
                )
            })
        } else {
            None
        };

        let body = if self.loading && !self.has_loaded {
            render_adw_loading("Loading triggers…", cx)
        } else if filtered.is_empty() {
            if query.is_empty() {
                render_adw_empty_state(
                    "triggers",
                    ZAP_SVG,
                    "No Triggers",
                    "Create your first trigger to automate WhatsApp replies with Lua.",
                    "New Trigger",
                    true,
                    cx,
                    |_, cx| {
                        if cx.has_global::<Router>() {
                            Router::global_mut(cx).navigate(AppRoute::TriggerNew);
                        }
                    },
                )
            } else {
                render_adw_empty_state(
                    "triggers-search",
                    SEARCH_SVG,
                    "No Matching Triggers",
                    "No triggers match your current search filter.",
                    "Clear Search",
                    false,
                    cx,
                    move |window, cx| {
                        ent_empty_clear.update(cx, |this, cx| {
                            this.search_query.clear();
                            if let Some(ref st) = this.search_state {
                                st.update(cx, |s, cx| s.set_value("", window, cx));
                            }
                            cx.notify();
                        });
                    },
                )
            }
        } else {
            let rows: Vec<AdwListRow> = filtered
                .into_iter()
                .map(|trig| {
                    let desc = truncate_description(trig.description.as_deref());
                    let edited = relative_time(
                        trig.updated_at
                            .as_deref()
                            .or(trig.created_at.as_deref()),
                    );
                    let subtitle = if !desc.is_empty() {
                        if trig.is_active {
                            format!("{desc} • Updated {edited}")
                        } else {
                            format!("{desc} • Paused")
                        }
                    } else if trig.is_active {
                        format!("Priority {} • Updated {edited}", trig.priority)
                    } else {
                        format!("Paused • Updated {edited}")
                    };
                    AdwListRow {
                        id: trig.id,
                        name: trig.name,
                        badge: trig.pattern,
                        subtitle,
                        is_active: trig.is_active,
                        icon: ZAP_SVG,
                    }
                })
                .collect();

            render_adw_grouped_list(
                "triggers",
                &self.list_scroll,
                rows,
                cx,
                |id, _, cx| {
                    if cx.has_global::<Router>() {
                        Router::global_mut(cx).navigate(AppRoute::TriggerDetail(id));
                    }
                },
                move |id, _, cx| {
                    ent_toggle_row.update(cx, |this, cx| {
                        if let Some(trig) = this.triggers.iter().find(|t| t.id == id).cloned() {
                            this.toggle_active(trig, cx);
                        }
                    });
                },
            )
        };

        v_flex()
            .id("triggers-list-root")
            .size_full()
            .bg(surface.page_background)
            .overflow_hidden()
            .on_key_down(move |ev: &KeyDownEvent, window, cx| {
                let key = ev.keystroke.key.as_str();
                if (ev.keystroke.modifiers.control || ev.keystroke.modifiers.platform)
                    && key.eq_ignore_ascii_case("f")
                {
                    cx.stop_propagation();
                    ent_key.update(cx, |this, cx| {
                        this.search_open = true;
                        if let Some(ref st) = this.search_state {
                            st.update(cx, |s, cx| s.focus(window, cx));
                        }
                        cx.notify();
                    });
                } else if key == "escape" {
                    ent_key.update(cx, |this, cx| {
                        if this.search_open {
                            cx.stop_propagation();
                            this.search_open = false;
                            this.search_query.clear();
                            if let Some(ref st) = this.search_state {
                                st.update(cx, |s, cx| s.set_value("", window, cx));
                            }
                            cx.notify();
                        }
                    });
                }
            })
            .child(header)
            .children(search_bar)
            .child(body)
            .into_any_element()
    }

    fn render_editor(&mut self, window: &mut Window, cx: &mut Context<Self>) -> AnyElement {
        self.ensure_editor_inputs(window, cx);
        let theme = *cx.app_theme();
        let shape = cx.shape();

        let title = if self.name.trim().is_empty() {
            if self.editing_id.is_some() {
                "Untitled Trigger".to_string()
            } else {
                "New Trigger".to_string()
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
        let config_content = v_flex()
            .w_full()
            .gap_4()
            // Enabled switch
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
                    .child(Switch::new("trigger-enabled-switch").checked(is_active).on_click(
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
            // Regex Pattern
            .child(
                v_flex()
                    .gap_1p5()
                    .child(
                        div()
                            .text_xs()
                            .font_weight(FontWeight::MEDIUM)
                            .text_color(theme.muted_foreground)
                            .child("Regex Pattern"),
                    )
                    .children(self.pattern_state.clone().map(|st| {
                        div()
                            .font_family("monospace")
                            .child(Input::new(&st))
                    })),
            )
            // Priority
            .child(
                v_flex()
                    .gap_1p5()
                    .child(
                        div()
                            .text_xs()
                            .font_weight(FontWeight::MEDIUM)
                            .text_color(theme.muted_foreground)
                            .child("Priority"),
                    )
                    .children(self.priority_state.clone().map(|st| Input::new(&st))),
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
        let debug_input_content = v_flex()
            .w_full()
            .gap_2()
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
                            .child("Payload (JSON)"),
                    )
                    .child(
                        div()
                            .id("trigger-debug-run-btn")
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
            .children(self.payload_state.clone().map(|st| {
                div()
                    .h(px(132.0))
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
                section_label: "Triggers",
                edited_label,
                file_name: "trigger.lua",
                ai_context_label: "trigger script",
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
                    Router::global_mut(cx).navigate(AppRoute::Triggers);
                }
            },
            Self::save_trigger,
            Self::run_test,
        )
    }

    pub fn render_global_overlays(
        &mut self,
        window: &mut Window,
        cx: &mut Context<Self>,
    ) -> Vec<AnyElement> {
        let mut out = Vec::new();

        if let Some(pos) = self.header_menu_pos {
            let entity = cx.entity().clone();
            let ent_docs = entity.clone();
            let ent_import = entity.clone();
            let ent_export = entity.clone();
            let ent_delete = entity.clone();
            let ent_close = entity;

            out.push(render_adw_overflow_menu(
                "triggers-header-menu-backdrop",
                "triggers-header",
                pos,
                !self.triggers.is_empty(),
                cx,
                AdwOverflowActions {
                    on_delivery_logs: None,
                    on_docs: Box::new(move |_, cx| {
                        ent_docs.update(cx, |this, cx| {
                            this.header_menu_pos = None;
                            cx.notify();
                        });
                        if cx.has_global::<Router>() {
                            Router::global_mut(cx).navigate(AppRoute::Documentation);
                        }
                    }),
                    on_import: Box::new(move |_, cx| {
                        ent_import.update(cx, |this, cx| {
                            this.header_menu_pos = None;
                            this.import_triggers(cx);
                        });
                    }),
                    on_export: Box::new(move |_, cx| {
                        ent_export.update(cx, |this, cx| {
                            this.header_menu_pos = None;
                            this.export_triggers(cx);
                        });
                    }),
                    on_delete_all: Box::new(move |_, cx| {
                        ent_delete.update(cx, |this, cx| {
                            this.header_menu_pos = None;
                            if !this.triggers.is_empty() {
                                this.confirm_modal = Some(ConfirmModal::DeleteAll);
                            }
                            cx.notify();
                        });
                    }),
                    on_dismiss: Box::new(move |_, cx| {
                        ent_close.update(cx, |this, cx| {
                            this.header_menu_pos = None;
                            cx.notify();
                        });
                    }),
                },
            ));
        }

        out.extend(super::workspace::render_workspace_overlays(
            &self.workspace,
            cx,
            |v| &mut v.workspace,
        ));

        if let Some(modal) = self.confirm_modal.clone() {
            let entity_cancel = cx.entity().clone();
            let entity_confirm = cx.entity().clone();
            match modal {
                ConfirmModal::DeleteOne { id, name } => {
                    out.push(render_confirm_modal(
                        "trigger-delete-modal",
                        "Delete Trigger",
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
                                this.delete_trigger(id.clone(), cx);
                            });
                        },
                    ));
                }
                ConfirmModal::DeleteAll => {
                    out.push(render_confirm_modal(
                        "trigger-delete-all-modal",
                        "Delete All Triggers",
                        "Are you sure you want to delete ALL triggers? This action cannot be undone.",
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
                                this.delete_all_triggers(cx);
                            });
                        },
                    ));
                }
            }
        }

        out
    }
}

impl Render for TriggersView {
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        match self.current_route(cx) {
            AppRoute::TriggerNew | AppRoute::TriggerDetail(_) => self.render_editor(window, cx),
            _ => self.render_list(window, cx),
        }
    }
}

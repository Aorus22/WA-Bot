//! Cron Jobs management list + island-layout Cron Editor view
//! matching web `CronManagementPage.tsx` and `CronEditorPage.tsx` 1:1.

use gpui::*;
use gpui_component::input::{InputEvent, Input, InputState, Textarea, TextareaState};
use serde_json::json;
use wabot_backend_client::client::HttpClient;
use wabot_backend_client::dto::CronJob;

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

const DEFAULT_CRON_SCHEDULE: &str = "0 * * * *";
const DEFAULT_CRON_SCRIPT: &str = r#"-- Scheduled Task
print("Executing sequence: " .. os.date())
send_text("628123456789@s.whatsapp.net", "Automatic scheduled broadcast")"#;

const CRON_PRESETS: &[(&str, &str)] = &[
    ("5m", "*/5 * * * *"),
    ("1h", "0 * * * *"),
    ("Daily", "0 8 * * *"),
    ("Weekly", "0 9 * * 1"),
];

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

pub struct CronView {
    _router_sub: Subscription,

    // List state
    jobs: Vec<CronJob>,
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
    schedule: String,
    description: String,
    is_active: bool,
    updated_at: Option<String>,
    created_at: Option<String>,
    is_saving: bool,
    is_testing: bool,

    name_state: Option<Entity<InputState>>,
    schedule_state: Option<Entity<InputState>>,
    desc_state: Option<Entity<TextareaState>>,

    workspace: WorkspaceState,
}

impl CronView {
    pub fn new(cx: &mut Context<Self>) -> Self {
        let router_sub = cx.observe_global::<Router>(|this, cx| {
            this.on_route_changed(cx);
        });
        let initial_log = ConsoleLogEntry {
            time: format_hms_now(),
            kind: ConsoleLogType::Info,
            message: "Ready to simulate cron job.".to_string(),
        };
        let mut view = Self {
            _router_sub: router_sub,
            jobs: Vec::new(),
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
            schedule: DEFAULT_CRON_SCHEDULE.to_string(),
            description: String::new(),
            is_active: true,
            updated_at: None,
            created_at: None,
            is_saving: false,
            is_testing: false,
            name_state: None,
            schedule_state: None,
            desc_state: None,
            workspace: WorkspaceState::new(DEFAULT_CRON_SCRIPT.to_string(), initial_log),
        };
        view.on_route_changed(cx);
        view
    }

    fn current_route(&self, cx: &App) -> AppRoute {
        if cx.has_global::<Router>() {
            Router::global(cx).current_route.clone()
        } else {
            AppRoute::Cron
        }
    }

    fn on_route_changed(&mut self, cx: &mut Context<Self>) {
        self.header_menu_pos = None;
        match self.current_route(cx) {
            AppRoute::Cron => {
                self.active_target = ActiveEditorTarget::None;
                self.load_jobs(cx);
            }
            AppRoute::CronNew => {
                if self.active_target != ActiveEditorTarget::New {
                    self.active_target = ActiveEditorTarget::New;
                    self.reset_editor_new();
                }
            }
            AppRoute::CronDetail(id) => {
                if self.active_target != ActiveEditorTarget::Edit(id.clone()) {
                    self.active_target = ActiveEditorTarget::Edit(id.clone());
                    if let Some(existing) = self.jobs.iter().find(|j| j.id == id).cloned() {
                        self.load_job_into_editor(&existing);
                    } else {
                        self.load_jobs(cx);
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
        self.schedule = DEFAULT_CRON_SCHEDULE.to_string();
        self.description.clear();
        self.is_active = true;
        self.updated_at = None;
        self.created_at = None;
        self.workspace.script = DEFAULT_CRON_SCRIPT.to_string();
        self.workspace.proposed_code = None;
        self.workspace.console_logs = vec![ConsoleLogEntry {
            time: format_hms_now(),
            kind: ConsoleLogType::Info,
            message: "Ready to simulate cron job.".to_string(),
        }];
        self.workspace.ai_messages.clear();
        self.workspace.ai_prompt.clear();
        self.workspace.ai_loading = false;
        self.workspace.ai_model_menu_pos = None;
        self.workspace.ai_applied_key = None;
        self.workspace.ai_copied_idx = None;
        self.pending_sync_inputs = true;
    }

    fn load_job_into_editor(&mut self, job: &CronJob) {
        self.editing_id = Some(job.id.clone());
        self.name = job.name.clone();
        self.schedule = job.schedule.clone();
        self.description = job.description.clone().unwrap_or_default();
        self.is_active = job.is_active;
        self.updated_at = job.updated_at.clone();
        self.created_at = job.created_at.clone();
        self.workspace.script = job.script.clone();
        self.workspace.proposed_code = None;
        self.workspace.console_logs = vec![ConsoleLogEntry {
            time: format_hms_now(),
            kind: ConsoleLogType::Info,
            message: format!("Loaded cron job \"{}\".", job.name),
        }];
        self.workspace.ai_messages.clear();
        self.workspace.ai_prompt.clear();
        self.workspace.ai_loading = false;
        self.workspace.ai_model_menu_pos = None;
        self.workspace.ai_applied_key = None;
        self.workspace.ai_copied_idx = None;
        self.pending_sync_inputs = true;
    }

    fn load_jobs(&mut self, cx: &mut Context<Self>) {
        if self.loading {
            return;
        }
        self.loading = true;
        let base_url = api_base_url(cx);
        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let res = TOKIO_RT
                    .spawn(async move { HttpClient::new(&base_url).get_cron_jobs().await })
                    .await;
                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            this.loading = false;
                            this.has_loaded = true;
                            match res {
                                Ok(Ok(list)) => {
                                    this.jobs = list;
                                    if let ActiveEditorTarget::Edit(ref id) = this.active_target {
                                        if let Some(found) =
                                            this.jobs.iter().find(|j| j.id == *id).cloned()
                                        {
                                            if this.editing_id.as_deref() != Some(id.as_str()) {
                                                this.load_job_into_editor(&found);
                                            }
                                        }
                                    }
                                }
                                Ok(Err(e)) => {
                                    toast::push_toast(
                                        format!("Failed to load cron jobs: {e}"),
                                        toast::ToastKind::Error,
                                        cx,
                                    );
                                }
                                Err(e) => {
                                    toast::push_toast(
                                        format!("Failed to load cron jobs: {e}"),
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
            let st = cx.new(|cx| InputState::new(window, cx).placeholder("Search jobs…"));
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
                    .placeholder("e.g., Daily Broadcast")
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

        if self.schedule_state.is_none() {
            let initial = self.schedule.clone();
            let st = cx.new(|cx| {
                InputState::new(window, cx)
                    .placeholder("0 * * * *")
                    .default_value(initial)
            });
            cx.subscribe_in(&st, window, |this, st, ev: &InputEvent, _, cx| {
                if matches!(ev, InputEvent::Change) {
                    this.schedule = st.read(cx).value().to_string();
                    cx.notify();
                }
            })
            .detach();
            self.schedule_state = Some(st);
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

        if self.pending_sync_inputs {
            self.pending_sync_inputs = false;
            if let Some(ref st) = self.name_state {
                let v = self.name.clone();
                st.update(cx, |s, cx| s.set_value(v, window, cx));
            }
            if let Some(ref st) = self.schedule_state {
                let v = self.schedule.clone();
                st.update(cx, |s, cx| s.set_value(v, window, cx));
            }
            if let Some(ref st) = self.desc_state {
                let v = self.description.clone();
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

    fn toggle_active(&mut self, job: CronJob, cx: &mut Context<Self>) {
        let base_url = api_base_url(cx);
        let id = job.id.clone();
        let next_active = !job.is_active;
        let payload = json!({
            "name": job.name,
            "schedule": job.schedule,
            "script": job.script,
            "description": job.description.unwrap_or_default(),
            "is_active": next_active,
        });
        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let res = TOKIO_RT
                    .spawn(async move { HttpClient::new(&base_url).update_cron_job(&id, &payload).await })
                    .await;
                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            match res {
                                Ok(Ok(updated)) => {
                                    if let Some(slot) =
                                        this.jobs.iter_mut().find(|j| j.id == updated.id)
                                    {
                                        *slot = updated;
                                    }
                                    toast::push_toast(
                                        if next_active {
                                            "Cron job activated"
                                        } else {
                                            "Cron job deactivated"
                                        },
                                        toast::ToastKind::Success,
                                        cx,
                                    );
                                }
                                Ok(Err(e)) => {
                                    toast::push_toast(
                                        format!("Failed to update job: {e}"),
                                        toast::ToastKind::Error,
                                        cx,
                                    );
                                }
                                Err(e) => {
                                    toast::push_toast(
                                        format!("Failed to update job: {e}"),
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

    #[allow(dead_code)]
    fn run_job_now(&mut self, job: CronJob, cx: &mut Context<Self>) {
        let base_url = api_base_url(cx);
        let name = job.name.clone();
        let script = job.script.clone();
        toast::push_toast(format!("Running \"{name}\"…"), toast::ToastKind::Info, cx);
        cx.spawn(move |_, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let res = TOKIO_RT
                    .spawn(async move { HttpClient::new(&base_url).test_cron_job(&script).await })
                    .await;
                let _ = cx_handle.update(|cx: &mut App| match res {
                    Ok(Ok(val)) => {
                        if let Some(err) = val.get("error").and_then(|v| v.as_str()) {
                            if !err.is_empty() {
                                toast::push_toast(
                                    format!("\"{name}\" error: {err}"),
                                    toast::ToastKind::Error,
                                    cx,
                                );
                                return;
                            }
                        }
                        toast::push_toast(
                            format!("\"{name}\" executed successfully"),
                            toast::ToastKind::Success,
                            cx,
                        );
                    }
                    Ok(Err(e)) => toast::push_toast(
                        format!("Failed to run \"{name}\": {e}"),
                        toast::ToastKind::Error,
                        cx,
                    ),
                    Err(e) => toast::push_toast(
                        format!("Failed to run \"{name}\": {e}"),
                        toast::ToastKind::Error,
                        cx,
                    ),
                });
            }
        })
        .detach();
    }

    fn delete_job(&mut self, id: String, cx: &mut Context<Self>) {
        let base_url = api_base_url(cx);
        let id_clone = id.clone();
        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let res = TOKIO_RT
                    .spawn(async move { HttpClient::new(&base_url).delete_cron_job(&id_clone).await })
                    .await;
                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            match res {
                                Ok(Ok(_)) => {
                                    this.jobs.retain(|j| j.id != id);
                                    toast::push_toast(
                                        "Cron job deleted",
                                        toast::ToastKind::Success,
                                        cx,
                                    );
                                }
                                Ok(Err(e)) => {
                                    toast::push_toast(
                                        format!("Failed to delete job: {e}"),
                                        toast::ToastKind::Error,
                                        cx,
                                    );
                                }
                                Err(e) => {
                                    toast::push_toast(
                                        format!("Failed to delete job: {e}"),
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

    fn delete_all_jobs(&mut self, cx: &mut Context<Self>) {
        let base_url = api_base_url(cx);
        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let res = TOKIO_RT
                    .spawn(async move { HttpClient::new(&base_url).delete_all_cron_jobs().await })
                    .await;
                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            match res {
                                Ok(Ok(_)) => {
                                    this.jobs.clear();
                                    toast::push_toast(
                                        "All cron jobs deleted",
                                        toast::ToastKind::Success,
                                        cx,
                                    );
                                }
                                Ok(Err(e)) => {
                                    toast::push_toast(
                                        format!("Failed to delete jobs: {e}"),
                                        toast::ToastKind::Error,
                                        cx,
                                    );
                                }
                                Err(e) => {
                                    toast::push_toast(
                                        format!("Failed to delete jobs: {e}"),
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

    fn export_jobs(&mut self, cx: &mut Context<Self>) {
        if self.jobs.is_empty() {
            toast::push_toast("No cron jobs to export", toast::ToastKind::Info, cx);
            return;
        }
        let json_str = match serde_json::to_string_pretty(&self.jobs) {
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
                    cx.prompt_for_new_path(&home, Some("cron-jobs-export.json"))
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

    fn import_jobs(&mut self, cx: &mut Context<Self>) {
        let base_url = api_base_url(cx);
        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let options = PathPromptOptions {
                    files: true,
                    directories: false,
                    multiple: false,
                    prompt: Some("Import cron jobs JSON".into()),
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
                                "name": item.get("name").and_then(|v| v.as_str()).unwrap_or("Imported Job"),
                                "schedule": item.get("schedule").and_then(|v| v.as_str()).unwrap_or(DEFAULT_CRON_SCHEDULE),
                                "script": item.get("script").and_then(|v| v.as_str()).unwrap_or(""),
                                "description": item.get("description").and_then(|v| v.as_str()).unwrap_or(""),
                                "is_active": item.get("is_active").and_then(|v| v.as_bool()).unwrap_or(true),
                            });
                            if client.create_cron_job(&body).await.is_ok() {
                                count += 1;
                            }
                        }
                        count
                    })
                    .await
                    .unwrap_or(0);

                let _ = cx_handle.update(|cx: &mut App| {
                    toast::push_toast(
                        format!("Imported {imported_count} job(s)"),
                        toast::ToastKind::Success,
                        cx,
                    );
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            this.load_jobs(cx);
                        });
                    }
                });
            }
        })
        .detach();
    }

    fn save_job(&mut self, _window: &mut Window, cx: &mut Context<Self>) {
        if self.is_saving {
            return;
        }
        if self.name.trim().is_empty() || self.schedule.trim().is_empty() {
            toast::push_toast("Name and Schedule are required", toast::ToastKind::Error, cx);
            return;
        }
        self.is_saving = true;
        let base_url = api_base_url(cx);
        let editing_id = self.editing_id.clone();
        let payload = json!({
            "name": self.name.trim(),
            "schedule": self.schedule.trim(),
            "script": self.workspace.script,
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
                            client.update_cron_job(&id, &payload).await
                        } else {
                            client.create_cron_job(&payload).await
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
                                        this.jobs.iter_mut().find(|j| j.id == saved.id)
                                    {
                                        *slot = saved.clone();
                                    } else {
                                        this.jobs.push(saved.clone());
                                    }
                                    toast::push_toast(
                                        if is_new {
                                            "Cron job created"
                                        } else {
                                            "Cron job saved"
                                        },
                                        toast::ToastKind::Success,
                                        cx,
                                    );
                                    if is_new && cx.has_global::<Router>() {
                                        this.active_target =
                                            ActiveEditorTarget::Edit(saved.id.clone());
                                        Router::global_mut(cx)
                                            .navigate(AppRoute::CronDetail(saved.id));
                                    }
                                }
                                Ok(Err(e)) => {
                                    toast::push_toast(
                                        format!("Failed to save job: {e}"),
                                        toast::ToastKind::Error,
                                        cx,
                                    );
                                }
                                Err(e) => {
                                    toast::push_toast(
                                        format!("Failed to save job: {e}"),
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

        self.workspace
            .push_log(ConsoleLogType::Info, "Simulating cron script execution...");
        let base_url = api_base_url(cx);
        let script = self.workspace.script.clone();
        cx.notify();

        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let res = TOKIO_RT
                    .spawn(async move { HttpClient::new(&base_url).test_cron_job(&script).await })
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
                                        } else {
                                            this.workspace.push_log(
                                                ConsoleLogType::Success,
                                                "Cron simulation completed.",
                                            );
                                        }
                                    } else {
                                        this.workspace.push_log(
                                            ConsoleLogType::Success,
                                            "Cron simulation completed.",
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
        let filtered: Vec<CronJob> = self
            .jobs
            .iter()
            .filter(|j| {
                if query.is_empty() {
                    true
                } else {
                    j.name.to_lowercase().contains(&query)
                        || j.schedule.to_lowercase().contains(&query)
                        || j.description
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
                id_prefix: "cron",
                title: "Cron Jobs",
                new_label: "New Job",
                total_count: self.jobs.len(),
                search_open: self.search_open,
                menu_open: self.header_menu_pos.is_some(),
            },
            cx,
            |_, cx| {
                if cx.has_global::<Router>() {
                    Router::global_mut(cx).navigate(AppRoute::CronNew);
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
                    "cron",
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
            render_adw_loading("Loading cron jobs…", cx)
        } else if filtered.is_empty() {
            if query.is_empty() {
                render_adw_empty_state(
                    "cron",
                    CLOCK_SVG,
                    "No Cron Jobs",
                    "Create your first scheduled job to run Lua scripts automatically.",
                    "New Job",
                    true,
                    cx,
                    |_, cx| {
                        if cx.has_global::<Router>() {
                            Router::global_mut(cx).navigate(AppRoute::CronNew);
                        }
                    },
                )
            } else {
                render_adw_empty_state(
                    "cron-search",
                    SEARCH_SVG,
                    "No Matching Jobs",
                    "No cron jobs match your current search filter.",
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
                .map(|job| {
                    let desc = truncate_description(job.description.as_deref());
                    let edited = relative_time(
                        job.updated_at
                            .as_deref()
                            .or(job.created_at.as_deref()),
                    );
                    let subtitle = if !desc.is_empty() {
                        if job.is_active {
                            format!("{desc} • Updated {edited}")
                        } else {
                            format!("{desc} • Paused")
                        }
                    } else if job.is_active {
                        format!("Updated {edited}")
                    } else {
                        format!("Paused • Updated {edited}")
                    };
                    AdwListRow {
                        id: job.id,
                        name: job.name,
                        badge: job.schedule,
                        subtitle,
                        is_active: job.is_active,
                        icon: CLOCK_SVG,
                    }
                })
                .collect();

            render_adw_grouped_list(
                "cron",
                &self.list_scroll,
                rows,
                cx,
                |id, _, cx| {
                    if cx.has_global::<Router>() {
                        Router::global_mut(cx).navigate(AppRoute::CronDetail(id));
                    }
                },
                move |id, _, cx| {
                    ent_toggle_row.update(cx, |this, cx| {
                        if let Some(job) = this.jobs.iter().find(|j| j.id == id).cloned() {
                            this.toggle_active(job, cx);
                        }
                    });
                },
            )
        };

        v_flex()
            .id("cron-list-root")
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
        let surface = cx.surface();
        let shape = cx.shape();

        let title = if self.name.trim().is_empty() {
            if self.editing_id.is_some() {
                "Untitled Job".to_string()
            } else {
                "New Cron Job".to_string()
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
        let current_schedule = self.schedule.clone();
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
                    .child(Switch::new("cron-enabled-switch").checked(is_active).on_click(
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
            // Schedule + presets
            .child(
                v_flex()
                    .gap_1p5()
                    .child(
                        div()
                            .text_xs()
                            .font_weight(FontWeight::MEDIUM)
                            .text_color(theme.muted_foreground)
                            .child("Schedule"),
                    )
                    .children(self.schedule_state.clone().map(|st| {
                        div()
                            .font_family("monospace")
                            .child(Input::new(&st))
                    }))
                    .child(
                        h_flex()
                            .w_full()
                            .gap_1p5()
                            .flex_wrap()
                            .children(CRON_PRESETS.iter().enumerate().map(|(i, (label, expr))| {
                                let selected = current_schedule.trim() == *expr;
                                let expr_str = (*expr).to_string();
                                div()
                                    .id(("cron-preset", i))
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
                                        theme.primary.opacity(0.14)
                                    } else {
                                        theme.muted.opacity(0.4)
                                    })
                                    .text_size(px(11.0))
                                    .font_weight(FontWeight::MEDIUM)
                                    .text_color(if selected {
                                        theme.primary
                                    } else {
                                        theme.muted_foreground
                                    })
                                    .hover(|s| {
                                        s.bg(theme.muted.opacity(0.75))
                                            .text_color(theme.foreground)
                                    })
                                    .child(*label)
                                    .on_click(cx.listener(move |this, _, window, cx| {
                                        this.schedule = expr_str.clone();
                                        if let Some(ref st) = this.schedule_state {
                                            st.update(cx, |s, cx| {
                                                s.set_value(expr_str.clone(), window, cx)
                                            });
                                        }
                                        cx.notify();
                                    }))
                            })),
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
        let task_name = if self.name.trim().is_empty() {
            "Untitled Job".to_string()
        } else {
            self.name.clone()
        };
        let debug_input_content = v_flex()
            .w_full()
            .gap_2p5()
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
                            .child("Simulation"),
                    )
                    .child(
                        div()
                            .id("cron-debug-run-btn")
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
                v_flex()
                    .w_full()
                    .p_3()
                    .gap_2()
                    .rounded(px(8.0))
                    .border_1()
                    .border_color(theme.border)
                    .bg(surface.card)
                    .child(
                        h_flex()
                            .w_full()
                            .items_center()
                            .justify_between()
                            .child(
                                div()
                                    .text_xs()
                                    .text_color(theme.muted_foreground)
                                    .child("Schedule"),
                            )
                            .child(
                                div()
                                    .text_xs()
                                    .font_family("monospace")
                                    .text_color(theme.foreground)
                                    .child(current_schedule),
                            ),
                    )
                    .child(
                        h_flex()
                            .w_full()
                            .items_center()
                            .justify_between()
                            .child(
                                div()
                                    .text_xs()
                                    .text_color(theme.muted_foreground)
                                    .child("Task"),
                            )
                            .child(
                                div()
                                    .text_xs()
                                    .font_weight(FontWeight::MEDIUM)
                                    .text_color(theme.foreground)
                                    .truncate()
                                    .child(task_name),
                            ),
                    ),
            )
            .into_any_element();

        render_workspace(
            self,
            WorkspaceProps {
                title,
                section_label: "Cron",
                edited_label,
                file_name: "cron.lua",
                ai_context_label: "cron script",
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
                    Router::global_mut(cx).navigate(AppRoute::Cron);
                }
            },
            Self::save_job,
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
                "cron-header-menu-backdrop",
                "cron-header",
                pos,
                !self.jobs.is_empty(),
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
                            this.import_jobs(cx);
                        });
                    }),
                    on_export: Box::new(move |_, cx| {
                        ent_export.update(cx, |this, cx| {
                            this.header_menu_pos = None;
                            this.export_jobs(cx);
                        });
                    }),
                    on_delete_all: Box::new(move |_, cx| {
                        ent_delete.update(cx, |this, cx| {
                            this.header_menu_pos = None;
                            if !this.jobs.is_empty() {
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
                        "cron-delete-modal",
                        "Delete Cron Job",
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
                                this.delete_job(id.clone(), cx);
                            });
                        },
                    ));
                }
                ConfirmModal::DeleteAll => {
                    out.push(render_confirm_modal(
                        "cron-delete-all-modal",
                        "Delete All Cron Jobs",
                        "Are you sure you want to delete ALL cron jobs? This action cannot be undone.",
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
                                this.delete_all_jobs(cx);
                            });
                        },
                    ));
                }
            }
        }

        out
    }
}

impl Render for CronView {
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        match self.current_route(cx) {
            AppRoute::CronNew | AppRoute::CronDetail(_) => self.render_editor(window, cx),
            _ => self.render_list(window, cx),
        }
    }
}

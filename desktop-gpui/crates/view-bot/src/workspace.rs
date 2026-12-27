//! Shared ScriptEditorWorkspace + AIAssistantPanel matching web
//! `ScriptEditorWorkspace.tsx` and `AIAssistant.tsx` 1:1.

use gpui::prelude::FluentBuilder as _;
use gpui::*;
use gpui_component::input::{Editor, EditorState, InputEvent, Textarea, TextareaState};
use gpui_component::text::TextView;
use wabot_backend_client::client::HttpClient;

use wabot_ui::components::toast;
use wabot_ui::components::ui::{h_flex, v_flex, Scrollbar};
use wabot_core::icons::*;
use wabot_core::theme::design_system::DesignSystemExt;
use wabot_core::theme::manager::AppThemeExt;
use wabot_core::theme::shape::ShapeExt;
use wabot_core::theme::surface::SurfaceExt;

use super::helpers::{
    api_base_url, compute_line_diff, extract_lua_code, format_hm_now, split_ai_markdown,
    AiContentPart, DiffLineKind,
};

pub const AI_MODELS: &[(&str, &str)] = &[
    ("gemma-3-27b-it", "Gemma 3 27B"),
    ("gemini-2.5-flash", "Gemini 2.5 Flash"),
    ("gemini-2.5-flash-lite", "Gemini 2.5 Flash Lite"),
    ("gemini-2.5-pro", "Gemini 2.5 Pro"),
    ("gemini-3-flash-preview", "Gemini 3 Flash"),
    ("gemini-3.1-flash-lite-preview", "Gemini 3.1 Flash Lite"),
];

pub const QUICK_PROMPTS: &[&str] = &[
    "Explain this script",
    "Add error handling",
    "Simplify and clean up",
];

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum ConsoleLogType {
    Info,
    Success,
    Error,
    Invoke,
    Print,
}

impl ConsoleLogType {
    pub fn label(self) -> &'static str {
        match self {
            Self::Info => "info",
            Self::Success => "success",
            Self::Error => "error",
            Self::Invoke => "invoke",
            Self::Print => "print",
        }
    }

    pub fn color(self) -> Hsla {
        match self {
            Self::Info => rgb(0xa1a1aa).into(),
            Self::Success => rgb(0x34d399).into(),
            Self::Error => rgb(0xfb7185).into(),
            Self::Invoke => rgb(0xfbbf24).into(),
            Self::Print => rgb(0x7dd3fc).into(),
        }
    }
}

#[derive(Clone, Debug)]
pub struct ConsoleLogEntry {
    pub time: String,
    pub kind: ConsoleLogType,
    pub message: String,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum RightSidebarTab {
    Ai,
    Debug,
}

#[derive(Clone, Debug)]
pub struct AiChatMessage {
    pub is_user: bool,
    pub content: String,
    pub timestamp: String,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
enum ResizeSide {
    Left,
    Right,
}

/// Reusable state for the 3-island Script Editor Workspace (Config | Code | AI/Debug).
pub struct WorkspaceState {
    pub is_left_open: bool,
    pub is_right_open: bool,
    pub right_tab: RightSidebarTab,
    pub left_width: f32,
    pub right_width: f32,
    dragging: Option<(ResizeSide, f32, f32)>,

    pub editor_state: Option<Entity<EditorState>>,
    pub script: String,
    pub proposed_code: Option<String>,

    pub console_logs: Vec<ConsoleLogEntry>,
    pub config_scroll: ScrollHandle,
    pub diff_scroll: ScrollHandle,
    pub logs_scroll: ScrollHandle,
    pub ai_scroll: ScrollHandle,

    // AI Assistant state
    pub ai_messages: Vec<AiChatMessage>,
    pub ai_prompt_state: Option<Entity<TextareaState>>,
    pub ai_prompt: String,
    pub ai_loading: bool,
    pub ai_model: String,
    pub ai_model_menu_pos: Option<Point<Pixels>>,
    pub ai_applied_key: Option<String>,
    pub ai_copied_idx: Option<usize>,
}

impl WorkspaceState {
    pub fn new(initial_script: String, initial_log: ConsoleLogEntry) -> Self {
        Self {
            is_left_open: true,
            is_right_open: true,
            right_tab: RightSidebarTab::Ai,
            left_width: 272.0,
            right_width: 356.0,
            dragging: None,
            editor_state: None,
            script: initial_script,
            proposed_code: None,
            console_logs: vec![initial_log],
            config_scroll: ScrollHandle::new(),
            diff_scroll: ScrollHandle::new(),
            logs_scroll: ScrollHandle::new(),
            ai_scroll: ScrollHandle::new(),
            ai_messages: Vec::new(),
            ai_prompt_state: None,
            ai_prompt: String::new(),
            ai_loading: false,
            ai_model: "gemma-3-27b-it".to_string(),
            ai_model_menu_pos: None,
            ai_applied_key: None,
            ai_copied_idx: None,
        }
    }

    pub fn reset(&mut self, script: String, initial_log: ConsoleLogEntry, window: Option<&mut Window>, cx: &mut App) {
        self.script = script.clone();
        self.proposed_code = None;
        self.console_logs = vec![initial_log];
        self.ai_messages.clear();
        self.ai_prompt.clear();
        self.ai_loading = false;
        self.ai_model_menu_pos = None;
        self.ai_applied_key = None;
        self.ai_copied_idx = None;
        if let Some(window) = window {
            if let Some(ref editor) = self.editor_state {
                editor.update(cx, |state, cx| state.set_value(script, window, cx));
            }
            if let Some(ref prompt) = self.ai_prompt_state {
                prompt.update(cx, |state, cx| state.set_value("", window, cx));
            }
        }
    }

    pub fn ensure_inputs<V: 'static>(
        &mut self,
        window: &mut Window,
        cx: &mut Context<V>,
        get_ws: fn(&mut V) -> &mut WorkspaceState,
    ) {
        if self.editor_state.is_none() {
            let initial = self.script.clone();
            let editor = cx.new(|cx| {
                EditorState::new(window, cx)
                    .language("lua")
                    .searchable(true)
                    .default_value(initial)
            });
            cx.subscribe_in(&editor, window, move |view, state, event: &InputEvent, _, cx| {
                if matches!(event, InputEvent::Change) {
                    let val = state.read(cx).value().to_string();
                    get_ws(view).script = val;
                }
            })
            .detach();
            self.editor_state = Some(editor);
        }

        if self.ai_prompt_state.is_none() {
            let prompt_state = cx.new(|cx| {
                TextareaState::new(window, cx).placeholder("Ask to edit or explain...")
            });
            cx.subscribe_in(&prompt_state, window, move |view, state, event: &InputEvent, window, cx| {
                match event {
                    InputEvent::Change => {
                        get_ws(view).ai_prompt = state.read(cx).value().to_string();
                        cx.notify();
                    }
                    InputEvent::PressEnter { secondary, .. } => {
                        if !*secondary {
                            let text = get_ws(view).ai_prompt.clone();
                            send_ai_prompt(view, text, window, cx, get_ws);
                        }
                    }
                    _ => {}
                }
            })
            .detach();
            self.ai_prompt_state = Some(prompt_state);
        }
    }

    pub fn push_log(&mut self, kind: ConsoleLogType, message: impl Into<String>) {
        self.console_logs.push(ConsoleLogEntry {
            time: super::helpers::format_hms_now(),
            kind,
            message: message.into(),
        });
        self.logs_scroll.scroll_to_bottom();
    }

    pub fn apply_proposed(&mut self, window: &mut Window, cx: &mut App) {
        if let Some(code) = self.proposed_code.take() {
            self.script = code.clone();
            if let Some(ref editor) = self.editor_state {
                editor.update(cx, |state, cx| state.set_value(code, window, cx));
            }
        }
    }

    pub fn model_label(&self) -> &'static str {
        AI_MODELS
            .iter()
            .find(|(v, _)| *v == self.ai_model)
            .map(|(_, l)| *l)
            .unwrap_or("Gemma 3 27B")
    }
}

pub fn send_ai_prompt<V: 'static>(
    view: &mut V,
    text: String,
    window: &mut Window,
    cx: &mut Context<V>,
    get_ws: fn(&mut V) -> &mut WorkspaceState,
) {
    let trimmed = text.trim().to_string();
    let ws = get_ws(view);
    if trimmed.is_empty() || ws.ai_loading {
        return;
    }

    ws.ai_prompt.clear();
    if let Some(ref prompt_state) = ws.ai_prompt_state {
        prompt_state.update(cx, |s, cx| s.set_value("", window, cx));
    }
    ws.ai_messages.push(AiChatMessage {
        is_user: true,
        content: trimmed.clone(),
        timestamp: format_hm_now(),
    });
    ws.ai_loading = true;
    ws.ai_scroll.scroll_to_bottom();
    let current_code = ws.script.clone();
    let model = ws.ai_model.clone();
    let base_url = api_base_url(cx);
    cx.notify();

    cx.spawn(move |this: WeakEntity<V>, cx: &mut AsyncApp| {
        let cx_handle = cx.clone();
        async move {
            let client = HttpClient::new(&base_url);
            let res = wabot_core::runtime::spawn(async move {
                    client
                        .chat_assistant(&trimmed, Some(&current_code), Some(&model))
                        .await
                })
                .await;

            let _ = cx_handle.update(|cx: &mut App| {
                if let Some(entity) = this.upgrade() {
                    entity.update(cx, |view, cx| {
                        let ws = get_ws(view);
                        ws.ai_loading = false;
                        match res {
                            Ok(Ok(data)) => {
                                if let Some(lua_code) = extract_lua_code(&data.answer) {
                                    ws.proposed_code = Some(lua_code);
                                }
                                ws.ai_messages.push(AiChatMessage {
                                    is_user: false,
                                    content: data.answer,
                                    timestamp: format_hm_now(),
                                });
                            }
                            _ => {
                                ws.ai_messages.push(AiChatMessage {
                                    is_user: false,
                                    content: "Failed to reach AI assistant. Try again.".to_string(),
                                    timestamp: format_hm_now(),
                                });
                            }
                        }
                        ws.ai_scroll.scroll_to_bottom();
                        cx.notify();
                    });
                }
            });
        }
    })
    .detach();
}

pub struct WorkspaceProps<'a> {
    pub title: String,
    pub section_label: &'static str,
    pub edited_label: Option<String>,
    pub file_name: &'static str,
    pub ai_context_label: &'static str,
    pub is_saving: bool,
    pub is_testing: bool,
    pub config_content: AnyElement,
    pub debug_input_content: AnyElement,
    pub _marker: std::marker::PhantomData<&'a ()>,
}

/// Renders the complete 1:1 island-layout ScriptEditorWorkspace.
pub fn render_workspace<V: 'static>(
    view: &mut V,
    props: WorkspaceProps<'_>,
    window: &mut Window,
    cx: &mut Context<V>,
    get_ws: fn(&mut V) -> &mut WorkspaceState,
    on_back: fn(&mut V, &mut Window, &mut Context<V>),
    on_save: fn(&mut V, &mut Window, &mut Context<V>),
    on_run_test: fn(&mut V, &mut Window, &mut Context<V>),
) -> AnyElement {
    get_ws(view).ensure_inputs(window, cx, get_ws);

    let theme = *cx.app_theme();
    let shape = cx.shape();
    let surface = cx.surface();
    let chrome = cx.design_system().chrome;
    let island_radius = if chrome.floating_panels { chrome.rail_radius } else { shape.radius_card };
    let island_bg = if window.is_window_active() {
        surface.chat_sidebar_background
    } else {
        surface.chat_sidebar_backdrop
    };
    let island_border = surface.chat_sidebar_border;
    let ws = get_ws(view);
    let is_left_open = ws.is_left_open;
    let is_right_open = ws.is_right_open;
    let right_tab = ws.right_tab;
    let left_width = ws.left_width;
    let right_width = ws.right_width;
    let has_proposed = ws.proposed_code.is_some();
    let proposed_clone = ws.proposed_code.clone();
    let script_clone = ws.script.clone();
    let editor_state = ws.editor_state.clone();
    let config_scroll = ws.config_scroll.clone();
    let diff_scroll = ws.diff_scroll.clone();
    let logs_scroll = ws.logs_scroll.clone();
    let ai_scroll = ws.ai_scroll.clone();
    let console_logs = ws.console_logs.clone();
    let ai_messages = ws.ai_messages.clone();
    let ai_loading = ws.ai_loading;
    let ai_prompt_empty = ws.ai_prompt.trim().is_empty();
    let ai_prompt_state = ws.ai_prompt_state.clone();
    let ai_model_label = ws.model_label();
    let ai_applied_key = ws.ai_applied_key.clone();
    let ai_copied_idx = ws.ai_copied_idx;

    let editor_bg: Hsla = rgb(0x1e1e1e).into();
    let tab_strip_bg: Hsla = rgb(0x181818).into();
    let zinc_200: Hsla = rgb(0xe4e4e7).into();
    let zinc_300: Hsla = rgb(0xd4d4d8).into();
    let zinc_400: Hsla = rgb(0xa1a1aa).into();
    let zinc_500: Hsla = rgb(0x71717a).into();
    let zinc_600: Hsla = rgb(0x52525b).into();
    let emerald_400: Hsla = rgb(0x34d399).into();
    let amber_400: Hsla = rgb(0xfbbf24).into();
    let rose_400: Hsla = rgb(0xfb7185).into();

    // ─── Top Bar (integrated into title bar area) ───
    let controls_room = wabot_ui::components::titlebar::controls_room(cx);
    let top_bar_inner = h_flex()
        .h(px(shape.header_height))
        .w_full()
        .flex_shrink_0()
        .pl_2p5()
        .pr(px(controls_room + 12.0))
        .when(!chrome.floating_panels, |bar| {
            bar.border_b_1()
                .border_color(surface.titlebar_border)
                .bg(surface.titlebar_background)
        })
        .when(chrome.floating_panels, |bar| {
            bar.h(px(46.))
                .pl(px(10.))
                .pr(px(controls_room + 4.))
                .rounded(px(chrome.rail_radius))
                .border_1()
                .border_color(surface.border)
                .bg(surface.glass(surface.control_fill))
                .shadow(vec![surface.sidebar_rim()])
        })
        .items_center()
        .gap_3()
        .child(
            h_flex()
                .items_center()
                .gap_1p5()
                .min_w_0()
                .child(
                    div()
                        .id("ws-back-btn")
                        .cursor_pointer()
                        .h(px(28.0))
                        .w(px(28.0))
                        .rounded(px(6.0))
                        .flex()
                        .items_center()
                        .justify_center()
                        .text_color(theme.muted_foreground)
                        .hover(|s| s.bg(theme.muted.opacity(0.6)).text_color(theme.foreground))
                        .child(svg().data(ARROW_LEFT_SVG).size(px(15.0)).text_color(theme.foreground))
                        .on_click(cx.listener(move |view, _, window, cx| {
                            on_back(view, window, cx);
                        })),
                )
                .child(
                    h_flex()
                        .items_center()
                        .gap_1p5()
                        .text_xs()
                        .min_w_0()
                        .child(
                            div()
                                .id("ws-breadcrumb-section")
                                .cursor_pointer()
                                .text_color(theme.muted_foreground)
                                .hover(|s| s.text_color(theme.foreground))
                                .child(props.section_label)
                                .on_click(cx.listener(move |view, _, window, cx| {
                                    on_back(view, window, cx);
                                })),
                        )
                        .child(div().text_color(theme.muted_foreground.opacity(0.5)).child("/"))
                        .child(
                            div()
                                .font_weight(FontWeight::MEDIUM)
                                .text_color(theme.foreground)
                                .truncate()
                                .child(props.title),
                        )
                        .when_some(props.edited_label, |el, edited| {
                            el.child(
                                div()
                                    .ml_2()
                                    .text_size(px(11.0))
                                    .text_color(theme.muted_foreground.opacity(0.7))
                                    .child(edited),
                            )
                        }),
                ),
        )
        .child(wabot_ui::components::titlebar::drag_area())
        .child(
            h_flex()
                .items_center()
                .gap_1p5()
                .flex_shrink_0()
                .child(
                    div()
                        .id("ws-toggle-left")
                        .cursor_pointer()
                        .h(px(28.0))
                        .w(px(28.0))
                        .rounded(px(6.0))
                        .flex()
                        .items_center()
                        .justify_center()
                        .when(is_left_open, |s| s.bg(theme.muted.opacity(0.7)).text_color(theme.foreground))
                        .when(!is_left_open, |s| {
                            s.text_color(theme.muted_foreground)
                                .hover(|h| h.bg(theme.muted.opacity(0.5)).text_color(theme.foreground))
                        })
                        .child(svg().data(PANEL_LEFT_SVG).size(px(15.0)).text_color(theme.foreground))
                        .on_click(cx.listener(move |view, _, _, cx| {
                            let ws = get_ws(view);
                            ws.is_left_open = !ws.is_left_open;
                            cx.notify();
                        })),
                )
                .child(
                    div()
                        .id("ws-toggle-right")
                        .cursor_pointer()
                        .h(px(28.0))
                        .w(px(28.0))
                        .rounded(px(6.0))
                        .flex()
                        .items_center()
                        .justify_center()
                        .when(is_right_open, |s| s.bg(theme.muted.opacity(0.7)).text_color(theme.foreground))
                        .when(!is_right_open, |s| {
                            s.text_color(theme.muted_foreground)
                                .hover(|h| h.bg(theme.muted.opacity(0.5)).text_color(theme.foreground))
                        })
                        .child(svg().data(PANEL_RIGHT_SVG).size(px(15.0)).text_color(theme.foreground))
                        .on_click(cx.listener(move |view, _, _, cx| {
                            let ws = get_ws(view);
                            ws.is_right_open = !ws.is_right_open;
                            cx.notify();
                        })),
                )
                .child(div().h(px(16.0)).w(px(1.0)).bg(theme.border).mx_1())
                .child(
                    h_flex()
                        .id("ws-save-btn")
                        .cursor_pointer()
                        .h(px(28.0))
                        .px_3()
                        .rounded(px(6.0))
                        .bg(theme.primary)
                        .text_color(theme.primary_foreground)
                        .text_xs()
                        .font_weight(FontWeight::MEDIUM)
                        .items_center()
                        .gap_1p5()
                        .when(props.is_saving, |s| s.opacity(0.6))
                        .when(!props.is_saving, |s| s.hover(|h| h.bg(theme.primary.opacity(0.9))))
                        .child(svg().data(SAVE_SVG).size(px(13.0)).text_color(theme.primary_foreground))
                        .child(if props.is_saving { "Saving…" } else { "Save" })
                        .on_click(cx.listener(move |view, _, window, cx| {
                            on_save(view, window, cx);
                        })),
                ),
        );
    let top_bar = if chrome.floating_panels {
        div()
            .w_full()
            .flex_shrink_0()
            .pt(px(8.))
            .px(px(8.))
            .child(top_bar_inner)
            .into_any_element()
    } else {
        top_bar_inner.into_any_element()
    };

    // ─── Center Island: Code Editor ───
    let center_island = v_flex()
        .flex_1()
        .min_w_0()
        .h_full()
        .min_h_0()
        .rounded(px(island_radius))
        .border_1()
        .border_color(island_border)
        .when(chrome.floating_panels, |el| el.shadow(vec![surface.sidebar_rim()]))
        .bg(editor_bg)
        .overflow_hidden()
        // VS Code Editor Tab Strip
        .child(
            h_flex()
                .h(px(36.0))
                .w_full()
                .flex_shrink_0()
                .bg(tab_strip_bg)
                .border_b_1()
                .border_color(gpui::white().opacity(0.08))
                .items_center()
                .justify_between()
                .child(
                    h_flex()
                        .h_full()
                        .px_3p5()
                        .bg(editor_bg)
                        .border_r_1()
                        .border_t_2()
                        .border_color(gpui::white().opacity(0.08))
                        .items_center()
                        .gap_2()
                        .text_xs()
                        .text_color(zinc_200)
                        .child(svg().data(FILE_CODE_SVG).size(px(14.0)).text_color(zinc_400))
                        .child(props.file_name)
                        .when(has_proposed, |el| {
                            el.child(
                                div()
                                    .ml_1()
                                    .text_size(px(10.0))
                                    .text_color(amber_400)
                                    .child("Diff"),
                            )
                        }),
                )
                .child(
                    h_flex()
                        .items_center()
                        .gap_1()
                        .pr_2()
                        .when(has_proposed, |el| {
                            el.child(
                                div()
                                    .id("ws-diff-reject")
                                    .cursor_pointer()
                                    .h(px(24.0))
                                    .px_2()
                                    .rounded(px(4.0))
                                    .flex()
                                    .items_center()
                                    .text_size(px(11.0))
                                    .text_color(zinc_400)
                                    .hover(|h| h.text_color(rose_400).bg(gpui::white().opacity(0.06)))
                                    .child("Reject")
                                    .on_click(cx.listener(move |view, _, _, cx| {
                                        get_ws(view).proposed_code = None;
                                        cx.notify();
                                    })),
                            )
                            .child(
                                h_flex()
                                    .id("ws-diff-accept")
                                    .cursor_pointer()
                                    .h(px(24.0))
                                    .px_2p5()
                                    .rounded(px(4.0))
                                    .bg(theme.primary)
                                    .text_color(theme.primary_foreground)
                                    .text_size(px(11.0))
                                    .font_weight(FontWeight::MEDIUM)
                                    .items_center()
                                    .gap_1()
                                    .hover(|h| h.bg(theme.primary.opacity(0.9)))
                                    .child(svg().data(CHECK_SVG).size(px(12.0)).text_color(theme.primary_foreground))
                                    .child("Accept")
                                    .on_click(cx.listener(move |view, _, window, cx| {
                                        get_ws(view).apply_proposed(window, cx);
                                        cx.notify();
                                    })),
                            )
                        })
                        .when(!has_proposed, |el| {
                            el.child(
                                h_flex()
                                    .id("ws-quick-run")
                                    .cursor_pointer()
                                    .h(px(24.0))
                                    .px_2()
                                    .rounded(px(4.0))
                                    .text_size(px(11.0))
                                    .font_weight(FontWeight::MEDIUM)
                                    .text_color(zinc_400)
                                    .items_center()
                                    .gap_1p5()
                                    .hover(|h| h.text_color(zinc_200).bg(gpui::white().opacity(0.08)))
                                    .child(svg().data(PLAY_SVG).size(px(12.0)).text_color(zinc_400))
                                    .child(if props.is_testing { "Running…" } else { "Run" })
                                    .on_click(cx.listener(move |view, _, window, cx| {
                                        let ws = get_ws(view);
                                        ws.is_right_open = true;
                                        ws.right_tab = RightSidebarTab::Debug;
                                        on_run_test(view, window, cx);
                                    })),
                            )
                        }),
                ),
        )
        // Editor or Diff Body
        .child(
            div()
                .flex_1()
                .min_h_0()
                .w_full()
                .relative()
                .overflow_hidden()
                .when_some(proposed_clone, |el, proposed| {
                    let diff_lines = compute_line_diff(&script_clone, &proposed);
                    el.child(
                        v_flex()
                            .id("ws-diff-scroll")
                            .size_full()
                            .overflow_y_scroll()
                            .track_scroll(&diff_scroll)
                            .py_3()
                            .font_family("monospace")
                            .text_size(px(12.5))
                            .children(diff_lines.into_iter().enumerate().map(|(idx, line)| {
                                let (row_bg, sign, sign_color, text_color) = match line.kind {
                                    DiffLineKind::Removed => (
                                        Hsla::from(rgb(0xef4444)).opacity(0.14),
                                        "-",
                                        rose_400,
                                        zinc_200,
                                    ),
                                    DiffLineKind::Added => (
                                        Hsla::from(rgb(0x10b981)).opacity(0.14),
                                        "+",
                                        emerald_400,
                                        zinc_200,
                                    ),
                                    DiffLineKind::Context => (
                                        gpui::transparent_black(),
                                        " ",
                                        zinc_600,
                                        zinc_300,
                                    ),
                                };
                                let old_s = line.old_num.map(|n| n.to_string()).unwrap_or_default();
                                let new_s = line.new_num.map(|n| n.to_string()).unwrap_or_default();
                                h_flex()
                                    .id(("diff-line", idx))
                                    .w_full()
                                    .px_3()
                                    .py(px(1.5))
                                    .bg(row_bg)
                                    .gap_2()
                                    .items_start()
                                    .child(
                                        div()
                                            .w(px(28.0))
                                            .flex_shrink_0()
                                            .text_right()
                                            .text_color(zinc_600)
                                            .child(old_s),
                                    )
                                    .child(
                                        div()
                                            .w(px(28.0))
                                            .flex_shrink_0()
                                            .text_right()
                                            .text_color(zinc_600)
                                            .child(new_s),
                                    )
                                    .child(
                                        div()
                                            .w(px(12.0))
                                            .flex_shrink_0()
                                            .text_color(sign_color)
                                            .child(sign),
                                    )
                                    .child(
                                        div()
                                            .flex_1()
                                            .min_w_0()
                                            .text_color(text_color)
                                            .child(line.text),
                                    )
                            })),
                    )
                    .child(Scrollbar::vertical(&diff_scroll))
                })
                .when(!has_proposed, |el| {
                    el.when_some(editor_state, |el, state| {
                        el.child(
                            div()
                                .size_full()
                                .p_2()
                                .bg(editor_bg)
                                .text_color(zinc_200)
                                .child(
                                    Editor::new(&state)
                                        .appearance(false)
                                        .bordered(false)
                                        .h(gpui::relative(1.0))
                                        .text_size(px(13.0))
                                        .text_color(zinc_200),
                                ),
                        )
                    })
                }),
        );

    // ─── Right Island: AI Panel ───
    let ai_panel = v_flex()
        .flex_1()
        .min_h_0()
        .w_full()
        .overflow_hidden()
        .when(!chrome.floating_panels, |el| el.bg(theme.background))
        .child(
            div()
                .flex_1()
                .min_h_0()
                .w_full()
                .relative()
                .overflow_hidden()
                .child(
                    v_flex()
                        .id("ws-ai-scroll")
                        .size_full()
                        .overflow_y_scroll()
                        .track_scroll(&ai_scroll)
                        .px_3p5()
                        .py_4()
                        .gap_4()
                        .when(ai_messages.is_empty() && !ai_loading, |el| {
                            el.justify_center().child(
                                v_flex()
                                    .px_1p5()
                                    .py_6()
                                    .child(
                                        div()
                                            .h(px(32.0))
                                            .w(px(32.0))
                                            .rounded_xl()
                                            .bg(theme.muted.opacity(0.7))
                                            .border_1()
                                            .border_color(theme.border.opacity(0.6))
                                            .flex()
                                            .items_center()
                                            .justify_center()
                                            .mb_3()
                                            .text_color(theme.foreground.opacity(0.8))
                                            .child(svg().data(SPARKLES_SVG).size(px(15.0)).text_color(theme.foreground)),
                                    )
                                    .child(
                                        div()
                                            .text_sm()
                                            .font_weight(FontWeight::MEDIUM)
                                            .text_color(theme.foreground)
                                            .child(format!("Ask about this {}", props.ai_context_label)),
                                    )
                                    .child(
                                        div()
                                            .text_xs()
                                            .text_color(theme.muted_foreground)
                                            .mt_1()
                                            .child("Lua suggestions open automatically as an inline diff in the editor."),
                                    )
                                    .child(
                                        v_flex()
                                            .mt_4()
                                            .gap_1p5()
                                            .children(QUICK_PROMPTS.iter().enumerate().map(|(qi, &q)| {
                                                let q_str = q.to_string();
                                                h_flex()
                                                    .id(("ai-quick-prompt", qi))
                                                    .w_full()
                                                    .cursor_pointer()
                                                    .items_center()
                                                    .justify_between()
                                                    .px_3()
                                                    .py_2()
                                                    .rounded_xl()
                                                    .border_1()
                                                    .border_color(theme.border.opacity(0.5))
                                                    .bg(theme.muted.opacity(0.25))
                                                    .text_xs()
                                                    .text_color(theme.muted_foreground)
                                                    .hover(|h| {
                                                        h.bg(theme.muted.opacity(0.6))
                                                            .text_color(theme.foreground)
                                                    })
                                                    .child(q)
                                                    .child(
                                                        svg()
                                                            .data(ARROW_UP_RIGHT_SVG)
                                                            .size(px(13.0)).text_color(theme.foreground)
                                                            .opacity(0.5),
                                                    )
                                                    .on_click(cx.listener(move |view, _, window, cx| {
                                                        send_ai_prompt(view, q_str.clone(), window, cx, get_ws);
                                                    }))
                                            })),
                                    ),
                            )
                        })
                        .when(!ai_messages.is_empty() || ai_loading, |el| {
                            el.children(ai_messages.into_iter().enumerate().map(|(idx, msg)| {
                                if msg.is_user {
                                    h_flex()
                                        .w_full()
                                        .justify_end()
                                        .child(
                                            div()
                                                .max_w(px(280.0))
                                                .rounded_2xl()
                                                .bg(theme.muted.opacity(0.8))
                                                .border_1()
                                                .border_color(theme.border.opacity(0.5))
                                                .px_3p5()
                                                .py_2()
                                                .text_xs()
                                                .text_color(theme.foreground)
                                                .child(msg.content),
                                        )
                                        .into_any_element()
                                } else {
                                    let lua_code = extract_lua_code(&msg.content);
                                    let msg_apply_key = format!("msg-{idx}");
                                    let parts = split_ai_markdown(&msg.content);
                                    let content_for_copy = msg.content.clone();
                                    let is_copied = ai_copied_idx == Some(idx);
                                    let is_msg_applied = ai_applied_key.as_deref() == Some(&msg_apply_key);

                                    v_flex()
                                        .w_full()
                                        .min_w_0()
                                        .gap_1p5()
                                        .children(parts.into_iter().enumerate().map(|(pi, part)| {
                                            match part {
                                                AiContentPart::Text(txt) => div()
                                                    .w_full()
                                                    .min_w_0()
                                                    .text_xs()
                                                    .text_color(theme.foreground.opacity(0.95))
                                                    .child(
                                                        TextView::markdown(
                                                            ("ai-md", idx * 100 + pi),
                                                            txt,
                                                        )
                                                        .selectable(true),
                                                    )
                                                    .into_any_element(),
                                                AiContentPart::Code { lang, code } => {
                                                    let block_key = format!("blk-{idx}-{pi}");
                                                    let is_blk_applied = ai_applied_key.as_deref() == Some(&block_key);
                                                    let code_for_apply = code.clone();
                                                    let block_key_click = block_key.clone();
                                                    v_flex()
                                                        .w_full()
                                                        .min_w_0()
                                                        .my_1()
                                                        .rounded_xl()
                                                        .border_1()
                                                        .border_color(theme.border.opacity(0.6))
                                                        .bg(tab_strip_bg)
                                                        .overflow_hidden()
                                                        .child(
                                                            h_flex()
                                                                .items_center()
                                                                .justify_between()
                                                                .px_3()
                                                                .py_1p5()
                                                                .border_b_1()
                                                                .border_color(gpui::white().opacity(0.08))
                                                                .bg(editor_bg)
                                                                .child(
                                                                    div()
                                                                        .text_size(px(10.5))
                                                                        .font_family("monospace")
                                                                        .text_color(zinc_400)
                                                                        .child(lang),
                                                                )
                                                                .child(
                                                                    h_flex()
                                                                        .id(("ai-blk-apply", idx * 100 + pi))
                                                                        .cursor_pointer()
                                                                        .items_center()
                                                                        .gap_1()
                                                                        .text_size(px(11.0))
                                                                        .text_color(if is_blk_applied { emerald_400 } else { zinc_300 })
                                                                        .hover(|h| h.text_color(gpui::white()))
                                                                        .when(is_blk_applied, |s| {
                                                                            s.child(svg().data(CHECK_SVG).size(px(12.0)).text_color(emerald_400))
                                                                        })
                                                                        .child(if is_blk_applied { "Applied" } else { "Apply diff" })
                                                                        .on_click(cx.listener(move |view, _, _, cx| {
                                                                            let ws = get_ws(view);
                                                                            ws.proposed_code = Some(code_for_apply.clone());
                                                                            ws.ai_applied_key = Some(block_key_click.clone());
                                                                            cx.notify();
                                                                        })),
                                                                ),
                                                        )
                                                        .child(
                                                            div()
                                                                .w_full()
                                                                .px_3()
                                                                .py_2p5()
                                                                .font_family("monospace")
                                                                .text_size(px(11.5))
                                                                .text_color(zinc_200)
                                                                .child(code),
                                                        )
                                                        .into_any_element()
                                                }
                                            }
                                        }))
                                        // Subtle action bar
                                        .child(
                                            h_flex()
                                                .items_center()
                                                .gap_1()
                                                .pt_0p5()
                                                .text_color(theme.muted_foreground.opacity(0.75))
                                                .child(
                                                    div()
                                                        .id(("ai-copy-msg", idx))
                                                        .cursor_pointer()
                                                        .h(px(24.0))
                                                        .w(px(24.0))
                                                        .rounded(px(6.0))
                                                        .flex()
                                                        .items_center()
                                                        .justify_center()
                                                        .hover(|h| h.bg(theme.muted.opacity(0.6)).text_color(theme.foreground))
                                                        .child(
                                                            svg()
                                                                .data(if is_copied { CHECK_SVG } else { COPY_SVG })
                                                                .size(px(12.0))
                                                                .when(is_copied, |s| s.text_color(emerald_400)),
                                                        )
                                                        .on_click(cx.listener(move |view, _, _, cx| {
                                                            cx.write_to_clipboard(ClipboardItem::new_string(
                                                                content_for_copy.clone(),
                                                            ));
                                                            get_ws(view).ai_copied_idx = Some(idx);
                                                            toast::success("Copied response", cx);
                                                            cx.notify();
                                                        })),
                                                )
                                                .when_some(lua_code, |el, code_for_msg| {
                                                    let msg_apply_key_click = msg_apply_key.clone();
                                                    el.child(
                                                        h_flex()
                                                            .id(("ai-msg-apply", idx))
                                                            .cursor_pointer()
                                                            .h(px(24.0))
                                                            .px_1p5()
                                                            .rounded(px(6.0))
                                                            .items_center()
                                                            .gap_1()
                                                            .text_size(px(11.0))
                                                            .hover(|h| h.bg(theme.muted.opacity(0.6)).text_color(theme.foreground))
                                                            .child(
                                                                svg()
                                                                    .data(if is_msg_applied { CHECK_SVG } else { CODE_2_SVG })
                                                                    .size(px(12.0))
                                                                    .when(is_msg_applied, |s| s.text_color(emerald_400)),
                                                            )
                                                            .child(if is_msg_applied { "Applied" } else { "Apply diff" })
                                                            .on_click(cx.listener(move |view, _, _, cx| {
                                                                let ws = get_ws(view);
                                                                ws.proposed_code = Some(code_for_msg.clone());
                                                                ws.ai_applied_key = Some(msg_apply_key_click.clone());
                                                                cx.notify();
                                                            })),
                                                    )
                                                })
                                                .child(
                                                    div()
                                                        .ml_auto()
                                                        .text_size(px(10.5))
                                                        .child(msg.timestamp),
                                                ),
                                        )
                                        .into_any_element()
                                }
                            }))
                            .when(ai_loading, |el| {
                                el.child(
                                    h_flex()
                                        .items_center()
                                        .gap_2()
                                        .text_xs()
                                        .text_color(theme.muted_foreground)
                                        .child("Thinking..."),
                                )
                            })
                        }),
                )
                .child(Scrollbar::vertical(&ai_scroll)),
        )
        // Floating Composer
        .child(
            div()
                .p_3()
                .pt_2()
                .flex_shrink_0()
                .when(!chrome.floating_panels, |el| el.bg(theme.background))
                .child(
                    v_flex()
                        .rounded_2xl()
                        .border_1()
                        .border_color(theme.border.opacity(0.7))
                        .bg(theme.muted.opacity(0.3))
                        .child(
                            div()
                                .px_3()
                                .pt_2()
                                .pb_1()
                                .min_h(px(44.0))
                                .max_h(px(110.0))
                                .when_some(ai_prompt_state, |el, state| {
                                    el.child(
                                        Textarea::new(&state)
                                            .appearance(false)
                                            .bordered(false)
                                            .text_xs()
                                            .text_color(theme.foreground),
                                    )
                                }),
                        )
                        .child(
                            h_flex()
                                .items_center()
                                .justify_between()
                                .gap_2()
                                .px_2()
                                .pb_2()
                                .pt_0p5()
                                .child(
                                    h_flex()
                                        .id("ai-model-trigger")
                                        .cursor_pointer()
                                        .h(px(28.0))
                                        .px_2()
                                        .rounded_xl()
                                        .items_center()
                                        .gap_1()
                                        .text_size(px(11.0))
                                        .font_weight(FontWeight::MEDIUM)
                                        .text_color(theme.muted_foreground)
                                        .hover(|h| h.bg(theme.muted.opacity(0.7)).text_color(theme.foreground))
                                        .child(ai_model_label)
                                        .child(svg().data(CHEVRON_DOWN_SVG).size(px(12.0)).text_color(theme.foreground))
                                        .on_mouse_down(MouseButton::Left, cx.listener(move |view, ev: &MouseDownEvent, _, cx| {
                                            cx.stop_propagation();
                                            let ws = get_ws(view);
                                            ws.ai_model_menu_pos = if ws.ai_model_menu_pos.is_some() {
                                                None
                                            } else {
                                                Some(point(ev.position.x, ev.position.y - px(14.0)))
                                            };
                                            cx.notify();
                                        })),
                                )
                                .child(
                                    div()
                                        .id("ai-send-btn")
                                        .cursor_pointer()
                                        .h(px(28.0))
                                        .w(px(28.0))
                                        .rounded_full()
                                        .bg(theme.primary)
                                        .text_color(theme.primary_foreground)
                                        .flex()
                                        .items_center()
                                        .justify_center()
                                        .when(ai_prompt_empty || ai_loading, |s| s.opacity(0.45))
                                        .when(!ai_prompt_empty && !ai_loading, |s| {
                                            s.hover(|h| h.bg(theme.primary.opacity(0.9)))
                                        })
                                        .child(svg().data(ARROW_UP_SVG).size(px(14.0)).text_color(theme.primary_foreground))
                                        .on_click(cx.listener(move |view, _, window, cx| {
                                            let text = get_ws(view).ai_prompt.clone();
                                            send_ai_prompt(view, text, window, cx, get_ws);
                                        })),
                                ),
                        ),
                ),
        );

    // ─── Right Island: Debug Panel ───
    let debug_panel = v_flex()
        .flex_1()
        .min_h_0()
        .w_full()
        .overflow_hidden()
        .when(!chrome.floating_panels, |el| el.bg(theme.background))
        .child(
            v_flex()
                .flex_shrink_0()
                .p_3()
                .border_b_1()
                .border_color(theme.border)
                .gap_2p5()
                .child(props.debug_input_content),
        )
        .child(
            v_flex()
                .flex_1()
                .min_h_0()
                .w_full()
                .bg(tab_strip_bg)
                .text_color(zinc_300)
                .child(
                    h_flex()
                        .h(px(28.0))
                        .px_3()
                        .border_b_1()
                        .border_color(gpui::white().opacity(0.06))
                        .items_center()
                        .justify_between()
                        .flex_shrink_0()
                        .child(
                            div()
                                .text_size(px(11.0))
                                .font_weight(FontWeight::MEDIUM)
                                .text_color(zinc_400)
                                .child("Output"),
                        )
                        .when(props.is_testing, |el| {
                            el.child(div().text_size(px(10.5)).text_color(zinc_400).child("Running…"))
                        }),
                )
                .child(
                    div()
                        .flex_1()
                        .min_h_0()
                        .w_full()
                        .relative()
                        .overflow_hidden()
                        .child(
                            v_flex()
                                .id("ws-logs-scroll")
                                .size_full()
                                .overflow_y_scroll()
                                .track_scroll(&logs_scroll)
                                .px_3()
                                .py_2p5()
                                .gap_1()
                                .font_family("monospace")
                                .text_size(px(11.5))
                                .when(console_logs.is_empty(), |el| {
                                    el.child(div().text_color(zinc_500).child("No output."))
                                })
                                .children(console_logs.into_iter().enumerate().map(|(li, log)| {
                                    h_flex()
                                        .id(("ws-log", li))
                                        .gap_2()
                                        .items_start()
                                        .child(
                                            div()
                                                .flex_shrink_0()
                                                .text_size(px(10.5))
                                                .text_color(zinc_600)
                                                .child(log.time),
                                        )
                                        .child(
                                            div()
                                                .flex_shrink_0()
                                                .text_size(px(10.5))
                                                .text_color(log.kind.color())
                                                .child(log.kind.label()),
                                        )
                                        .child(
                                            div()
                                                .flex_1()
                                                .min_w_0()
                                                .text_color(zinc_200)
                                                .child(log.message),
                                        )
                                })),
                        )
                        .child(Scrollbar::vertical(&logs_scroll)),
                ),
        );

    // ─── Right Island Container ───
    let right_island = v_flex()
        .w(px(right_width))
        .flex_shrink_0()
        .h_full()
        .min_h_0()
        .bg(island_bg)
        .rounded(px(island_radius))
        .border_1()
        .border_color(island_border)
        .when(chrome.floating_panels, |el| el.shadow(vec![surface.sidebar_rim()]))
        .overflow_hidden()
        .child(
            // Modern Rounded-Top Tab Header
            h_flex()
                .h(px(40.0))
                .px_2()
                .pt_1p5()
                .border_b_1()
                .border_color(island_border)
                .bg(if chrome.floating_panels { surface.control_fill } else { theme.muted.opacity(0.3) })
                .items_end()
                .justify_between()
                .flex_shrink_0()
                .child(
                    h_flex()
                        .items_end()
                        .gap_1()
                        .h_full()
                        .child(
                            h_flex()
                                .id("ws-tab-ai")
                                .cursor_pointer()
                                .h(px(32.0))
                                .px_3()
                                .rounded_t_lg()
                                .border_1()
                                .items_center()
                                .gap_1p5()
                                .text_xs()
                                .font_weight(FontWeight::MEDIUM)
                                .when(right_tab == RightSidebarTab::Ai, |s| {
                                    s.bg(if chrome.floating_panels {
                                        surface.control_fill_hover
                                    } else {
                                        theme.background
                                    })
                                    .text_color(theme.foreground)
                                    .border_color(island_border)
                                    .border_b_0()
                                })
                                .when(right_tab != RightSidebarTab::Ai, |s| {
                                    s.border_color(gpui::transparent_black())
                                        .text_color(theme.muted_foreground)
                                        .hover(|h| h.bg(theme.muted.opacity(0.6)).text_color(theme.foreground))
                                })
                                .child(svg().data(SPARKLES_SVG).size(px(13.0)).text_color(theme.foreground))
                                .child("AI")
                                .on_click(cx.listener(move |view, _, _, cx| {
                                    get_ws(view).right_tab = RightSidebarTab::Ai;
                                    cx.notify();
                                })),
                        )
                        .child(
                            h_flex()
                                .id("ws-tab-debug")
                                .cursor_pointer()
                                .h(px(32.0))
                                .px_3()
                                .rounded_t_lg()
                                .border_1()
                                .items_center()
                                .gap_1p5()
                                .text_xs()
                                .font_weight(FontWeight::MEDIUM)
                                .when(right_tab == RightSidebarTab::Debug, |s| {
                                    s.bg(if chrome.floating_panels {
                                        surface.control_fill_hover
                                    } else {
                                        theme.background
                                    })
                                    .text_color(theme.foreground)
                                    .border_color(island_border)
                                    .border_b_0()
                                })
                                .when(right_tab != RightSidebarTab::Debug, |s| {
                                    s.border_color(gpui::transparent_black())
                                        .text_color(theme.muted_foreground)
                                        .hover(|h| h.bg(theme.muted.opacity(0.6)).text_color(theme.foreground))
                                })
                                .child(svg().data(TERMINAL_SVG).size(px(13.0)).text_color(theme.foreground))
                                .child("Debug")
                                .on_click(cx.listener(move |view, _, _, cx| {
                                    get_ws(view).right_tab = RightSidebarTab::Debug;
                                    cx.notify();
                                })),
                        ),
                )
                .child(
                    h_flex()
                        .items_center()
                        .gap_0p5()
                        .pb_1()
                        .child(if right_tab == RightSidebarTab::Ai {
                            div()
                                .id("ws-ai-new-chat")
                                .cursor_pointer()
                                .h(px(28.0))
                                .w(px(28.0))
                                .rounded_lg()
                                .flex()
                                .items_center()
                                .justify_center()
                                .text_color(theme.muted_foreground)
                                .hover(|h| h.bg(theme.muted.opacity(0.7)).text_color(theme.foreground))
                                .child(svg().data(PLUS_SVG).size(px(13.0)).text_color(theme.foreground))
                                .on_click(cx.listener(move |view, _, window, cx| {
                                    let ws = get_ws(view);
                                    ws.ai_messages.clear();
                                    ws.ai_prompt.clear();
                                    if let Some(ref p) = ws.ai_prompt_state {
                                        p.update(cx, |s, cx| s.set_value("", window, cx));
                                    }
                                    cx.notify();
                                }))
                        } else {
                            div()
                                .id("ws-debug-clear")
                                .cursor_pointer()
                                .h(px(28.0))
                                .w(px(28.0))
                                .rounded_lg()
                                .flex()
                                .items_center()
                                .justify_center()
                                .text_color(theme.muted_foreground)
                                .hover(|h| h.bg(theme.muted.opacity(0.7)).text_color(theme.foreground))
                                .child(svg().data(TRASH_SVG).size(px(13.0)).text_color(theme.foreground))
                                .on_click(cx.listener(move |view, _, _, cx| {
                                    get_ws(view).console_logs.clear();
                                    cx.notify();
                                }))
                        })
                        .child(
                            div()
                                .id("ws-right-close")
                                .cursor_pointer()
                                .h(px(28.0))
                                .w(px(28.0))
                                .rounded_lg()
                                .flex()
                                .items_center()
                                .justify_center()
                                .text_color(theme.muted_foreground)
                                .hover(|h| h.bg(theme.muted.opacity(0.7)).text_color(theme.foreground))
                                .child(svg().data(X_SVG).size(px(13.0)).text_color(theme.foreground))
                                .on_click(cx.listener(move |view, _, _, cx| {
                                    get_ws(view).is_right_open = false;
                                    cx.notify();
                                })),
                        ),
                ),
        )
        .child(if right_tab == RightSidebarTab::Ai {
            ai_panel.into_any_element()
        } else {
            debug_panel.into_any_element()
        });

    // ─── Full Workspace Shell ───
    v_flex()
        .id("script-editor-workspace")
        .size_full()
        .min_h_0()
        .bg(surface.page_background)
        .overflow_hidden()
        .on_key_down(cx.listener(move |view, event: &KeyDownEvent, window, cx| {
            if (event.keystroke.modifiers.control || event.keystroke.modifiers.platform)
                && event.keystroke.key.eq_ignore_ascii_case("s")
            {
                cx.stop_propagation();
                on_save(view, window, cx);
            }
        }))
        .on_mouse_move(cx.listener(move |view, event: &MouseMoveEvent, _, cx| {
            let ws = get_ws(view);
            if let Some((side, start_x, start_w)) = ws.dragging {
                let dx = f32::from(event.position.x) - start_x;
                match side {
                    ResizeSide::Left => {
                        ws.left_width = (start_w + dx).clamp(220.0, 420.0);
                    }
                    ResizeSide::Right => {
                        ws.right_width = (start_w - dx).clamp(280.0, 560.0);
                    }
                }
                cx.notify();
            }
        }))
        .on_mouse_up(MouseButton::Left, cx.listener(move |view, _, _, cx| {
            let ws = get_ws(view);
            if ws.dragging.is_some() {
                ws.dragging = None;
                cx.notify();
            }
        }))
        .child(top_bar)
        .child(
            h_flex()
                .flex_1()
                .min_h_0()
                .w_full()
                .p_2()
                .when(!chrome.floating_panels, |el| el.bg(theme.muted.opacity(0.3)))
                .overflow_hidden()
                // Left Island: Config Form
                .when(is_left_open, |el| {
                    el.child(
                        v_flex()
                            .w(px(left_width))
                            .flex_shrink_0()
                            .h_full()
                            .min_h_0()
                            .bg(island_bg)
                            .rounded(px(island_radius))
                            .border_1()
                            .border_color(island_border)
                            .when(chrome.floating_panels, |el| el.shadow(vec![surface.sidebar_rim()]))
                            .overflow_hidden()
                            .relative()
                            .child(
                                v_flex()
                                    .id("ws-config-scroll")
                                    .size_full()
                                    .overflow_y_scroll()
                                    .track_scroll(&config_scroll)
                                    .px_3p5()
                                    .py_3p5()
                                    .gap_3p5()
                                    .child(props.config_content),
                            )
                            .child(Scrollbar::vertical(&config_scroll)),
                    )
                    .child(
                        div()
                            .id("ws-gutter-left")
                            .w(px(8.0))
                            .h_full()
                            .flex_shrink_0()
                            .cursor_col_resize()
                            .flex()
                            .items_center()
                            .justify_center()
                            .on_mouse_down(MouseButton::Left, cx.listener(move |view, event: &MouseDownEvent, _, _| {
                                let ws = get_ws(view);
                                ws.dragging = Some((
                                    ResizeSide::Left,
                                    f32::from(event.position.x),
                                    ws.left_width,
                                ));
                            }))
                            .child(
                                div()
                                    .w(px(2.0))
                                    .h(px(32.0))
                                    .rounded_full()
                                    .bg(theme.border.opacity(0.35)),
                            ),
                    )
                })
                // Center Island: Code Editor
                .child(center_island)
                // Right Island: AI | Debug
                .when(is_right_open, |el| {
                    el.child(
                        div()
                            .id("ws-gutter-right")
                            .w(px(8.0))
                            .h_full()
                            .flex_shrink_0()
                            .cursor_col_resize()
                            .flex()
                            .items_center()
                            .justify_center()
                            .on_mouse_down(MouseButton::Left, cx.listener(move |view, event: &MouseDownEvent, _, _| {
                                let ws = get_ws(view);
                                ws.dragging = Some((
                                    ResizeSide::Right,
                                    f32::from(event.position.x),
                                    ws.right_width,
                                ));
                            }))
                            .child(
                                div()
                                    .w(px(2.0))
                                    .h(px(32.0))
                                    .rounded_full()
                                    .bg(theme.border.opacity(0.35)),
                            ),
                    )
                    .child(right_island)
                }),
        )
        .into_any_element()
}

/// Render workspace-owned popovers (such as the AI model picker) through
/// `GlobalOverlayHost` via `components::overlay::positioned_overlay_layer`.
pub fn render_workspace_overlays<V: 'static>(
    ws: &WorkspaceState,
    cx: &mut Context<V>,
    get_ws: fn(&mut V) -> &mut WorkspaceState,
) -> Vec<AnyElement> {
    let mut out = Vec::new();
    if let Some(pos) = ws.ai_model_menu_pos {
        let theme = *cx.app_theme();
        let ai_model = ws.ai_model.clone();
        let entity = cx.entity().downgrade();

        let menu = wabot_ui::components::overlay::popover_surface(cx)
            .id("ai-model-popover")
            .w(px(208.0))
            .children(AI_MODELS.iter().enumerate().map(|(mi, &(val, label))| {
                let selected = ai_model == val;
                let val_str = val.to_string();
                h_flex()
                    .id(("ai-model-opt", mi))
                    .cursor_pointer()
                    .w_full()
                    .px_2p5()
                    .py_1p5()
                    .rounded_lg()
                    .items_center()
                    .justify_between()
                    .text_xs()
                    .text_color(theme.foreground)
                    .when(selected, |s| s.bg(theme.muted).font_weight(FontWeight::MEDIUM))
                    .hover(|h| h.bg(theme.muted.opacity(0.7)))
                    .child(label)
                    .when(selected, |s| {
                        s.child(svg().data(CHECK_SVG).size(px(12.0)).text_color(theme.primary))
                    })
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(move |view, _, _, cx| {
                            cx.stop_propagation();
                            let ws = get_ws(view);
                            ws.ai_model = val_str.clone();
                            ws.ai_model_menu_pos = None;
                            cx.notify();
                        }),
                    )
            }));

        out.push(wabot_ui::components::overlay::positioned_overlay_layer(
            "ai-model-popover-backdrop",
            wabot_ui::components::overlay::POPOVER_PRIORITY,
            Anchor::BottomLeft,
            pos,
            px(8.0),
            move |_, cx| {
                let _ = entity.update(cx, |view, cx| {
                    get_ws(view).ai_model_menu_pos = None;
                    cx.notify();
                });
            },
            menu,
        ));
    }
    out
}


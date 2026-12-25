//! API Reference & Lua Scripting Documentation view matching web `DocumentationPage.tsx` 1:1.

use gpui::prelude::FluentBuilder as _;
use gpui::*;
use gpui_component::text::{TextView, TextViewStyle};
use wabot_backend_client::client::HttpClient;

use crate::components::toast;
use crate::components::ui::{h_flex, v_flex, Scrollbar};
use crate::icons::*;
use crate::router::{AppRoute, Router};
use crate::theme::design_system::DesignSystemExt;
use crate::theme::manager::AppThemeExt;
use crate::theme::shape::ShapeExt;
use crate::theme::surface::SurfaceExt;
use crate::views::bot::helpers::api_base_url;

#[derive(Clone, Debug)]
struct DocSection {
    title: String,
    markdown: String,
}

fn parse_doc_sections(raw: &str) -> (String, Vec<DocSection>) {
    let mut intro = String::new();
    let mut sections: Vec<DocSection> = Vec::new();
    let mut current_title: Option<String> = None;
    let mut current_body = String::new();
    let mut in_code_block = false;

    for line in raw.lines() {
        let trimmed = line.trim();
        if trimmed.starts_with("```") {
            in_code_block = !in_code_block;
        }
        if !in_code_block && line.starts_with("## ") {
            if let Some(title) = current_title.take() {
                sections.push(DocSection {
                    title,
                    markdown: current_body.trim().to_string(),
                });
                current_body.clear();
            }
            current_title = Some(line.trim_start_matches("## ").trim().to_string());
            current_body.push_str(line);
            current_body.push('\n');
        } else if current_title.is_some() {
            current_body.push_str(line);
            current_body.push('\n');
        } else {
            intro.push_str(line);
            intro.push('\n');
        }
    }

    if let Some(title) = current_title {
        sections.push(DocSection {
            title,
            markdown: current_body.trim().to_string(),
        });
    }

    (intro.trim().to_string(), sections)
}

fn section_icon(title: &str) -> &'static [u8] {
    let lower = title.to_lowercase();
    if lower.contains("global") || lower.contains("variable") {
        GLOBE_SVG
    } else if lower.contains("messag") {
        MESSAGE_SQUARE_SVG
    } else if lower.contains("util") || lower.contains("http") || lower.contains("webhook") {
        ZAP_SVG
    } else if lower.contains("state") || lower.contains("storage") || lower.contains("database") {
        DATABASE_SVG
    } else if lower.contains("security") || lower.contains("auth") {
        SHIELD_SVG
    } else if lower.contains("example") || lower.contains("bot") {
        CODE_SVG
    } else {
        BOOK_OPEN_SVG
    }
}

pub struct DocumentationView {
    _router_sub: Subscription,
    loading: bool,
    has_loaded: bool,
    intro: String,
    sections: Vec<DocSection>,
    active_section: usize,
    toc_scroll: ScrollHandle,
    content_scroll: ScrollHandle,
}

impl DocumentationView {
    pub fn new(cx: &mut Context<Self>) -> Self {
        let router_sub = cx.observe_global::<Router>(|this, cx| {
            if cx.has_global::<Router>()
                && Router::global(cx).current_route == AppRoute::Documentation
                && !this.has_loaded
            {
                this.load_docs(cx);
            }
        });
        let mut view = Self {
            _router_sub: router_sub,
            loading: false,
            has_loaded: false,
            intro: String::new(),
            sections: Vec::new(),
            active_section: 0,
            toc_scroll: ScrollHandle::new(),
            content_scroll: ScrollHandle::new(),
        };
        if cx.has_global::<Router>() && Router::global(cx).current_route == AppRoute::Documentation {
            view.load_docs(cx);
        }
        view
    }

    fn load_docs(&mut self, cx: &mut Context<Self>) {
        if self.loading {
            return;
        }
        self.loading = true;
        let base_url = api_base_url(cx);
        cx.notify();

        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let res = crate::runtime::spawn(async move { HttpClient::new(&base_url).get_docs().await })
                    .await;
                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            this.loading = false;
                            this.has_loaded = true;
                            match res {
                                Ok(Ok(raw)) => {
                                    let (intro, sections) = parse_doc_sections(&raw);
                                    this.intro = intro;
                                    this.sections = sections;
                                    this.active_section = 0;
                                }
                                Ok(Err(e)) => {
                                    toast::push_toast(
                                        format!("Failed to load documentation: {e}"),
                                        toast::ToastKind::Error,
                                        cx,
                                    );
                                }
                                Err(e) => {
                                    toast::push_toast(
                                        format!("Failed to load documentation: {e}"),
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
    fn scroll_to_section(&mut self, scroll_idx: usize) {
        let viewport = self.content_scroll.bounds();
        if let Some(item) = self.content_scroll.bounds_for_item(scroll_idx) {
            let max_y = self.content_scroll.max_offset().y.max(Pixels::ZERO);
            let target_y = (viewport.top() - item.top() + px(24.0)).clamp(-max_y, Pixels::ZERO);
            self.content_scroll.set_offset(point(px(0.0), target_y));
        } else {
            self.content_scroll.scroll_to_item(scroll_idx);
        }
    }
}

impl Render for DocumentationView {
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let theme = *cx.app_theme();
        let shape = cx.shape();
        let surface = cx.surface();
        let design = cx.design_system();
        let chrome = design.chrome;
        let sidebar_bg = if window.is_window_active() {
            surface.chat_sidebar_background
        } else {
            surface.chat_sidebar_backdrop
        };
        let sidebar_border = surface.chat_sidebar_border;
        let header_height = px(shape.header_height);
        let controls_room = crate::components::titlebar::controls_room(cx);
        let has_intro = !self.intro.is_empty();
        let active_title = self
            .sections
            .get(self.active_section)
            .map(|s| s.title.clone())
            .unwrap_or_else(|| "API Reference".to_string());
        let doc_text_style = TextViewStyle::default().inline_code(HighlightStyle {
            color: Some(theme.primary),
            background_color: Some(gpui::transparent_black()),
            font_weight: Some(FontWeight::MEDIUM),
            ..Default::default()
        });

        h_flex()
            .size_full()
            .bg(surface.page_background)
            .overflow_hidden()
            // Left TOC Sidebar (256px)
            .child(
                v_flex()
                    .w(px(256.0))
                    .h_full()
                    .flex_shrink_0()
                    .when(chrome.floating_panels, |slot| slot.py(px(8.)).pr(px(8.)))
                    .child(
                        v_flex()
                            .size_full()
                            .min_h_0()
                            .border_r_1()
                            .border_color(sidebar_border)
                            .bg(sidebar_bg)
                            .when(chrome.floating_panels, |panel| {
                                panel
                                    .rounded(px(chrome.rail_radius))
                                    .border_1()
                                    .overflow_hidden()
                                    .shadow(vec![surface.sidebar_rim()])
                            })
                    .child(
                        h_flex()
                            .h(header_height)
                            .flex_shrink_0()
                            .px_4()
                            .when(chrome.compact_sidebar_header, |header| header.px(px(12.)))
                            .items_center()
                            .when(!chrome.floating_panels, |header| {
                                header.border_b_1().border_color(sidebar_border)
                            })
                            .child(
                                h_flex()
                                    .items_center()
                                    .gap_2()
                                    .child(
                                        svg()
                                            .data(BOOK_OPEN_SVG)
                                            .size(px(16.0))
                                            .text_color(theme.primary),
                                    )
                                    .child(
                                        div()
                                            .text_sm()
                                            .font_weight(FontWeight::SEMIBOLD)
                                            .text_color(theme.foreground)
                                            .child("API Reference"),
                                    ),
                            )
                            .child(crate::components::titlebar::drag_area())
                            .child(
                                div()
                                    .id("docs-refresh-btn")
                                    .cursor_pointer()
                                    .h(px(26.0))
                                    .w(px(26.0))
                                    .rounded(px(6.0))
                                    .flex()
                                    .items_center()
                                    .justify_center()
                                    .text_color(theme.muted_foreground)
                                    .hover(|s| {
                                        s.bg(theme.muted.opacity(0.6))
                                            .text_color(theme.foreground)
                                    })
                                    .child(
                                        svg()
                                            .data(REFRESH_CW_SVG)
                                            .size(px(13.0))
                                            .text_color(theme.foreground),
                                    )
                                    .on_click(cx.listener(|this, _, _, cx| {
                                        this.load_docs(cx);
                                    })),
                            ),
                    )
                    .child(
                        div()
                            .relative()
                            .flex_1()
                            .min_h_0()
                            .w_full()
                            .overflow_hidden()
                            .child(
                                div()
                                    .id("docs-toc-scroll")
                                    .size_full()
                                    .flex()
                                    .flex_col()
                                    .overflow_y_scroll()
                                    .track_scroll(&self.toc_scroll)
                                    .child(
                                        v_flex()
                                            .flex_none()
                                            .w_full()
                                            .p_2p5()
                                            .gap_0p5()
                                            .children(self.sections.iter().enumerate().map(
                                                |(idx, sec)| {
                                                    let active = self.active_section == idx;
                                                    let scroll_idx =
                                                        if has_intro { idx + 1 } else { idx };
                                                    h_flex()
                                                        .id(("docs-toc-item", idx))
                                                        .cursor_pointer()
                                                        .w_full()
                                                        .px_2p5()
                                                        .py_2()
                                                        .gap_2()
                                                        .items_center()
                                                        .rounded(px(design.chat.row_radius))
                                                        .when(active, |s| {
                                                            if design.chat.row_selection_uses_rim {
                                                                let (sel_bg, stroke, _) = surface.sidebar_selection();
                                                                s.bg(sel_bg)
                                                                    .border_1()
                                                                    .border_color(stroke)
                                                                    .shadow(vec![surface.sidebar_rim()])
                                                                    .text_color(theme.primary)
                                                                    .font_weight(FontWeight::MEDIUM)
                                                            } else {
                                                                s.bg(theme.primary.opacity(0.12))
                                                                    .text_color(theme.primary)
                                                                    .font_weight(FontWeight::MEDIUM)
                                                            }
                                                        })
                                                        .when(!active, |s| {
                                                            s.text_color(theme.muted_foreground)
                                                                .hover(|h| {
                                                                    h.bg(surface.row_hover)
                                                                        .text_color(
                                                                            theme.foreground,
                                                                        )
                                                                })
                                                        })
                                                        .child(
                                                            svg()
                                                                .data(section_icon(&sec.title))
                                                                .size(px(13.5))
                                                                .text_color(if active {
                                                                    theme.primary
                                                                } else {
                                                                    theme.muted_foreground
                                                                })
                                                                .flex_shrink_0(),
                                                        )
                                                        .child(
                                                            div()
                                                                .flex_1()
                                                                .min_w_0()
                                                                .text_xs()
                                                                .truncate()
                                                                .child(sec.title.clone()),
                                                        )
                                                        .on_click(cx.listener(
                                                            move |this, _, _, cx| {
                                                                this.active_section = idx;
                                                                this.scroll_to_section(scroll_idx);
                                                                cx.notify();
                                                            },
                                                        ))
                                                },
                                            )),
                                    ),
                            )
                            .child(Scrollbar::vertical(&self.toc_scroll)),
                    ),
                    ),
            )
            // Right Markdown Content
            .child(
                v_flex()
                    .flex_1()
                    .min_w_0()
                    .h_full()
                    .overflow_hidden()
                    // Integrated title bar area matching sidebar header
                    .child(
                        h_flex()
                            .h(header_height)
                            .w_full()
                            .flex_shrink_0()
                            .pl_6()
                            .pr(px(controls_room + 12.0))
                            .items_center()
                            .when(!chrome.floating_panels, |bar| {
                                bar.border_b_1()
                                    .border_color(surface.titlebar_border)
                                    .bg(surface.titlebar_background)
                            })
                            .when(chrome.floating_panels, |bar| {
                                bar.mt(px(8.))
                                    .mr(px(8.))
                                    .mb(px(6.))
                                    .h(px(46.))
                                    .pl(px(16.))
                                    .pr(px(controls_room + 4.))
                                    .rounded(px(chrome.rail_radius))
                                    .border_1()
                                    .border_color(surface.border)
                                    .bg(surface.glass(surface.control_fill))
                                    .shadow(vec![surface.sidebar_rim()])
                            })
                            .child(
                                div()
                                    .text_xs()
                                    .font_weight(FontWeight::MEDIUM)
                                    .text_color(theme.muted_foreground)
                                    .truncate()
                                    .child(active_title),
                            )
                            .child(crate::components::titlebar::drag_area()),
                    )
                    .child(
                        div()
                            .relative()
                            .flex_1()
                            .min_h_0()
                            .w_full()
                            .overflow_hidden()
                            .child(if self.loading && !self.has_loaded {
                        v_flex()
                            .size_full()
                            .py_12()
                            .items_center()
                            .text_sm()
                            .text_color(theme.muted_foreground)
                            .child("Loading documentation…")
                            .into_any_element()
                    } else if self.intro.is_empty() && self.sections.is_empty() {
                        v_flex()
                            .size_full()
                            .py_12()
                            .gap_2()
                            .items_center()
                            .child(
                                div()
                                    .text_sm()
                                    .font_weight(FontWeight::MEDIUM)
                                    .text_color(theme.foreground)
                                    .child("Documentation unavailable"),
                            )
                            .child(
                                div()
                                    .text_xs()
                                    .text_color(theme.muted_foreground)
                                    .child("Could not load API reference from backend."),
                            )
                            .into_any_element()
                    } else {
                        let last_idx = self.sections.len().saturating_sub(1);
                        div()
                            .id("docs-content-scroll")
                            .size_full()
                            .flex()
                            .flex_col()
                            .items_center()
                            .justify_start()
                            .overflow_y_scroll()
                            .track_scroll(&self.content_scroll)
                            .px_8()
                            .py_6()
                            .gap_6()
                            .when(has_intro, |s| {
                                s.child(
                                    div()
                                        .flex_none()
                                        .w_full()
                                        .max_w(px(900.0))
                                        .child(
                                            TextView::markdown(
                                                "docs-intro-md",
                                                self.intro.clone(),
                                            )
                                            .style(doc_text_style.clone())
                                            .selectable(true),
                                        ),
                                )
                            })
                            .children(self.sections.iter().enumerate().map(|(idx, sec)| {
                                let is_last = idx == last_idx;
                                div()
                                    .id(("docs-section-block", idx))
                                    .flex_none()
                                    .w_full()
                                    .max_w(px(900.0))
                                    .pb(if is_last { px(32.0) } else { px(16.0) })
                                    .when(!is_last, |d| {
                                        d.border_b_1()
                                            .border_color(theme.border.opacity(0.4))
                                    })
                                    .child(
                                        TextView::markdown(
                                            SharedString::from(format!("docs-sec-md-{idx}")),
                                            sec.markdown.clone(),
                                        )
                                        .style(doc_text_style.clone())
                                        .selectable(true),
                                    )
                            }))
                            .into_any_element()
                    })
                    .child(Scrollbar::vertical(&self.content_scroll)),
                    ),
            )
    }
}

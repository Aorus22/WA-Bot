use crate::*;
use crate::conversation::muse_header::{
    muse_live_status, MuseInfoAction, MuseInfoSection, MUSE_INFO_ACTIONS, MUSE_INFO_SECTIONS,
};
use std::collections::HashMap;

/// Thumbnails shown under the Library row on the Muse info screen.
const MUSE_LIBRARY_STRIP: usize = 4;
/// Page size used when fetching Library counts.
const MUSE_INFO_PAGE: usize = 30;

impl ChatView {
    pub(crate) fn load_muse_custom_identity(&mut self, cx: &mut Context<Self>) {
        let base_url = Self::compose_base_url(cx);
        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx = cx.clone();
            async move {
                let client = HttpClient::new(&base_url);
                let res = wabot_core::runtime::spawn(async move { client.get_settings().await }).await;
                let _ = cx.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            if let Ok(Ok(settings)) = res {
                                this.muse_custom_identity = settings.muse_custom_identity();
                                this.muse_animate_avatar = settings.muse_animate_avatar();
                                cx.notify();
                            }
                        });
                    }
                });
            }
        })
        .detach();
    }

    pub(crate) fn toggle_muse_custom_identity_from_info(&mut self, cx: &mut Context<Self>) {
        if self.muse_identity_saving {
            return;
        }
        let prev = self.muse_custom_identity;
        let next = !prev;
        self.muse_custom_identity = next;
        self.muse_identity_saving = true;
        cx.notify();

        let base_url = Self::compose_base_url(cx);
        let mut data = HashMap::new();
        data.insert(
            "muse_custom_identity".to_string(),
            if next { "true" } else { "false" }.to_string(),
        );
        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx = cx.clone();
            async move {
                let client = HttpClient::new(&base_url);
                let res = wabot_core::runtime::spawn(async move { client.update_settings(&data).await }).await;
                let _ = cx.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            this.muse_identity_saving = false;
                            match res {
                                Ok(Ok(settings)) => {
                                    this.muse_custom_identity = settings.muse_custom_identity();
                                }
                                _ => {
                                    this.muse_custom_identity = prev;
                                    toast::error("Failed to save setting", cx);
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

    pub(crate) fn toggle_muse_animate_avatar_from_info(&mut self, cx: &mut Context<Self>) {
        if self.muse_identity_saving {
            return;
        }
        let prev = self.muse_animate_avatar;
        let next = !prev;
        self.muse_animate_avatar = next;
        self.muse_identity_saving = true;
        cx.notify();

        let base_url = Self::compose_base_url(cx);
        let mut data = HashMap::new();
        data.insert(
            "muse_animate_avatar".to_string(),
            if next { "true" } else { "false" }.to_string(),
        );
        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx = cx.clone();
            async move {
                let client = HttpClient::new(&base_url);
                let res = wabot_core::runtime::spawn(async move { client.update_settings(&data).await }).await;
                let _ = cx.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            this.muse_identity_saving = false;
                            match res {
                                Ok(Ok(settings)) => {
                                    this.muse_animate_avatar = settings.muse_animate_avatar();
                                }
                                _ => {
                                    this.muse_animate_avatar = prev;
                                    toast::error("Failed to save setting", cx);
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

    /// Dedicated Muse info screen built from modular sections so future groups
    /// can be added without restructuring the layout.
    pub(crate) fn render_muse_info_main(&mut self, chat: &Chat, cx: &mut Context<Self>) -> AnyElement {
        let theme = *cx.app_theme();
        let border_color = theme.border;
        let primary_color = theme.primary;
        let text_color = theme.foreground;
        let muted_text = theme.muted_foreground;
        let base_url = Self::compose_base_url(cx);
        let chat_name = {
            let t = chat_title(chat).trim();
            if t.is_empty() { "Muse".to_string() } else { t.to_string() }
        };
        let live_status = muse_live_status(&chat.id, cx);
        let photo_url = (!chat.avatar.trim().is_empty())
            .then(|| resolve_avatar_url(&chat.avatar, &chat.id, &base_url))
            .filter(|u| !u.is_empty());

        let profile_avatar = {
            let av = div()
                .id("muse-info-avatar")
                .rounded_full()
                .border_1()
                .border_color(border_color)
                .overflow_hidden()
                .flex_shrink_0()
                .when(photo_url.is_some(), |el| {
                    let url = photo_url.clone().unwrap_or_default();
                    el.cursor_pointer()
                        .tooltip(|window, cx| Tooltip::new("View photo").build(window, cx))
                        .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                            this.open_preview(url.clone(), None, cx);
                        }))
                })
                .child(crate::helpers::render_chat_avatar(chat, 112.0, &base_url, &theme));
            av
        };

        let profile_header = v_flex()
            .items_center()
            .gap_2()
            .py_2()
            .child(profile_avatar)
            .child(
                div()
                    .text_xl()
                    .font_weight(FontWeight::BOLD)
                    .text_color(text_color)
                    .max_w_full()
                    .child(chat_name),
            )
            .children(live_status.map(|st| {
                div()
                    .text_sm()
                    .text_color(muted_text)
                    .max_w_full()
                    .child(st)
            }));

        let divider = || div().h(px(1.0)).w_full().bg(border_color.opacity(0.3));
        let mut root = v_flex().gap_3().child(profile_header);

        for section in MUSE_INFO_SECTIONS {
            root = root.child(divider());
            match section {
                MuseInfoSection::Identity => {
                    root = root.child(
                        v_flex()
                            .w_full()
                            .gap_1()
                            .child(
                                h_flex()
                                    .w_full()
                                    .items_center()
                                    .justify_between()
                                    .gap_3()
                                    .px_2()
                                    .py_2()
                                    .child(
                                        v_flex()
                                            .flex_1()
                                            .min_w_0()
                                            .gap_0p5()
                                            .child(
                                                div()
                                                    .text_sm()
                                                    .font_weight(FontWeight::MEDIUM)
                                                    .text_color(text_color)
                                                    .child("Show Muse's custom name and photo"),
                                            )
                                            .child(
                                                div()
                                                    .text_xs()
                                                    .text_color(muted_text)
                                                    .child("When off, show the name Muse and the default photo."),
                                            ),
                                    )
                                    .child(
                                        div()
                                            .id("muse-info-toggle-custom-identity")
                                            .w(px(38.0))
                                            .h(px(22.0))
                                            .flex_none()
                                            .rounded_full()
                                            .p_0p5()
                                            .cursor_pointer()
                                            .when(self.muse_identity_saving, |el| el.opacity(0.6))
                                            .bg(if self.muse_custom_identity {
                                                primary_color
                                            } else {
                                                border_color
                                            })
                                            .flex()
                                            .items_center()
                                            .child(
                                                div()
                                                    .size(px(18.0))
                                                    .rounded_full()
                                                    .bg(rgb(0xffffff))
                                                    .ml(if self.muse_custom_identity { px(16.0) } else { px(1.0) }),
                                            )
                                            .on_mouse_down(MouseButton::Left, cx.listener(|this, _, _, cx| {
                                                this.toggle_muse_custom_identity_from_info(cx);
                                            })),
                                    ),
                            )
                            .child(
                                h_flex()
                                    .w_full()
                                    .items_center()
                                    .justify_between()
                                    .gap_3()
                                    .px_2()
                                    .py_2()
                                    .when(!self.muse_custom_identity, |el| el.opacity(0.65))
                                    .child(
                                        v_flex()
                                            .flex_1()
                                            .min_w_0()
                                            .gap_0p5()
                                            .child(
                                                div()
                                                    .text_sm()
                                                    .font_weight(FontWeight::MEDIUM)
                                                    .text_color(text_color)
                                                    .child("Animate Muse's avatar"),
                                            )
                                            .child(
                                                div()
                                                    .text_xs()
                                                    .text_color(muted_text)
                                                    .child("Uses Muse's animated avatar when custom name and photo is enabled."),
                                            ),
                                    )
                                    .child(
                                        div()
                                            .id("muse-info-toggle-animate-avatar")
                                            .w(px(38.0))
                                            .h(px(22.0))
                                            .flex_none()
                                            .rounded_full()
                                            .p_0p5()
                                            .cursor_pointer()
                                            .when(self.muse_identity_saving, |el| el.opacity(0.6))
                                            .bg(if self.muse_animate_avatar {
                                                primary_color
                                            } else {
                                                border_color
                                            })
                                            .flex()
                                            .items_center()
                                            .child(
                                                div()
                                                    .size(px(18.0))
                                                    .rounded_full()
                                                    .bg(rgb(0xffffff))
                                                    .ml(if self.muse_animate_avatar { px(16.0) } else { px(1.0) }),
                                            )
                                            .on_mouse_down(MouseButton::Left, cx.listener(|this, _, _, cx| {
                                                this.toggle_muse_animate_avatar_from_info(cx);
                                            })),
                                    ),
                            ),
                    );
                }
                MuseInfoSection::Library => {
                    let total = self.info_media.len() + self.info_docs.len() + self.info_links.len();
                    let more = self.info_media.len() >= MUSE_INFO_PAGE
                        || self.info_docs.len() >= MUSE_INFO_PAGE
                        || self.info_links.len() >= MUSE_INFO_PAGE;
                    let count_label = if self.is_loading_info && total == 0 {
                        String::new()
                    } else if more {
                        format!("{total}+")
                    } else {
                        total.to_string()
                    };
                    let strip: Vec<(bool, String)> = self
                        .info_media
                        .iter()
                        .take(MUSE_LIBRARY_STRIP)
                        .map(|m| {
                            let url = m
                                .media_url
                                .as_deref()
                                .map(|u| resolve_media_url(u, &base_url))
                                .unwrap_or_default();
                            (m.message_type == "image", url)
                        })
                        .collect();

                    root = root.child(
                        v_flex()
                            .gap_2()
                            .child(
                                h_flex()
                                    .id("muse-info-library-open")
                                    .items_center()
                                    .gap_3()
                                    .px_2()
                                    .py_2()
                                    .rounded_lg()
                                    .cursor_pointer()
                                    .hover(move |s| s.bg(theme.muted.opacity(0.45)))
                                    .child(svg().data(IMAGE_SVG).size(px(18.0)).text_color(muted_text))
                                    .child(div().flex_1().text_sm().text_color(text_color).child("Library"))
                                    .child(div().text_xs().text_color(muted_text).child(count_label))
                                    .child(svg().data(CHEVRON_RIGHT_SVG).size(px(14.0)).text_color(muted_text))
                                    .on_mouse_down(MouseButton::Left, cx.listener(|this, _, _, cx| {
                                        this.info_media_open = true;
                                        cx.notify();
                                    })),
                            )
                            .children((!strip.is_empty()).then(|| {
                                h_flex().gap_2().px_2().children(strip.into_iter().map(|(is_image, url)| {
                                    let cell = div()
                                        .w(px(62.0))
                                        .h(px(62.0))
                                        .rounded_lg()
                                        .overflow_hidden()
                                        .border_1()
                                        .border_color(border_color.opacity(0.4))
                                        .bg(theme.muted.opacity(0.2))
                                        .cursor_pointer();
                                    if is_image && !url.is_empty() {
                                        cell.on_mouse_down(MouseButton::Left, cx.listener({
                                            let u = url.clone();
                                            move |this, _, _, cx| this.open_preview(u.clone(), None, cx)
                                        }))
                                        .child(
                                            img(url.clone())
                                                .id(format!("muse-info-strip-{url}"))
                                                .w_full()
                                                .h_full()
                                                .object_fit(ObjectFit::Cover),
                                        )
                                        .into_any_element()
                                    } else {
                                        cell.flex()
                                            .items_center()
                                            .justify_center()
                                            .on_mouse_down(MouseButton::Left, cx.listener({
                                                let u = url.clone();
                                                move |_, _, _, cx| {
                                                    if !u.is_empty() {
                                                        cx.open_url(&u);
                                                    }
                                                }
                                            }))
                                            .child(svg().data(VIDEO_SVG).size(px(20.0)).text_color(muted_text))
                                            .into_any_element()
                                    }
                                }))
                            })),
                    );
                }
                MuseInfoSection::Actions => {
                    let chat_id = chat.id.clone();
                    let muted = !matches!(chat.mute_mode.as_str(), "" | "off");
                    let chat_mute_mode = chat.mute_mode.clone();
                    let is_pinned = chat.pinned_at.is_some();
                    let is_archived = chat.archived;
                    let mut col = v_flex();

                    for action in MUSE_INFO_ACTIONS {
                        match action {
                            MuseInfoAction::Search => {
                                col = col.child(
                                    Self::info_row("muse-info-search", SEARCH_SVG, "Search".into(), None, false, &theme)
                                        .on_mouse_down(MouseButton::Left, cx.listener(|this, _, window, cx| {
                                            this.toggle_search_sheet(window, cx);
                                        })),
                                );
                            }
                            MuseInfoAction::Starred => {
                                col = col.child(
                                    Self::info_row("muse-info-starred", STAR_SVG, "Starred messages".into(), None, false, &theme)
                                        .on_mouse_down(MouseButton::Left, cx.listener(|this, _, _, cx| {
                                            this.toggle_starred_sheet(cx);
                                        })),
                                );
                            }
                            MuseInfoAction::Mute => {
                                let cid = chat_id.clone();
                                col = col.child(
                                    v_flex()
                                        .gap_2()
                                        .px_2()
                                        .py_2()
                                        .child(
                                            h_flex()
                                                .items_center()
                                                .gap_3()
                                                .child(svg().data(VOLUME_X_SVG).size(px(18.0)).text_color(muted_text))
                                                .child(
                                                    v_flex()
                                                        .child(div().text_sm().text_color(text_color).child("Notifications"))
                                                        .child(div().text_xs().text_color(muted_text).child(if muted { "Muted" } else { "On" })),
                                                ),
                                        )
                                        .child(
                                            Self::info_choice_bar(&theme).children(
                                                [("off", "On"), ("8h", "8 hours"), ("1w", "1 week"), ("forever", "Always off")].into_iter().map(
                                                    |(mode, label)| {
                                                        let selected = match mode {
                                                            "off" => !muted,
                                                            "forever" => muted && chat_mute_mode != "until",
                                                            _ => false,
                                                        };
                                                        let cid = cid.clone();
                                                        div()
                                                            .id(SharedString::from(format!("muse-info-mute-{mode}")))
                                                            .cursor_pointer()
                                                            .px_2()
                                                            .py_1p5()
                                                            .rounded_lg()
                                                            .text_xs()
                                                            .font_weight(if selected { FontWeight::BOLD } else { FontWeight::NORMAL })
                                                            .bg(if selected { theme.primary.opacity(0.18) } else { rgba(0x00000000).into() })
                                                            .text_color(if selected { primary_color } else { muted_text })
                                                            .child(label)
                                                            .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                                                                this.set_mute(cid.clone(), mode.to_string(), cx);
                                                            }))
                                                    },
                                                ),
                                            ),
                                        ),
                                );
                            }
                            MuseInfoAction::Pin => {
                                let cid = chat_id.clone();
                                col = col.child(
                                    Self::info_row(
                                        "muse-info-pin",
                                        PIN_SVG,
                                        if is_pinned { "Unpin chat".into() } else { "Pin chat".into() },
                                        None,
                                        false,
                                        &theme,
                                    )
                                    .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                                        this.toggle_pin(cid.clone(), is_pinned, cx);
                                    })),
                                );
                            }
                            MuseInfoAction::Archive => {
                                let cid = chat_id.clone();
                                col = col.child(
                                    Self::info_row(
                                        "muse-info-archive",
                                        ARCHIVE_SVG,
                                        if is_archived { "Unarchive chat".into() } else { "Archive chat".into() },
                                        None,
                                        false,
                                        &theme,
                                    )
                                    .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                                        this.toggle_archive(cid.clone(), is_archived, cx);
                                    })),
                                );
                            }
                        }
                    }
                    root = root.child(col);
                }
            }
        }

        root.into_any_element()
    }
}

use wabot_backend_client::dto::BotShortcut;
use wabot_ui::components::chat_shared::{chat_row, ChatRowStyle};
use wabot_core::theme::design_system::{DesignSystemExt, SelectionIndicator};
use crate::*;
use wabot_core::theme::surface::SurfaceExt;

/// Returns the floating assistant shortcut buttons to show in the chat list.
/// Buttons are hidden while chat selection mode is active or when the account
/// has no chat for that assistant yet.
pub(crate) fn visible_bot_shortcuts<'a>(bots: &'a [BotShortcut], select_mode: bool) -> Vec<&'a BotShortcut> {
    if select_mode {
        return Vec::new();
    }
    bots.iter().filter(|b| b.has_chat && !b.jid.is_empty()).collect()
}

impl ChatView {
    /// Archived entry shown first in the conversation list.
    pub(crate) fn render_archived_row(
        &mut self,
        cx: &mut Context<Self>,
        archived_count: usize,
    ) -> Option<impl IntoElement> {
        let theme = *cx.app_theme();
        let design = cx.design_system();
        let surface = cx.surface();
        let radius_card = px(design.chat.row_radius);
        let accent = design.chat.accent(&theme);
        let text_color = theme.foreground;
        if !self.archived_mode && self.search_query.is_empty() {
            Some(
                h_flex()
                    .id("btn-archived-row")
                    .mx_2()
                    .mt(px(design.chat.archive_top_margin))
                    .px_3()
                    .py_2p5()
                    .rounded(radius_card)
                    .items_center()
                    .gap_3()
                    .cursor_pointer()
                    .hover(|s| s.bg(surface.archived_row_hover))
                    .on_mouse_down(MouseButton::Left, cx.listener(|this, _, _, cx| {
                        this.archived_mode = true;
                        cx.notify();
                    }))
                    .child(
                        div()
                            .w(px(32.0))
                            .h(px(32.0))
                            .rounded_full()
                            .bg(design.chat.archive_icon_bg(&surface))
                            .flex()
                            .items_center()
                            .justify_center()
                            .child(svg().data(ARCHIVE_SVG).size(px(16.0)).text_color(accent)),
                    )
                    .child(
                        div()
                            .flex_1()
                            .text_sm()
                            .font_weight(FontWeight::SEMIBOLD)
                            .text_color(text_color)
                            .child("Archived"),
                    )
                    .children(if archived_count > 0 {
                        Some(
                            div()
                                .text_xs()
                                .font_weight(FontWeight::BOLD)
                                .text_color(accent)
                                .child(format!("{}", archived_count)),
                        )
                    } else {
                        None
                    }),
            )
        } else {
            None
        }
    }

    /// "Pinned" section label above the pinned chats.
    pub(crate) fn render_pinned_label(
        &mut self,
        cx: &mut Context<Self>,
        pinned_count: usize,
    ) -> Option<impl IntoElement> {
        let theme = *cx.app_theme();
        let muted_text = theme.muted_foreground;
        if !self.archived_mode && self.search_query.is_empty() && pinned_count > 0 {
            Some(
                h_flex()
                    .mx_4()
                    .mt_2()
                    .mb_1()
                    .items_center()
                    .gap_2()
                    .child(svg().data(PIN_SVG).size(px(13.0)).text_color(muted_text))
                    .child(div().text_xs().font_weight(FontWeight::SEMIBOLD).text_color(muted_text).child("Pinned"))
                    .child(div().text_xs().text_color(muted_text.opacity(0.7)).child(format!("{pinned_count}"))),
            )
        } else {
            None
        }
    }

    /// Virtualised conversation list with its scrollbar.
    pub(crate) fn render_chat_list(
        &mut self,
        cx: &mut Context<Self>,
    ) -> impl IntoElement {
        let theme = *cx.app_theme();
        let text_color = theme.foreground;
        let muted_text = theme.muted_foreground;
        let is_loading_chats = self.is_loading_chats;
        div()
            .flex_1()
            .relative()
            .overflow_hidden()
            .child(if is_loading_chats && self.cached_filtered_chats.is_empty() {
                v_flex()
                    .size_full()
                    .p_2()
                    .child(
                        v_flex()
                            .py_12()
                            .items_center()
                            .justify_center()
                            .gap_2()
                            .child(wabot_ui::components::motion::spinning(Icon::new(IconName::LoaderCircle).size(px(24.))))
                            .child(div().text_xs().text_color(muted_text).child("Loading conversations..."))
                    )
                    .into_any_element()
            } else if self.cached_filtered_chats.is_empty() && !ChatStore::global(cx).chats_loaded {
                v_flex()
                    .size_full()
                    .items_center()
                    .py_12()
                    .gap_3()
                    .child(div().text_sm().text_color(muted_text).child("Couldn’t load conversations"))
                    .child(
                        div()
                            .id("retry-conversations")
                            .cursor_pointer()
                            .rounded_full()
                            .px_4()
                            .py_2()
                            .bg(theme.primary)
                            .text_color(theme.primary_foreground)
                            .text_sm()
                            .child("Try again")
                            .on_click(cx.listener(|this, _, _, cx| {
                                this.load_chats(cx);
                                cx.notify();
                            })),
                    )
                    .into_any_element()
            } else if self.cached_filtered_chats.is_empty() {
                v_flex()
                    .size_full()
                    .p_2()
                    .child(
                        v_flex()
                            .py_12()
                            .px_4()
                            .items_center()
                            .justify_center()
                            .gap_2()
                            .child(svg().data(MESSAGE_SQUARE_SVG).size(px(32.0)).text_color(muted_text))
                            .child(
                                div()
                                    .text_sm()
                                    .font_weight(FontWeight::SEMIBOLD)
                                    .text_color(text_color)
                                    .child(if self.search_query.is_empty() {
                                        "No messages yet"
                                    } else {
                                        "No results found"
                                    }),
                            )
                            .child(
                                div()
                                    .text_xs()
                                    .text_color(muted_text)
                                    .child(if self.search_query.is_empty() {
                                        "Incoming messages will appear here."
                                    } else {
                                        "Try another search keyword."
                                    }),
                            )
                    )
                    .into_any_element()
            } else {
                uniform_list(
                    "chat-list-scroll",
                    self.cached_chat_entries.len(),
                    cx.processor(|this, range: Range<usize>, _window, cx| {
                        let theme = cx.app_theme();
                        let surface = cx.surface();
                        let muted_text = theme.muted_foreground;
                        let text_color = theme.foreground;
                        let selected_chat_id = this.selected_chat_id.clone();
                        let base_url = if cx.has_global::<AuthState>() {
                            AuthState::global(cx).base_url.clone()
                        } else {
                            "http://127.0.0.1:3000/api".to_string()
                        };

                        let mut items = Vec::with_capacity(range.len());
                        for ix in range {
                            let (index, in_community) = match this.cached_chat_entries.get(ix) {
                                Some(ChatListEntry::Community { jid, name, unread, collapsed }) => {
                                    items.push(Self::render_community_heading(jid, name, *unread, *collapsed, cx));
                                    continue;
                                }
                                Some(ChatListEntry::BottomSpacer) => {
                                    items.push(div().w_full().h(px(72.0)).into_any_element());
                                    continue;
                                }
                                Some(ChatListEntry::Chat { index, in_community }) => (*index, *in_community),
                                None => continue,
                            };
                            if let Some(chat) = this.cached_filtered_chats.get(index) {
                                let select_mode = this.chat_select_mode;
                                let ticked = select_mode && this.selected_chats.contains(&chat.id);
                                let is_selected = if select_mode { ticked } else { selected_chat_id.as_deref() == Some(&chat.id) };
                                let chat_id = chat.id.clone();
                                let is_pinned = chat.pinned_at.is_some();
                                let is_muted = chat.mute_mode != "off" && !chat.mute_mode.is_empty();

                                let first_line = chat.last_msg.lines().find(|l| !l.trim().is_empty()).unwrap_or("").trim();
                                let last_msg_snippet = if first_line.is_empty() {
                                    "Tap to chat".to_string()
                                } else {
                                    MessageBubbleHelper::decode_content(first_line)
                                };

                                // Pending approval takes top priority, then live bot status / typing.
                                let has_approval = cx
                                    .has_global::<ChatStore>()
                                    .then(|| ChatStore::global(cx).has_pending_approval_for_chat(&chat.id))
                                    .unwrap_or(false);
                                let typing_label = cx
                                    .has_global::<ChatStore>()
                                    .then(|| ChatStore::global(cx).status_label(&chat.id, chat.is_group))
                                    .flatten();
                                let is_typing = has_approval || typing_label.is_some();
                                let preview = if has_approval {
                                    "Approval needed".to_string()
                                } else {
                                    typing_label.clone().unwrap_or(last_msg_snippet)
                                };
                                let last_message_tick = if !is_typing && chat.last_message_from_me {
                                    match chat.last_message_status.as_str() {
                                        "sent" => Some(svg().data(CHECK_SVG).size(px(12.0)).text_color(muted_text).flex_shrink_0()),
                                        "delivered" => Some(svg().data(CHECK_CHECK_SVG).size(px(13.0)).text_color(muted_text).flex_shrink_0()),
                                        "read" => Some(svg().data(CHECK_CHECK_SVG).size(px(13.0)).text_color(rgb(0x53bdeb)).flex_shrink_0()),
                                        _ => None,
                                    }
                                } else {
                                    None
                                };
                                let formatted_time = Self::format_chat_time(chat.last_time);
                                let unread = chat.unread;

                                let design = cx.design_system();
                                let chat_accent = design.chat.accent(&theme);
                                let badge_fg = design.chat.unread_badge_fg(&theme);
                                let radius_card = px(design.chat.row_radius);
                                let (selected, stroke, selected_hover) = if design.chat.row_selection_uses_rim {
                                    surface.sidebar_selection()
                                } else {
                                    (surface.chat_list_selected, surface.card_stroke, surface.chat_list_selected_hover)
                                };
                                let card = chat_row(&chat.id, is_selected, ChatRowStyle {
                                    radius: radius_card,
                                    selected,
                                    hover: surface.chat_list_hover,
                                    selected_hover,
                                    rim: design.chat.row_selection_uses_rim.then(|| (stroke, surface.sidebar_rim())),
                                })
                                    .when(in_community, |s| s.pl_6())
                                    .when(design.chat.row_selection_indicator == SelectionIndicator::LeadingPill && is_selected, |s| {
                                        // Selection pill on the list item's leading edge.
                                        s.child(
                                            div()
                                                .absolute()
                                                .left(px(0.0))
                                                .top(px(28.0))
                                                .w(px(3.0))
                                                .h(px(16.0))
                                                .rounded(px(1.5))
                                                .bg(theme.primary),
                                        )
                                    })
                                    .on_mouse_down(
                                        MouseButton::Left,
                                        cx.listener({
                                            let cid = chat_id.clone();
                                            move |this, _, window, cx| {
                                                this.chat_context_menu = None;
                                                if this.chat_select_mode {
                                                    this.toggle_chat_select(&cid, cx);
                                                } else {
                                                    this.select_chat(cid.clone(), window, cx);
                                                }
                                            }
                                        }),
                                    )
                                    .on_mouse_down(
                                        MouseButton::Right,
                                        cx.listener({
                                            let c_id = chat_id.clone();
                                            let c_name = chat.name.clone();
                                            let pinned = is_pinned;
                                            let archived = chat.archived;
                                            let muted = is_muted;
                                            // The announcement group is left together with its community.
                                            let group = chat.is_group && !chat.is_announcement;
                                            let unread_count = chat.unread as u32;
                                            move |this, ev: &MouseDownEvent, _, cx| {
                                                this.context_menu = None;
                                                this.chat_context_menu = Some(ChatContextMenu {
                                                    chat_id: c_id.clone(),
                                                    chat_name: c_name.clone(),
                                                    is_pinned: pinned,
                                                    is_archived: archived,
                                                    is_muted: muted,
                                                    position: ev.position,
                                                    show_mute_submenu: false,
                                                    is_group: group,
                                                    unread: unread_count,
                                                    confirm_leave: false,
                                                });
                                                cx.notify();
                                            }
                                        }),
                                    )
                                    // Tick circle while selecting chats
                                    .children(select_mode.then(|| {
                                        div()
                                            .w(px(20.0))
                                            .h(px(20.0))
                                            .flex_shrink_0()
                                            .rounded_full()
                                            .border_1()
                                            .border_color(theme.primary)
                                            .bg(if ticked { theme.primary } else { rgba(0x00000000).into() })
                                            .flex()
                                            .items_center()
                                            .justify_center()
                                            .children(ticked.then(|| svg().data(CHECK_SVG).size(px(12.0)).text_color(rgb(0xffffff))))
                                    }))
                                    // Contact Avatar
                                    .child(if chat.bot.as_deref() == Some("muse") && chat.avatar.trim().is_empty() {
                                        crate::helpers::render_bot_glyph_circle(48.0, &theme)
                                    } else {
                                        div()
                                            .w(px(48.0))
                                            .h(px(48.0))
                                            .rounded_full()
                                            .flex_shrink_0()
                                            .overflow_hidden()
                                            .relative()
                                            .bg(avatar_color_for(&chat_id))
                                            .child(
                                                div()
                                                    .size_full()
                                                    .flex()
                                                    .items_center()
                                                    .justify_center()
                                                    .text_color(rgb(0xffffff))
                                                    .font_weight(FontWeight::BOLD)
                                                    .text_sm()
                                                    .child(
                                                        chat.name
                                                            .chars()
                                                            .next()
                                                            .map(|c| c.to_uppercase().to_string())
                                                            .unwrap_or_else(|| "#".to_string()),
                                                    ),
                                            )
                                            .children(if !chat.avatar.is_empty() {
                                                let a_url = resolve_avatar_url(&chat.avatar, &chat.id, &base_url);
                                                Some(SharpAvatarOverlay {
                                                    url: a_url,
                                                    size_px: 48.0,
                                                })
                                            } else {
                                                None
                                            })
                                            .into_any_element()
                                    })
                                    // Chat Title & Last Message
                                    .child(
                                        v_flex()
                                            .flex_1()
                                            .min_w(px(0.0))
                                            .justify_center()
                                            .gap_0p5()
                                            // Outside its section (pinned, search, archive) a group names its community.
                                            .children((!in_community && !chat.community_name.is_empty()).then(|| {
                                                div()
                                                    .truncate()
                                                    .text_size(px(11.0))
                                                    .line_height(px(14.0))
                                                    .text_color(muted_text)
                                                    .child(chat.community_name.clone())
                                            }))
                                            .child(
                                                h_flex()
                                                    .items_center()
                                                    .gap_1p5()
                                                    .children(chat.is_announcement.then(|| {
                                                        svg()
                                                            .data(MEGAPHONE_SVG)
                                                            .size(px(14.0))
                                                            .text_color(theme.primary)
                                                            .flex_shrink_0()
                                                    }))
                                                    .child(
                                                        div()
                                                            .flex_1()
                                                            .truncate()
                                                            .text_sm()
                                                            .font_weight(if unread > 0 { FontWeight::BOLD } else { FontWeight::MEDIUM })
                                                            .text_color(text_color)
                                                            .child(chat_title(chat).to_string()),
                                                    )
                                                    .children(if is_muted {
                                                        Some(
                                                            svg()
                                                                .data(VOLUME_X_SVG)
                                                                .size(px(13.0))
                                                                .text_color(muted_text)
                                                                .flex_shrink_0(),
                                                        )
                                                    } else {
                                                        None
                                                    })
                                                    .children(if is_pinned {
                                                        Some(
                                                            svg()
                                                                .data(PIN_SVG)
                                                                .size(px(12.0))
                                                                .text_color(muted_text)
                                                                .flex_shrink_0(),
                                                        )
                                                    } else {
                                                        None
                                                    }),
                                            )
                                            .child(
                                                h_flex()
                                                    .min_w(px(0.0))
                                                    .gap_1()
                                                    .items_center()
                                                    .text_xs()
                                                    .text_color(if has_approval {
                                                        let sidebar_base = wabot_core::theme::color::blend_over(
                                                            surface.chat_sidebar_background,
                                                            Hsla { a: 1.0, ..surface.window_fill },
                                                            surface.chat_sidebar_background.a,
                                                        );
                                                        let row_bg = if is_selected {
                                                            wabot_core::theme::color::blend_over(selected, sidebar_base, selected.a)
                                                        } else {
                                                            sidebar_base
                                                        };
                                                        wabot_core::theme::color::ensure_min_contrast(theme.destructive, row_bg, 4.5)
                                                    } else if is_typing {
                                                        Hsla::from(if theme.background.l < 0.5 { rgb(0x25d366) } else { rgb(0x008069) })
                                                    } else if unread > 0 {
                                                        text_color
                                                    } else {
                                                        muted_text
                                                    })
                                                    .when(is_typing, |d| d.font_weight(FontWeight::MEDIUM))
                                                    .children(last_message_tick)
                                                    .child(div().min_w(px(0.0)).truncate().child(preview)),
                                            ),
                                    )
                                    // Timestamp & Unread Badge
                                    .child(
                                        v_flex()
                                            .items_end()
                                            .justify_center()
                                            .gap_1()
                                            .h_full()
                                            .flex_shrink_0()
                                            .child(
                                                div()
                                                    .text_xs()
                                                    .text_color(if unread > 0 { chat_accent } else { muted_text })
                                                    .font_weight(if unread > 0 { FontWeight::BOLD } else { FontWeight::NORMAL })
                                                    .child(formatted_time),
                                            )
                                            .children(if unread > 0 {
                                                Some(
                                                    h_flex()
                                                        .gap_1p5()
                                                        .items_center()
                                                        .children(if chat.has_unread_mention {
                                                            Some(
                                                                div()
                                                                    .id(SharedString::from(format!("unread-mention-{}", chat.id)))
                                                                    .size(px(UNREAD_BADGE_SIZE))
                                                                    .flex_shrink_0()
                                                                    .rounded_full()
                                                                    .bg(chat_accent)
                                                                    .text_xs()
                                                                    .font_weight(FontWeight::BOLD)
                                                                    .text_color(badge_fg)
                                                                    .flex()
                                                                    .items_center()
                                                                    .justify_center()
                                                                    .tooltip(|window, cx| Tooltip::new("Unread mention").build(window, cx))
                                                                    .child("@"),
                                                            )
                                                        } else { None })
                                                        .child(
                                                            wabot_ui::components::chat_shared::unread_badge(
                                                                unread, UNREAD_BADGE_SIZE, chat_accent, badge_fg,
                                                            ),
                                                        ),
                                                )
                                            } else {
                                                None
                                            }),
                                    )
                                    .into_any_element();
                                items.push(card);
                            }
                        }
                        items
                    }),
                )
                .size_full()
                .p_2()
                .track_scroll(&self.chat_list_scroll_handle)
                .into_any_element()
            })
            .child(
                Scrollbar::vertical(&self.chat_list_scroll_handle)
                    .mode(ScrollbarMode::Hover)
                    .styles(|s| {
                        s.track(|t| t.bg(transparent_black()))
                            .thumb(|th| th.bg(theme.muted_foreground.opacity(0.35)).radius(px(3.0)).width(px(6.0)))
                            .thumb_hover(|th| th.bg(theme.muted_foreground.opacity(0.65)).radius(px(4.0)).width(px(8.0)))
                            .thumb_active(|th| th.bg(theme.primary.opacity(0.8)).radius(px(4.0)).width(px(8.0)))
                    }),
            )
            .children(self.render_bot_shortcuts(cx))
    }

    /// Floating round Muse and Meta AI shortcut buttons over the bottom-right
    /// corner of the chat list. Hidden when a chat does not exist or while
    /// selecting multiple chats.
    fn render_bot_shortcuts(&mut self, cx: &mut Context<Self>) -> Option<AnyElement> {
        if !cx.has_global::<ChatStore>() {
            return None;
        }
        let bots = ChatStore::global(cx).bots.clone();
        let has_pending_approval = ChatStore::global(cx).has_any_pending_approval();
        let visible = visible_bot_shortcuts(&bots, self.chat_select_mode);
        if visible.is_empty() {
            return None;
        }
        let surface = cx.surface();
        let theme = *cx.app_theme();
        let base_url = if cx.has_global::<AuthState>() {
            AuthState::global(cx).base_url.clone()
        } else {
            "http://127.0.0.1:3000/api".to_string()
        };
        let stack = v_flex()
            .absolute()
            .bottom_3()
            .right_3()
            .gap_2p5()
            .items_center()
            .children(visible.into_iter().map(|bot| {
                let bot_jid = bot.jid.clone();
                let bot_name = if bot.name.trim().is_empty() {
                    if bot.kind == "muse" { "Muse".to_string() } else { "Meta AI".to_string() }
                } else {
                    bot.name.clone()
                };
                let tooltip_name = bot_name.clone();
                let avatar_node: AnyElement = if bot.avatar.trim().is_empty() {
                    crate::helpers::render_bot_glyph_circle(40.0, &theme)
                } else {
                    let a_url = resolve_avatar_url(&bot.avatar, &bot.jid, &base_url);
                    let fallback_theme = theme;
                    div()
                        .w(px(40.0))
                        .h(px(40.0))
                        .rounded_full()
                        .overflow_hidden()
                        .relative()
                        .child(
                            img(a_url)
                                .size_full()
                                .rounded_full()
                                .object_fit(ObjectFit::Cover)
                                .with_fallback(move || crate::helpers::render_bot_glyph_circle(40.0, &fallback_theme))
                                .with_loading(move || crate::helpers::render_bot_glyph_circle(40.0, &fallback_theme)),
                        )
                        .into_any_element()
                };
                div()
                    .id(SharedString::from(format!("bot-fab-{}", bot.kind)))
                    .relative()
                    .w(px(44.0))
                    .h(px(44.0))
                    .rounded_full()
                    .bg(surface.popover)
                    .border_1()
                    .border_color(surface.card_stroke)
                    .shadow_md()
                    .flex()
                    .items_center()
                    .justify_center()
                    .cursor_pointer()
                    .hover(|s| s.bg(surface.chat_list_hover))
                    .tooltip(move |window, cx| Tooltip::new(tooltip_name.clone()).build(window, cx))
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(move |this, _, window, cx| {
                            cx.stop_propagation();
                            this.chat_context_menu = None;
                            this.select_chat(bot_jid.clone(), window, cx);
                        }),
                    )
                    .child(avatar_node)
                    .children((bot.kind == "muse" && has_pending_approval).then(|| {
                        let sidebar_base = wabot_core::theme::color::blend_over(
                            surface.chat_sidebar_background,
                            Hsla { a: 1.0, ..surface.window_fill },
                            surface.chat_sidebar_background.a,
                        );
                        let dot_bg = wabot_core::theme::color::ensure_min_contrast(
                            wabot_core::theme::color::ensure_min_contrast(theme.destructive, surface.popover, 3.0),
                            sidebar_base,
                            3.0,
                        );
                        div()
                            .absolute()
                            .top(px(1.0))
                            .right(px(1.0))
                            .size(px(10.0))
                            .rounded_full()
                            .bg(dot_bg)
                            .border_1()
                            .border_color(surface.popover)
                    }))
                    .into_any_element()
            }));
        Some(stack.into_any_element())
    }

    /// Heading of a community in the chat list: the chevron folds its groups,
    /// the rest opens the community sheet. As tall as a chat, for `uniform_list`.
    fn render_community_heading(
        jid: &str,
        name: &str,
        unread: u32,
        collapsed: bool,
        cx: &Context<Self>,
    ) -> AnyElement {
        let theme = *cx.app_theme();
        let surface = cx.surface();
        let radius = px(cx.shape().radius_row);
        let (fold_id, open_id) = (jid.to_string(), jid.to_string());
        h_flex()
            .id(SharedString::from(format!("community-{jid}")))
            .w_full()
            .h(px(72.0))
            .px_3()
            .gap_2()
            .items_center()
            .child(
                div()
                    .id(SharedString::from(format!("community-fold-{jid}")))
                    .cursor_pointer()
                    .p_1p5()
                    .flex_shrink_0()
                    .rounded(px(cx.shape().radius_button))
                    .hover(|s| s.bg(surface.chat_list_hover))
                    .tooltip(move |window, cx| {
                        Tooltip::new(if collapsed { "Show groups" } else { "Hide groups" }).build(window, cx)
                    })
                    .child(
                        svg()
                            .data(if collapsed { CHEVRON_RIGHT_SVG } else { CHEVRON_DOWN_SVG })
                            .size(px(16.0))
                            .text_color(theme.muted_foreground),
                    )
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(move |this, _, _, cx| this.toggle_community(&fold_id, cx)),
                    ),
            )
            .child(
                h_flex()
                    .id(SharedString::from(format!("community-open-{jid}")))
                    .cursor_pointer()
                    .flex_1()
                    .min_w_0()
                    .px_2()
                    .py_2()
                    .gap_2()
                    .items_center()
                    .rounded(radius)
                    .hover(|s| s.bg(surface.chat_list_hover))
                    .tooltip(|window, cx| Tooltip::new("Community info").build(window, cx))
                    .child(svg().data(NETWORK_SVG).size(px(16.0)).flex_shrink_0().text_color(theme.primary))
                    .child(
                        div()
                            .flex_1()
                            .min_w_0()
                            .truncate()
                            .text_sm()
                            .font_weight(FontWeight::BOLD)
                            .text_color(theme.foreground)
                            .child(name.to_string()),
                    )
                    .children((collapsed && unread > 0).then(|| {
                        let design = cx.design_system();
                        wabot_ui::components::chat_shared::unread_badge(
                            unread,
                            UNREAD_BADGE_SIZE,
                            design.chat.accent(&theme),
                            design.chat.unread_badge_fg(&theme),
                        )
                    }))
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(move |this, _, _, cx| this.open_community(open_id.clone(), cx)),
                    ),
            )
            .into_any_element()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn bot_shortcuts_only_show_existing_chats_outside_select_mode() {
        let bots = vec![
            BotShortcut { jid: "1@bot".into(), kind: "muse".into(), name: "Muse".into(), has_chat: true, ..Default::default() },
            BotShortcut { jid: "2@bot".into(), kind: "meta_ai".into(), name: "Meta AI".into(), has_chat: false, ..Default::default() },
        ];
        let shown = visible_bot_shortcuts(&bots, false);
        assert_eq!(shown.len(), 1);
        assert_eq!(shown[0].kind, "muse");
        assert!(visible_bot_shortcuts(&bots, true).is_empty());
    }
}

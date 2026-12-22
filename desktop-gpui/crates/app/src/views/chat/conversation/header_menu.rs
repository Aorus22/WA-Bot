use crate::theme::surface::SurfaceExt;
use crate::views::chat::*;

impl ChatView {
    /// True when no drawer is docked at the window's right edge, so the window
    /// controls sit over the conversation header and it must leave them room.
    pub(crate) fn controls_over_conversation(&self) -> bool {
        !(self.is_info_sheet_open
            || self.info_sheet_closing
            || self.is_starred_sheet_open
            || self.starred_sheet_closing
            || self.viewed_by_message.is_some()
            || self.viewed_by_closing
            || self.is_search_sheet_open
            || self.search_sheet_closing)
    }

    /// Open a header dropdown just below the button that was pressed.
    pub(crate) fn open_header_menu(&mut self, kind: HeaderMenuKind, position: Point<Pixels>, cx: &mut Context<Self>) {
        // Pressing the same button again closes it. The menu's own "click outside"
        // handler already closed it for this very click, so look at that too.
        let just_dismissed = self
            .header_menu_dismissed
            .take()
            .is_some_and(|(k, at)| k == kind && at.elapsed() < std::time::Duration::from_millis(100));
        if just_dismissed {
            self.header_menu = None;
        } else if self.header_menu.as_ref().is_some_and(|m| m.kind == kind) {
            self.header_menu = None;
        } else {
            self.header_menu = Some(HeaderMenu { kind, position, show_mute: false, confirm_exit: false });
        }
        cx.notify();
    }

    /// Dropdowns of the header buttons: call choice, the conversation's
    /// three-dot menu and the chat list's three-dot menu.
    pub(crate) fn render_header_menu(&mut self, window: &mut Window, cx: &mut Context<Self>) -> Option<impl IntoElement> {
        let menu_state = self.header_menu.clone()?;
        let theme = *cx.app_theme();
        let shape = cx.shape();
        let surface = cx.surface();
        let border_color = surface.border;
        let primary_color = theme.primary;
        let text_color = theme.foreground;
        let muted_text = theme.muted_foreground;
        let hover_bg = surface.menu_hover;
        let danger: Hsla = rgb(0xef4444).into();
        macro_rules! styled_menu_row {
            ($($args:tt)*) => {
                menu_row($($args)*)
                    .when(shape.styled, |row| row.px_3().py_1p5().rounded(px(shape.radius_menu_item)).overflow_hidden())
            };
        }

        let chat: Option<Chat> = self.selected_chat_id.as_ref().and_then(|id| {
            cx.has_global::<ChatStore>()
                .then(|| ChatStore::global(cx).chats.iter().find(|c| c.id == *id).cloned())
                .flatten()
        });

        let mut menu = menu_surface(252.0, cx)
            .when(shape.styled && !shape.winui, |menu| menu.shadow_sm())
                .when(shape.winui, |menu| menu.shadow(crate::theme::shape::flyout_shadow()));

        match menu_state.kind {
            HeaderMenuKind::Call => {
                menu = menu
                    .child(
                        styled_menu_row!(window, cx, "hm-voice", PHONE_SVG, "Voice call", muted_text, text_color, hover_bg)
                            .on_mouse_down(MouseButton::Left, cx.listener(|this, _, _, cx| {
                                cx.stop_propagation();
                                this.header_menu = None;
                                this.start_call(false, cx);
                            })),
                    )
                    .child(
                        styled_menu_row!(window, cx, "hm-video", VIDEO_SVG, "Video call", muted_text, text_color, hover_bg)
                            .on_mouse_down(MouseButton::Left, cx.listener(|this, _, _, cx| {
                                cx.stop_propagation();
                                this.header_menu = None;
                                this.start_call(true, cx);
                            })),
                    );
            }
            HeaderMenuKind::Chat => {
                let chat = chat?;
                let chat_id = chat.id.clone();
                let is_group = chat.is_group;
                let muted = !matches!(chat.mute_mode.as_str(), "" | "off");

                let can_add =
                    self.group_info.as_ref().is_some_and(|group| group.jid == chat_id && can_add_members(group));
                if can_add {
                    let cid = chat_id.clone();
                    menu = menu.child(
                        styled_menu_row!(window, cx, "hm-add", PLUS_SVG, "Add member", muted_text, text_color, hover_bg)
                            .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                                cx.stop_propagation();
                                this.open_add_members(cid.clone(), cx);
                            })),
                    );
                }
                menu = menu
                    .child(
                        styled_menu_row!(
                            window,
                            cx,
                            "hm-info",
                            USER_SVG,
                            if is_group { "Group info" } else { "Contact info" },
                            muted_text,
                            text_color,
                            hover_bg,
                        )
                        .on_mouse_down(MouseButton::Left, cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.header_menu = None;
                            if !this.is_info_sheet_open || this.info_sheet_closing {
                                this.toggle_info_sheet(cx);
                            }
                        })),
                    )
                    .child(
                        styled_menu_row!(window, cx, "hm-search", SEARCH_SVG, "Search", muted_text, text_color, hover_bg)
                            .on_mouse_down(MouseButton::Left, cx.listener(|this, _, window, cx| {
                                cx.stop_propagation();
                                this.header_menu = None;
                                this.toggle_search_sheet(window, cx);
                            })),
                    )
                    .child(
                        styled_menu_row!(window, cx, "hm-select", CHECK_SVG, "Select messages", muted_text, text_color, hover_bg)
                            .on_mouse_down(MouseButton::Left, cx.listener(|this, _, _, cx| {
                                cx.stop_propagation();
                                this.enter_select_mode(None, cx);
                            })),
                    );

                // Mute notifications (durations expand inline) / Unmute
                if muted {
                    let cid = chat_id.clone();
                    menu = menu.child(
                        styled_menu_row!(window, cx, "hm-unmute", VOLUME_X_SVG, "Unmute notifications", muted_text, text_color, hover_bg)
                            .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                                cx.stop_propagation();
                                this.set_mute(cid.clone(), "off".to_string(), cx);
                                this.header_menu = None;
                                cx.notify();
                            })),
                    );
                } else {
                    menu = menu.child(
                        styled_menu_row!(window, cx, "hm-mute", VOLUME_X_SVG, "Mute notifications", muted_text, text_color, hover_bg)
                            .child(div().flex_1())
                            .child(svg().data(CHEVRON_RIGHT_SVG).size(px(13.0)).text_color(muted_text))
                            .on_mouse_down(MouseButton::Left, cx.listener(|this, _, _, cx| {
                                cx.stop_propagation();
                                if let Some(m) = this.header_menu.as_mut() {
                                    m.show_mute = !m.show_mute;
                                    cx.notify();
                                }
                            })),
                    );
                    if menu_state.show_mute {
                        for (id, label, mode) in [
                            ("hm-mute-8h", "8 hours", "8h"),
                            ("hm-mute-1w", "1 week", "1w"),
                            ("hm-mute-all", "Always", "forever"),
                        ] {
                            let cid = chat_id.clone();
                            menu = menu.child(
                                with_hover_fade(
                                    h_flex()
                                        .id(id)
                                        .cursor_pointer()
                                        .pl_12()
                                        .pr_5()
                                        .py_2()
                                        .when(shape.styled, |row| row.pr_3().py_1p5().rounded(px(shape.radius_menu_item)).overflow_hidden())
                                        .items_center(),
                                    id,
                                    hover_bg,
                                    px(shape.radius_menu_item),
                                    window,
                                    cx,
                                )
                                    .child(div().text_xs().font_weight(FontWeight::MEDIUM).text_color(text_color).child(label))
                                    .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                                        cx.stop_propagation();
                                        this.set_mute(cid.clone(), mode.to_string(), cx);
                                        this.header_menu = None;
                                        cx.notify();
                                    })),
                            );
                        }
                    }
                }

                menu = menu.child(
                    styled_menu_row!(window, cx, "hm-disappearing", HOURGLASS_SVG, "Disappearing messages", muted_text, text_color, hover_bg)
                        .on_mouse_down(MouseButton::Left, cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            this.header_menu = None;
                            if !this.is_info_sheet_open || this.info_sheet_closing {
                                this.toggle_info_sheet(cx);
                            }
                        })),
                );

                {
                    let (cid, name) = (chat_id.clone(), chat.name.clone());
                    menu = menu
                        .child(
                            styled_menu_row!(window, cx, "hm-export", DOWNLOAD_SVG, "Export chat", muted_text, text_color, hover_bg)
                                .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                                    cx.stop_propagation();
                                    this.export_chat(cid.clone(), name.clone(), cx);
                                })),
                        )
                        .child(
                            styled_menu_row!(window, cx, "hm-close", X_SVG, "Close chat", muted_text, text_color, hover_bg)
                                .on_mouse_down(MouseButton::Left, cx.listener(|this, _, _, cx| {
                                    cx.stop_propagation();
                                    this.header_menu = None;
                                    this.back_to_list(cx);
                                })),
                        );
                }

                // The announcement group is left together with its community.
                if is_group && !chat.is_announcement {
                    let cid = chat_id.clone();
                    let confirming = menu_state.confirm_exit;
                    menu = menu.child(menu_separator(border_color)).child(
                        styled_menu_row!(
                            window,
                            cx,
                            "hm-exit",
                            USER_MINUS_SVG,
                            if confirming { "Click again to exit group" } else { "Exit group" },
                            danger,
                            danger,
                            hover_bg,
                        )
                        .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                            cx.stop_propagation();
                            let armed = this.header_menu.as_ref().is_some_and(|m| m.confirm_exit);
                            if armed {
                                this.leave_group_action(cid.clone(), cx);
                                this.header_menu = None;
                            } else if let Some(m) = this.header_menu.as_mut() {
                                m.confirm_exit = true;
                            }
                            cx.notify();
                        })),
                    );
                }
            }
            HeaderMenuKind::Sidebar => {
                menu = menu
                    .child(
                        styled_menu_row!(window, cx, "sm-new-group", USERS_SVG, "New group", muted_text, text_color, hover_bg)
                            .on_mouse_down(MouseButton::Left, cx.listener(|this, _, window, cx| {
                                cx.stop_propagation();
                                this.open_new_group(None, window, cx);
                            })),
                    )
                    .child(
                        styled_menu_row!(window, cx, "sm-new-community", NETWORK_SVG, "New community", muted_text, text_color, hover_bg)
                            .on_mouse_down(MouseButton::Left, cx.listener(|this, _, window, cx| {
                                cx.stop_propagation();
                                this.open_new_community(window, cx);
                            })),
                    )
                    .child(
                        styled_menu_row!(window, cx, "sm-join", LINK_SVG, "Join group via link", muted_text, text_color, hover_bg)
                            .on_mouse_down(MouseButton::Left, cx.listener(|this, _, window, cx| {
                                cx.stop_propagation();
                                this.header_menu = None;
                                this.is_join_group_open = true;
                                if let Some(field) = this.join_link_field.clone() {
                                    field.focus(window, cx);
                                }
                                cx.notify();
                            })),
                    )
                    .child(
                        styled_menu_row!(window, cx, "sm-starred", STAR_SVG, "Starred messages", muted_text, text_color, hover_bg)
                            .on_mouse_down(MouseButton::Left, cx.listener(|this, _, _, cx| {
                                cx.stop_propagation();
                                this.header_menu = None;
                                this.toggle_starred_sheet(cx);
                            })),
                    )
                    .child(
                        styled_menu_row!(window, cx, "sm-select", CHECK_SVG, "Select chats", muted_text, text_color, hover_bg)
                            .on_mouse_down(MouseButton::Left, cx.listener(|this, _, _, cx| {
                                cx.stop_propagation();
                                this.enter_chat_select_mode(cx);
                            })),
                    )
                    .child(
                        styled_menu_row!(window, cx, "sm-read-all", CHECK_CHECK_SVG, "Mark all as read", primary_color, text_color, hover_bg)
                            .on_mouse_down(MouseButton::Left, cx.listener(|this, _, _, cx| {
                                cx.stop_propagation();
                                this.mark_all_read(cx);
                            })),
                    )
                    .child(menu_separator(border_color))
                    .child(
                        styled_menu_row!(window, cx, "sm-logout", ARROW_LEFT_SVG, "Log out", danger, danger, hover_bg)
                            .on_mouse_down(MouseButton::Left, cx.listener(|this, _, window, cx| {
                                cx.stop_propagation();
                                this.open_logout(window, cx);
                            })),
                    );
            }
        }

        let entity = cx.entity().downgrade();
        Some(crate::components::overlay::positioned_overlay_layer(
            "header-menu-backdrop",
            crate::components::overlay::CONTEXT_MENU_PRIORITY,
            Anchor::TopRight,
            menu_state.position,
            px(8.0),
            move |_, cx| {
                let _ = entity.update(cx, |this, cx| {
                    if let Some(open) = this.header_menu.take() {
                        this.header_menu_dismissed = Some((open.kind, std::time::Instant::now()));
                    }
                    cx.notify();
                });
            },
            menu.with_animation(
                "header-menu-in",
                Animation::new(std::time::Duration::from_millis(140))
                    .with_easing(|d| 1.0 - (1.0 - d).powi(5)),
                move |el, delta| el.opacity(delta),
            ),
        ))
    }
}

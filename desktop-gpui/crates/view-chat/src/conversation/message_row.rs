use crate::*;

impl ChatView {
    /// One row of the message list: optional day separator, the message body and its entrance animation.
    /// Also triggers loading older/newer pages when the row index nears either end.
    pub(crate) fn render_message_row(
        this: &mut ChatView,
        index: usize,
        window: &mut Window,
        cx: &mut Context<ChatView>,
        list_top_inset: f32,
        list_width: f32,
    ) -> AnyElement {
        let theme = *cx.app_theme();
        let muted_text = theme.muted_foreground;
        let _text_color = theme.foreground;

        let is_group_chat = this.selected_chat_id.as_ref().map(|cid| {
            cid.ends_with("@g.us") || if cx.has_global::<ChatStore>() {
                ChatStore::global(cx).chats.iter().find(|c| c.id == *cid).map(|c| c.is_group).unwrap_or(false)
            } else {
                false
            }
        }).unwrap_or(false);

        // Auto-load older/newer pages near either edge, except while the user is
        // actively dragging the scrollbar thumb (wait until release). Read the
        // scrollbar handle's own flag because GPUI holds a mutable `RefCell`
        // borrow on `ListState` while running this item renderer.
        let is_dragging_scrollbar = this.messages_scrollbar.is_dragging();
        if !is_dragging_scrollbar && !this.is_loading_messages {
            if index <= 2 && this.has_more && !this.is_loading_more {
                this.load_older_messages(cx);
            }
            if index + 3 >= this.cached_render_messages.len()
                && this.has_more_next
                && !this.is_loading_newer
            {
                this.load_newer_messages(cx);
            }
        }

        let body: AnyElement = if index == 0 {
            let first_label = this
                .date_label_at(1)
                .unwrap_or_else(|| "TODAY".to_string());
            h_flex()
                .w_full()
                .justify_center()
                .py_3()
                .when(list_top_inset > 0.0, |el| el.pt(px(list_top_inset + 12.0)))
                .child(Self::day_pill(
                    first_label,
                    theme.muted.opacity(0.4),
                    rgba(0x00000000).into(),
                    muted_text,
                ))
                .into_any_element()
        } else {
            Self::render_message_bubble(this, index, window, cx, is_group_chat, list_width)
        };

        // Day separator: shown above the first message of
        // each day, like the web's date pill.
        let day_separator: Option<AnyElement> = if index > 1 {
            let current = this
                .cached_render_messages
                .get(index - 1)
                .map(|m| MessageBubbleHelper::day_index(m.msg.timestamp));
            let previous = this
                .cached_render_messages
                .get(index - 2)
                .map(|m| MessageBubbleHelper::day_index(m.msg.timestamp));
            match (current, previous) {
                (Some(cur), Some(prev)) if cur != prev => this
                    .date_label_at(index)
                    .map(|label| {
                        h_flex()
                            .w_full()
                            .justify_center()
                            .py_3()
                            .child(Self::day_pill(
                                label,
                                theme.muted.opacity(0.4),
                                rgba(0x00000000).into(),
                                muted_text,
                            ))
                            .into_any_element()
                    }),
                _ => None,
            }
        } else {
            None
        };

        let row = v_flex()
            .w_full()
            .relative()
            .children(day_separator)
            .child(body);

        // Select mode: tick circle on the left, and the whole row toggles.
        let row = match index
            .checked_sub(1)
            .and_then(|i| this.cached_render_messages.get(i))
            .map(|m| m.msg.id.clone())
            .filter(|_| this.select_mode)
        {
            Some(id) => {
                let ticked = this.selected_messages.contains(&id);
                let toggle_id = id.clone();
                div()
                    .relative()
                    .w_full()
                    .pl(px(44.0))
                    .bg(if ticked { theme.primary.opacity(0.14) } else { rgba(0x00000000).into() })
                    .child(row)
                    .child(
                        div()
                            .absolute()
                            .left(px(14.0))
                            .top_0()
                            .bottom_0()
                            .flex()
                            .items_center()
                            .child(
                                div()
                                    .w(px(20.0))
                                    .h(px(20.0))
                                    .rounded_full()
                                    .border_1()
                                    .border_color(theme.primary)
                                    .bg(if ticked { theme.primary } else { rgba(0x00000000).into() })
                                    .flex()
                                    .items_center()
                                    .justify_center()
                                    .children(ticked.then(|| svg().data(CHECK_SVG).size(px(12.0)).text_color(rgb(0xffffff)))),
                            ),
                    )
                    .child(
                        div()
                            .absolute()
                            .inset_0()
                            .cursor_pointer()
                            .block_mouse_except_scroll()
                            .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                                this.toggle_select(&toggle_id, cx);
                            })),
                    )
            }
            None => row,
        };

        let fresh_key = index
            .checked_sub(1)
            .and_then(|i| this.cached_render_messages.get(i))
            .and_then(|m| this.fresh_arrival_key(&m.msg.id));
        match fresh_key {
            Some(anim_key) => wabot_ui::components::motion::bubble_in(
                row,
                (ElementId::from("msg-in"), anim_key),
                MSG_ENTER_MS,
                MSG_ENTER_RISE_PX,
            )
            .into_any_element(),
            None => row.into_any_element(),
        }
    }
}

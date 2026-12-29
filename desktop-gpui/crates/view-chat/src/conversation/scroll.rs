use gpui_component::theme::Colorize as _;
use wabot_ui::components::ui::scroll_area::ScrollbarHandle;
use crate::*;

/// Fixed virtual height per row used to compute a stable scrollbar thumb size
/// that does not grow and shrink as GPUI lazily measures mixed text and media rows.
const VIRTUAL_ROW_PX: f32 = 64.0;

/// Index-proportional scrollbar handle over .
///
/// Keeps a fixed virtual content height () so the
/// thumb never grows or shrinks as mixed text/media rows are lazily measured,
/// and locks the thumb directly to the pointer offset while dragging so it
/// never detaches from the cursor.
#[derive(Clone)]
pub(crate) struct StableListScrollbar {
    list: ListState,
    dragging: std::rc::Rc<std::cell::Cell<bool>>,
    drag_offset: std::rc::Rc<std::cell::Cell<Option<Point<Pixels>>>>,
}

impl StableListScrollbar {
    pub(crate) fn new(list: ListState) -> Self {
        Self {
            list,
            dragging: std::rc::Rc::new(std::cell::Cell::new(false)),
            drag_offset: std::rc::Rc::new(std::cell::Cell::new(None)),
        }
    }

    /// Reads the scrollbar's own drag flag without borrowing `ListState`'s
    /// internal `RefCell` (safe inside `gpui::list` item render callbacks).
    pub(crate) fn is_dragging(&self) -> bool {
        self.dragging.get()
    }
}

impl ScrollbarHandle for StableListScrollbar {
    fn viewport_bounds(&self) -> Bounds<Pixels> {
        self.list.viewport_bounds()
    }

    fn content_size(&self) -> Size<Pixels> {
        let vp = self.list.viewport_bounds().size;
        let count = self.list.item_count();
        let real_max = f32::from(self.list.max_offset_for_scrollbar().y);
        if real_max <= 0.0 || count <= 1 {
            return vp;
        }
        let virtual_h = (count as f32 * VIRTUAL_ROW_PX).max(f32::from(vp.height) + 1.0);
        size(vp.width, px(virtual_h))
    }

    fn offset(&self) -> Point<Pixels> {
        if self.dragging.get() {
            if let Some(drag_off) = self.drag_offset.get() {
                return drag_off;
            }
        }
        let vp = self.list.viewport_bounds();
        let vp_h = f32::from(vp.size.height);
        let virtual_max = (f32::from(self.content_size().height) - vp_h).max(0.0);
        let count = self.list.item_count();
        if virtual_max <= 0.0 || count <= 1 {
            return Point::default();
        }
        let last_visible = self
            .list
            .bounds_for_item(count - 1)
            .is_some_and(|b| b.bottom() <= vp.bottom() + px(2.0));
        if self.list.is_following_tail() || last_visible {
            return point(px(0.0), px(-virtual_max));
        }

        let top = self.list.logical_scroll_top();
        let sub = self
            .list
            .bounds_for_item(top.item_ix)
            .map(|b| {
                let h = f32::from(b.size.height);
                if h > 0.0 {
                    (f32::from(top.offset_in_item) / h).clamp(0.0, 1.0)
                } else {
                    0.0
                }
            })
            .unwrap_or(0.0);
        let cur_ix = top.item_ix as f32 + sub;
        let denom = (count.saturating_sub(1).max(1)) as f32;
        let progress = (cur_ix / denom).clamp(0.0, 0.99);
        point(px(0.0), px(-progress * virtual_max))
    }

    fn set_offset(&self, offset: Point<Pixels>) {
        let vp_h = f32::from(self.list.viewport_bounds().size.height);
        let virtual_max = (f32::from(self.content_size().height) - vp_h).max(0.0);
        let count = self.list.item_count();
        if virtual_max <= 0.0 || count <= 1 {
            return;
        }
        let clamped_y = f32::from(offset.y).clamp(-virtual_max, 0.0);
        if self.dragging.get() {
            self.drag_offset.set(Some(point(px(0.0), px(clamped_y))));
        }
        let progress = (-clamped_y / virtual_max).clamp(0.0, 1.0);
        let max_ix = count.saturating_sub(1);
        let target_f = progress * (max_ix as f32);
        let item_ix = (target_f.floor() as usize).min(max_ix);
        let frac = (target_f - target_f.floor()).clamp(0.0, 1.0);
        let row_h = self
            .list
            .bounds_for_item(item_ix)
            .map(|b| f32::from(b.size.height))
            .filter(|h| *h > 0.0)
            .unwrap_or(VIRTUAL_ROW_PX);
        self.list.scroll_to(ListOffset {
            item_ix,
            offset_in_item: px(frac * row_h),
        });
    }

    fn start_drag(&self) {
        self.dragging.set(true);
        self.list.scrollbar_drag_started();
    }

    fn end_drag(&self) {
        self.dragging.set(false);
        self.drag_offset.set(None);
        self.list.scrollbar_drag_ended();
    }
}

/// Alpha-composite `fg` over opaque `bg` in RGB so translucent overlays keep
/// their appearance over empty space without letting message text bleed through.
fn composite_over(fg: Hsla, bg: Hsla) -> Hsla {
    let f = fg.to_rgb();
    let b = bg.to_rgb();
    let a = f.a.clamp(0.0, 1.0);
    Hsla::from(gpui::Rgba {
        r: f.r * a + b.r * (1.0 - a),
        g: f.g * a + b.g * (1.0 - a),
        b: f.b * a + b.b * (1.0 - a),
        a: 1.0,
    })
}

/// Pick opaque background and border colors for the floating sticky date pill
/// across every design (Tahoe, Default, GTK, WinUI; light and dark).
/// - Tahoe keeps its glass-tinted opaque `window_fill` + `card_stroke`.
/// - Other designs blend `muted.opacity(0.4)` over the really visible
///   background (`pane_bg` if opaque, else `window_fill`) so the pill looks
///   identical over empty space while never letting scrolled text bleed through.
pub(crate) fn sticky_day_pill_colors(
    is_tahoe: bool,
    pane_bg: Hsla,
    window_fill: Hsla,
    foreground: Hsla,
    muted: Hsla,
    card_stroke: Hsla,
) -> (Hsla, Hsla) {
    let mut base = if pane_bg.a >= 0.99 { pane_bg } else { window_fill };
    base.a = 1.0;
    if is_tahoe {
        let mut ink = foreground;
        ink.a = 1.0;
        let dark = base.l < 0.5;
        let tinted = base.mix_oklab(ink, if dark { 0.92 } else { 0.96 });
        (tinted, card_stroke)
    } else {
        (composite_over(muted.opacity(0.4), base), rgba(0x00000000).into())
    }
}

impl ChatView {
    /// Centered date pill, shared by the in-flow day separators and the
    /// sticky header at the top of the message list.
    pub(crate) fn day_pill(label: String, bg: Hsla, border_color: Hsla, text: Hsla) -> AnyElement {
        // The original small pill. Digits have one width ("tnum"), so
        // "16 OCTOBER 2026" and "18 OCTOBER 2026" come out the same size.
        div()
            .px_3()
            .py_1()
            .rounded_full()
            .bg(bg)
            .border_1()
            .border_color(border_color)
            .text_xs()
            .font_weight(FontWeight::MEDIUM)
            .font_features(FontFeatures(std::sync::Arc::new(vec![("tnum".to_string(), 1)])))
            .text_color(text)
            .child(label)
            .into_any_element()
    }

    /// Date label of the message at `index` in the cached list (clamped).
    pub(crate) fn date_label_at(&self, index: usize) -> Option<String> {
        let len = self.cached_render_messages.len();
        if len == 0 {
            return None;
        }
        let msg_idx = index.saturating_sub(1).min(len - 1);
        self.cached_render_messages
            .get(msg_idx)
            .map(|m| MessageBubbleHelper::format_date_label(m.msg.timestamp).to_uppercase())
    }

    /// Label for the floating day header — the web's `sticky top-0` date pill:
    /// the day group occupying the top of the message list. `None` while that
    /// group's own in-flow pill is still on screen (it *is* the header), and
    /// while the next group's pill has scrolled up to take its place.
    pub(crate) fn sticky_day_label(&self, sticky_top: f32) -> Option<String> {
        let len = self.cached_render_messages.len();
        if len == 0 {
            return None;
        }
        let state = &self.messages_list_state;
        let msg_idx = state
            .logical_scroll_top()
            .item_ix
            .saturating_sub(1)
            .min(len - 1);

        let timestamps: Vec<i64> = self
            .cached_render_messages
            .iter()
            .map(|m| m.msg.timestamp)
            .collect();

        // The in-flow pill for this day is still visible → the real pill wins.
        // Unknown (no layout yet) counts as "not above" so the header never
        // doubles up with the pill it mirrors.
        let pill_ix = MessageBubbleHelper::day_group_pill_index(&timestamps, msg_idx);
        let pill_above = if sticky_top > 16.0 {
            state
                .bounds_for_item(pill_ix)
                .map(|b| b.top() <= state.viewport_bounds().top() + px(sticky_top))
                .unwrap_or_else(|| state.item_is_above_viewport(pill_ix).unwrap_or(false))
        } else {
            state.item_is_above_viewport(pill_ix).unwrap_or(false)
        };
        if !pill_above {
            return None;
        }

        // The next day's pill has reached the top → it takes over from here.
        if let Some(next_ix) = MessageBubbleHelper::next_day_group_pill_index(&timestamps, msg_idx) {
            if let Some(bounds) = state.bounds_for_item(next_ix) {
                // Header inset (`sticky_top`) plus the pill's own height (~24px).
                if bounds.top() <= state.viewport_bounds().top() + px(sticky_top + 24.0) {
                    return None;
                }
            }
        }

        self.cached_render_messages
            .get(msg_idx)
            .map(|m| MessageBubbleHelper::format_date_label(m.msg.timestamp).to_uppercase())
    }

    /// Whether the user has scrolled up away from the newest messages. The
    /// list follows the tail while it sits at the bottom, so that is the signal.
    pub(crate) fn should_show_scroll_to_bottom(&self) -> bool {
        !self.cached_render_messages.is_empty()
            && (self.has_more_next || !self.messages_list_state.is_following_tail())
    }

    /// Keep tail-following disabled while viewing a historical window so
    /// reaching the bottom of the loaded slice does not re-engage snapping
    /// and cascade `load_newer_messages`. Re-enable it once back at the live end.
    pub(crate) fn sync_message_follow_mode(&self) {
        if self.has_more_next {
            self.messages_list_state.set_follow_mode(FollowMode::Normal);
        } else if self.messages_list_state.is_scrolled_to_end() == Some(true)
            && !self.messages_list_state.is_following_tail()
        {
            self.messages_list_state.set_follow_mode(FollowMode::Tail);
        }
    }

    /// Scroll to the newest messages at the bottom.
    pub(crate) fn scroll_to_bottom(&mut self, cx: &mut Context<Self>) {
        if self.has_more_next {
            if let Some(chat_id) = self.selected_chat_id.clone() {
                self.load_messages(&chat_id, cx);
            }
        } else {
            self.messages_list_state.set_follow_mode(FollowMode::Tail);
        }
        self.messages_list_state.scroll_to_end();
        cx.notify();
    }


    /// PageUp/PageDown/Home/End scroll the conversation. Returns whether the
    /// key was consumed.
    ///
    /// They act while the composer or nothing in particular has focus; any
    /// other text field keeps them for its caret. In the composer Home/End stay
    /// caret keys once there is a draft to move through.
    pub(crate) fn handle_scroll_key(&mut self, key: &str, window: &mut Window, cx: &mut Context<Self>) -> bool {
        if !matches!(key, "pageup" | "pagedown" | "home" | "end")
            || self.cached_render_messages.is_empty()
            || self.preview_image_url.is_some()
            || !cx
                .try_global::<wabot_core::router::Router>()
                .is_some_and(|router| router.current_route.is_active("/chat"))
        {
            return false;
        }
        let composer_focused = self
            .compose_textarea
            .as_ref()
            .is_some_and(|textarea| textarea.read(cx).focus_handle(cx).is_focused(window));
        if !composer_focused && window.focused(cx).is_some() {
            return false;
        }
        if composer_focused && matches!(key, "home" | "end") && !self.compose_text.is_empty() {
            return false;
        }

        let state = &self.messages_list_state;
        match key {
            // A little less than a screen, so a line of context carries over.
            "pageup" => state.scroll_by(-state.viewport_bounds().size.height * 0.9),
            "pagedown" => state.scroll_by(state.viewport_bounds().size.height * 0.9),
            "home" => state.scroll_to(ListOffset { item_ix: 0, offset_in_item: px(0.) }),
            _ => self.scroll_to_bottom(cx),
        }
        cx.notify();
        true
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn sticky_day_pill_is_opaque_in_tahoe_and_keeps_other_designs() {
        let pane_opaque = Hsla::from(rgb(0x1f2c34));
        let pane_clear = pane_opaque.opacity(0.0);
        let win_dark = Hsla::from(rgb(0x162026));
        let win_light = Hsla::from(rgb(0xf3f3f3));
        let fg_dark = Hsla::from(rgb(0xffffff));
        let fg_light = Hsla::from(rgb(0x101010));
        let muted_dark = Hsla::from(rgb(0x223038));
        let muted_light = Hsla::from(rgb(0xe0e0e0));
        let stroke = fg_dark.opacity(0.14);

        // Tahoe stays opaque with card_stroke.
        let (tahoe_bg, tahoe_border) =
            sticky_day_pill_colors(true, pane_clear, win_dark, fg_dark, muted_dark, stroke);
        assert!(tahoe_bg.a >= 0.99, "Tahoe sticky date pill must be opaque");
        assert_eq!(tahoe_border, stroke);

        // Default / GTK / WinUI dark: opaque blend over opaque pane_bg.
        let (dark_bg, dark_border) =
            sticky_day_pill_colors(false, pane_opaque, win_dark, fg_dark, muted_dark, stroke);
        assert!(dark_bg.a >= 0.99, "dark sticky date pill must be opaque");
        assert_eq!(dark_border, Hsla::from(rgba(0x00000000)));
        assert_eq!(dark_bg, composite_over(muted_dark.opacity(0.4), pane_opaque));

        // Transparent pane_bg falls back to window_fill.
        let (fallback_bg, _) =
            sticky_day_pill_colors(false, pane_clear, win_dark, fg_dark, muted_dark, stroke);
        assert!(fallback_bg.a >= 0.99);
        assert_eq!(fallback_bg, composite_over(muted_dark.opacity(0.4), win_dark));

        // Light mode with translucent window_fill still produces a fully opaque pill.
        let (light_bg, _) =
            sticky_day_pill_colors(false, win_light.opacity(0.8), win_light.opacity(0.8), fg_light, muted_light, stroke);
        assert!(light_bg.a >= 0.99, "light sticky date pill must be opaque");
        assert_eq!(light_bg, composite_over(muted_light.opacity(0.4), win_light));
    }
}

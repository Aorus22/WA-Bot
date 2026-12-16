use crate::theme::surface::SurfaceExt;
use crate::views::chat::*;

impl ChatView {
    /// Right-click menu for the text of a bubble: open or copy the link under
    /// the pointer, copy the selection. Raised by `MentionText` in place of
    /// the bubble's own menu.
    pub(crate) fn render_text_menu(
        &mut self,
        window: &mut Window,
        cx: &mut Context<Self>,
    ) -> Option<impl IntoElement> {
        let request = self.text_menu.clone()?;
        let theme = *cx.app_theme();
        let shape = cx.shape();
        let surface = cx.surface();
        let hover_bg = surface.menu_hover;
        macro_rules! styled_menu_row {
            ($($args:tt)*) => {
                menu_row($($args)*)
                    .when(shape.styled, |row| row.px_3().py_1p5().rounded(px(shape.radius_menu_item)).overflow_hidden())
            };
        }
        let (muted_text, text_color) = (theme.muted_foreground, theme.foreground);

        let mut card = menu_surface(208.0, cx)
            .when(shape.styled && !shape.winui, |menu| menu.shadow_sm())
                .when(shape.winui, |menu| menu.shadow(crate::theme::shape::flyout_shadow()));
        if let Some(url) = request.link.clone() {
            card = card
                .child(
                    styled_menu_row!(window, cx, "tm-open", EXTERNAL_LINK_SVG, "Open in browser", muted_text, text_color, hover_bg)
                        .on_mouse_down(MouseButton::Left, cx.listener({
                            let url = url.clone();
                            move |this, _, _, cx| {
                                cx.stop_propagation();
                                cx.open_url(&url);
                                this.text_menu = None;
                                cx.notify();
                            }
                        })),
                )
                .child(
                    styled_menu_row!(window, cx, "tm-copy-link", LINK_SVG, "Copy link", muted_text, text_color, hover_bg)
                        .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                            cx.stop_propagation();
                            cx.write_to_clipboard(ClipboardItem::new_string(url.clone()));
                            toast::success("Disalin ke clipboard", cx);
                            this.text_menu = None;
                            cx.notify();
                        })),
                );
        }
        if let Some(text) = request.selection.clone() {
            card = card.child(
                styled_menu_row!(window, cx, "tm-copy", COPY_SVG, "Copy", muted_text, text_color, hover_bg)
                    .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                        cx.stop_propagation();
                        cx.write_to_clipboard(ClipboardItem::new_string(text.clone()));
                        toast::success("Disalin ke clipboard", cx);
                        this.text_menu = None;
                        cx.notify();
                    })),
            );
        }

        let entity = cx.entity().downgrade();
        Some(crate::components::overlay::positioned_overlay_layer(
            "text-menu-backdrop",
            crate::components::overlay::CONTEXT_MENU_PRIORITY,
            Anchor::TopLeft,
            request.position,
            px(8.0),
            move |_, cx| {
                let _ = entity.update(cx, |this, cx| {
                    this.text_menu = None;
                    cx.notify();
                });
            },
            v_flex()
                .child(card)
                .with_animation(
                    "text-menu-in",
                    Animation::new(std::time::Duration::from_millis(140))
                        .with_easing(|d| 1.0 - (1.0 - d).powi(5)),
                    move |el, delta| el.opacity(delta),
                ),
        ))
    }
}

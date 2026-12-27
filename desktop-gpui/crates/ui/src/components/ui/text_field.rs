//! The app's text input.
//!
//! Every editable single-line field goes through [`TextField`], so each one
//! gets the same editing behaviour for free (selection, Ctrl+A, clipboard, IME,
//! cursor movement) instead of re-implementing it from raw key presses. Views
//! own a `TextField`, render it with [`TextField::element`] and learn about
//! edits through the event closure given to [`TextField::new`].

use gpui::prelude::FluentBuilder as _;
use gpui::*;
use gpui_component::input::{Input, InputEvent, InputState};
use gpui_component::h_flex;

use wabot_core::theme::manager::ActiveTokens;
use wabot_core::theme::shape::ShapeTokens;

#[derive(Clone, Debug, PartialEq, Eq)]
pub enum TextFieldEvent {
    /// The text changed; carries the new value.
    Change(String),
    /// Enter was pressed.
    Enter,
}

#[derive(Clone)]
pub struct TextField {
    state: Entity<InputState>,
    /// Tracks focus for the field shell so the Fluent accent line follows it.
    shell_focus: FocusHandle,
    input_focus: FocusHandle,
}

impl TextField {
    pub fn new<V: 'static>(
        placeholder: impl Into<SharedString>,
        window: &mut Window,
        cx: &mut Context<V>,
        on_event: impl Fn(&mut V, TextFieldEvent, &mut Window, &mut Context<V>) + 'static,
    ) -> Self {
        Self::build(placeholder.into(), false, window, cx, on_event)
    }

    /// A field whose text is hidden (API keys, passwords).
    pub fn secret<V: 'static>(
        placeholder: impl Into<SharedString>,
        window: &mut Window,
        cx: &mut Context<V>,
        on_event: impl Fn(&mut V, TextFieldEvent, &mut Window, &mut Context<V>) + 'static,
    ) -> Self {
        Self::build(placeholder.into(), true, window, cx, on_event)
    }

    fn build<V: 'static>(
        placeholder: SharedString,
        masked: bool,
        window: &mut Window,
        cx: &mut Context<V>,
        on_event: impl Fn(&mut V, TextFieldEvent, &mut Window, &mut Context<V>) + 'static,
    ) -> Self {
        let state = cx.new(|cx| InputState::new(window, cx).placeholder(placeholder).masked(masked));
        cx.subscribe_in(&state, window, move |view, state, event: &InputEvent, window, cx| {
            match event {
                InputEvent::Change => {
                    let value = state.read(cx).value().to_string();
                    on_event(view, TextFieldEvent::Change(value), window, cx);
                }
                InputEvent::PressEnter { .. } => on_event(view, TextFieldEvent::Enter, window, cx),
                _ => {}
            }
        })
        .detach();
        let input_focus = state.read(cx).focus_handle(cx);
        Self { state, shell_focus: cx.focus_handle(), input_focus }
    }

    pub fn value(&self, cx: &App) -> String {
        self.state.read(cx).value().to_string()
    }

    pub fn is_empty(&self, cx: &App) -> bool {
        self.state.read(cx).value().is_empty()
    }

    /// Replace the text; this also emits a `Change` event.
    pub fn set_value(&self, value: impl Into<SharedString>, window: &mut Window, cx: &mut App) {
        let value = value.into();
        self.state.update(cx, |state, cx| state.set_value(value, window, cx));
    }

    pub fn focus(&self, window: &mut Window, cx: &mut App) {
        self.state.update(cx, |state, cx| state.focus(window, cx));
    }

    /// The field, styled like the rest of the app: rounded, muted fill, an
    /// optional leading icon and a clear button while it has text.
    pub fn element(
        &self,
        theme: &ActiveTokens,
        shape: ShapeTokens,
        leading: Option<&'static [u8]>,
    ) -> Div {
        self.build_element(
            theme.foreground,
            theme.muted_foreground,
            theme.muted.opacity(0.5),
            theme.border.opacity(0.3),
            shape,
            leading,
            Some(theme.accent),
        )
    }

    /// The same field in explicit colours, for a surface the theme does not
    /// describe (the status viewer's always-dark backdrop).
    pub fn element_on(
        &self,
        text: Hsla,
        icon: Hsla,
        fill: Hsla,
        border: Hsla,
        shape: ShapeTokens,
        leading: Option<&'static [u8]>,
    ) -> Div {
        self.build_element(text, icon, fill, border, shape, leading, None)
    }

    fn build_element(
        &self,
        text: Hsla,
        icon: Hsla,
        fill: Hsla,
        border: Hsla,
        shape: ShapeTokens,
        leading: Option<&'static [u8]>,
        accent: Option<Hsla>,
    ) -> Div {
        let fluent = wabot_core::theme::design_system::DesignSystem::for_style(shape.style())
            .chrome
            .text_field_bottom_accent;
        let dark_text = text.l < 0.5;
        let (fill, border) = if fluent {
            // Fluent TextBox: raised fill with a 1px control stroke.
            // ControlFillColorDefault: white 70% on light, white 5.9% on dark.
            let fill = if dark_text { gpui::white().opacity(0.70) } else { gpui::white().opacity(0.0588) };
            (fill, if dark_text { gpui::black().opacity(0.0588) } else { gpui::white().opacity(0.0706) })
        } else if shape.styled {
            (text.opacity(0.10), text.opacity(0.0))
        } else {
            (fill, border)
        };
        let field = h_flex()
            .w_full()
            .items_center()
            .gap_2()
            .px_3()
            .rounded(px(shape.radius_field))
            .when(!shape.styled || fluent, |this| this.border_1().border_color(border))
            .bg(fill)
            .cursor_text();
        let content = field
            .when_some(leading, |el, icon_data| {
                el.child(svg().data(icon_data).size(px(14.0)).flex_shrink_0().text_color(icon))
            })
            .child(
                Input::new(&self.state)
                    .appearance(false)
                    .bordered(false)
                    .cleanable(true)
                    .flex_1()
                    .text_sm()
                    .text_color(text),
            );
        match accent.filter(|_| fluent) {
            // The 2px accent underline Fluent draws under a focused TextBox.
            Some(accent) => {
                let input_focus = self.input_focus.clone();
                // ControlFillColorInputActive: #1E1E1E at 70% on dark, white on light.
                let focused_fill = if dark_text { gpui::white() } else { Hsla::from(gpui::rgb(0x1e1e1e)).opacity(0.70) };
                div().w_full().child(
                    content
                        .id(("text-field", self.state.entity_id().as_u64()))
                        .track_focus(&self.shell_focus)
                        .in_focus(move |s| {
                            s.bg(focused_fill).shadow(vec![gpui::BoxShadow {
                                color: accent,
                                offset: gpui::point(px(0.0), px(-2.0)),
                                blur_radius: px(0.0),
                                spread_radius: px(0.0),
                                inset: true,
                            }])
                        })
                        .on_mouse_down(MouseButton::Left, move |_, window, cx| {
                            window.focus(&input_focus, cx);
                        }),
                )
            }
            None => content,
        }
    }
}

/// Multi-line counterpart of [`TextField`]. Enter inserts a newline. It is
/// returned unstyled so the caller decides how it looks.
#[derive(Clone)]
pub struct TextArea {
    state: Entity<gpui_component::input::TextareaState>,
}

impl TextArea {
    pub fn new<V: 'static>(
        placeholder: impl Into<SharedString>,
        window: &mut Window,
        cx: &mut Context<V>,
        on_change: impl Fn(&mut V, String, &mut Window, &mut Context<V>) + 'static,
    ) -> Self {
        let placeholder = placeholder.into();
        let state = cx.new(|cx| gpui_component::input::TextareaState::new(window, cx).placeholder(placeholder));
        cx.subscribe_in(&state, window, move |view, state, event: &InputEvent, window, cx| {
            if matches!(event, InputEvent::Change) {
                let value = state.read(cx).value().to_string();
                on_change(view, value, window, cx);
            }
        })
        .detach();
        Self { state }
    }

    pub fn value(&self, cx: &App) -> String {
        self.state.read(cx).value().to_string()
    }

    pub fn set_value(&self, value: impl Into<SharedString>, window: &mut Window, cx: &mut App) {
        let value = value.into();
        self.state.update(cx, |state, cx| state.set_value(value, window, cx));
    }

    pub fn focus(&self, window: &mut Window, cx: &mut App) {
        self.state.update(cx, |state, cx| state.focus(window, cx));
    }

    pub fn element(&self) -> gpui_component::input::Textarea {
        gpui_component::input::Textarea::new(&self.state).appearance(false).bordered(false)
    }
}

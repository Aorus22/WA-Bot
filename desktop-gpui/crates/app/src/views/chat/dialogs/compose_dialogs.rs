use crate::theme::shape::ShapeExt;
use crate::theme::surface::SurfaceExt;
use crate::views::chat::*;

impl ChatView {
    /// Text input used by the compose dialogs. Inputs are created on demand,
    /// keyed by `key`, seeded from the matching draft and mirror edits back to it.
    pub(crate) fn dialog_field_row(
        &mut self,
        key: &str,
        placeholder: &str,
        theme: &ActiveTokens,
        window: &mut Window,
        cx: &mut Context<Self>,
    ) -> AnyElement {
        if !self.dialog_fields.contains_key(key) {
            let field_key = key.to_string();
            let field = TextField::new(placeholder.to_string(), window, cx, move |this, event, _, cx| {
                if let TextFieldEvent::Change(value) = event {
                    this.set_dialog_value(&field_key, value);
                    cx.notify();
                }
            });
            let initial = self.dialog_value(key);
            if !initial.is_empty() {
                field.set_value(initial, window, cx);
            }
            if matches!(key, "poll-question" | "location-latitude" | "contact-name" | "int-body") {
                field.focus(window, cx);
            }
            self.dialog_fields.insert(key.to_string(), field);
        }
        self.dialog_fields[key]
                    .element(theme, cx.shape(), None)
                    .into_any_element()
    }

    fn dialog_value(&self, key: &str) -> String {
        match key {
            "poll-question" => self.poll_draft.question.clone(),
            "location-latitude" => self.location_draft.latitude.clone(),
            "location-longitude" => self.location_draft.longitude.clone(),
            "location-name" => self.location_draft.name.clone(),
            "location-address" => self.location_draft.address.clone(),
            "contact-name" => self.contact_draft.name.clone(),
            "contact-phone" => self.contact_draft.phone.clone(),
            "int-body" => self.interactive_draft.body.clone(),
            "int-footer" => self.interactive_draft.footer.clone(),
            "int-list-title" => self.interactive_draft.list_title.clone(),
            "int-list-btn" => self.interactive_draft.list_button_text.clone(),
            "int-list-sec" => self.interactive_draft.list_section_title.clone(),
            _ => {
                if let Some(i) = key.strip_prefix("poll-option-").and_then(|s| s.parse::<usize>().ok()) {
                    self.poll_draft.options.get(i).cloned().unwrap_or_default()
                } else if let Some(i) = key.strip_prefix("int-qr-").and_then(|s| s.parse::<usize>().ok()) {
                    self.interactive_draft.quick_replies.get(i).cloned().unwrap_or_default()
                } else if let Some(i) = key.strip_prefix("int-cta-label-").and_then(|s| s.parse::<usize>().ok()) {
                    self.interactive_draft.cta_buttons.get(i).map(|b| b.display_text.clone()).unwrap_or_default()
                } else if let Some(i) = key.strip_prefix("int-cta-value-").and_then(|s| s.parse::<usize>().ok()) {
                    self.interactive_draft.cta_buttons.get(i).map(|b| b.value.clone()).unwrap_or_default()
                } else if let Some(i) = key.strip_prefix("int-list-row-title-").and_then(|s| s.parse::<usize>().ok()) {
                    self.interactive_draft.list_rows.get(i).map(|r| r.title.clone()).unwrap_or_default()
                } else if let Some(i) = key.strip_prefix("int-list-row-desc-").and_then(|s| s.parse::<usize>().ok()) {
                    self.interactive_draft.list_rows.get(i).map(|r| r.description.clone()).unwrap_or_default()
                } else if let Some(i) = key.strip_prefix("int-card-title-").and_then(|s| s.parse::<usize>().ok()) {
                    self.interactive_draft.cards.get(i).map(|c| c.title.clone()).unwrap_or_default()
                } else if let Some(i) = key.strip_prefix("int-card-body-").and_then(|s| s.parse::<usize>().ok()) {
                    self.interactive_draft.cards.get(i).map(|c| c.body.clone()).unwrap_or_default()
                } else if let Some(i) = key.strip_prefix("int-card-media-").and_then(|s| s.parse::<usize>().ok()) {
                    self.interactive_draft.cards.get(i).map(|c| c.media_url.clone()).unwrap_or_default()
                } else if let Some(i) = key.strip_prefix("int-card-btn-text-").and_then(|s| s.parse::<usize>().ok()) {
                    self.interactive_draft.cards.get(i).map(|c| c.btn_text.clone()).unwrap_or_default()
                } else if let Some(i) = key.strip_prefix("int-card-btn-url-").and_then(|s| s.parse::<usize>().ok()) {
                    self.interactive_draft.cards.get(i).map(|c| c.btn_url.clone()).unwrap_or_default()
                } else {
                    String::new()
                }
            }
        }
    }

    fn set_dialog_value(&mut self, key: &str, value: String) {
        match key {
            "poll-question" => self.poll_draft.question = value,
            "location-latitude" => self.location_draft.latitude = value,
            "location-longitude" => self.location_draft.longitude = value,
            "location-name" => self.location_draft.name = value,
            "location-address" => self.location_draft.address = value,
            "contact-name" => self.contact_draft.name = value,
            "contact-phone" => self.contact_draft.phone = value,
            "int-body" => self.interactive_draft.body = value,
            "int-footer" => self.interactive_draft.footer = value,
            "int-list-title" => self.interactive_draft.list_title = value,
            "int-list-btn" => self.interactive_draft.list_button_text = value,
            "int-list-sec" => self.interactive_draft.list_section_title = value,
            _ => {
                if let Some(i) = key.strip_prefix("poll-option-").and_then(|s| s.parse::<usize>().ok()) {
                    if let Some(slot) = self.poll_draft.options.get_mut(i) {
                        *slot = value;
                    }
                } else if let Some(i) = key.strip_prefix("int-qr-").and_then(|s| s.parse::<usize>().ok()) {
                    if let Some(slot) = self.interactive_draft.quick_replies.get_mut(i) {
                        *slot = value;
                    }
                } else if let Some(i) = key.strip_prefix("int-cta-label-").and_then(|s| s.parse::<usize>().ok()) {
                    if let Some(slot) = self.interactive_draft.cta_buttons.get_mut(i) {
                        slot.display_text = value;
                    }
                } else if let Some(i) = key.strip_prefix("int-cta-value-").and_then(|s| s.parse::<usize>().ok()) {
                    if let Some(slot) = self.interactive_draft.cta_buttons.get_mut(i) {
                        slot.value = value;
                    }
                } else if let Some(i) = key.strip_prefix("int-list-row-title-").and_then(|s| s.parse::<usize>().ok()) {
                    if let Some(slot) = self.interactive_draft.list_rows.get_mut(i) {
                        slot.title = value;
                    }
                } else if let Some(i) = key.strip_prefix("int-list-row-desc-").and_then(|s| s.parse::<usize>().ok()) {
                    if let Some(slot) = self.interactive_draft.list_rows.get_mut(i) {
                        slot.description = value;
                    }
                } else if let Some(i) = key.strip_prefix("int-card-title-").and_then(|s| s.parse::<usize>().ok()) {
                    if let Some(slot) = self.interactive_draft.cards.get_mut(i) {
                        slot.title = value;
                    }
                } else if let Some(i) = key.strip_prefix("int-card-body-").and_then(|s| s.parse::<usize>().ok()) {
                    if let Some(slot) = self.interactive_draft.cards.get_mut(i) {
                        slot.body = value;
                    }
                } else if let Some(i) = key.strip_prefix("int-card-media-").and_then(|s| s.parse::<usize>().ok()) {
                    if let Some(slot) = self.interactive_draft.cards.get_mut(i) {
                        slot.media_url = value;
                    }
                } else if let Some(i) = key.strip_prefix("int-card-btn-text-").and_then(|s| s.parse::<usize>().ok()) {
                    if let Some(slot) = self.interactive_draft.cards.get_mut(i) {
                        slot.btn_text = value;
                    }
                } else if let Some(i) = key.strip_prefix("int-card-btn-url-").and_then(|s| s.parse::<usize>().ok()) {
                    if let Some(slot) = self.interactive_draft.cards.get_mut(i) {
                        slot.btn_url = value;
                    }
                }
            }
        }
    }

    /// Checkbox row used by the compose dialogs (multi-select, live location).
    pub(crate) fn dialog_toggle_row(
        label: &'static str,
        checked: bool,
        border_color: Hsla,
        text_color: Hsla,
        primary_color: Hsla,
        primary_foreground: Hsla,
        handler: impl Fn(&MouseDownEvent, &mut Window, &mut App) + 'static,
    ) -> AnyElement {
        h_flex()
            .w_full()
            .cursor_pointer()
            .items_center()
            .gap_2()
            .on_mouse_down(MouseButton::Left, handler)
            .child(
                div()
                    .w(px(18.0))
                    .h(px(18.0))
                    .rounded_md()
                    .border_1()
                    .border_color(if checked { primary_color } else { border_color })
                    .bg(if checked { primary_color } else { rgba(0x00000000).into() })
                    .flex()
                    .items_center()
                    .justify_center()
                    .children(if checked {
                        Some(svg().data(CHECK_SVG).size(px(11.0)).text_color(primary_foreground))
                    } else {
                        None
                    }),
            )
            .child(div().text_sm().text_color(text_color).child(label))
            .into_any_element()
    }

    /// Footer button used by the compose dialogs.
    pub(crate) fn dialog_button(
        label: String,
        primary: bool,
        border_color: Hsla,
        text_color: Hsla,
        primary_color: Hsla,
        primary_foreground: Hsla,
        hover_bg: Hsla,
        shape: crate::theme::shape::ShapeTokens,
        handler: impl Fn(&MouseDownEvent, &mut Window, &mut App) + 'static,
    ) -> AnyElement {
        h_flex()
            .cursor_pointer()
            .items_center()
            .justify_center()
            .gap_1p5()
            .px_4()
            .py_2()
            .rounded_xl()
            .when(shape.styled, |button| button.rounded(px(shape.radius_button)))
            .border_1()
            .border_color(if primary { primary_color } else { border_color })
            .bg(if primary { primary_color } else { rgba(0x00000000).into() })
            .hover(move |s| {
                if primary {
                    s.opacity(0.88)
                } else {
                    s.bg(hover_bg)
                }
            })
            .text_xs()
            .font_weight(if primary { FontWeight::SEMIBOLD } else { FontWeight::MEDIUM })
            .text_color(if primary { primary_foreground } else { text_color })
            .child(label)
            .on_mouse_down(MouseButton::Left, handler)
            .into_any_element()
    }

    /// Poll / location / contact modal, mirroring the web's compose dialogs.
    pub(crate) fn render_compose_dialog(
        &mut self,
        window: &mut Window,
        theme: ActiveTokens,
        primary_color: Hsla,
        text_color: Hsla,
        muted_text: Hsla,
        cx: &mut Context<Self>,
    ) -> Option<AnyElement> {
        let dialog = self.compose_dialog?;
        let shape = cx.shape();
        let surface = cx.surface();
        let scrim = surface.scrim;
        let dialog_bg = surface.dialog;
        let dialog_border = surface.border;
        let busy = self.is_sending_attachment;

        let (title, sticky_top, body, action_label): (&str, Option<AnyElement>, Vec<AnyElement>, &str) = match dialog {
            ComposeDialog::Poll => {
                let option_count = self.poll_draft.options.len();
                let can_remove = option_count > 2;
                let options: Vec<AnyElement> = (0..option_count)
                    .map(|idx| {
                        let field = self.dialog_field_row(
                            &format!("poll-option-{idx}"),
                            &format!("Opsi {}", idx + 1),
                            &theme,
                            window,
                            cx,
                        );
                        h_flex()
                            .w_full()
                            .gap_2()
                            .items_center()
                            .child(div().flex_1().child(field))
                            .children(if can_remove {
                                Some(
                                    div()
                                        .cursor_pointer()
                                        .p_2()
                                        .rounded_lg()
                                        .hover(move |s| s.bg(theme.muted.opacity(0.5)))
                                        .child(svg().data(X_SVG).size(px(13.0)).text_color(muted_text))
                                        .on_mouse_down(
                                            MouseButton::Left,
                                            cx.listener(move |this, _, _, cx| {
                                                this.poll_draft.remove_option(idx);
                                                // Later options shift up: rebuild their inputs.
                                                this.dialog_fields.retain(|key, _| !key.starts_with("poll-option-"));
                                                cx.notify();
                                            }),
                                        )
                                        .into_any_element(),
                                )
                            } else {
                                None
                            })
                            .into_any_element()
                    })
                    .collect();

                let at_max = self.poll_draft.options.len() >= POLL_MAX_OPTIONS;
                let mut body: Vec<AnyElement> = vec![self.dialog_field_row("poll-question", "Pertanyaan", &theme, window, cx)];
                body.extend(options);
                body.push(
                    div()
                        .w_full()
                        .cursor_pointer()
                        .px_3()
                        .py_1p5()
                        .rounded_lg()
                        .when(shape.styled, |button| button.rounded(px(shape.radius_button)))
                        .border_1()
                        .border_color(dialog_border)
                        .text_xs()
                        .text_color(if at_max { muted_text } else { primary_color })
                        .child("+ Tambah opsi")
                        .on_mouse_down(MouseButton::Left, cx.listener(|this, _, _, cx| {
                            this.poll_draft.add_option();
                            cx.notify();
                        }))
                        .into_any_element(),
                );
                body.push(Self::dialog_toggle_row(
                    "Izinkan jawaban ganda",
                    self.poll_draft.multi_select,
                    dialog_border,
                    text_color,
                    primary_color,
                    theme.primary_foreground,
                    cx.listener(|this, _, _, cx| {
                        this.poll_draft.multi_select = !this.poll_draft.multi_select;
                        cx.notify();
                    }),
                ));
                ("Buat poll", None, body, "Kirim")
            }
            ComposeDialog::Location => {
                let body = vec![
                    h_flex()
                        .w_full()
                        .gap_2()
                        .child(
                            div().flex_1().child(self.dialog_field_row("location-latitude", "Latitude", &theme, window, cx)),
                        )
                        .child(
                            div().flex_1().child(self.dialog_field_row("location-longitude", "Longitude", &theme, window, cx)),
                        )
                        .into_any_element(),
                    self.dialog_field_row("location-name", "Nama tempat (opsional)", &theme, window, cx),
                    self.dialog_field_row("location-address", "Alamat (opsional)", &theme, window, cx),
                    Self::dialog_toggle_row(
                        "Bagikan lokasi live",
                        self.location_draft.live,
                        dialog_border,
                        text_color,
                        primary_color,
                        theme.primary_foreground,
                        cx.listener(|this, _, _, cx| {
                            this.location_draft.live = !this.location_draft.live;
                            cx.notify();
                        }),
                    ),
                ];
                ("Bagikan lokasi", None, body, "Bagikan")
            }
            ComposeDialog::Contact => {
                let body = vec![
                    self.dialog_field_row("contact-name", "Nama kontak", &theme, window, cx),
                    self.dialog_field_row("contact-phone", "Nomor telepon (mis. +62812…)", &theme, window, cx),
                ];
                ("Bagikan kontak", None, body, "Bagikan")
            }
            ComposeDialog::Interactive => {
                let current_tab = self.interactive_draft.tab;
                let seg_track_bg = surface.attachment_separator;
                let seg_active_bg = surface.active_toggle_bg;
                let seg_hover_bg = surface.attachment_hover;
                let card_surface = theme.muted.opacity(0.24);
                let subtle_border = dialog_border.opacity(0.75);

                let section_label = |label: &'static str, badge: Option<String>| -> AnyElement {
                    h_flex()
                        .w_full()
                        .items_center()
                        .justify_between()
                        .pt_1()
                        .child(
                            div()
                                .text_xs()
                                .font_weight(FontWeight::SEMIBOLD)
                                .text_color(muted_text)
                                .child(label),
                        )
                        .children(badge.map(|b| {
                            div()
                                .px_1p5()
                                .py_0p5()
                                .rounded_md()
                                .bg(theme.muted.opacity(0.35))
                                .text_xs()
                                .text_color(muted_text)
                                .child(b)
                        }))
                        .into_any_element()
                };

                let add_row_button = |label: String, handler: Box<dyn Fn(&MouseDownEvent, &mut Window, &mut App) + 'static>| -> AnyElement {
                    h_flex()
                        .w_full()
                        .cursor_pointer()
                        .items_center()
                        .justify_center()
                        .gap_1p5()
                        .px_3()
                        .py_2()
                        .rounded_xl()
                        .when(shape.styled, |btn| btn.rounded(px(shape.radius_button)))
                        .border_1()
                        .border_color(subtle_border)
                        .bg(theme.muted.opacity(0.14))
                        .hover(move |s| s.bg(seg_hover_bg))
                        .child(svg().data(PLUS_SVG).size(px(13.0)).text_color(primary_color))
                        .child(
                            div()
                                .text_xs()
                                .font_weight(FontWeight::SEMIBOLD)
                                .text_color(primary_color)
                                .child(label),
                        )
                        .on_mouse_down(MouseButton::Left, move |ev, window, cx| handler(ev, window, cx))
                        .into_any_element()
                };

                let tab_btn = |label: &'static str, icon: &'static [u8], tab: InteractiveTab| {
                    let active = current_tab == tab;
                    h_flex()
                        .flex_1()
                        .items_center()
                        .justify_center()
                        .gap_1p5()
                        .py_1p5()
                        .px_2()
                        .rounded_lg()
                        .when(active && shape.styled, |el| el.rounded(px(shape.radius_toggle_selected)))
                        .cursor_pointer()
                        .bg(if active { seg_active_bg } else { rgba(0x00000000).into() })
                        .when(active, |el| el.border_1().border_color(subtle_border).shadow_sm())
                        .hover(move |s| {
                            if active {
                                s.bg(seg_active_bg)
                            } else {
                                s.bg(seg_hover_bg)
                            }
                        })
                        .child(
                            svg()
                                .data(icon)
                                .size(px(13.0))
                                .text_color(if active { primary_color } else { muted_text }),
                        )
                        .child(
                            div()
                                .text_xs()
                                .font_weight(if active { FontWeight::SEMIBOLD } else { FontWeight::MEDIUM })
                                .text_color(if active { text_color } else { muted_text })
                                .child(label),
                        )
                        .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                            if this.interactive_draft.tab != tab {
                                this.interactive_draft.tab = tab;
                                this.compose_dialog_scroll.set_offset(point(px(0.0), px(0.0)));
                                cx.notify();
                            }
                        }))
                };
                let tabs_row = h_flex()
                    .w_full()
                    .p(px(3.0))
                    .gap_1()
                    .rounded_xl()
                    .bg(seg_track_bg)
                    .border_1()
                    .border_color(dialog_border.opacity(0.5))
                    .child(tab_btn("Buttons", MESSAGE_SQUARE_SVG, InteractiveTab::Buttons))
                    .child(tab_btn("List Menu", FILE_TEXT_SVG, InteractiveTab::List))
                    .child(tab_btn("Carousel", IMAGE_SVG, InteractiveTab::Carousel))
                    .into_any_element();

                let mut body: Vec<AnyElement> = vec![
                    v_flex()
                        .w_full()
                        .gap_2()
                        .child(section_label("Konten Pesan", None))
                        .child(self.dialog_field_row("int-body", "Tulis pesan utama (wajib)…", &theme, window, cx))
                        .child(self.dialog_field_row("int-footer", "Footer (opsional)", &theme, window, cx))
                        .into_any_element(),
                ];

                match current_tab {
                    InteractiveTab::Buttons => {
                        let mode = self.interactive_draft.button_mode;
                        let mode_pill = |label: &'static str, m: InteractiveButtonMode| {
                            let active = mode == m;
                            div()
                                .px_2p5()
                                .py_1()
                                .rounded_md()
                                .cursor_pointer()
                                .text_xs()
                                .font_weight(if active { FontWeight::SEMIBOLD } else { FontWeight::MEDIUM })
                                .bg(if active { seg_active_bg } else { rgba(0x00000000).into() })
                                .when(active, |el| el.shadow_sm())
                                .hover(move |s| {
                                    if active {
                                        s.bg(seg_active_bg)
                                    } else {
                                        s.bg(seg_hover_bg)
                                    }
                                })
                                .text_color(if active { text_color } else { muted_text })
                                .child(label)
                                .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                                    this.interactive_draft.button_mode = m;
                                    cx.notify();
                                }))
                        };
                        body.push(
                            h_flex()
                                .w_full()
                                .pt_1()
                                .items_center()
                                .justify_between()
                                .child(
                                    div()
                                        .text_xs()
                                        .font_weight(FontWeight::SEMIBOLD)
                                        .text_color(muted_text)
                                        .child("Tombol Aksi"),
                                )
                                .child(
                                    h_flex()
                                        .p(px(2.5))
                                        .gap_0p5()
                                        .rounded_lg()
                                        .bg(seg_track_bg)
                                        .border_1()
                                        .border_color(dialog_border.opacity(0.5))
                                        .child(mode_pill("Quick Reply", InteractiveButtonMode::QuickReply))
                                        .child(mode_pill("CTA", InteractiveButtonMode::Cta)),
                                )
                                .into_any_element(),
                        );

                        match mode {
                            InteractiveButtonMode::QuickReply => {
                                let count = self.interactive_draft.quick_replies.len();
                                let can_remove = count > 1;
                                for i in 0..count {
                                    let field = self.dialog_field_row(
                                        &format!("int-qr-{i}"),
                                        &format!("Teks tombol {}", i + 1),
                                        &theme,
                                        window,
                                        cx,
                                    );
                                    body.push(
                                        h_flex()
                                            .w_full()
                                            .items_center()
                                            .gap_2()
                                            .child(
                                                div()
                                                    .w(px(22.0))
                                                    .h(px(22.0))
                                                    .flex_shrink_0()
                                                    .rounded_full()
                                                    .bg(primary_color.opacity(0.14))
                                                    .flex()
                                                    .items_center()
                                                    .justify_center()
                                                    .text_xs()
                                                    .font_weight(FontWeight::SEMIBOLD)
                                                    .text_color(primary_color)
                                                    .child(format!("{}", i + 1)),
                                            )
                                            .child(div().flex_1().child(field))
                                            .children(if can_remove {
                                                Some(
                                                    div()
                                                        .cursor_pointer()
                                                        .p_1p5()
                                                        .rounded_lg()
                                                        .hover(move |s| s.bg(seg_hover_bg))
                                                        .child(svg().data(X_SVG).size(px(13.0)).text_color(muted_text))
                                                        .on_mouse_down(
                                                            MouseButton::Left,
                                                            cx.listener(move |this, _, _, cx| {
                                                                if this.interactive_draft.quick_replies.len() > 1 && i < this.interactive_draft.quick_replies.len() {
                                                                    this.interactive_draft.quick_replies.remove(i);
                                                                    this.dialog_fields.retain(|key, _| !key.starts_with("int-qr-"));
                                                                    cx.notify();
                                                                }
                                                            }),
                                                        )
                                                        .into_any_element(),
                                                )
                                            } else {
                                                None
                                            })
                                            .into_any_element(),
                                    );
                                }
                                if count < 10 {
                                    body.push(add_row_button(
                                        format!("Tambah tombol ({count}/10)"),
                                        Box::new(cx.listener(|this, _, _, cx| {
                                            if this.interactive_draft.quick_replies.len() < 10 {
                                                this.interactive_draft.quick_replies.push(String::new());
                                                cx.notify();
                                            }
                                        })),
                                    ));
                                }
                            }
                            InteractiveButtonMode::Cta => {
                                let count = self.interactive_draft.cta_buttons.len();
                                let can_remove = count > 1;
                                for i in 0..count {
                                    let is_copy = self.interactive_draft.cta_buttons[i].kind == "cta_copy";
                                    let label_field = self.dialog_field_row(&format!("int-cta-label-{i}"), "Label tombol", &theme, window, cx);
                                    let value_field = self.dialog_field_row(
                                        &format!("int-cta-value-{i}"),
                                        if is_copy { "Kode untuk disalin" } else { "https://…" },
                                        &theme,
                                        window,
                                        cx,
                                    );
                                    let cta_kind_pill = |label: &'static str, icon: &'static [u8], target_copy: bool| {
                                        let active = is_copy == target_copy;
                                        h_flex()
                                            .items_center()
                                            .gap_1()
                                            .px_2()
                                            .py_0p5()
                                            .rounded_md()
                                            .cursor_pointer()
                                            .bg(if active { seg_active_bg } else { rgba(0x00000000).into() })
                                            .when(active, |el| el.shadow_sm())
                                            .hover(move |s| {
                                                if active {
                                                    s.bg(seg_active_bg)
                                                } else {
                                                    s.bg(seg_hover_bg)
                                                }
                                            })
                                            .child(svg().data(icon).size(px(11.0)).text_color(if active { primary_color } else { muted_text }))
                                            .child(
                                                div()
                                                    .text_xs()
                                                    .font_weight(if active { FontWeight::SEMIBOLD } else { FontWeight::MEDIUM })
                                                    .text_color(if active { text_color } else { muted_text })
                                                    .child(label),
                                            )
                                            .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                                                if let Some(btn) = this.interactive_draft.cta_buttons.get_mut(i) {
                                                    btn.kind = if target_copy { "cta_copy".to_string() } else { "cta_url".to_string() };
                                                    cx.notify();
                                                }
                                            }))
                                    };
                                    body.push(
                                        v_flex()
                                            .w_full()
                                            .p_3()
                                            .gap_2()
                                            .rounded_xl()
                                            .bg(card_surface)
                                            .border_1()
                                            .border_color(subtle_border)
                                            .child(
                                                h_flex()
                                                    .w_full()
                                                    .items_center()
                                                    .justify_between()
                                                    .child(
                                                        div()
                                                            .text_xs()
                                                            .font_weight(FontWeight::SEMIBOLD)
                                                            .text_color(text_color)
                                                            .child(format!("CTA {}", i + 1)),
                                                    )
                                                    .child(
                                                        h_flex()
                                                            .items_center()
                                                            .gap_1p5()
                                                            .child(
                                                                h_flex()
                                                                    .p(px(2.0))
                                                                    .gap_0p5()
                                                                    .rounded_lg()
                                                                    .bg(seg_track_bg)
                                                                    .child(cta_kind_pill("URL", LINK_SVG, false))
                                                                    .child(cta_kind_pill("Copy", COPY_SVG, true)),
                                                            )
                                                            .children(if can_remove {
                                                                Some(
                                                                    div()
                                                                        .cursor_pointer()
                                                                        .p_1()
                                                                        .rounded_md()
                                                                        .hover(move |s| s.bg(seg_hover_bg))
                                                                        .child(svg().data(X_SVG).size(px(13.0)).text_color(muted_text))
                                                                        .on_mouse_down(
                                                                            MouseButton::Left,
                                                                            cx.listener(move |this, _, _, cx| {
                                                                                if this.interactive_draft.cta_buttons.len() > 1 && i < this.interactive_draft.cta_buttons.len() {
                                                                                    this.interactive_draft.cta_buttons.remove(i);
                                                                                    this.dialog_fields.retain(|key, _| !key.starts_with("int-cta-"));
                                                                                    cx.notify();
                                                                                }
                                                                            }),
                                                                        ),
                                                                )
                                                            } else {
                                                                None
                                                            }),
                                                    ),
                                            )
                                            .child(label_field)
                                            .child(value_field)
                                            .into_any_element(),
                                    );
                                }
                                if count < 3 {
                                    body.push(add_row_button(
                                        format!("Tambah CTA ({count}/3)"),
                                        Box::new(cx.listener(|this, _, _, cx| {
                                            if this.interactive_draft.cta_buttons.len() < 3 {
                                                this.interactive_draft.cta_buttons.push(InteractiveCtaItemDraft::default());
                                                cx.notify();
                                            }
                                        })),
                                    ));
                                }
                            }
                        }
                    }
                    InteractiveTab::List => {
                        body.push(section_label("Pengaturan Menu", None));
                        body.push(
                            h_flex()
                                .w_full()
                                .gap_2()
                                .child(
                                    div()
                                        .flex_1()
                                        .child(self.dialog_field_row("int-list-title", "Judul header (opsional)", &theme, window, cx)),
                                )
                                .child(
                                    div()
                                        .flex_1()
                                        .child(self.dialog_field_row("int-list-btn", "Teks tombol menu", &theme, window, cx)),
                                )
                                .into_any_element(),
                        );
                        body.push(self.dialog_field_row("int-list-sec", "Nama section", &theme, window, cx));
                        let row_count = self.interactive_draft.list_rows.len();
                        let can_remove = row_count > 1;
                        body.push(section_label("Daftar Item", Some(format!("{row_count}/10"))));
                        for i in 0..row_count {
                            let title_field = self.dialog_field_row(&format!("int-list-row-title-{i}"), &format!("Judul item {}", i + 1), &theme, window, cx);
                            let desc_field = self.dialog_field_row(&format!("int-list-row-desc-{i}"), "Deskripsi singkat (opsional)", &theme, window, cx);
                            body.push(
                                v_flex()
                                    .w_full()
                                    .p_2p5()
                                    .gap_1p5()
                                    .rounded_xl()
                                    .bg(card_surface)
                                    .border_1()
                                    .border_color(subtle_border)
                                    .child(
                                        h_flex()
                                            .w_full()
                                            .items_center()
                                            .justify_between()
                                            .child(
                                                div()
                                                    .text_xs()
                                                    .font_weight(FontWeight::SEMIBOLD)
                                                    .text_color(muted_text)
                                                    .child(format!("Item {}", i + 1)),
                                            )
                                            .children(if can_remove {
                                                Some(
                                                    div()
                                                        .cursor_pointer()
                                                        .p_1()
                                                        .rounded_md()
                                                        .hover(move |s| s.bg(seg_hover_bg))
                                                        .child(svg().data(X_SVG).size(px(12.0)).text_color(muted_text))
                                                        .on_mouse_down(
                                                            MouseButton::Left,
                                                            cx.listener(move |this, _, _, cx| {
                                                                if this.interactive_draft.list_rows.len() > 1 && i < this.interactive_draft.list_rows.len() {
                                                                    this.interactive_draft.list_rows.remove(i);
                                                                    this.dialog_fields.retain(|key, _| !key.starts_with("int-list-row-"));
                                                                    cx.notify();
                                                                }
                                                            }),
                                                        ),
                                                )
                                            } else {
                                                None
                                            }),
                                    )
                                    .child(title_field)
                                    .child(desc_field)
                                    .into_any_element(),
                            );
                        }
                        if row_count < 10 {
                            body.push(add_row_button(
                                format!("Tambah item ({row_count}/10)"),
                                Box::new(cx.listener(|this, _, _, cx| {
                                    if this.interactive_draft.list_rows.len() < 10 {
                                        this.interactive_draft.list_rows.push(InteractiveListRowDraft::default());
                                        cx.notify();
                                    }
                                })),
                            ));
                        }
                    }
                    InteractiveTab::Carousel => {
                        let card_count = self.interactive_draft.cards.len();
                        body.push(section_label("Kartu Carousel", Some(format!("{card_count}/10"))));
                        for i in 0..card_count {
                            let picked_name = self.interactive_draft.cards[i]
                                .local_path
                                .as_ref()
                                .and_then(|p| p.file_name())
                                .and_then(|n| n.to_str())
                                .map(|s| s.to_string());
                            let media_field = self.dialog_field_row(&format!("int-card-media-{i}"), "URL gambar / video", &theme, window, cx);
                            let title_field = self.dialog_field_row(&format!("int-card-title-{i}"), "Judul kartu", &theme, window, cx);
                            let body_field = self.dialog_field_row(&format!("int-card-body-{i}"), "Deskripsi kartu", &theme, window, cx);
                            let btn_text_field = self.dialog_field_row(&format!("int-card-btn-text-{i}"), "Label tombol (opsional)", &theme, window, cx);
                            let btn_url_field = self.dialog_field_row(&format!("int-card-btn-url-{i}"), "URL (kosong = Quick Reply)", &theme, window, cx);

                            let mut card = v_flex()
                                .w_full()
                                .p_3()
                                .gap_2()
                                .rounded_xl()
                                .bg(card_surface)
                                .border_1()
                                .border_color(subtle_border)
                                .child(
                                    h_flex()
                                        .w_full()
                                        .justify_between()
                                        .items_center()
                                        .child(
                                            h_flex()
                                                .items_center()
                                                .gap_1p5()
                                                .child(
                                                    div()
                                                        .w(px(20.0))
                                                        .h(px(20.0))
                                                        .rounded_full()
                                                        .bg(primary_color.opacity(0.14))
                                                        .flex()
                                                        .items_center()
                                                        .justify_center()
                                                        .text_xs()
                                                        .font_weight(FontWeight::SEMIBOLD)
                                                        .text_color(primary_color)
                                                        .child(format!("{}", i + 1)),
                                                )
                                                .child(
                                                    div()
                                                        .text_xs()
                                                        .font_weight(FontWeight::SEMIBOLD)
                                                        .text_color(text_color)
                                                        .child(format!("Kartu {}", i + 1)),
                                                ),
                                        )
                                        .children(if card_count > 2 {
                                            Some(
                                                div()
                                                    .cursor_pointer()
                                                    .p_1()
                                                    .rounded_md()
                                                    .hover(move |s| s.bg(seg_hover_bg))
                                                    .child(svg().data(X_SVG).size(px(13.0)).text_color(muted_text))
                                                    .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                                                        if this.interactive_draft.cards.len() > 2 && i < this.interactive_draft.cards.len() {
                                                            this.interactive_draft.cards.remove(i);
                                                            this.dialog_fields.retain(|key, _| !key.starts_with("int-card-"));
                                                            cx.notify();
                                                        }
                                                    })),
                                            )
                                        } else {
                                            None
                                        }),
                                )
                                .child(
                                    h_flex()
                                        .w_full()
                                        .gap_1p5()
                                        .items_center()
                                        .child(div().flex_1().child(media_field))
                                        .child(
                                            h_flex()
                                                .cursor_pointer()
                                                .items_center()
                                                .gap_1()
                                                .px_2p5()
                                                .py_1p5()
                                                .rounded_lg()
                                                .border_1()
                                                .border_color(subtle_border)
                                                .bg(seg_track_bg)
                                                .hover(move |s| s.bg(seg_hover_bg))
                                                .child(svg().data(IMAGE_SVG).size(px(13.0)).text_color(primary_color))
                                                .child(
                                                    div()
                                                        .text_xs()
                                                        .font_weight(FontWeight::MEDIUM)
                                                        .text_color(text_color)
                                                        .child("File"),
                                                )
                                                .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                                                    this.pick_carousel_card_image(i, cx);
                                                })),
                                        ),
                                );

                            if let Some(fname) = picked_name {
                                card = card.child(
                                    h_flex()
                                        .w_full()
                                        .items_center()
                                        .justify_between()
                                        .gap_2()
                                        .px_2p5()
                                        .py_1()
                                        .rounded_lg()
                                        .bg(primary_color.opacity(0.12))
                                        .border_1()
                                        .border_color(primary_color.opacity(0.28))
                                        .child(
                                            h_flex()
                                                .flex_1()
                                                .min_w(px(0.0))
                                                .items_center()
                                                .gap_1p5()
                                                .child(svg().data(CHECK_SVG).size(px(12.0)).text_color(primary_color))
                                                .child(
                                                    div()
                                                        .text_xs()
                                                        .text_color(primary_color)
                                                        .truncate()
                                                        .child(fname),
                                                ),
                                        )
                                        .child(
                                            div()
                                                .cursor_pointer()
                                                .p_0p5()
                                                .rounded_md()
                                                .hover(move |s| s.bg(seg_hover_bg))
                                                .child(svg().data(X_SVG).size(px(12.0)).text_color(muted_text))
                                                .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                                                    if let Some(card) = this.interactive_draft.cards.get_mut(i) {
                                                        card.local_path = None;
                                                        cx.notify();
                                                    }
                                                })),
                                        ),
                                );
                            }

                            card = card
                                .child(title_field)
                                .child(body_field)
                                .child(
                                    h_flex()
                                        .w_full()
                                        .gap_2()
                                        .child(div().flex_1().child(btn_text_field))
                                        .child(div().flex_1().child(btn_url_field)),
                                );

                            body.push(card.into_any_element());
                        }
                        if card_count < 10 {
                            body.push(add_row_button(
                                format!("Tambah kartu ({card_count}/10)"),
                                Box::new(cx.listener(|this, _, _, cx| {
                                    if this.interactive_draft.cards.len() < 10 {
                                        this.interactive_draft.cards.push(InteractiveCarouselCardDraft::default());
                                        cx.notify();
                                    }
                                })),
                            ));
                        }
                    }
                }

                ("Pesan Interaktif", Some(tabs_row), body, "Kirim")
            }
        };

        let is_interactive = matches!(dialog, ComposeDialog::Interactive);
        let submit = move |this: &mut ChatView, cx: &mut Context<ChatView>| match dialog {
            ComposeDialog::Poll => this.send_poll(cx),
            ComposeDialog::Location => this.send_location(cx),
            ComposeDialog::Contact => this.send_contact(cx),
            ComposeDialog::Interactive => this.send_interactive_draft(cx),
        };

        Some(crate::components::overlay::modal_layer(
            crate::components::motion::modal_in(
                crate::components::overlay::swallow_overlay_events(
                    div()
                        .id("compose-dialog-backdrop")
                        .absolute()
                        .inset_0()
                        .bg(scrim)
                        .flex()
                        .items_center()
                        .justify_center(),
                )
                .child(
                    crate::components::overlay::swallow_overlay_events(
                        v_flex()
                            .w(px(if is_interactive { 480.0 } else { 420.0 }))
                            .p_5()
                            .gap_3()
                            .rounded_2xl()
                            .when(shape.styled, |dialog| dialog.rounded(px(shape.radius_popover)))
                            .bg(dialog_bg)
                            .border_1()
                            .border_color(dialog_border)
                            .when(!shape.styled, |dialog| dialog.shadow_2xl())
                            .when(shape.styled && !shape.winui, |dialog| dialog.shadow_md())
                            .when(shape.winui, |dialog| dialog.shadow(crate::theme::shape::dialog_shadow())),
                    )
                    .on_key_down(cx.listener(|this, ev: &KeyDownEvent, _, cx| {
                        if ev.keystroke.key.as_str() == "escape" {
                            this.close_compose_dialog(cx);
                        }
                    }))
                        .child(
                            h_flex()
                                .w_full()
                                .justify_between()
                                .items_center()
                                .when(is_interactive, |el| el.pb_3().border_b_1().border_color(dialog_border.opacity(0.55)))
                                .when(shape.styled && !is_interactive, |header| header.h(px(shape.header_height)).bg(surface.headerbar))
                                .child(
                                    h_flex()
                                        .items_center()
                                        .gap_2p5()
                                        .children(if is_interactive {
                                            Some(
                                                div()
                                                    .w(px(34.0))
                                                    .h(px(34.0))
                                                    .flex_shrink_0()
                                                    .rounded_xl()
                                                    .bg(primary_color.opacity(0.14))
                                                    .flex()
                                                    .items_center()
                                                    .justify_center()
                                                    .child(svg().data(MESSAGE_SQUARE_SVG).size(px(17.0)).text_color(primary_color)),
                                            )
                                        } else {
                                            None
                                        })
                                        .child(
                                            v_flex()
                                                .gap_0p5()
                                                .child(
                                                    div()
                                                        .text_base()
                                                        .font_weight(FontWeight::BOLD)
                                                        .text_color(text_color)
                                                        .child(title),
                                                )
                                                .children(if is_interactive {
                                                    Some(
                                                        div()
                                                            .text_xs()
                                                            .text_color(muted_text)
                                                            .child("Tombol cepat, daftar menu, atau kartu geser"),
                                                    )
                                                } else {
                                                    None
                                                }),
                                        ),
                                )
                                .child(
                                    div()
                                        .cursor_pointer()
                                        .p_1p5()
                                        .rounded(px(cx.shape().radius_button))
                                        .hover(move |s| s.bg(theme.muted.opacity(0.5)))
                                        .child(svg().data(X_SVG).size(px(15.0)).text_color(muted_text))
                                        .on_mouse_down(MouseButton::Left, cx.listener(|this, _, _, cx| {
                                            this.close_compose_dialog(cx);
                                        })),
                                ),
                        )
                        .children(sticky_top)
                        .child(
                            div()
                                .relative()
                                .w_full()
                                .child(
                                    v_flex()
                                        .id("compose-dialog-body")
                                        .w_full()
                                        .max_h(px(420.0))
                                        .overflow_y_scroll()
                                        .track_scroll(&self.compose_dialog_scroll)
                                        .pr_3()
                                        .gap_2p5()
                                        .children(body),
                                )
                                .child(
                                    Scrollbar::vertical(&self.compose_dialog_scroll)
                                        .mode(ScrollbarMode::Always)
                                        .styles(|s| {
                                            s.track(|t| t.bg(rgba(0x00000000).into()))
                                                .thumb(|th| {
                                                    th.bg(muted_text.opacity(0.35))
                                                        .radius(px(3.0))
                                                        .width(px(6.0))
                                                })
                                                .thumb_hover(|th| {
                                                    th.bg(muted_text.opacity(0.65))
                                                        .radius(px(4.0))
                                                        .width(px(8.0))
                                                })
                                                .thumb_active(|th| {
                                                    th.bg(primary_color.opacity(0.8))
                                                        .radius(px(4.0))
                                                        .width(px(8.0))
                                                })
                                        }),
                                ),
                        )
                        .child(
                            h_flex()
                                .w_full()
                                .when(is_interactive, |el| el.pt_3().border_t_1().border_color(dialog_border.opacity(0.55)))
                                .justify_end()
                                .gap_2()
                                .child(Self::dialog_button(
                                    "Batal".to_string(),
                                    false,
                                    dialog_border,
                                    text_color,
                                    primary_color,
                                    theme.primary_foreground,
                                    theme.muted.opacity(0.45),
                                    shape,
                                    cx.listener(|this, _, _, cx| this.close_compose_dialog(cx)),
                                ))
                                .child(Self::dialog_button(
                                    if busy { "Mengirim…".to_string() } else { action_label.to_string() },
                                    true,
                                    dialog_border,
                                    text_color,
                                    primary_color,
                                    theme.primary_foreground,
                                    theme.muted.opacity(0.45),
                                    shape,
                                    cx.listener(move |this, _, _, cx| submit(this, cx)),
                                )),
                        ),
                ),
                "compose-dialog-in",
            ),
        ))
    }

}

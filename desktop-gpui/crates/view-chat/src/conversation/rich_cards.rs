use super::rich_bubbles::{ContactHelper, LocationHelper, PollHelper};
use wabot_core::theme::surface::SurfaceExt;
use crate::*;
use wabot_backend_client::dto::{
    AlbumItemMeta, AlbumMeta, ContactMeta, InteractiveButtonMeta, InteractiveCardMeta,
    InteractiveMeta, LinkPreviewMeta, LocationMeta, PollMeta, StatusReplyMeta,
};

const CARD_WIDTH: f32 = 260.0;

/// A small outlined action button used at the bottom of the cards.
fn card_button(label: &str, icon: &'static [u8], color: Hsla) -> Div {
    h_flex()
        .flex_1()
        .justify_center()
        .items_center()
        .gap_1p5()
        .py_2()
        .rounded_lg()
        .cursor_pointer()
        .bg(color.opacity(0.12))
        .hover(move |s| s.bg(color.opacity(0.22)))
        .child(svg().data(icon).size(px(14.0)).text_color(color))
        .child(
            div()
                .text_size(px(11.0))
                .font_weight(FontWeight::BOLD)
                .text_color(color)
                .child(label.to_string()),
        )
}

impl ChatView {
    /// Poll bubble, like the web's: the question, one tappable row per option
    /// with its vote count behind a tally bar, and the voter total.
    pub(crate) fn render_poll_card(
        chat_id: &str,
        msg_id: &str,
        poll: &PollMeta,
        primary_color: Hsla,
        bubble_text: Rgba,
        card_max_w: f32,
        cx: &mut Context<Self>,
    ) -> AnyElement {
        let (counts, total) = PollHelper::compute_tallies(poll);
        let mine: Vec<String> = poll
            .votes
            .as_ref()
            .and_then(|votes| votes.get("me").cloned())
            .unwrap_or_default();

        let options = poll.options.iter().map(|option| {
            let count = counts.get(&option.name).copied().unwrap_or(0);
            let percent = PollHelper::option_percentage(count, total);
            let voted = mine.contains(&option.name);
            let next = PollHelper::toggle_vote(&mine, &option.name, poll.multi_select);
            let (chat_id, msg_id) = (chat_id.to_string(), msg_id.to_string());
            div()
                .id(format!("poll-{msg_id}-{}", option.name))
                .relative()
                .overflow_hidden()
                .rounded_lg()
                .border_1()
                .border_color(if voted { primary_color } else { Hsla::from(bubble_text).opacity(0.15) })
                .cursor_pointer()
                .hover(move |s| s.border_color(primary_color.opacity(0.6)))
                .child(
                    div()
                        .absolute()
                        .top_0()
                        .bottom_0()
                        .left_0()
                        .w(relative(percent as f32 / 100.0))
                        .bg(primary_color.opacity(0.18)),
                )
                .child(
                    h_flex()
                        .relative()
                        .justify_between()
                        .items_center()
                        .gap_3()
                        .px_2p5()
                        .py_1p5()
                        .child(
                            div()
                                .flex_1()
                                .min_w_0()
                                .text_size(px(13.0))
                                .when(voted, |d| d.font_weight(FontWeight::BOLD).text_color(primary_color))
                                .child(format!("{} {}", if voted { "●" } else { "○" }, option.name)),
                        )
                        .child(
                            div()
                                .flex_shrink_0()
                                .text_size(px(11.0))
                                .font_weight(FontWeight::BOLD)
                                .opacity(0.6)
                                .child(count.to_string()),
                        ),
                )
                .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                    this.vote_poll(chat_id.clone(), msg_id.clone(), next.clone(), cx);
                }))
        });

        v_flex()
            .w(px(CARD_WIDTH.min(card_max_w)))
            .max_w_full()
            .gap_2()
            .child(div().text_size(px(14.0)).font_weight(FontWeight::BOLD).child(poll.question.clone()))
            .child(v_flex().gap_1p5().children(options))
            .child(
                div().text_size(px(11.0)).opacity(0.6).child(format!(
                    "{total} voter{}{}",
                    if total == 1 { "" } else { "s" },
                    if poll.multi_select { " · select multiple" } else { "" },
                )),
            )
            .into_any_element()
    }

    /// Location bubble: optional map thumbnail, the place and its coordinates,
    /// and an Open in Maps action.
    pub(crate) fn render_location_card(
        msg_id: &str,
        location: &LocationMeta,
        base_url: &str,
        primary_color: Hsla,
        card_max_w: f32,
        cx: &mut Context<Self>,
    ) -> AnyElement {
        let live = location.live.unwrap_or(false);
        let title = location
            .name
            .as_deref()
            .filter(|n| !n.trim().is_empty())
            .or(location.address.as_deref().filter(|a| !a.trim().is_empty()))
            .map(str::to_string)
            .unwrap_or_else(|| if live { "Live location".into() } else { "Location".into() });
        let maps_url = LocationHelper::google_maps_url(location.latitude, location.longitude);

        v_flex()
            .w(px(CARD_WIDTH.min(card_max_w)))
            .max_w_full()
            .gap_2()
            .children(location.thumbnail_url.as_ref().map(|thumb| {
                img(resolve_media_url(thumb, base_url))
                    .id(format!("location-thumb-{msg_id}"))
                    .w_full()
                    .h(px(120.0))
                    .rounded_lg()
                    .object_fit(ObjectFit::Cover)
            }))
            .child(
                h_flex()
                    .items_center()
                    .gap_2()
                    .child(
                        div()
                            .w(px(36.0))
                            .h(px(36.0))
                            .flex_none()
                            .rounded_full()
                            .flex()
                            .items_center()
                            .justify_center()
                            .bg(primary_color.opacity(0.12))
                            .child(svg().data(MAP_PIN_SVG).size(px(18.0)).text_color(primary_color)),
                    )
                    .child(
                        v_flex()
                            .min_w_0()
                            .child(
                                div()
                                    .text_size(px(13.0))
                                    .font_weight(FontWeight::BOLD)
                                    .overflow_hidden()
                                    .text_ellipsis()
                                    .whitespace_nowrap()
                                    .child(title),
                            )
                            .child(div().text_size(px(11.0)).opacity(0.6).child(format!(
                                "{:.5}, {:.5}{}",
                                location.latitude,
                                location.longitude,
                                if live { " · live" } else { "" },
                            ))),
                    ),
            )
            .child(
                card_button("Open in Maps", EXTERNAL_LINK_SVG, primary_color)
                    .on_mouse_down(MouseButton::Left, cx.listener(move |_this, _, _, cx| {
                        cx.open_url(&maps_url);
                    })),
            )
            .into_any_element()
    }

    /// Shared contact bubble: one row per card with its name and number, and
    /// a Message action that opens a chat with them.
    pub(crate) fn render_contact_card(
        msg_id: &str,
        contact: &ContactMeta,
        primary_color: Hsla,
        card_max_w: f32,
        cx: &mut Context<Self>,
    ) -> AnyElement {
        let entries: Vec<(String, Option<String>)> = if contact.contacts.is_empty() {
            vec![(contact.display_name.clone().unwrap_or_else(|| "Contact".into()), None)]
        } else {
            contact
                .contacts
                .iter()
                .map(|c| (c.display_name.clone(), c.vcard.as_deref().and_then(ContactHelper::phone_of)))
                .collect()
        };

        v_flex()
            .w(px(CARD_WIDTH.min(card_max_w)))
            .max_w_full()
            .gap_2()
            .children(entries.into_iter().enumerate().map(|(index, (name, phone))| {
                let jid = phone
                    .as_deref()
                    .map(|p| p.chars().filter(char::is_ascii_digit).collect::<String>())
                    .filter(|digits| digits.len() >= 6)
                    .map(|digits| format!("{digits}@s.whatsapp.net"));
                let chat_name = name.clone();
                v_flex()
                    .gap_2()
                    .child(
                        h_flex()
                            .items_center()
                            .gap_3()
                            .child(
                                div()
                                    .w(px(40.0))
                                    .h(px(40.0))
                                    .flex_none()
                                    .rounded_full()
                                    .flex()
                                    .items_center()
                                    .justify_center()
                                    .bg(primary_color.opacity(0.12))
                                    .child(svg().data(USER_SVG).size(px(20.0)).text_color(primary_color)),
                            )
                            .child(
                                v_flex()
                                    .min_w_0()
                                    .child(
                                        div()
                                            .text_size(px(13.0))
                                            .font_weight(FontWeight::BOLD)
                                            .overflow_hidden()
                                            .text_ellipsis()
                                            .whitespace_nowrap()
                                            .child(name),
                                    )
                                    .children(phone.map(|phone| {
                                        div().text_size(px(11.0)).opacity(0.6).child(phone)
                                    })),
                            ),
                    )
                    .children(jid.map(|jid| {
                        card_button("Message", MESSAGE_SQUARE_SVG, primary_color)
                            .id(format!("contact-{msg_id}-{index}"))
                            .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, window, cx| {
                                this.open_direct_chat(&jid, &chat_name, window, cx);
                            }))
                    }))
            }))
            .into_any_element()
    }

    /// Quote card for a reply to a status (story): the label "Status", then the
    /// status text or a word for its media, with the picture beside it.
    pub(crate) fn render_status_reply_card(
        reply: &StatusReplyMeta,
        base_url: &str,
        primary_color: Hsla,
        muted_text: Hsla,
        theme_muted: Hsla,
        chat_scale: u8,
        max_w: f32,
    ) -> AnyElement {
        let text = reply.content.as_deref().map(str::trim).filter(|t| !t.is_empty());
        let label = match (text, reply.status_type.as_str()) {
            (Some(text), _) => text.to_string(),
            (None, "image") => "Photo".to_string(),
            (None, "video") => "Video".to_string(),
            (None, "audio") => "Voice message".to_string(),
            (None, _) => "Status".to_string(),
        };
        // A video's `mediaUrl` is the clip, which `img` cannot draw.
        let thumbnail = (reply.status_type == "image")
            .then_some(reply.media_url.as_deref())
            .flatten()
            .filter(|url| !url.trim().is_empty())
            .map(|url| resolve_media_url(url, base_url));
        h_flex()
            .min_w_0()
            .max_w(px(max_w))
            .mb_1()
            .bg(theme_muted.opacity(0.35))
            .border_l_4()
            .border_color(primary_color)
            .rounded_r_lg()
            .overflow_hidden()
            .items_center()
            .justify_between()
            .gap_2()
            .child(
                v_flex()
                    .flex_1()
                    .min_w(px(0.0))
                    .px_2p5()
                    .py_1p5()
                    .overflow_hidden()
                    .child(
                        div()
                            .chat_text(0.75, 1.0, chat_scale)
                            .font_weight(FontWeight::BOLD)
                            .text_color(primary_color)
                            .child("Status"),
                    )
                    .child(
                        div()
                            .chat_text(0.75, 1.0, chat_scale)
                            .text_color(muted_text)
                            .overflow_hidden()
                            .line_clamp(2)
                            .child(label),
                    ),
            )
            .children(thumbnail.map(|url| {
                img(url).w(px(48.0)).h(px(48.0)).flex_shrink_0().object_fit(ObjectFit::Cover)
            }))
            .into_any_element()
    }

    /// Link preview card of a message (`extra.linkPreview`): picture, title,
    /// description and site. Clicking opens the link.
    pub(crate) fn render_link_preview_card(
        msg_id: &str,
        preview: &LinkPreviewMeta,
        base_url: &str,
        primary_color: Hsla,
        bubble_text: Rgba,
        chat_scale: u8,
        card_max_w: f32,
        cx: &mut Context<Self>,
    ) -> AnyElement {
        let tone: Hsla = bubble_text.into();
        let url = preview.url.clone();
        let host = {
            let rest = url.split_once("://").map_or(url.as_str(), |(_, rest)| rest);
            rest.split(['/', '?', '#']).next().unwrap_or(rest).trim_start_matches("www.").to_string()
        };
        let title = preview.title.as_deref().map(str::trim).filter(|t| !t.is_empty());
        let description = preview.description.as_deref().map(str::trim).filter(|t| !t.is_empty());
        let thumbnail = preview
            .thumbnail_url
            .as_deref()
            .filter(|t| !t.trim().is_empty())
            .map(|t| resolve_media_url(t, base_url));
        v_flex()
            .id(format!("link-preview-{msg_id}"))
            .w(px(CARD_WIDTH.min(card_max_w)))
            .max_w_full()
            .rounded_lg()
            .overflow_hidden()
            .cursor_pointer()
            .bg(tone.opacity(0.08))
            .border_l_4()
            .border_color(primary_color)
            .hover(move |s| s.bg(tone.opacity(0.14)))
            .on_mouse_down(MouseButton::Left, cx.listener(move |_this, _, _, cx| {
                cx.open_url(&url);
            }))
            .children(thumbnail.map(|thumb| {
                img(thumb)
                    .id(format!("link-preview-img-{msg_id}"))
                    .w_full()
                    .h(px(130.0))
                    .object_fit(ObjectFit::Cover)
            }))
            .child(
                v_flex()
                    .w_full()
                    .min_w_0()
                    .px_2p5()
                    .py_1p5()
                    .gap_0p5()
                    .children(title.map(|title| {
                        div()
                            .chat_text(0.8125, 1.1, chat_scale)
                            .font_weight(FontWeight::BOLD)
                            .text_color(tone)
                            .overflow_hidden()
                            .line_clamp(2)
                            .child(title.to_string())
                    }))
                    .children(description.map(|text| {
                        div()
                            .chat_text(0.75, 1.0, chat_scale)
                            .text_color(tone.opacity(0.75))
                            .overflow_hidden()
                            .line_clamp(3)
                            .child(text.to_string())
                    }))
                    .child(
                        div()
                            .chat_text(0.6875, 1.0, chat_scale)
                            .text_color(tone.opacity(0.55))
                            .overflow_hidden()
                            .line_clamp(1)
                            .child(host),
                    ),
            )
            .into_any_element()
    }

    pub(crate) fn render_album_card(
        chat_id: &str,
        msg_id: &str,
        album: &AlbumMeta,
        caption: &str,
        base_url: &str,
        primary_color: Hsla,
        bubble_text: Rgba,
        card_max_w: f32,
        cx: &mut Context<Self>,
    ) -> AnyElement {
        let card_w = CARD_WIDTH.min(card_max_w);
        let half_w = ((card_w - 4.0) / 2.0).max(40.0);
        let scale = card_w / CARD_WIDTH;
        let items = &album.items;
        let total = items.len();
        let display_count = total.min(4);
        let extra_count = total.saturating_sub(4);
        let expected_total = album.expected_image_count + album.expected_video_count;

        let render_tile = |idx: usize, w_px: f32, h_px: f32, show_more: usize| -> AnyElement {
            let item: &AlbumItemMeta = &items[idx];
            let is_video = item.media_type == "video";
            let thumb_src = item
                .thumbnail
                .as_deref()
                .filter(|t| !t.is_empty())
                .or_else(|| (!item.media_url.is_empty()).then_some(item.media_url.as_str()))
                .map(|u| resolve_media_url(u, base_url));
            let chat_id = chat_id.to_string();
            let all_items = items.clone();

            div()
                .id(format!("album-{msg_id}-tile-{idx}"))
                .relative()
                .w(px(w_px))
                .h(px(h_px))
                .rounded_lg()
                .overflow_hidden()
                .cursor_pointer()
                .bg(rgba(0x00000033))
                .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                    this.open_album_item(chat_id.clone(), all_items.clone(), idx, cx);
                }))
                .children(thumb_src.map(|url| {
                    img(url)
                        .id(format!("album-{msg_id}-img-{idx}"))
                        .w_full()
                        .h_full()
                        .object_fit(ObjectFit::Cover)
                }))
                .when(is_video, |el| {
                    el.child(
                        div()
                            .absolute()
                            .inset_0()
                            .flex()
                            .items_center()
                            .justify_center()
                            .bg(rgba(0x00000044))
                            .child(
                                div()
                                    .px_2()
                                    .py_1()
                                    .rounded_full()
                                    .bg(rgba(0x00000099))
                                    .text_size(px(11.0))
                                    .font_weight(FontWeight::BOLD)
                                    .text_color(rgb(0xffffff))
                                    .child("▶ Video"),
                            ),
                    )
                })
                .when(show_more > 0, |el| {
                    el.child(
                        div()
                            .absolute()
                            .inset_0()
                            .flex()
                            .items_center()
                            .justify_center()
                            .bg(rgba(0x00000088))
                            .text_size(px(20.0))
                            .font_weight(FontWeight::BOLD)
                            .text_color(rgb(0xffffff))
                            .child(format!("+{show_more}")),
                    )
                })
                .into_any_element()
        };

        let grid: AnyElement = if total == 0 {
            h_flex()
                .w(px(card_w))
                .max_w_full()
                .py_3()
                .px_2()
                .rounded_lg()
                .bg(primary_color.opacity(0.1))
                .items_center()
                .justify_center()
                .child(
                    div()
                        .text_xs()
                        .text_color(Hsla::from(bubble_text).opacity(0.75))
                        .child(if expected_total > 0 {
                            format!("🖼️ Album ({expected_total} media)...")
                        } else {
                            "🖼️ Album".to_string()
                        }),
                )
                .into_any_element()
        } else if display_count == 1 {
            render_tile(0, card_w, 180.0 * scale, 0)
        } else if display_count == 2 {
            h_flex()
                .w(px(card_w))
                .gap_1()
                .child(render_tile(0, half_w, 150.0 * scale, 0))
                .child(render_tile(1, half_w, 150.0 * scale, 0))
                .into_any_element()
        } else if display_count == 3 {
            v_flex()
                .w(px(card_w))
                .gap_1()
                .child(
                    h_flex()
                        .gap_1()
                        .child(render_tile(0, half_w, 110.0 * scale, 0))
                        .child(render_tile(1, half_w, 110.0 * scale, 0)),
                )
                .child(render_tile(2, card_w, 110.0 * scale, 0))
                .into_any_element()
        } else {
            v_flex()
                .w(px(card_w))
                .gap_1()
                .child(
                    h_flex()
                        .gap_1()
                        .child(render_tile(0, half_w, 110.0 * scale, 0))
                        .child(render_tile(1, half_w, 110.0 * scale, 0)),
                )
                .child(
                    h_flex()
                        .gap_1()
                        .child(render_tile(2, half_w, 110.0 * scale, 0))
                        .child(render_tile(3, half_w, 110.0 * scale, extra_count)),
                )
                .into_any_element()
        };

        let clean_caption = caption.trim();
        let has_caption = !clean_caption.is_empty() && clean_caption != "[Album]";

        v_flex()
            .w(px(card_w))
            .max_w_full()
            .gap_1p5()
            .child(grid)
            .when(has_caption, |el| {
                el.child(
                    div()
                        .text_size(px(13.0))
                        .text_color(bubble_text)
                        .child(clean_caption.to_string()),
                )
            })
            .into_any_element()
    }

    fn render_interactive_button_row(
        chat_id: &str,
        msg_id: &str,
        btn_id_prefix: &str,
        idx: usize,
        btn: &InteractiveButtonMeta,
        primary_color: Hsla,
        bubble_text: Rgba,
        cx: &mut Context<Self>,
    ) -> AnyElement {
        let label = if !btn.display_text.is_empty() {
            btn.display_text.clone()
        } else if let Some(t) = btn.title.as_deref().filter(|s| !s.is_empty()) {
            t.to_string()
        } else {
            "Action".to_string()
        };

        let icon = match btn.name.as_str() {
            "cta_url" => EXTERNAL_LINK_SVG,
            "cta_copy" => COPY_SVG,
            "single_select" => MESSAGE_SQUARE_SVG,
            _ => REPLY_SVG,
        };

        let chat_id = chat_id.to_string();
        let msg_id = msg_id.to_string();
        let btn_clone = btn.clone();
        let modal_title = label.clone();

        h_flex()
            .id(format!("{btn_id_prefix}-{idx}"))
            .w_full()
            .justify_center()
            .items_center()
            .gap_1p5()
            .px_2p5()
            .py_1p5()
            .rounded_lg()
            .cursor_pointer()
            .border_1()
            .border_color(Hsla::from(bubble_text).opacity(0.15))
            .bg(primary_color.opacity(0.10))
            .hover(move |s| s.bg(primary_color.opacity(0.20)))
            .child(svg().data(icon).size(px(13.0)).flex_shrink_0().text_color(primary_color))
            .child(
                div()
                    .min_w_0()
                    .truncate()
                    .text_size(px(12.0))
                    .font_weight(FontWeight::SEMIBOLD)
                    .text_color(primary_color)
                    .child(label),
            )
            .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                match btn_clone.name.as_str() {
                    "cta_url" => {
                        if let Some(ref url) = btn_clone.url {
                            cx.open_url(url);
                        }
                    }
                    "cta_copy" => {
                        if let Some(ref code) = btn_clone.copy_code {
                            cx.write_to_clipboard(ClipboardItem::new_string(code.clone()));
                            toast::success("Copied to clipboard", cx);
                        }
                    }
                    "single_select" => {
                        this.interactive_list_modal = Some((
                            chat_id.clone(),
                            msg_id.clone(),
                            modal_title.clone(),
                            btn_clone.sections.clone(),
                        ));
                        cx.notify();
                    }
                    _ => {
                        let reply_text = if !btn_clone.display_text.is_empty() {
                            btn_clone.display_text.clone()
                        } else {
                            btn_clone.id.clone().unwrap_or_default()
                        };
                        if !reply_text.is_empty() {
                            this.send_quick_reply_text(
                                chat_id.clone(),
                                Some(msg_id.clone()),
                                reply_text,
                                cx,
                            );
                        }
                    }
                }
            }))
            .into_any_element()
    }

    pub(crate) fn render_interactive_card(
        chat_id: &str,
        msg_id: &str,
        interactive: &InteractiveMeta,
        base_url: &str,
        primary_color: Hsla,
        bubble_text: Rgba,
        card_max_w: f32,
        cx: &mut Context<Self>,
    ) -> AnyElement {
        let header_media = interactive
            .media_url
            .as_deref()
            .filter(|u| !u.is_empty())
            .map(|u| resolve_media_url(u, base_url));
        let title = interactive.title.as_deref().map(str::trim).filter(|s| !s.is_empty());
        let footer = interactive.footer.as_deref().map(str::trim).filter(|s| !s.is_empty());

        let is_carousel = interactive.kind == "carousel" && !interactive.cards.is_empty();
        let card_w = (if is_carousel { 340.0 } else { CARD_WIDTH }).min(card_max_w);
        let carousel_item_w = 200.0_f32.min((card_w - 8.0).max(120.0));

        v_flex()
            .w(px(card_w))
            .max_w_full()
            .gap_1p5()
            .children(header_media.map(|url| {
                img(url)
                    .id(format!("interactive-hdr-{msg_id}"))
                    .w_full()
                    .h(px(140.0))
                    .rounded_lg()
                    .object_fit(ObjectFit::Cover)
            }))
            .children(title.map(|t| {
                div()
                    .text_size(px(14.0))
                    .font_weight(FontWeight::BOLD)
                    .text_color(bubble_text)
                    .child(t.to_string())
            }))
            .when(!interactive.body.trim().is_empty(), |el| {
                el.child(
                    div()
                        .text_size(px(13.0))
                        .text_color(bubble_text)
                        .child(interactive.body.clone()),
                )
            })
            .children(footer.map(|f| {
                div()
                    .text_size(px(11.0))
                    .text_color(Hsla::from(bubble_text).opacity(0.6))
                    .child(f.to_string())
            }))
            .when(!interactive.buttons.is_empty(), |el| {
                let btns = interactive.buttons.iter().enumerate().map(|(i, btn)| {
                    Self::render_interactive_button_row(
                        chat_id,
                        msg_id,
                        &format!("int-btn-{msg_id}"),
                        i,
                        btn,
                        primary_color,
                        bubble_text,
                        cx,
                    )
                });
                el.child(v_flex().pt_1().gap_1().children(btns))
            })
            .when(is_carousel, |el| {
                let cards = interactive.cards.iter().enumerate().map(|(ci, card): (usize, &InteractiveCardMeta)| {
                    let card_media = card
                        .media_url
                        .as_deref()
                        .filter(|u| !u.is_empty())
                        .map(|u| resolve_media_url(u, base_url));
                    let card_title = card.title.as_deref().map(str::trim).filter(|s| !s.is_empty());
                    let card_body = card.body.as_deref().map(str::trim).filter(|s| !s.is_empty());
                    let card_footer = card.footer.as_deref().map(str::trim).filter(|s| !s.is_empty());
                    let card_btns = card.buttons.iter().enumerate().map(|(bi, btn)| {
                        Self::render_interactive_button_row(
                            chat_id,
                            msg_id,
                            &format!("int-card-{msg_id}-{ci}"),
                            bi,
                            btn,
                            primary_color,
                            bubble_text,
                            cx,
                        )
                    });

                    v_flex()
                        .w(px(carousel_item_w))
                        .flex_shrink_0()
                        .rounded_xl()
                        .overflow_hidden()
                        .border_1()
                        .border_color(Hsla::from(bubble_text).opacity(0.15))
                        .bg(Hsla::from(bubble_text).opacity(0.05))
                        .children(card_media.map(|url| {
                            img(url)
                                .id(format!("int-card-img-{msg_id}-{ci}"))
                                .w_full()
                                .h(px(110.0))
                                .object_fit(ObjectFit::Cover)
                        }))
                        .child(
                            v_flex()
                                .p_2()
                                .gap_1()
                                .children(card_title.map(|t| {
                                    div()
                                        .text_size(px(12.5))
                                        .font_weight(FontWeight::BOLD)
                                        .text_color(bubble_text)
                                        .child(t.to_string())
                                }))
                                .children(card_body.map(|b| {
                                    div()
                                        .text_size(px(11.5))
                                        .text_color(Hsla::from(bubble_text).opacity(0.85))
                                        .child(b.to_string())
                                }))
                                .children(card_footer.map(|f| {
                                    div()
                                        .text_size(px(10.5))
                                        .text_color(Hsla::from(bubble_text).opacity(0.55))
                                        .child(f.to_string())
                                }))
                                .child(v_flex().pt_1().gap_1().children(card_btns)),
                        )
                });
                el.child(
                    h_flex()
                        .id(format!("int-carousel-{msg_id}"))
                        .w_full()
                        .min_w_0()
                        .gap_2()
                        .pt_1()
                        .overflow_x_scroll()
                        .children(cards),
                )
            })
            .into_any_element()
    }

    pub(crate) fn render_interactive_list_modal(
        &mut self,
        theme: ActiveTokens,
        primary_color: Hsla,
        text_color: Hsla,
        muted_text: Hsla,
        cx: &mut Context<Self>,
    ) -> Option<AnyElement> {
        let (chat_id, msg_id, title, sections) = self.interactive_list_modal.clone()?;
        let surface = cx.surface();
        let scrim = surface.scrim;
        let dialog_bg = surface.dialog;
        let dialog_border = surface.border;

        let section_els = sections.into_iter().enumerate().map(|(si, sec)| {
            let sec_title = sec.title.as_deref().map(str::trim).filter(|s| !s.is_empty()).map(str::to_string);
            let rows = sec.rows.into_iter().enumerate().map(|(ri, row)| {
                let row_title = row.title.clone();
                let row_desc = row.description.clone().filter(|d| !d.trim().is_empty());
                let cid = chat_id.clone();
                let mid = msg_id.clone();
                let reply = if !row.title.is_empty() { row.title.clone() } else { row.id.clone() };
                v_flex()
                    .id(format!("int-list-row-{si}-{ri}"))
                    .w_full()
                    .px_3()
                    .py_2()
                    .rounded_lg()
                    .cursor_pointer()
                    .hover(move |s| s.bg(theme.muted.opacity(0.45)))
                    .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                        this.interactive_list_modal = None;
                        if !reply.is_empty() {
                            this.send_quick_reply_text(
                                cid.clone(),
                                Some(mid.clone()),
                                reply.clone(),
                                cx,
                            );
                        }
                        cx.notify();
                    }))
                    .child(div().text_sm().font_weight(FontWeight::MEDIUM).text_color(text_color).child(row_title))
                    .children(row_desc.map(|d| div().text_xs().text_color(muted_text).child(d)))
            });

            v_flex()
                .w_full()
                .gap_1()
                .children(sec_title.map(|t| {
                    div()
                        .px_3()
                        .pt_1()
                        .text_xs()
                        .font_weight(FontWeight::BOLD)
                        .text_color(primary_color)
                        .child(t)
                }))
                .children(rows)
        });

        let entity = cx.entity().downgrade();
        Some(
            wabot_ui::components::overlay::Modal::new("interactive-list-modal")
                .animated(false)
                .on_dismiss(move |_, cx| {
                    let _ = entity.update(cx, |this, cx| {
                        this.interactive_list_modal = None;
                        cx.notify();
                    });
                })
                .render(
                    cx,
                    wabot_ui::components::overlay::modal_surface(cx)
                        .w(px(360.0))
                        .max_h(px(460.0))
                        .p_4()
                        .gap_3()
                        .child(
                    h_flex()
                        .justify_between()
                        .items_center()
                        .child(div().text_base().font_weight(FontWeight::BOLD).text_color(text_color).child(title))
                        .child(
                            div()
                                .id("close-int-list-modal")
                                .cursor_pointer()
                                .p_1()
                                .rounded_md()
                                .hover(|s| s.bg(theme.muted.opacity(0.4)))
                                .child(svg().data(X_SVG).size(px(16.0)).text_color(muted_text))
                                .on_mouse_down(MouseButton::Left, cx.listener(|this, _, _, cx| {
                                    cx.stop_propagation();
                                    this.interactive_list_modal = None;
                                    cx.notify();
                                })),
                        ),
                )
                .child(
                    v_flex()
                        .id("int-list-scroll")
                        .flex_1()
                        .overflow_y_scroll()
                        .gap_2()
                        .children(section_els),
                ),
                ),
        )
    }
}

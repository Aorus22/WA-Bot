use wabot_ui::components::emoji_picker::EMOJI_FONT_FAMILY;
use crate::*;
use wabot_core::theme::surface::SurfaceExt;
use gpui_component::theme::Colorize as _;

impl ChatView {
    /// One message bubble row (avatar/sender in groups, quoted reply, media, text, ticks, reactions).
    pub(crate) fn render_message_bubble(
        this: &mut ChatView,
        index: usize,
        window: &mut Window,
        cx: &mut Context<ChatView>,
        is_group_chat: bool,
        list_width: f32,
    ) -> AnyElement {
        let theme = *cx.app_theme();
        let shape = cx.shape();
        let surface = cx.surface();
        let chat_scale = ThemeManager::global(cx).chat_font_scale;
        let primary_color = theme.primary;
        let muted_text = theme.muted_foreground;
        let base_url = if cx.has_global::<AuthState>() {
            AuthState::global(cx).base_url.clone()
        } else {
            "http://127.0.0.1:3000/api".to_string()
        };
        if let Some(r_msg) = this.cached_render_messages.get(index - 1) {
            let msg_idx = index - 1;
            let is_from_me = r_msg.is_from_me;
            let max_bubble_w =
                bubble_max_width(list_width, !is_from_me && is_group_chat, this.select_mode);
            let media_max_w = (max_bubble_w - 10.0).max(120.0);
            let card_max_w = (max_bubble_w - 30.0).max(120.0);
            let is_first_in_sequence = if msg_idx > 0 {
                if let Some(prev) = this.cached_render_messages.get(msg_idx - 1) {
                    prev.msg.from != r_msg.msg.from
                } else {
                    true
                }
            } else {
                true
            };

            let sender_jid = r_msg.msg.from.clone();
            let sender_name = r_msg.msg.sender_name.clone().unwrap_or_else(|| {
                sender_jid.split('@').next().unwrap_or(&sender_jid).to_string()
            });
            let sender_color = avatar_color_for(&sender_jid);

            let (content, mention_spans) = render_message_mentions_with_spans(&r_msg.content, &r_msg.msg, this.group_info.as_ref());
            let time_str = r_msg.time_str.clone();
            let ticks = r_msg.ticks;
            let reply_to_id = r_msg.msg.reply_to_id.clone();
            // A reply to a status quotes the status (its own card), not a message.
            let status_reply = r_msg.msg.extra.as_ref().and_then(|extra| extra.status_reply.clone());
            let quoted = r_msg.quoted.clone().or_else(|| reply_to_id.as_ref().map(|_| {
                ("Message".to_string(), "Open original message".to_string())
            })).filter(|_| status_reply.is_none());
            let link_preview = r_msg.msg.extra.as_ref().and_then(|extra| extra.link_preview.clone());
            let is_pinned = this.is_pinned(&r_msg.msg.id);
            // The quoted line is cached as raw text; resolve the original's
            // mentions here so it shows names instead of numeric IDs.
            let quoted_original = reply_to_id
                .as_deref()
                .and_then(|rid| this.cached_render_messages.iter().find(|m| m.msg.id == rid))
                .map(|m| m.msg.clone());
            let quoted = quoted.map(|(sender, line)| {
                let (line, spans) = match quoted_original.as_ref() {
                    Some(original) => render_message_mentions_with_spans(&line, original, this.group_info.as_ref()),
                    None => (line, Vec::new()),
                };
                // A picture, voice note or file has no text to quote: say what it is.
                let is_placeholder = line.trim().is_empty() || (line.starts_with('[') && line.ends_with(']'));
                match quoted_original.as_ref() {
                    Some(original) if is_placeholder => (sender, quote_media_label(original), Vec::new()),
                    _ => (sender, line, spans),
                }
            });
            // Pictures and stickers show a small thumbnail at the end of the quote.
            let quoted_thumb = quoted_original
                .as_ref()
                .filter(|m| matches!(m.message_type.as_str(), "image" | "sticker" | "gif"))
                .and_then(|m| m.media_url.as_deref())
                .map(|url| resolve_media_url(url, &base_url));
            let msg_clone = r_msg.msg.clone();

            let msg_type = r_msg.msg.message_type.as_str();
            let is_image = is_image_message(&r_msg.msg);
            let is_sticker = msg_type == "sticker" || (r_msg.msg.media_url.is_some() && content == "[Sticker]");
            let is_video = msg_type == "video" || (r_msg.msg.media_url.is_some() && content == "[Video]");
            let ai_audio = r_msg.msg.extra.as_ref().and_then(|e| e.ai.as_ref()).and_then(|ai| ai.audio_url.as_ref());
            let is_audio = ai_audio.is_some() || matches!(msg_type, "audio" | "ptt" | "voice")
                || (r_msg.msg.media_url.is_some() && matches!(content.as_str(), "[Voice Message]" | "[Audio]"));
            // Documents keep their file name as content, so the type
            // (or a file extension) is the only reliable signal.
            let doc_file_name = content.clone();
            let is_document = msg_type == "document"
                || (r_msg.msg.media_url.is_some()
                    && looks_like_document_name(&doc_file_name));
            let image_has_caption = is_image
                && !content.is_empty()
                && content != "[Image]";
            let video_has_caption = is_video && !content.is_empty() && content != "[Video]";
            // Video shows like a picture: its thumbnail, sized the same way.
            let video_thumbnail = if is_video {
                r_msg.msg.extra.as_ref()
                    .and_then(|extra| extra.thumbnail.as_deref())
                    .map(|url| resolve_media_url(url, &base_url))
            } else {
                None
            };
            let show_image_timestamp = (is_image && r_msg.msg.media_url.is_some() && !image_has_caption)
                || (is_video && !video_has_caption);

            let is_dark_bg = theme.background.l < 0.5;
            // WhatsApp Web's mention colour.
            let selection_color: Hsla = if is_dark_bg { rgba(0xffffff40).into() } else { rgba(0x00000026).into() };
            let mention_color: Hsla = if is_dark_bg { rgb(0x06cf9c).into() } else { rgb(0x008069).into() };
            let link_color: Hsla = if is_dark_bg { rgb(0x53bdeb).into() } else { rgb(0x027eb5).into() };
            let (bubble_bg, bubble_text) = if is_sticker {
                (rgba(0x00000000), if is_dark_bg { rgb(0xe9edef) } else { rgb(0x303030) })
            } else if cx.design_system().chat.palette_bubbles {
                if is_from_me {
                    (
                                            theme.accent.mix_oklab(surface.view, 0.20).into(),
                                            theme.foreground.into(),
                                        )
                } else {
                    (surface.card.into(), theme.foreground.into())
                }
            } else if let Some(c) = theme.chat {
                // Preset-defined bubbles (WhatsApp theme).
                if is_from_me {
                    (c.bubble_out.into(), c.bubble_out_text.into())
                } else {
                    (c.bubble_in.into(), c.bubble_in_text.into())
                }
            } else if is_dark_bg {
                if is_from_me {
                    (rgb(0x005c4b), rgb(0xe9edef))
                } else {
                    (rgb(0x202c33), rgb(0xe9edef))
                }
            } else {
                if is_from_me {
                    (rgb(0xdcf8c6), rgb(0x303030))
                } else {
                    (rgb(0xffffff), rgb(0x303030))
                }
            };

            let rich_card: Option<AnyElement> = if let Some(ai) = r_msg.msg.extra.as_ref().and_then(|e| e.ai.as_ref()) {
                Some(Self::render_ai_card(
                    &r_msg.msg,
                    ai,
                    &mut this.ai_reveal,
                    &mut this.ai_reveal_timer_active,
                    &base_url,
                    primary_color,
                    bubble_text,
                    chat_scale,
                    card_max_w,
                    cx,
                ))
            } else {
                match (msg_type, r_msg.msg.extra.as_ref()) {
                    ("poll", Some(extra)) => extra.poll.as_ref().map(|poll| {
                        let chat_id = this.selected_chat_id.clone().unwrap_or_default();
                        Self::render_poll_card(&chat_id, &r_msg.msg.id, poll, primary_color, bubble_text, card_max_w, cx)
                    }),
                    ("location", Some(extra)) => extra.location.as_ref().map(|location| {
                        Self::render_location_card(&r_msg.msg.id, location, &base_url, primary_color, card_max_w, cx)
                    }),
                    ("contact", Some(extra)) => extra.contact.as_ref().map(|contact| {
                        Self::render_contact_card(&r_msg.msg.id, contact, primary_color, card_max_w, cx)
                    }),
                    ("album", Some(extra)) => extra.album.as_ref().map(|album| {
                        let chat_id = this.selected_chat_id.clone().unwrap_or_default();
                        Self::render_album_card(&chat_id, &r_msg.msg.id, album, &content, &base_url, primary_color, bubble_text, card_max_w, cx)
                    }),
                    ("album", None) if r_msg.msg.status == "pending" => Some(
                        h_flex()
                            .w(px(260.0_f32.min(card_max_w)))
                            .max_w_full()
                            .py_3()
                            .px_3()
                            .gap_2p5()
                            .rounded_lg()
                            .bg(primary_color.opacity(0.1))
                            .items_center()
                            .justify_center()
                            .child(Spinner::new().color(primary_color))
                            .child(
                                div()
                                    .text_xs()
                                    .text_color(Hsla::from(bubble_text).opacity(0.8))
                                    .child("Uploading album..."),
                            )
                            .into_any_element(),
                    ),
                    ("interactive", Some(extra)) => extra.interactive.as_ref().map(|interactive| {
                        let chat_id = this.selected_chat_id.clone().unwrap_or_default();
                        Self::render_interactive_card(&chat_id, &r_msg.msg.id, interactive, &base_url, primary_color, bubble_text, card_max_w, cx)
                    }),
                    _ => None,
                }
            };
            let has_rich_card = rich_card.is_some();
            let has_edits = r_msg.msg.extra.as_ref().is_some_and(|extra| !extra.edits.is_empty());

            // Pin / star / disappearing icons that sit beside the time.
            let footer_marks = (!show_image_timestamp)
                .then(|| Self::footer_marks(&r_msg.msg, is_pinned, Hsla::from(bubble_text)));
            let overlay_marks = if show_image_timestamp {
                Self::footer_marks(&r_msg.msg, is_pinned, rgb(0xffffff).into())
            } else {
                Vec::new()
            };

            // Time and ticks drawn over a picture or video without a caption.
            let timestamp_overlay = show_image_timestamp.then(|| {
                                h_flex()
                                    .absolute()
                                    .right(px(6.0))
                                    .bottom(px(6.0))
                                    .items_center()
                                    .gap_1()
                                    .px_1p5()
                                    .py(px(2.0))
                                    .rounded_lg()
                                    .bg(rgba(0x00000099))
                                    .children(overlay_marks)
                                    .child(
                                        div()
                                            .chat_text(0.75, 1.0, chat_scale)
                                            .text_color(rgb(0xffffff))
                                            .child(time_str.clone()),
                                    )
                                    .children(if is_from_me {
                                        match ticks {
                                            MessageTicks::Read => Some(
                                                svg()
                                                    .data(CHECK_CHECK_SVG)
                                                    .size(px(14.0))
                                                    .text_color(rgb(0x53bdeb)),
                                            ),
                                            MessageTicks::Delivered => Some(
                                                svg()
                                                    .data(CHECK_CHECK_SVG)
                                                    .size(px(14.0))
                                                    .text_color(rgb(0xffffff).opacity(0.8)),
                                            ),
                                            MessageTicks::Sent => Some(
                                                svg()
                                                    .data(CHECK_SVG)
                                                    .size(px(14.0))
                                                    .text_color(rgb(0xffffff).opacity(0.8)),
                                            ),
                                            MessageTicks::Failed => Some(
                                                svg()
                                                    .data(X_SVG)
                                                    .size(px(12.0))
                                                    .text_color(rgb(0xef4444)),
                                            ),
                                            MessageTicks::None => None,
                                        }
                                    } else {
                                        None
                                    })
            });

            let is_highlighted = this.highlighted_message_id.as_deref() == Some(&r_msg.msg.id);
            let fresh_glow_key = (!is_sticker && !is_highlighted)
                .then(|| this.fresh_arrival_key(&r_msg.msg.id))
                .flatten();
            let base_bubble_bg: Hsla = bubble_bg.into();
            let final_bubble_bg = if is_highlighted { theme.primary.opacity(0.35) } else { base_bubble_bg };
            // Like WhatsApp: fit the picture inside the bounded frame keeping its
            // aspect ratio, enlarging small ones to fill it. Only extreme aspect
            // ratios hit the minimum size and get cover-cropped; everything else
            // shows in full. The bubble is exactly as wide as the picture, so a
            // caption wraps to the picture's width instead of widening the bubble.
            let dims_source: Option<Option<String>> = if is_image {
                r_msg.msg.media_url.as_ref().map(|m_url| Some(resolve_media_url(m_url, &base_url)))
            } else if is_video {
                Some(video_thumbnail.clone())
            } else {
                None
            };
            let image_dims: Option<(f32, f32)> = {
                dims_source.map(|source| {
                    let natural = source.and_then(|full_url| {
                        if let Some(dims) = this.image_dims_cache.get(&full_url).copied() {
                            return Some(dims);
                        }
                        match preview_load_state(&full_url, window, cx) {
                            PreviewLoad::Ready(nw, nh) if nw > 0.0 && nh > 0.0 => {
                                if this.image_dims_cache.len() >= 4096 {
                                    this.image_dims_cache.clear();
                                }
                                this.image_dims_cache.insert(full_url, (nw, nh));
                                Some((nw, nh))
                            }
                            _ => None,
                        }
                    });
                    fit_media_dims(natural, media_max_w)
                })
            };
            let quote_max_w = if is_image || is_video {
                image_dims.map(|(w, _)| w).unwrap_or(media_max_w)
            } else {
                card_max_w
            };
            let mut bubble = if is_image || is_video {
                // Media bubbles sit close to the thumbnail; text bubbles keep the
                // roomier text padding.
                // `px_1` is 4px a side, hence the 8px added to the picture's width.
                let media_bubble = v_flex().min_w_0().max_w(px(max_bubble_w)).px_1().py_1();
                match image_dims {
                    Some((image_w, _)) => media_bubble.w(px(image_w + 8.0)),
                    None => media_bubble,
                }
            } else {
                v_flex()
                    .min_w_0()
                    .max_w(px(max_bubble_w))
                    .px_3p5()
                    .py_2()
            }
                .rounded(px(shape.radius_bubble))
                .when(cx.design_system().chat.tail_corner && is_from_me, |bubble| {
                    bubble.rounded_br(px(shape.radius_bubble_tail))
                })
                .when(cx.design_system().chat.tail_corner && !is_from_me, |bubble| {
                    bubble.rounded_bl(px(shape.radius_bubble_tail))
                })
                .bg(if is_sticker { gpui::Background::from(final_bubble_bg) } else { surface.glass(final_bubble_bg) })
                .when(shape.shadows, |b| b.shadow_sm())
                .gap_1();
            if is_highlighted {
                bubble = bubble.border_2().border_color(primary_color);
            } else if !is_sticker {
                // Keep a 1px transparent border reserved so the arrival glow pulse
                // animates only border color (zero layout shift).
                bubble = bubble.border_1().border_color(if cx.design_system().chat.bubble_bordered { surface.card_stroke } else { gpui::transparent_black() });
            }
            let bubble = bubble
                // Right-click opens Context Menu popover!
                .on_mouse_down(
                    MouseButton::Right,
                    cx.listener({
                        let m = msg_clone.clone();
                        let me = is_from_me;
                        move |this, ev: &MouseDownEvent, _, cx| {
                            this.context_menu = Some(MessageContextMenu {
                                msg: m.clone(),
                                is_from_me: me,
                                position: ev.position,
                                reaction_picker: false,
                                pin_picker: false,
                            });
                            cx.notify();
                        }
                    }),
                )
                // Forwarded indicator matching Web
                .children((r_msg.msg.forwarded == Some(true)).then(|| {
                    let fwd_color = if is_sticker {
                        muted_text
                    } else {
                        Hsla::from(bubble_text).opacity(0.65)
                    };
                    h_flex()
                        .items_center()
                        .gap_1()
                        .when(is_image || is_video, |el| el.px_2p5().pt_1())
                        .child(
                            svg()
                                .data(FORWARD_SVG)
                                .size(px(12.0))
                                .text_color(fwd_color),
                        )
                        .child(
                            div()
                                .chat_text(0.70, 1.0, chat_scale)
                                .italic()
                                .text_color(fwd_color)
                                .child("Forwarded"),
                        )
                }))
                // Quoted reply box matching Web
                .children(if let Some((q_sender, q_line, q_spans)) = quoted {
                    let quote_hover_bg = theme.muted.opacity(0.6);
                    Some(
                        h_flex()
                            .id(format!("quote-{}", r_msg.msg.id))
                            .min_w_0()
                            .max_w(px(quote_max_w))
                            .cursor_pointer()
                            .mb_1()
                            .items_center()
                            .gap_2()
                            .px_2p5()
                            .py_1p5()
                            .bg(theme.muted.opacity(0.35))
                            .hover(move |s| s.bg(quote_hover_bg))
                            .border_l_4()
                            .border_color(primary_color)
                            .rounded_r_lg()
                            .overflow_hidden()
                            .on_mouse_down(MouseButton::Left, cx.listener({
                                let target = reply_to_id.clone();
                                move |this, _, _, cx| {
                                    cx.stop_propagation();
                                    if let Some(target) = target.as_deref() {
                                        this.navigate_to_message(target, cx);
                                    }
                                }
                            }))
                            .child(
                                v_flex()
                                    .flex_1()
                                    .min_w_0()
                                    .overflow_hidden()
                                    .child(
                                        div()
                                            .min_w_0()
                                            .truncate()
                                            .chat_text(0.75, 1.0, chat_scale)
                                            .font_weight(FontWeight::BOLD)
                                            .text_color(primary_color)
                                            .child(q_sender),
                                    )
                                    .child(
                                        div()
                                            .w_full()
                                            .min_w_0()
                                            .chat_text(0.75, 1.0, chat_scale)
                                            .text_color(muted_text)
                                            .overflow_hidden()
                                            .line_clamp(2)
                                            .text_ellipsis()
                                            .child(
                                                StyledText::new(q_line).with_highlights(q_spans.into_iter().map(|span| {
                                                    (span.range, HighlightStyle {
                                                        color: Some(mention_color),
                                                        font_weight: Some(FontWeight::MEDIUM),
                                                        ..Default::default()
                                                    })
                                                })),
                                            ),
                                    ),
                            )
                            .children(quoted_thumb.map(|url| {
                                this.image_assets.track_loaded(&url, window, cx);
                                this.active_chat_media_urls.insert(url.clone());
                                img(url)
                                    .id(format!("quote-thumb-{}", r_msg.msg.id))
                                    .w(px(40.0))
                                    .h(px(40.0))
                                    .flex_shrink_0()
                                    .rounded_md()
                                    .object_fit(ObjectFit::Cover)
                            })),
                    )
                } else {
                    None
                })
                // Deleted for everyone by the sender; we keep it and say so.
                .children(r_msg.msg.revoked_at.map(|_| {
                    div()
                        .mb_1()
                        .text_xs()
                        .italic()
                        .text_color(rgb(0xe5484d))
                        .child("🚫 Deleted for everyone · kept here")
                }))
                // Quote of the status this message replies to
                .children(status_reply.as_ref().map(|reply| {
                    Self::render_status_reply_card(reply, &base_url, primary_color, muted_text, theme.muted, chat_scale, quote_max_w)
                }))
                // Media attachment: Image or Sticker
                .children({
                    let is_pending = r_msg.msg.status == "pending";
                    if is_image {
                        if let Some(ref m_url) = r_msg.msg.media_url {
                            let full_url = resolve_media_url(m_url, &base_url);
                            let click_url = full_url.clone();
                            let (image_w, image_h) = image_dims.unwrap_or((
                                MESSAGE_IMAGE_MIN_WIDTH,
                                MESSAGE_IMAGE_MIN_HEIGHT,
                            ));
                            // gpui has no mipmaps, so a full-size picture drawn this
                            // small comes out aliased; hand it a copy at the size the
                            // bubble shows it instead (see `media::thumbnail`).
                            let picture = bubble_picture(
                                &mut this.bubble_pictures,
                                &full_url,
                                (image_w, image_h),
                                window,
                                cx,
                            );
                            if picture.is_none() {
                                // Animated GIF/WebP or small images stay in GPUI's
                                // asset cache directly; track them under the byte budget.
                                this.image_assets.track_loaded(&full_url, window, cx);
                                this.active_chat_media_urls.insert(full_url.clone());
                            }
                            let frame = div()
                                .w(px(image_w))
                                .h(px(image_h))
                                .rounded_xl()
                                .overflow_hidden()
                                .relative()
                                .when(!is_pending, |f| {
                                    f.cursor_pointer().on_mouse_down(MouseButton::Left, cx.listener({
                                        let u = click_url.clone();
                                        let open_msg = r_msg.msg.clone();
                                        let open_chat = r_msg.msg.chat_id.clone();
                                        move |this, _, _, cx| {
                                            this.open_preview(u.clone(), Some((open_chat.clone(), open_msg.clone())), cx);
                                        }
                                    }))
                                })
                                .child(
                                    // The id is what lets gpui key frame state for
                                    // multi-frame GIF/WebP; without it only the first
                                    // frame ever renders.
                                    img(match picture {
                                        Some(picture) => ImageSource::Render(picture),
                                        None => match m_url.strip_prefix(LOCAL_MEDIA_PREFIX) {
                                            Some(path) => ImageSource::from(std::path::PathBuf::from(path)),
                                            None => ImageSource::from(full_url),
                                        },
                                    })
                                        .id(format!("msg-image-{}-{}", r_msg.msg.id, this.anim_epoch))
                                        .w(px(image_w))
                                        .h(px(image_h))
                                        .rounded_xl()
                                        .object_fit(ObjectFit::Cover)
                                )
                                .when(is_pending, |f| f.child(media_uploading_overlay()));
                            let frame = frame.children(timestamp_overlay);
                            Some(frame.into_any_element())
                        } else if is_pending {
                            let (image_w, image_h) = image_dims.unwrap_or((
                                MESSAGE_IMAGE_MIN_WIDTH,
                                MESSAGE_IMAGE_MIN_HEIGHT,
                            ));
                            Some(
                                div()
                                    .w(px(image_w))
                                    .h(px(image_h))
                                    .rounded_xl()
                                    .overflow_hidden()
                                    .relative()
                                    .bg(rgb(0x111b21))
                                    .child(media_uploading_overlay())
                                    .children(timestamp_overlay)
                                    .into_any_element(),
                            )
                        } else {
                            None
                        }
                    } else if is_sticker {
                        if let Some(ref m_url) = r_msg.msg.media_url {
                            let full_url = resolve_media_url(m_url, &base_url);
                            let click_url = full_url.clone();
                            let sticker_audio_url = r_msg
                                .msg
                                .extra
                                .as_ref()
                                .and_then(|e| e.sticker_audio_url.as_deref())
                                .map(|u| resolve_media_url(u, &base_url));
                            let is_playing_audio = sticker_audio_url.is_some()
                                && crate::media::sticker_audio::is_playing(&r_msg.msg.id);
                            this.image_assets.track_loaded(&full_url, window, cx);
                            this.active_chat_media_urls.insert(full_url.clone());
                            Some(
                                div()
                                    .relative()
                                    .w(px(160.0))
                                    .h(px(160.0))
                                    .when(!is_pending, |el| {
                                        el.cursor_pointer()
                                            // Web parity: tapping a sound sticker toggles its audio;
                                            // regular stickers open in the full-screen viewer.
                                            .on_mouse_down(MouseButton::Left, cx.listener({
                                                let open_msg = r_msg.msg.clone();
                                                let open_chat = r_msg.msg.chat_id.clone();
                                                let audio_url = sticker_audio_url.clone();
                                                move |this, _, _, cx| {
                                                    if let Some(ref audio) = audio_url {
                                                        let duration_hint = open_msg.extra.as_ref().and_then(|e| e.sticker_audio_duration);
                                                        this.toggle_message_audio(&open_msg.id, audio, duration_hint, cx);
                                                    } else {
                                                        this.open_preview(click_url.clone(), Some((open_chat.clone(), open_msg.clone())), cx);
                                                    }
                                                }
                                            }))
                                    })
                                    .child(
                                        img(full_url)
                                            .id(format!("msg-sticker-{}-{}", r_msg.msg.id, this.anim_epoch))
                                            .w(px(160.0))
                                            .h(px(160.0))
                                            .object_fit(ObjectFit::Contain)
                                    )
                                    .when(is_pending, |el| el.child(media_uploading_overlay()))
                                    .when(!is_pending && sticker_audio_url.is_some(), |el| {
                                        el.child(
                                            div()
                                                .absolute()
                                                .bottom_1()
                                                .left_1()
                                                .w(px(24.0))
                                                .h(px(24.0))
                                                .rounded_full()
                                                .flex()
                                                .items_center()
                                                .justify_center()
                                                .bg(if is_playing_audio {
                                                    primary_color
                                                } else {
                                                    gpui::black().opacity(0.55)
                                                })
                                                .child(
                                                    svg()
                                                        .data(wabot_core::assets::icons::VOLUME_2_SVG)
                                                        .size(px(14.0))
                                                        .text_color(gpui::white()),
                                                ),
                                        )
                                    })
                                    .into_any_element()
                            )
                        } else if is_pending {
                            Some(
                                div()
                                    .relative()
                                    .w(px(160.0))
                                    .h(px(160.0))
                                    .rounded_xl()
                                    .overflow_hidden()
                                    .bg(rgba(0x00000022))
                                    .child(media_uploading_overlay())
                                    .into_any_element(),
                            )
                        } else {
                            None
                        }
                    } else if is_video {
                        let video_url = r_msg.msg.media_url.as_ref().map(|url| resolve_media_url(url, &base_url));
                        if let Some(ref thumb_url) = video_thumbnail {
                            this.image_assets.track_loaded(thumb_url, window, cx);
                            this.active_chat_media_urls.insert(thumb_url.clone());
                        }
                        let (video_w, video_h) = image_dims.unwrap_or((MESSAGE_IMAGE_MIN_WIDTH, MESSAGE_IMAGE_MIN_HEIGHT));
                        Some(
                            video_preview_with_loading(
                                format!("msg-video-{}", r_msg.msg.id),
                                video_thumbnail.clone(),
                                video_w,
                                video_h,
                                is_pending,
                            )
                                .id(SharedString::from(format!("msg-video-frame-{}", r_msg.msg.id)))
                                .children(timestamp_overlay)
                                .when(!is_pending, |el| {
                                    el.cursor_pointer().on_mouse_down(MouseButton::Left, cx.listener({
                                        let open_msg = r_msg.msg.clone();
                                        move |this, _, _, cx| match &video_url {
                                            Some(url) => this.open_video(url.clone(), Some((open_msg.chat_id.clone(), open_msg.clone())), cx),
                                            None => toast::error("This video was not downloaded", cx),
                                        }
                                    }))
                                })
                                .into_any_element(),
                        )
                    } else if is_audio {
                        let is_voice_note = msg_type == "ptt" || msg_type == "voice" || content == "[Voice Message]";
                        let audio_url = ai_audio.or(r_msg.msg.media_url.as_ref()).map(|u| resolve_media_url(u, &base_url));
                        let progress = crate::media::sticker_audio::playback_progress(&r_msg.msg.id);
                        let is_playing = progress.is_some();
                        let label = if is_voice_note { "Voice message" } else { "Audio" };
                        let icon_svg = if is_voice_note { MIC_SVG } else { VOLUME_2_SVG };
                        let text_col: Hsla = bubble_text.into();

                        if let Some(full_audio_url) = audio_url {
                            // Deterministic 26-bar waveform seeded from message id.
                            let mut hash: u64 = 0xcbf29ce484222325;
                            for b in r_msg.msg.id.as_bytes() {
                                hash ^= *b as u64;
                                hash = hash.wrapping_mul(0x100000001b3);
                            }
                            const BAR_COUNT: usize = 26;
                            let filled_bars: usize = match progress {
                                Some((elapsed, Some(dur))) if dur > 0.0 => {
                                    ((elapsed / dur).clamp(0.0, 1.0) * BAR_COUNT as f32).ceil() as usize
                                }
                                Some((elapsed, _)) => {
                                    (((elapsed / 12.0) % 1.0).clamp(0.08, 1.0) * BAR_COUNT as f32).ceil() as usize
                                }
                                None => 0,
                            };
                            let fmt_secs = |secs: f32| -> String {
                                let s = secs.max(0.0).floor() as u32;
                                format!("{}:{:02}", s / 60, s % 60)
                            };
                            let time_label = if is_pending {
                                "Uploading...".to_string()
                            } else {
                                match progress {
                                    Some((elapsed, Some(dur))) => format!("{} / {}", fmt_secs(elapsed), fmt_secs(dur)),
                                    Some((elapsed, None)) => fmt_secs(elapsed),
                                    None => label.to_string(),
                                }
                            };

                            let audio_w = 268.0_f32.min(card_max_w);
                            let bar_slot_w = ((audio_w - 50.0) / BAR_COUNT as f32).clamp(3.0, 6.0);
                            let bar_fill_w = (bar_slot_w - 1.5).clamp(2.0, 3.0);
                            let bars: Vec<AnyElement> = (0..BAR_COUNT)
                                .map(|i| {
                                    hash = hash.wrapping_mul(6364136223846793005).wrapping_add(1442695040888963407);
                                    let raw = ((hash >> 32) % 100) as f32 / 100.0;
                                    // Taper ends slightly for a natural voice-note silhouette.
                                    let edge = ((i as f32 + 0.5) / BAR_COUNT as f32 * std::f32::consts::PI).sin();
                                    let height_px = 5.0 + (raw * 0.7 + edge * 0.3) * 19.0;
                                    let bar_color = if i < filled_bars {
                                        primary_color
                                    } else {
                                        text_col.opacity(0.32)
                                    };
                                    let fraction = i as f32 / BAR_COUNT as f32;
                                    let seek_msg_id = r_msg.msg.id.clone();
                                    let seek_url = full_audio_url.clone();
                                    div()
                                        .id(SharedString::from(format!("msg-audio-bar-{}-{}", r_msg.msg.id, i)))
                                        .w(px(bar_slot_w))
                                        .h(px(26.0))
                                        .flex()
                                        .items_center()
                                        .justify_center()
                                        .when(!is_pending, |el| {
                                            el.cursor_pointer().on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                                                cx.stop_propagation();
                                                this.seek_message_audio(&seek_msg_id, &seek_url, fraction, None, cx);
                                            }))
                                        })
                                        .child(
                                            div()
                                                .w(px(bar_fill_w))
                                                .h(px(height_px))
                                                .rounded_full()
                                                .bg(bar_color),
                                        )
                                        .into_any_element()
                                })
                                .collect();

                            let btn_bg = if is_playing {
                                primary_color
                            } else {
                                primary_color.opacity(0.88)
                            };
                            let btn_hover = primary_color;

                            Some(
                                h_flex()
                                    .id(SharedString::from(format!("msg-audio-{}", r_msg.msg.id)))
                                    .w(px(audio_w))
                                    .max_w_full()
                                    .py_1()
                                    .items_center()
                                    .gap_3()
                                    .child(
                                        div()
                                            .id(SharedString::from(format!("msg-audio-btn-{}", r_msg.msg.id)))
                                            .w(px(38.0))
                                            .h(px(38.0))
                                            .flex_shrink_0()
                                            .rounded_full()
                                            .flex()
                                            .items_center()
                                            .justify_center()
                                            .bg(btn_bg)
                                            .when(!is_pending, |el| {
                                                el.cursor_pointer()
                                                    .hover(move |s| s.bg(btn_hover))
                                                    .on_mouse_down(MouseButton::Left, cx.listener({
                                                        let msg_id = r_msg.msg.id.clone();
                                                        let url = full_audio_url.clone();
                                                        move |this, _, _, cx| {
                                                            cx.stop_propagation();
                                                            this.toggle_message_audio(&msg_id, &url, None, cx);
                                                        }
                                                    }))
                                            })
                                            .child(if is_pending {
                                                Spinner::new().color(gpui::white()).into_any_element()
                                            } else {
                                                svg()
                                                    .data(if is_playing { PAUSE_SVG } else { PLAY_SVG })
                                                    .size(px(16.0))
                                                    .text_color(gpui::white())
                                                    .into_any_element()
                                            }),
                                    )
                                    .child(
                                        v_flex()
                                            .flex_1()
                                            .min_w_0()
                                            .gap_1()
                                            .child(
                                                h_flex()
                                                    .h(px(26.0))
                                                    .items_center()
                                                    .children(bars),
                                            )
                                            .child(
                                                h_flex()
                                                    .items_center()
                                                    .gap_1p5()
                                                    .child(
                                                        svg()
                                                            .data(icon_svg)
                                                            .size(px(12.0))
                                                            .text_color(if is_playing { primary_color } else { text_col.opacity(0.65) }),
                                                    )
                                                    .child(
                                                        div()
                                                            .chat_text(0.75, 1.0, chat_scale)
                                                            .text_color(text_col.opacity(0.72))
                                                            .child(time_label),
                                                    ),
                                            ),
                                    )
                                    .into_any_element(),
                            )
                        } else if is_pending {
                            Some(
                                h_flex()
                                    .items_center()
                                    .gap_2()
                                    .py_1()
                                    .child(Spinner::new().color(primary_color))
                                    .child(
                                        div()
                                            .chat_text(0.85, 1.2, chat_scale)
                                            .italic()
                                            .text_color(text_col.opacity(0.75))
                                            .child("Uploading..."),
                                    )
                                    .into_any_element(),
                            )
                        } else {
                            Some(
                                h_flex()
                                    .items_center()
                                    .gap_2()
                                    .py_1()
                                    .child(
                                        svg()
                                            .data(icon_svg)
                                            .size(px(15.0))
                                            .text_color(text_col.opacity(0.6)),
                                    )
                                    .child(
                                        div()
                                            .chat_text(0.85, 1.2, chat_scale)
                                            .italic()
                                            .text_color(text_col.opacity(0.7))
                                            .child(format!("{label} unavailable")),
                                    )
                                    .into_any_element(),
                            )
                        }
                    } else if is_document {
                        // Web's document card: icon tile, file name,
                        // extension, then Open / Save As actions.
                        Some(Self::render_document_card(
                            &doc_file_name,
                            r_msg.msg.media_url.as_ref().map(|u| resolve_media_url(u, &base_url)),
                            is_pending,
                            is_dark_bg,
                            primary_color,
                            bubble_text,
                            card_max_w,
                            cx,
                        ))
                    } else {
                        None
                    }
                })
                // Poll, location and contact cards (the text is only a placeholder for them)
                .children(rich_card.map(|card| div().min_w_0().max_w_full().text_color(bubble_text).child(card)))
                // Preview of the link in the text, the backend's own scrape of it
                .children(link_preview.as_ref().map(|preview| {
                    Self::render_link_preview_card(&r_msg.msg.id, preview, &base_url, primary_color, bubble_text, chat_scale, card_max_w, cx)
                }))
                // Message Body Text (hide placeholder if it's media without caption)
                .children({
                    let is_media_placeholder = (is_image && (content == "[Image]" || content.is_empty()))
                        || (is_sticker && (content == "[Sticker]" || content.is_empty()))
                        || (is_video && (content == "[Video]" || content.is_empty()))
                        || (is_audio && (matches!(content.as_str(), "[Voice Message]" | "[Audio]") || content.is_empty()))
                        || is_document
                        || has_rich_card;
                    if !content.is_empty() && !is_media_placeholder {
                        Some(
                            div()
                                .min_w_0()
                                .when(is_image || is_video, |el| el.w_full().px_2p5().pt_1())
                                .chat_text(0.875, 1.25, chat_scale)
                                .text_color(bubble_text)
                                .child({
                                    let view = cx.entity();
                                    // WhatsApp formatting (not for markdown-mode messages,
                                    // whose `*`/`_` mean something else).
                                    let formatted = (wabot_core::text_format::enabled(cx)
                                        && !MessageBubbleHelper::is_markdown(&r_msg.msg.content))
                                    .then(|| wabot_core::text_format::parse(&content));
                                    let (body_text, body_mentions, body_formats) = match &formatted {
                                        Some(f) => (
                                            f.text.clone(),
                                            mention_spans
                                                .iter()
                                                .map(|m| (f.map_range(&m.range), SharedString::from(m.jid.clone())))
                                                .collect::<Vec<_>>(),
                                            f.spans.clone(),
                                        ),
                                        None => (
                                            content.clone(),
                                            mention_spans
                                                .iter()
                                                .map(|m| (m.range.clone(), SharedString::from(m.jid.clone())))
                                                .collect(),
                                            Vec::new(),
                                        ),
                                    };
                                    MentionText::new(
                                        format!("message-body-{}", r_msg.msg.id),
                                        body_text,
                                        body_mentions,
                                        mention_color,
                                    )
                                    .formats(body_formats)
                                    .link_color(link_color)
                                    .on_text_menu({
                                        let view = view.clone();
                                        move |request, _, cx| {
                                            view.update(cx, |this, cx| {
                                                this.context_menu = None;
                                                this.text_menu = Some(request);
                                                cx.notify();
                                            });
                                        }
                                    })
                                    .selection_color(selection_color)
                                    .on_click({
                                        let content = content.clone();
                                        let spans = mention_spans.clone();
                                        move |jid, window, cx| {
                                            let name = spans.iter().find(|m| m.jid == jid)
                                                .map(|m| content[m.range.clone()].trim_start_matches('@').to_string())
                                                .unwrap_or_default();
                                            view.update(cx, |this, cx| this.open_direct_chat(jid, &name, window, cx));
                                        }
                                    })
                                })
                        )
                    } else {
                        None
                    }
                })
                // Bottom Right Timestamp & Checkmarks
                .children((!show_image_timestamp).then(||
                    h_flex()
                        .w_full()
                        .when(is_image || is_video, |el| el.px_2p5().pb_1())
                        .justify_end()
                        .items_center()
                        .gap_1()
                        .children(footer_marks.unwrap_or_default())
                        .children(has_edits.then(|| {
                            let msg_id = r_msg.msg.id.clone();
                            div()
                                .id(SharedString::from(format!("edited-{msg_id}")))
                                .chat_text(0.75, 1.0, chat_scale)
                                .cursor_pointer()
                                .text_color(bubble_text.opacity(0.6))
                                .hover(|s| s.text_color(bubble_text.opacity(0.9)))
                                .child("Edited")
                                .on_mouse_down(MouseButton::Left, cx.listener(move |this, ev: &MouseDownEvent, _, cx| {
                                    cx.stop_propagation();
                                    this.context_menu = None;
                                    this.text_menu = None;
                                    this.edit_history = Some(EditHistoryPopover {
                                        msg_id: msg_id.clone(),
                                        position: ev.position,
                                    });
                                    cx.notify();
                                }))
                        }))
                        .child(
                            div()
                                .chat_text(0.75, 1.0, chat_scale)
                                .text_color(bubble_text.opacity(0.6))
                                .child(time_str),
                        )
                        .children(if is_from_me {
                            match ticks {
                                MessageTicks::Read => Some(
                                    svg()
                                        .data(CHECK_CHECK_SVG)
                                        .size(px(14.0))
                                        .text_color(rgb(0x53bdeb)),
                                ),
                                MessageTicks::Delivered => Some(
                                    svg()
                                        .data(CHECK_CHECK_SVG)
                                        .size(px(14.0))
                                        .text_color(bubble_text.opacity(0.6)),
                                ),
                                MessageTicks::Sent => Some(
                                    svg()
                                        .data(CHECK_SVG)
                                        .size(px(14.0))
                                        .text_color(bubble_text.opacity(0.6)),
                                ),
                                MessageTicks::Failed => Some(
                                    svg()
                                        .data(X_SVG)
                                        .size(px(12.0))
                                        .text_color(rgb(0xef4444)),
                                ),
                                MessageTicks::None => None,
                            }
                        } else {
                            None
                        }),
                ));

            let bubble: AnyElement = match fresh_glow_key {
                Some(anim_key) => {
                    let glow_bg = wabot_ui::components::motion::lerp_color(
                        final_bubble_bg,
                        primary_color,
                        if is_dark_bg { 0.24 } else { 0.16 },
                    );
                    let base_border: Hsla = rgba(0x00000000).into();
                    let glow_border = primary_color.opacity(if is_dark_bg { 0.72 } else { 0.55 });
                    wabot_ui::components::motion::arrival_glow(
                        bubble,
                        (ElementId::from("msg-glow"), anim_key),
                        MSG_GLOW_MS,
                        final_bubble_bg,
                        glow_bg,
                        base_border,
                        glow_border,
                    )
                    .into_any_element()
                }
                None => bubble.into_any_element(),
            };

            // Reaction chips row (like web's ReactionChips):
            // floats above the bubble, tap toggles own reaction.
            let reactions_chips = {
                let reactions_list = r_msg.msg.reactions.clone().unwrap_or_default();
                if reactions_list.is_empty() {
                    None
                } else {
                    let cid_for_chips = this.selected_chat_id.clone().unwrap_or_default();
                    Some(
                        h_flex()
                            .flex_wrap()
                            .gap_1()
                            .mb(px(-2.0))
                            .relative()
                            .children(reactions_list.iter().map(|r| {
                                let em = r.emoji.clone();
                                let cid = cid_for_chips.clone();
                                let mid = r_msg.msg.id.clone();
                                let count_label = if r.senders.len() > 1 {
                                    format!("{}", r.senders.len())
                                } else {
                                    String::new()
                                };
                                div()
                                    .cursor_pointer()
                                    .px_1p5()
                                    .py(px(2.0))
                                    .rounded_full()
                                    .border_1()
                                    .border_color(theme.border.opacity(0.5))
                                    .bg(if is_dark_bg { rgba(0xffffff1a) } else { rgba(0x0000000d) })
                                    .chat_text(0.75, 1.0, chat_scale)
                                    .hover(|s| s.bg(if is_dark_bg { rgba(0xffffff33) } else { rgba(0x0000001a) }))
                                    .child(h_flex()
                                        .items_center()
                                        .gap(px(2.0))
                                        .child(div().font_family(EMOJI_FONT_FAMILY).child(r.emoji.clone()))
                                        .children(if count_label.is_empty() { None } else { Some(
                                            div()
                                                .chat_text(0.625, 0.875, chat_scale)
                                                .font_weight(FontWeight::BOLD)
                                                .opacity(0.7)
                                                .child(count_label),
                                        ) }))
                                    .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                                        this.react_message(cid.clone(), mid.clone(), em.clone(), cx);
                                    }))
                                    .into_any_element()
                            })),
                    )
                }
            };

            if is_from_me {
                v_flex()
                    .w_full()
                    .items_end()
                    .px_6()
                    .pb_2()
                    .children(reactions_chips)
                    .child(bubble)
                    .into_any_element()
            } else if is_group_chat {
                let avatar_slot = div()
                    .w(px(32.0))
                    .h(px(32.0))
                    .flex_shrink_0()
                    .children(if is_first_in_sequence {
                        Some(render_avatar(
                            &sender_jid,
                            &sender_name,
                            "",
                            false,
                            32.0,
                            &base_url,
                            &theme,
                        ))
                    } else {
                        None
                    });

                let msg_column = v_flex()
                    .flex_1()
                    .min_w_0()
                    .items_start()
                    .gap_1()
                    .children(if is_first_in_sequence {
                        Some(
                            div()
                                .chat_text(0.75, 1.0, chat_scale)
                                .font_weight(FontWeight::BOLD)
                                .text_color(sender_color)
                                .ml_1()
                                .child(sender_name),
                        )
                    } else {
                        None
                    })
                    .children(reactions_chips)
                    .child(bubble);

                h_flex()
                    .w_full()
                    .justify_start()
                    .items_start()
                    .gap_2p5()
                    .px_6()
                    .pb_2()
                    .child(avatar_slot)
                    .child(msg_column)
                    .into_any_element()
            } else {
                v_flex()
                    .w_full()
                    .items_start()
                    .px_6()
                    .pb_2()
                    .children(reactions_chips)
                    .child(bubble)
                    .into_any_element()
            }
        } else {
            div().into_any_element()
        }
    }
}

/// Maximum outer width for a message bubble inside `list_width`, keeping
/// the 520px upper limit in wide windows and shrinking cleanly in narrow panes.
pub(crate) fn bubble_max_width(list_width: f32, is_group_received: bool, select_mode: bool) -> f32 {
    if list_width <= 0.0 {
        return 520.0;
    }
    let horizontal_chrome = 48.0
        + if is_group_received { 42.0 } else { 0.0 }
        + if select_mode { 44.0 } else { 0.0 };
    (list_width - horizontal_chrome - 8.0).max(160.0).min(520.0)
}

/// Fit an image/video thumbnail to the wide-mode bounds, then scale down
/// proportionally (never up) if `max_w` is narrower.
pub(crate) fn fit_media_dims(natural: Option<(f32, f32)>, max_w: f32) -> (f32, f32) {
    let (base_w, base_h) = match natural {
        Some((nw, nh)) if nw > 0.0 && nh > 0.0 => {
            let scale = (MESSAGE_IMAGE_MAX_WIDTH / nw).min(MESSAGE_IMAGE_MAX_HEIGHT / nh);
            (
                (nw * scale).clamp(MESSAGE_IMAGE_MIN_WIDTH, MESSAGE_IMAGE_MAX_WIDTH),
                (nh * scale).clamp(MESSAGE_IMAGE_MIN_HEIGHT, MESSAGE_IMAGE_MAX_HEIGHT),
            )
        }
        _ => (MESSAGE_IMAGE_MIN_WIDTH, MESSAGE_IMAGE_MIN_HEIGHT),
    };
    if max_w > 0.0 && base_w > max_w {
        let shrink = max_w / base_w;
        (max_w, base_h * shrink)
    } else {
        (base_w, base_h)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn bubble_max_width_keeps_520_when_wide_and_shrinks_when_narrow() {
        assert_eq!(bubble_max_width(900.0, false, false), 520.0);
        assert_eq!(bubble_max_width(900.0, true, false), 520.0);
        assert_eq!(bubble_max_width(0.0, true, false), 520.0);
        // 480px window with 68px rail = 412px pane.
        assert_eq!(bubble_max_width(412.0, false, false), 356.0);
        assert_eq!(bubble_max_width(412.0, true, false), 314.0);
        // 1100px window with rail (68) + sidebar (360) + drawer (320) = 352px pane.
        assert_eq!(bubble_max_width(352.0, true, false), 254.0);
    }

    #[test]
    fn fit_media_dims_scales_down_preserving_aspect_and_never_scales_up() {
        // Wide window keeps the exact wide-mode 340px cap.
        let wide = fit_media_dims(Some((1600.0, 1200.0)), 480.0);
        assert!((wide.0 - 340.0).abs() < 0.01);
        assert!((wide.1 - 255.0).abs() < 0.01);

        // Narrow window scales down keeping 4:3 aspect ratio.
        let narrow = fit_media_dims(Some((1600.0, 1200.0)), 244.0);
        assert!((narrow.0 - 244.0).abs() < 0.01);
        assert!((narrow.1 - 183.0).abs() < 0.01);

        // Fallback unloaded thumbnail scales down too.
        let fallback = fit_media_dims(None, 200.0);
        assert!((fallback.0 - 200.0).abs() < 0.01);
        assert!((fallback.1 - 150.0).abs() < 0.01);

        // Never scales up above its natural-fit width when max_w is larger.
        let no_upscale = fit_media_dims(None, 320.0);
        assert_eq!(no_upscale, (MESSAGE_IMAGE_MIN_WIDTH, MESSAGE_IMAGE_MIN_HEIGHT));
    }
}

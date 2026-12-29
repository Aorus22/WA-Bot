use crate::*;

impl ChatView {
    /// Send a sticker by its media URL (web's `handleStickerSelect`).
    pub fn send_sticker(&mut self, media_url: String, is_animated: bool, cx: &mut Context<Self>) {
        self.send_sticker_with_audio(media_url, is_animated, None, cx);
    }

    /// Send a sticker with an optional attached audio URL (sound sticker).
    pub fn send_sticker_with_audio(
        &mut self,
        media_url: String,
        is_animated: bool,
        audio_url: Option<String>,
        cx: &mut Context<Self>,
    ) {
        let Some(chat_id) = self.selected_chat_id.clone() else {
            return;
        };
        self.attach_panel = AttachPanel::None;
        let base_url = Self::compose_base_url(cx);
        let temp_id = self.push_optimistic_attachment(
            cx,
            &chat_id,
            "[Sticker]".to_string(),
            "[Sticker]".to_string(),
            "sticker",
            Some(media_url.clone()),
            Vec::new(),
        );

        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let client = HttpClient::new(&base_url);
                let target = chat_id.clone();
                let url = media_url.clone();
                let audio = audio_url.clone();
                let res = wabot_core::runtime::spawn(async move {
                        client
                            .send_sticker_with_audio(&target, &url, is_animated, audio.as_deref())
                            .await
                    })
                    .await;
                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            match res {
                                Ok(Ok(id_res)) => {
                                    this.finish_optimistic_attachment(
                                        cx,
                                        &chat_id,
                                        &temp_id,
                                        Some(id_res.id),
                                    );
                                }
                                other => {
                                    let reason = match other {
                                        Ok(Err(error)) => error.to_string(),
                                        _ => "request interrupted".to_string(),
                                    };
                                    toast::error(format!("Failed to send sticker: {reason}"), cx);
                                    this.finish_optimistic_attachment(cx, &chat_id, &temp_id, None);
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

    /// Open the native file picker for `kind` and stage the picked file for review.
    pub fn pick_attachment(&mut self, kind: MediaKind, cx: &mut Context<Self>) {
        let Some(chat_id) = self.selected_chat_id.clone() else {
            return;
        };
        if self.editing_message.is_some() {
            toast::info("Finish editing before attaching a file", cx);
            return;
        }
        self.attach_panel = AttachPanel::None;
        self.is_sending_attachment = true;

        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let options = PathPromptOptions {
                    files: true,
                    directories: false,
                    multiple: matches!(kind, MediaKind::Media),
                    prompt: Some(kind.prompt().into()),
                };
                let receiver = cx_handle.update(|cx: &mut App| cx.prompt_for_paths(options));
                let picked = match receiver.await {
                    Ok(Ok(Some(paths))) if !paths.is_empty() => paths,
                    _ => Vec::new(),
                };
                if picked.is_empty() {
                    // Cancelled: nothing to send.
                    let _ = cx_handle.update(|cx: &mut App| {
                        if let Some(view) = this.upgrade() {
                            view.update(cx, |this, cx| {
                                this.is_sending_attachment = false;
                                cx.notify();
                            });
                        }
                    });
                    return;
                }
                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            if this.selected_chat_id.as_deref() != Some(chat_id.as_str()) {
                                this.is_sending_attachment = false;
                                cx.notify();
                                return;
                            }
                            this.is_sending_attachment = false;
                            for path in picked {
                                this.stage_attachment_path(path, kind, cx);
                            }
                        });
                    }
                });
            }
        })
        .detach();
        cx.notify();
    }

    /// Attach files dropped anywhere on the open conversation. Media extensions
    /// use the normal image/video/audio path; other files are sent as documents.
    pub(crate) fn handle_dropped_files(
        &mut self,
        paths: &ExternalPaths,
        cx: &mut Context<Self>,
    ) {
        if self.selected_chat_id.is_none() {
            return;
        }
        if self.editing_message.is_some() {
            toast::info("Finish editing before attaching a file", cx);
            return;
        }
        if self.read_only_chat(cx).is_some() {
            toast::error("Only admins can send messages.", cx);
            return;
        }

        let dropped_files: Vec<_> = paths
            .paths()
            .iter()
            .filter(|path| path.is_file())
            .cloned()
            .collect();
        if dropped_files.is_empty() {
            toast::error("No files can be attached", cx);
            return;
        }

        self.attach_panel = AttachPanel::None;
        for path in dropped_files {
            let file_name = path
                .file_name()
                .map(|name| name.to_string_lossy().to_string())
                .unwrap_or_else(|| "file".to_string());
            let kind = MediaKind::from_file_name(&file_name);
            self.stage_attachment_path(path, kind, cx);
        }
        cx.notify();
    }

    fn stage_attachment_path(&mut self, path: std::path::PathBuf, kind: MediaKind, cx: &mut Context<Self>) {
        let file_name = path
            .file_name()
            .map(|name| name.to_string_lossy().to_string())
            .unwrap_or_else(|| "file".to_string());
        let media_type = kind.media_type(&file_name).to_string();
        let mime_type = attachment_mime_type(&file_name);
        self.pending_attachments.push(PendingAttachment {
            file_name,
            path: Some(path),
            image: None,
            media_type,
            mime_type,
            kind,
        });
        cx.notify();
    }

    #[allow(clippy::too_many_arguments)]
    pub(super) fn send_attachment_path(
        &mut self,
        chat_id: String,
        path: std::path::PathBuf,
        kind: MediaKind,
        media_type: String,
        mime_type: Option<String>,
        caption_display: String,
        caption_wire: String,
        mentions: Vec<String>,
        cx: &mut Context<Self>,
    ) {
        let file_name = path
            .file_name()
            .map(|name| name.to_string_lossy().to_string())
            .unwrap_or_else(|| "file".to_string());
        self.is_sending_attachment = true;

        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let read = wabot_core::runtime::spawn_blocking(move || std::fs::read(path))
                    .await;
                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| match read {
                            Ok(Ok(bytes)) => this.send_attachment_bytes(
                                chat_id,
                                file_name,
                                media_type,
                                bytes,
                                caption_display,
                                caption_wire,
                                mentions,
                                mime_type,
                                kind,
                                cx,
                            ),
                            _ => {
                                this.is_sending_attachment = false;
                                toast::error("Failed to read file", cx);
                                cx.notify();
                            }
                        });
                    }
                });
            }
        })
        .detach();
        cx.notify();
    }

    /// Send `bytes` as a media message with an optimistic local bubble. Shared by
    /// attachment preview, file picker, and pasted image flows.
    #[allow(clippy::too_many_arguments)]
    pub(crate) fn send_attachment_bytes(
        &mut self,
        chat_id: String,
        file_name: String,
        media_type: String,
        bytes: Vec<u8>,
        caption_display: String,
        caption_wire: String,
        mentions: Vec<String>,
        mime_type: Option<String>,
        kind: MediaKind,
        cx: &mut Context<Self>,
    ) {
        let base_url = Self::compose_base_url(cx);
        self.is_sending_attachment = true;
        let (content_display, content_wire) = if caption_wire.is_empty() {
            let fallback = kind.optimistic_content(&file_name, &media_type);
            (fallback.clone(), fallback)
        } else {
            let display = if caption_display.is_empty() {
                caption_wire.clone()
            } else {
                caption_display
            };
            (display, caption_wire.clone())
        };
        let msg_type = kind.optimistic_type(&media_type).to_string();
        let local_preview = if msg_type == "image" { write_local_preview(&file_name, &bytes) } else { None };
        let temp_id = self.push_optimistic_attachment(
            cx,
            &chat_id,
            content_display,
            content_wire,
            &msg_type,
            local_preview,
            mentions.clone(),
        );
        if temp_id.is_empty() {
            self.is_sending_attachment = false;
            return;
        }

        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let client = HttpClient::new(&base_url);
                let target = chat_id.clone();
                let file_for_send = file_name.clone();
                let media_for_send = media_type.clone();
                let res = wabot_core::runtime::spawn(async move {
                        if media_for_send == "audio" {
                            client
                                .send_audio(&target, bytes, &file_for_send, false, None, None)
                                .await
                        } else {
                            let mut builder = SendMediaBuilder::new(
                                &target,
                                media_for_send,
                                bytes,
                                file_for_send,
                            )
                            .caption(caption_wire)
                            .mentions(mentions);
                            if let Some(mime) = mime_type {
                                builder = builder.mime_type(mime);
                            }
                            client.send_media(builder).await
                        }
                    })
                    .await;

                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            this.is_sending_attachment = false;
                            match res {
                                Ok(Ok(id_res)) => {
                                    this.finish_optimistic_attachment(
                                        cx,
                                        &chat_id,
                                        &temp_id,
                                        Some(id_res.id),
                                    );
                                }
                                _ => {
                                    this.finish_optimistic_attachment(cx, &chat_id, &temp_id, None);
                                    toast::error("Failed to send attachment", cx);
                                }
                            }
                            cx.notify();
                        });
                    }
                });
            }
        })
        .detach();
        cx.notify();
    }

    /// Insert the local pending bubble for an outgoing attachment.
    #[allow(clippy::too_many_arguments)]
    pub(crate) fn push_optimistic_attachment(
        &mut self,
        cx: &mut Context<Self>,
        chat_id: &str,
        content_display: String,
        content_wire: String,
        msg_type: &str,
        media_url: Option<String>,
        mentions: Vec<String>,
    ) -> String {
        let now = wabot_core::runtime::SystemTime::now()
            .duration_since(wabot_core::runtime::UNIX_EPOCH)
            .unwrap_or_default();
        // WhatsApp timestamps are second-aligned; align optimistic messages to
        // whole seconds so a same-second reply never sorts ahead of the send.
        let now_ms = (now.as_secs() as i64) * 1000;
        let temp_id = format!("temp-{}-{}", msg_type, now.as_nanos());
        let extra = (!mentions.is_empty()).then(|| wabot_backend_client::dto::MessageExtra {
            mentions,
            ..Default::default()
        });
        let msg = Message {
            id: temp_id.clone(),
            chat_id: chat_id.to_string(),
            from: "me".to_string(),
            to: chat_id.to_string(),
            content: content_wire,
            timestamp: now_ms,
            status: "pending".to_string(),
            message_type: msg_type.to_string(),
            media_url,
            is_automatic: None,
            notification_suppressed: false,
            sender_name: Some("You".to_string()),
            reply_to_id: self.reply_to.as_ref().map(|r| r.id.clone()),
            forwarded: None,
            reactions: None,
            extra,
            ..Default::default()
        };

        if cx.has_global::<ChatStore>() {
            let store = ChatStore::global_mut(cx);
            store.upsert_message(chat_id, msg.clone());
            if let Some(c) = store.chats.iter_mut().find(|c| c.id == chat_id) {
                c.last_msg = content_display.clone();
                c.last_time = now_ms;
                c.last_message_id = temp_id.clone();
                c.last_message_status = "pending".to_string();
                c.last_message_from_me = true;
            }
        }

        let old_items = self.messages_list_state.item_count();
        self.cached_render_messages.push(RenderMessage {
            msg,
            is_from_me: true,
            content: content_display,
            time_str: Self::format_chat_time(now_ms),
            ticks: MessageTicks::Sent,
            quoted: None,
        });
        self.record_fresh_message(&temp_id);
        let total_items = self.cached_render_messages.len() + 1;
        self.messages_list_state.splice(old_items..old_items, total_items.saturating_sub(old_items));
        self.messages_list_state.scroll_to_end();
        temp_id
    }

    /// Reconcile the optimistic attachment bubble with the server response.
    pub(crate) fn finish_optimistic_attachment(
        &mut self,
        cx: &mut Context<Self>,
        chat_id: &str,
        temp_id: &str,
        real_id: Option<String>,
    ) {
        let Some(real_id) = real_id else {
            // Failure: keep the bubble around marked as failed.
            if cx.has_global::<ChatStore>() {
                ChatStore::global_mut(cx).patch_message(chat_id, temp_id, |m| {
                    m.status = "failed".to_string();
                });
            }
            if let Some(rm) = self.cached_render_messages.iter_mut().find(|m| m.msg.id == temp_id) {
                rm.msg.status = "failed".to_string();
                rm.ticks = MessageTicks::Failed;
            }
            self.messages_list_state.remeasure();
            return;
        };

        // The authoritative WS broadcast may have landed first; then the temp
        // bubble is a duplicate and gets dropped (web does the same).
        let already_arrived = cx.has_global::<ChatStore>()
            && ChatStore::global(cx)
                .messages_by_chat
                .get(chat_id)
                .map(|entry| entry.messages.iter().any(|m| m.id == real_id))
                .unwrap_or(false);

        if already_arrived {
            self.migrate_fresh_message_id(temp_id, &real_id);
            if cx.has_global::<ChatStore>() {
                ChatStore::global_mut(cx).delete_message(chat_id, temp_id);
            }
            self.cached_render_messages.retain(|m| m.msg.id != temp_id);
        } else {
            self.migrate_fresh_message_id(temp_id, &real_id);
            let rid = real_id.clone();
            if cx.has_global::<ChatStore>() {
                let store = ChatStore::global_mut(cx);
                store.patch_message(chat_id, temp_id, move |m| {
                    m.id = rid.clone();
                    m.status = "sent".to_string();
                });
                if let Some(chat) = store.chats.iter_mut().find(|c| c.id == chat_id && c.last_message_id == temp_id) {
                    chat.last_message_id = real_id.clone();
                    chat.last_message_status = "sent".to_string();
                }
            }
            if let Some(rm) = self.cached_render_messages.iter_mut().find(|m| m.msg.id == temp_id) {
                rm.msg.id = real_id;
                rm.msg.status = "sent".to_string();
            }
        }
        self.messages_list_state.remeasure();
    }

    /// Send the poll dialog contents (web's `PollDialog`).
    pub fn send_poll(&mut self, cx: &mut Context<Self>) {
        let Some(chat_id) = self.selected_chat_id.clone() else {
            return;
        };
        let (question, options, multi_select) = match self.poll_draft.validated() {
            Ok(parts) => parts,
            Err(msg) => {
                toast::error(msg, cx);
                return;
            }
        };
        if self.is_sending_attachment {
            return;
        }
        self.is_sending_attachment = true;
        let base_url = Self::compose_base_url(cx);
        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let client = HttpClient::new(&base_url);
                let res = wabot_core::runtime::spawn(async move {
                        client.send_poll(&chat_id, &question, &options, multi_select).await
                    })
                    .await;
                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            this.is_sending_attachment = false;
                            match res {
                                Ok(Ok(_)) => {
                                    this.poll_draft.reset();
                                    this.close_compose_dialog(cx);
                                    toast::success("Poll sent", cx);
                                }
                                _ => toast::error("Failed to send poll", cx),
                            }
                            cx.notify();
                        });
                    }
                });
            }
        })
        .detach();
        cx.notify();
    }

    /// Send the location dialog contents (web's `LocationDialog`).
    pub fn send_location(&mut self, cx: &mut Context<Self>) {
        let Some(chat_id) = self.selected_chat_id.clone() else {
            return;
        };
        let (latitude, longitude, name, address, live) = match self.location_draft.validated() {
            Ok(parts) => parts,
            Err(msg) => {
                toast::error(msg, cx);
                return;
            }
        };
        if self.is_sending_attachment {
            return;
        }
        self.is_sending_attachment = true;
        let base_url = Self::compose_base_url(cx);
        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let client = HttpClient::new(&base_url);
                let res = wabot_core::runtime::spawn(async move {
                        client
                            .send_location(&chat_id, latitude, longitude, Some(&name), Some(&address), Some(live))
                            .await
                    })
                    .await;
                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            this.is_sending_attachment = false;
                            match res {
                                Ok(Ok(_)) => {
                                    this.location_draft.reset();
                                    this.close_compose_dialog(cx);
                                    toast::success("Location shared", cx);
                                }
                                _ => toast::error("Failed to share location", cx),
                            }
                            cx.notify();
                        });
                    }
                });
            }
        })
        .detach();
        cx.notify();
    }

    /// Send the contact dialog contents (web's `ContactDialog`).
    pub fn send_contact(&mut self, cx: &mut Context<Self>) {
        let Some(chat_id) = self.selected_chat_id.clone() else {
            return;
        };
        let (name, phone) = match self.contact_draft.validated() {
            Ok(parts) => parts,
            Err(msg) => {
                toast::error(msg, cx);
                return;
            }
        };
        if self.is_sending_attachment {
            return;
        }
        self.is_sending_attachment = true;
        let base_url = Self::compose_base_url(cx);
        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let client = HttpClient::new(&base_url);
                let res = wabot_core::runtime::spawn(async move { client.send_contact(&chat_id, &name, &phone, None).await })
                    .await;
                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            this.is_sending_attachment = false;
                            match res {
                                Ok(Ok(_)) => {
                                    this.contact_draft.reset();
                                    this.close_compose_dialog(cx);
                                    toast::success("Contact shared", cx);
                                }
                                _ => toast::error("Failed to share contact", cx),
                            }
                            cx.notify();
                        });
                    }
                });
            }
        })
        .detach();
        cx.notify();
    }

    pub fn send_quick_reply_text(
        &mut self,
        chat_id: String,
        reply_to_id: Option<String>,
        text: String,
        cx: &mut Context<Self>,
    ) {
        let base_url = Self::compose_base_url(cx);
        cx.spawn(move |_this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let client = HttpClient::new(&base_url);
                let ok = wabot_core::runtime::spawn(async move {
                        match reply_to_id.as_deref() {
                            Some(id) if !id.is_empty() && !id.starts_with("temp-") => {
                                client.reply_message(&chat_id, id, &text, &[]).await.is_ok()
                            }
                            _ => client.send_message(&chat_id, &text, &[]).await.is_ok(),
                        }
                    })
                    .await
                    .unwrap_or(false);
                if !ok {
                    let _ = cx_handle.update(|cx: &mut App| {
                        toast::error("Failed to send quick reply", cx);
                    });
                }
            }
        })
        .detach();
    }

    pub(crate) fn send_album_attachments(
        &mut self,
        chat_id: String,
        attachments: Vec<PendingAttachment>,
        caption_display: String,
        caption_wire: String,
        mentions: Vec<String>,
        cx: &mut Context<Self>,
    ) {
        if self.is_sending_attachment {
            return;
        }
        self.is_sending_attachment = true;
        let base_url = Self::compose_base_url(cx);
        let (opt_display, opt_wire) = if caption_wire.is_empty() {
            ("[Album]".to_string(), "[Album]".to_string())
        } else {
            let display = if caption_display.is_empty() {
                caption_wire.clone()
            } else {
                caption_display
            };
            (display, caption_wire.clone())
        };
        let temp_id = self.push_optimistic_attachment(
            cx,
            &chat_id,
            opt_display,
            opt_wire,
            "album",
            None,
            mentions.clone(),
        );

        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let files_res = wabot_core::runtime::spawn_blocking(move || -> std::io::Result<Vec<(String, Vec<u8>, Option<String>)>> {
                        let mut files = Vec::with_capacity(attachments.len());
                        for att in attachments {
                            let bytes = if let Some(path) = att.path {
                                std::fs::read(path)?
                            } else if let Some(img) = att.image {
                                img.bytes.clone()
                            } else {
                                continue;
                            };
                            files.push((att.file_name, bytes, att.mime_type));
                        }
                        Ok(files)
                    })
                    .await;

                let res = match files_res {
                    Ok(Ok(files)) if files.len() >= 2 => {
                        let client = HttpClient::new(&base_url);
                        let target = chat_id.clone();
                        let cap = caption_wire.clone();
                        wabot_core::runtime::spawn(async move {
                                let cap_opt = (!cap.is_empty()).then_some(cap.as_str());
                                client.send_album(&target, files, cap_opt, &mentions).await
                            })
                            .await
                            .ok()
                    }
                    _ => None,
                };

                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            this.is_sending_attachment = false;
                            match res {
                                Some(Ok(id_res)) => {
                                    this.finish_optimistic_attachment(cx, &chat_id, &temp_id, id_res.id);
                                }
                                _ => {
                                    this.finish_optimistic_attachment(cx, &chat_id, &temp_id, None);
                                    toast::error("Failed to send album", cx);
                                }
                            }
                            cx.notify();
                        });
                    }
                });
            }
        })
        .detach();
        cx.notify();
    }

    pub fn pick_carousel_card_image(&mut self, card_index: usize, cx: &mut Context<Self>) {
        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let options = PathPromptOptions {
                    files: true,
                    directories: false,
                    multiple: false,
                    prompt: Some("Choose an image or video for the carousel card".into()),
                };
                let receiver = cx_handle.update(|cx: &mut App| cx.prompt_for_paths(options));
                let picked = match receiver.await {
                    Ok(Ok(Some(paths))) => paths.into_iter().next(),
                    _ => None,
                };
                if let Some(path) = picked {
                    let _ = cx_handle.update(|cx: &mut App| {
                        if let Some(view) = this.upgrade() {
                            view.update(cx, |this, cx| {
                                if let Some(card) = this.interactive_draft.cards.get_mut(card_index) {
                                    card.local_path = Some(path);
                                    cx.notify();
                                }
                            });
                        }
                    });
                }
            }
        })
        .detach();
    }

    pub fn send_interactive_draft(&mut self, cx: &mut Context<Self>) {
        let Some(chat_id) = self.selected_chat_id.clone() else {
            return;
        };
        if self.is_sending_attachment {
            return;
        }
        let draft = self.interactive_draft.clone();
        let body = draft.body.trim().to_string();
        if body.is_empty() {
            toast::error("Message body is required", cx);
            return;
        }
        let footer = draft.footer.trim().to_string();

        struct PendingCarouselCard {
            title: String,
            body: String,
            media_url: String,
            local_path: Option<std::path::PathBuf>,
            buttons: Vec<serde_json::Value>,
        }

        enum PendingInteractive {
            Buttons(Vec<serde_json::Value>),
            CtaUrl(String, String),
            CtaCopy(String, String),
            Cta(Vec<serde_json::Value>),
            List(Option<String>, String, Vec<serde_json::Value>),
            Carousel(Vec<PendingCarouselCard>),
        }

        let action = match draft.tab {
            InteractiveTab::Buttons => match draft.button_mode {
                InteractiveButtonMode::QuickReply => {
                    let btns: Vec<serde_json::Value> = draft
                        .quick_replies
                        .iter()
                        .enumerate()
                        .filter(|(_, t)| !t.trim().is_empty())
                        .map(|(i, t)| serde_json::json!({ "id": format!("btn_{}", i + 1), "text": t.trim() }))
                        .collect();
                    if btns.is_empty() || btns.len() > 10 {
                        toast::error("Add 1 to 10 quick reply buttons", cx);
                        return;
                    }
                    PendingInteractive::Buttons(btns)
                }
                InteractiveButtonMode::Cta => {
                    let valid: Vec<_> = draft
                        .cta_buttons
                        .iter()
                        .filter(|b| !b.display_text.trim().is_empty() && !b.value.trim().is_empty())
                        .collect();
                    if valid.is_empty() || valid.len() > 3 {
                        toast::error("Add 1 to 3 CTA buttons", cx);
                        return;
                    }
                    if valid.len() == 1 {
                        let b = valid[0];
                        if b.kind == "cta_copy" {
                            PendingInteractive::CtaCopy(b.display_text.trim().to_string(), b.value.trim().to_string())
                        } else {
                            PendingInteractive::CtaUrl(b.display_text.trim().to_string(), b.value.trim().to_string())
                        }
                    } else {
                        let btns: Vec<serde_json::Value> = valid
                            .into_iter()
                            .map(|b| {
                                if b.kind == "cta_copy" {
                                    serde_json::json!({
                                        "type": "cta_copy",
                                        "text": b.display_text.trim(),
                                        "copyCode": b.value.trim(),
                                    })
                                } else {
                                    serde_json::json!({
                                        "type": "cta_url",
                                        "text": b.display_text.trim(),
                                        "url": b.value.trim(),
                                    })
                                }
                            })
                            .collect();
                        PendingInteractive::Cta(btns)
                    }
                }
            },
            InteractiveTab::List => {
                let rows: Vec<serde_json::Value> = draft
                    .list_rows
                    .iter()
                    .enumerate()
                    .filter(|(_, r)| !r.title.trim().is_empty())
                    .map(|(i, r)| serde_json::json!({
                        "id": format!("row_{}", i + 1),
                        "title": r.title.trim(),
                        "description": r.description.trim(),
                    }))
                    .collect();
                if rows.is_empty() || rows.len() > 10 {
                    toast::error("Add 1 to 10 list rows", cx);
                    return;
                }
                let btn_text = if draft.list_button_text.trim().is_empty() {
                    "Lihat Menu".to_string()
                } else {
                    draft.list_button_text.trim().to_string()
                };
                let sec_title = if draft.list_section_title.trim().is_empty() {
                    "Pilihan".to_string()
                } else {
                    draft.list_section_title.trim().to_string()
                };
                let title_opt = (!draft.list_title.trim().is_empty()).then(|| draft.list_title.trim().to_string());
                PendingInteractive::List(
                    title_opt,
                    btn_text,
                    vec![serde_json::json!({ "title": sec_title, "rows": rows })],
                )
            }
            InteractiveTab::Carousel => {
                let cards: Vec<PendingCarouselCard> = draft
                    .cards
                    .iter()
                    .enumerate()
                    .filter(|(_, c)| !c.media_url.trim().is_empty() || c.local_path.is_some())
                    .map(|(i, c)| {
                        let btn_text = c.btn_text.trim();
                        let btn_url = c.btn_url.trim();
                        let buttons = if !btn_text.is_empty() && !btn_url.is_empty() {
                            vec![serde_json::json!({
                                "type": "cta_url",
                                "text": btn_text,
                                "url": btn_url,
                            })]
                        } else if !btn_text.is_empty() {
                            vec![serde_json::json!({
                                "type": "quick_reply",
                                "id": format!("card_{}_btn_1", i + 1),
                                "text": btn_text,
                            })]
                        } else {
                            vec![serde_json::json!({
                                "type": "quick_reply",
                                "id": format!("card_{}_btn_1", i + 1),
                                "text": "Pilih",
                            })]
                        };
                        PendingCarouselCard {
                            title: c.title.trim().to_string(),
                            body: c.body.trim().to_string(),
                            media_url: c.media_url.trim().to_string(),
                            local_path: c.local_path.clone(),
                            buttons,
                        }
                    })
                    .collect();
                if cards.len() < 2 || cards.len() > 10 {
                    toast::error("Carousel requires 2 to 10 cards with a media URL or local file", cx);
                    return;
                }
                PendingInteractive::Carousel(cards)
            }
        };

        self.is_sending_attachment = true;
        let base_url = Self::compose_base_url(cx);
        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let client = HttpClient::new(&base_url);
                let res = wabot_core::runtime::spawn(async move {
                        let footer_opt = (!footer.is_empty()).then_some(footer.as_str());
                        match action {
                            PendingInteractive::Buttons(btns) => {
                                client.send_buttons(&chat_id, &body, footer_opt, &btns).await.map_err(|e| e.to_string())
                            }
                            PendingInteractive::CtaUrl(label, url) => {
                                client.send_cta_url(&chat_id, &body, &label, &url, footer_opt).await.map_err(|e| e.to_string())
                            }
                            PendingInteractive::CtaCopy(label, code) => {
                                client.send_cta_copy(&chat_id, &body, &label, &code, footer_opt).await.map_err(|e| e.to_string())
                            }
                            PendingInteractive::Cta(btns) => {
                                client.send_cta(&chat_id, &body, footer_opt, &btns).await.map_err(|e| e.to_string())
                            }
                            PendingInteractive::List(title, btn_text, sections) => {
                                client.send_list(&chat_id, title.as_deref(), &body, footer_opt, &btn_text, &sections).await.map_err(|e| e.to_string())
                            }
                            PendingInteractive::Carousel(pending_cards) => {
                                let mut cards_json = Vec::with_capacity(pending_cards.len());
                                for card in pending_cards {
                                    let (media_url, media_type) = if let Some(path) = card.local_path {
                                        let bytes = std::fs::read(&path)
                                            .map_err(|e| format!("Failed to read file: {e}"))?;
                                        let file_name = path
                                            .file_name()
                                            .and_then(|n| n.to_str())
                                            .unwrap_or("image.jpg");
                                        let is_video = is_video_file(file_name);
                                        let mime = match extension_lower(file_name).as_str() {
                                            "png" => "image/png",
                                            "webp" => "image/webp",
                                            "gif" => "image/gif",
                                            "mp4" | "m4v" => "video/mp4",
                                            "mov" => "video/quicktime",
                                            "webm" => "video/webm",
                                            _ if is_video => "video/mp4",
                                            _ => "image/jpeg",
                                        };
                                        let data_uri = format!("data:{mime};base64,{}", base64_encode(&bytes));
                                        (data_uri, if is_video { "video" } else { "image" })
                                    } else {
                                        let mtype = if is_video_file(&card.media_url) { "video" } else { "image" };
                                        (card.media_url, mtype)
                                    };
                                    cards_json.push(serde_json::json!({
                                        "title": card.title,
                                        "body": card.body,
                                        "mediaType": media_type,
                                        "mediaUrl": media_url,
                                        "buttons": card.buttons,
                                    }));
                                }
                                client.send_carousel(&chat_id, &body, footer_opt, &cards_json).await.map_err(|e| e.to_string())
                            }
                        }
                    })
                    .await;
                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            this.is_sending_attachment = false;
                            match res {
                                Ok(Ok(_)) => {
                                    this.interactive_draft.reset();
                                    this.close_compose_dialog(cx);
                                    toast::success("Interactive message sent", cx);
                                }
                                _ => toast::error("Failed to send interactive message", cx),
                            }
                            cx.notify();
                        });
                    }
                });
            }
        })
        .detach();
        cx.notify();
    }

    pub(super) fn resolve_compose_mentions(&self, text: &str, cx: &App) -> (String, Vec<String>) {
        if text.is_empty() {
            return (String::new(), Vec::new());
        }
        let selected_mentions = self.compose_textarea.as_ref().and_then(|area| {
            let tokens = area.read(cx).tokens();
            (!tokens.is_empty()).then(|| encode_selected_mentions(&self.compose_text, tokens))
        });
        selected_mentions.unwrap_or_else(|| prepare_mention_text(text, self.group_info.as_ref()))
    }

    /// Send current message in compose bar (supports regular send, reply, and edit)
    pub fn send_current_message(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        if let Some(notice) = self.composer_notice(cx) {
            toast::error(notice, cx);
            return;
        }
        let text = self.compose_text.trim().to_string();
        if !self.pending_attachments.is_empty() && self.editing_message.is_none() {
            self.send_pending_attachments(window, cx);
            return;
        }
        if text.is_empty() || self.is_sending {
            return;
        }
        let chat_id = match &self.selected_chat_id {
            Some(id) => id.clone(),
            None => return,
        };

        // Capture the selected identities before clearing the textarea.
        let selected_mentions = self.compose_textarea.as_ref().and_then(|area| {
            let tokens = area.read(cx).tokens();
            (!tokens.is_empty()).then(|| encode_selected_mentions(&self.compose_text, tokens))
        });

        // The user may have dismissed the card for this link; read that before the field clears.
        let no_link_preview = self.editing_message.is_none()
            && super::link_preview::first_url(&text).is_some_and(|url| self.dismissed_link_previews.contains(&url));
        self.set_compose_text(String::new(), window, cx);
        self.reset_compose_link();
        self.is_sending = true;

        // Markdown mode wraps the outgoing text in the `{{md:…}}` wire format
        // the renderers understand; the optimistic bubble keeps the plain text.
        let wire_text = if self.is_md_mode {
            encode_markdown(&text)
        } else {
            text.clone()
        };

        let base_url = if cx.has_global::<AuthState>() {
            AuthState::global(cx).base_url.clone()
        } else {
            "http://127.0.0.1:3000/api".to_string()
        };

        // Case 1: Editing existing message
        if let Some(edit_msg) = self.editing_message.take() {
            self.update_compose_placeholder(window, cx);
            let edit_id = edit_msg.id.clone();
            let sent_text = wire_text.clone();
            let target_chat = chat_id.clone();

            if cx.has_global::<ChatStore>() {
                ChatStore::global_mut(cx).patch_message(&target_chat, &edit_id, |m| {
                    m.content = sent_text.clone();
                });
            }
            if let Some(rm) = self.cached_render_messages.iter_mut().find(|m| m.msg.id == edit_id) {
                rm.content = text.clone();
                rm.msg.content = sent_text.clone();
            }

            cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
                let view_weak = this;
                let cx_handle = cx.clone();
                async move {
                    let client = HttpClient::new(&base_url);
                    let res = wabot_core::runtime::spawn(async move { client.edit_message(&target_chat, &edit_id, &sent_text).await })
                        .await;

                    let _ = cx_handle.update(|cx: &mut App| {
                        if let Some(view) = view_weak.upgrade() {
                            view.update(cx, |this, cx| {
                                this.is_sending = false;
                                match res {
                                    Ok(Ok(_)) => {
                                        toast::success("Message edited", cx);
                                    }
                                    _ => {
                                        toast::error("Failed to edit message", cx);
                                    }
                                }
                                cx.notify();
                            });
                        }
                    });
                }
            })
            .detach();
            return;
        }

        // Case 2: Replying to message or Case 3: Regular send
        let (mention_text, mention_jids) = selected_mentions
            .unwrap_or_else(|| prepare_mention_text(&text, self.group_info.as_ref()));
        let wire_text = if self.is_md_mode {
            encode_markdown(&mention_text)
        } else {
            mention_text
        };
        let reply_to_id = self.reply_to.take().map(|m| m.id);
        self.update_compose_placeholder(window, cx);
        let now = wabot_core::runtime::SystemTime::now()
            .duration_since(wabot_core::runtime::UNIX_EPOCH)
            .unwrap_or_default();
        let now_ms = (now.as_secs() as i64) * 1000;
        let temp_id = format!("temp-{}", now.as_nanos());

        let opt_msg = Message {
            id: temp_id.clone(),
            chat_id: chat_id.clone(),
            from: "me".to_string(),
            to: chat_id.clone(),
            content: wire_text.clone(),
            timestamp: now_ms,
            status: "pending".to_string(),
            message_type: "text".to_string(),
            media_url: None,
            is_automatic: None,
            notification_suppressed: false,
            sender_name: Some("You".to_string()),
            reply_to_id: reply_to_id.clone(),
            forwarded: None,
            reactions: None,
            extra: if mention_jids.is_empty() {
                None
            } else {
                Some(wabot_backend_client::dto::MessageExtra {
                    edits: Vec::new(),
                    edited_at: None,
                    poll: None,
                    location: None,
                    contact: None,
                    view_once: None,
                    gif: None,
                    link_preview: None,
                    mentions: mention_jids.clone(),
                    mention_names: Default::default(),
                    mention_chats: Default::default(),
                    mentions_me: false,
                    ..Default::default()
                })
            },
            ..Default::default()
        };

        if cx.has_global::<ChatStore>() {
            let store = ChatStore::global_mut(cx);
            store.upsert_message(&chat_id, opt_msg.clone());
            if let Some(c) = store.chats.iter_mut().find(|c| c.id == chat_id) {
                c.last_msg = text.clone();
                c.last_time = now_ms;
                c.last_message_id = temp_id.clone();
                c.last_message_status = "pending".to_string();
                c.last_message_from_me = true;
            }
        }

        // Optimistically add to cached render messages
        let old_items = self.messages_list_state.item_count();
        self.cached_render_messages.push(RenderMessage {
            msg: opt_msg.clone(),
            is_from_me: true,
            content: text.clone(),
            time_str: Self::format_chat_time(now_ms),
            ticks: MessageTicks::Sent,
            quoted: None,
        });
        self.record_fresh_message(&temp_id);
        let total_items = self.cached_render_messages.len() + 1;
        if total_items > old_items {
            self.messages_list_state.splice(old_items..old_items, total_items - old_items);
        } else {
            self.messages_list_state.reset(total_items);
        }
        self.messages_list_state.scroll_to_end();

        let target_chat = chat_id.clone();
        let sent_text = wire_text.clone();
        let opt_id_clone = temp_id.clone();
        let rep_id = reply_to_id.clone();
        // The reply endpoint returns no message id: the bubble keeps its temp id
        // and the WebSocket echo swaps in the real one (ChatStore rule 4).
        let is_reply = reply_to_id.is_some();
        let sent_mentions = mention_jids.clone();

        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let view_weak = this;
            let cx_handle = cx.clone();
            async move {
                let client = HttpClient::new(&base_url);
                let c_target = target_chat.clone();
                let s_text = sent_text.clone();

                let res = if let Some(r_id) = rep_id {
                    let rep_id_clone = r_id.clone();
                    wabot_core::runtime::spawn(async move {
                            client.reply_message(&c_target, &rep_id_clone, &s_text, &sent_mentions).await
                                .map(|_| wabot_backend_client::dto::IdResult {
                                    status: "success".to_string(),
                                    id: format!("rep-{}", now_ms),
                                })
                        })
                        .await
                } else {
                    wabot_core::runtime::spawn(async move {
                            client.send_message_with_preview(&c_target, &s_text, &sent_mentions, no_link_preview).await
                        })
                        .await
                };

                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = view_weak.upgrade() {
                        view.update(cx, |this, cx| {
                            this.is_sending = false;
                            match res {
                                Ok(Ok(id_res)) => {
                                    if cx.has_global::<ChatStore>() {
                                        let store = ChatStore::global_mut(cx);
                                        store.patch_message(
                                            &target_chat,
                                            &opt_id_clone,
                                            |m| {
                                                if !is_reply {
                                                    m.id = id_res.id.clone();
                                                }
                                                m.status = "sent".to_string();
                                            },
                                        );
                                        if let Some(chat) = store.chats.iter_mut().find(|c| c.id == target_chat && c.last_message_id == opt_id_clone) {
                                            if !is_reply {
                                                chat.last_message_id = id_res.id.clone();
                                            }
                                            chat.last_message_status = "sent".to_string();
                                            chat.last_message_from_me = true;
                                        }
                                    }
                                    if let Some(rm) = this.cached_render_messages.iter_mut().find(|m| m.msg.id == opt_id_clone) {
                                        if !is_reply {
                                            rm.msg.id = id_res.id.clone();
                                        }
                                        rm.msg.status = "sent".to_string();
                                    }
                                    if !is_reply {
                                        this.migrate_fresh_message_id(&opt_id_clone, &id_res.id);
                                    }
                                }
                                _ => {
                                    if cx.has_global::<ChatStore>() {
                                        ChatStore::global_mut(cx).patch_message(
                                            &target_chat,
                                            &opt_id_clone,
                                            |m| {
                                                m.status = "error".to_string();
                                            },
                                        );
                                    }
                                    toast::error("Failed to send message", cx);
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

}

/// Pending previews older than this are pruned the next time one is written.
const LOCAL_PREVIEW_TTL: std::time::Duration = std::time::Duration::from_secs(24 * 60 * 60);

/// Save an outgoing picture where the optimistic bubble can draw it before the
/// upload finishes. Returns the `file://` media url, or `None` if it can't be
/// written (the bubble then waits for the real message, as before).
fn write_local_preview(file_name: &str, bytes: &[u8]) -> Option<String> {
    let dir = std::env::temp_dir().join("wabot-pending");
    std::fs::create_dir_all(&dir).ok()?;
    if let Ok(entries) = std::fs::read_dir(&dir) {
        for entry in entries.flatten() {
            let old = entry
                .metadata()
                .and_then(|m| m.modified())
                .ok()
                .and_then(|t| t.elapsed().ok())
                .is_some_and(|age| age > LOCAL_PREVIEW_TTL);
            if old {
                let _ = std::fs::remove_file(entry.path());
            }
        }
    }
    let ext = match crate::messages::image_menu::sniff_image_format(bytes)? {
        ImageFormat::Png => "png",
        ImageFormat::Jpeg => "jpg",
        ImageFormat::Gif => "gif",
        ImageFormat::Webp => "webp",
        ImageFormat::Bmp => "bmp",
        _ => return None,
    };
    let stem: String = std::path::Path::new(file_name)
        .file_stem()
        .and_then(|s| s.to_str())
        .unwrap_or("image")
        .chars()
        .filter(|c| c.is_ascii_alphanumeric() || matches!(c, '-' | '_'))
        .collect();
    let nanos = wabot_core::runtime::SystemTime::now()
        .duration_since(wabot_core::runtime::UNIX_EPOCH)
        .unwrap_or_default()
        .as_nanos();
    let path = dir.join(format!("{nanos}-{stem}.{ext}"));
    std::fs::write(&path, bytes).ok()?;
    Some(format!("{LOCAL_MEDIA_PREFIX}{}", path.display()))
}

fn attachment_mime_type(file_name: &str) -> Option<String> {
    let extension = std::path::Path::new(file_name)
        .extension()?
        .to_str()?
        .to_ascii_lowercase();
    let mime = match extension.as_str() {
        "png" => "image/png",
        "jpg" | "jpeg" => "image/jpeg",
        "gif" => "image/gif",
        "webp" => "image/webp",
        "bmp" => "image/bmp",
        "mp4" | "m4v" => "video/mp4",
        "mov" => "video/quicktime",
        "webm" => "video/webm",
        "mp3" => "audio/mpeg",
        "m4a" => "audio/mp4",
        "ogg" | "opus" => "audio/ogg",
        "wav" => "audio/wav",
        "pdf" => "application/pdf",
        _ => return None,
    };
    Some(mime.to_string())
}

fn encode_selected_mentions(
    text: &str,
    tokens: &[gpui_component::input::InlineTokenSpan],
) -> (String, Vec<String>) {
    let mut content = String::new();
    let mut mentions = Vec::new();
    let mut offset = 0;
    for span in tokens {
        let range = span.range();
        if text.get(range.clone()) != Some(span.token().text().as_ref()) {
            continue;
        }
        let jid = span.token().id().to_string();
        content.push_str(&text[offset..range.start]);
        content.push('@');
        content.push_str(jid.split('@').next().unwrap_or(&jid));
        offset = range.end;
        if !mentions.contains(&jid) {
            mentions.push(jid);
        }
    }
    content.push_str(&text[offset..]);
    (content.trim().to_owned(), mentions)
}

#[cfg(test)]
mod mention_tests {
    use super::encode_selected_mentions;
    use gpui_component::input::{InlineToken, InputContent};

    #[test]
    fn same_name_mentions_keep_selected_ids_and_plain_text() {
        let text = " 🌿 @Ayu S @Ayu S @Ayu S @Ayu S ";
        let mut content = InputContent::new(text);
        for ((start, label), id) in text.match_indices("@Ayu S").zip(["12@lid", "34@lid", "12@lid"]) {
            content = content.with_token(start..start + label.len(), InlineToken::new(id, label.to_owned())).unwrap();
        }
        let (wire, ids) = encode_selected_mentions(text, content.tokens());
        assert_eq!(wire, "🌿 @12 @34 @12 @Ayu S");
        assert_eq!(ids, ["12@lid", "34@lid"]);
    }
}

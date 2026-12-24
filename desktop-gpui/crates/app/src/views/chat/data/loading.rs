use crate::views::chat::*;

impl ChatView {
    /// Resolved image URLs currently held by the Info Sheet media grid.
    pub(crate) fn collect_info_media_urls(&self, cx: &App) -> Vec<String> {
        let base_url = if cx.has_global::<AuthState>() {
            AuthState::global(cx).base_url.clone()
        } else {
            "http://127.0.0.1:3000/api".to_string()
        };
        self.info_media
            .iter()
            .filter(|m| m.message_type == "image" || m.message_type == "gif" || m.message_type == "sticker")
            .filter_map(|m| m.media_url.as_deref())
            .filter(|u| !u.is_empty())
            .map(|u| resolve_media_url(u, &base_url))
            .collect()
    }

    /// Resolved sticker URLs currently loaded in the sticker picker.
    pub(crate) fn collect_sticker_panel_urls(&self, cx: &App) -> Vec<String> {
        let base_url = if cx.has_global::<AuthState>() {
            AuthState::global(cx).base_url.clone()
        } else {
            "http://127.0.0.1:3000/api".to_string()
        };
        self.sticker_picker
            .recent
            .iter()
            .chain(self.sticker_picker.favorites.iter())
            .map(|s| resolve_media_url(&s.media_url, &base_url))
            .collect()
    }

    /// Fetch all chats from GET /api/chats and populate ChatStore
    pub fn load_chats(&mut self, cx: &mut Context<Self>) {
        if self.is_loading_chats {
            return;
        }
        self.is_loading_chats = true;

        let base_url = if cx.has_global::<AuthState>() {
            AuthState::global(cx).base_url.clone()
        } else {
            "http://127.0.0.1:3000/api".to_string()
        };
        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let view_weak = this;
            let cx_handle = cx.clone();
            async move {
                let client = HttpClient::new(&base_url);
                let result = TOKIO_RT.spawn(async move {
                    for delay in [1, 3] {
                        match client.get_chats().await {
                            Ok(chats) => return Ok(chats),
                            Err(error) => {
                                eprintln!("[chats] Load failed, retrying in {delay}s: {error}");
                                tokio::time::sleep(std::time::Duration::from_secs(delay)).await;
                            }
                        }
                    }
                    client.get_chats().await
                }).await;

                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = view_weak.upgrade() {
                        view.update(cx, |this, cx| {
                            this.is_loading_chats = false;
                            match result {
                                Ok(Ok(chats)) => {
                                    eprintln!("[chats] Loaded {} conversations", chats.len());
                                    ChatStore::global_mut(cx).set_chats(chats);
                                }
                                Ok(Err(error)) => eprintln!("[chats] Load failed: {error}"),
                                Err(error) => eprintln!("[chats] Task failed: {error}"),
                            }
                            cx.notify();
                        });
                    }
                });
            }
        })
        .detach();
    }

    /// Select a chat, mark as read, and load its messages
    pub fn select_chat(&mut self, chat_id: String, window: &mut Window, cx: &mut Context<Self>) {
        self.selected_chat_id = Some(chat_id.clone());
        // WhatsApp only sends typing indicators while the account is online, and
        // one-to-one chats also need a subscription. The backend handles both,
        // groups just need the online part.
        {
            let (base_url, target) = (Self::compose_base_url(cx), chat_id.clone());
            // WhatsApp expires the subscription and the backend goes offline again
            // after a while, so renew both while the chat stays open.
            cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
                let cx = cx.clone();
                async move {
                    loop {
                        let url = base_url.clone();
                        let chat = target.clone();
                        let _ = TOKIO_RT
                            .spawn(async move { HttpClient::new(&url).subscribe_chat_presence(&chat).await })
                            .await;
                        cx.background_executor().timer(std::time::Duration::from_secs(240)).await;
                        let still_open = this
                            .upgrade()
                            .map(|view| cx.update(|cx: &mut App| view.read(cx).selected_chat_id.as_deref() == Some(target.as_str())))
                            .unwrap_or(false);
                        if !still_open {
                            break;
                        }
                    }
                }
            })
            .detach();
        }
        self.mention_query = None;
        self.group_info = None;
        self.info_sheet_tab = InfoSheetTab::Media;
        self.info_media_open = false;
        self.header_menu = None;
        self.select_mode = false;
        self.selected_messages.clear();
        self.info_confirm_exit = false;
        self.group_settings.reset();
        self.reply_to = None;
        self.editing_message = None;
        self.pending_attachments.clear();
        self.delete_message_dialog = None;
        self.update_compose_placeholder(window, cx);
        self.context_menu = None;
        self.chat_context_menu = None;
        // Switching conversations cuts both drawers immediately — a lingering
        // exit animation would sit over the wrong thread.
        self.is_info_sheet_open = false;
        self.is_search_sheet_open = false;
        self.info_sheet_closing = false;
        self.search_sheet_closing = false;
        self.viewed_by_message = None;
        self.viewed_by_closing = false;
        // Pins, the link card and a recording belong to the conversation they were made in.
        self.pinned_messages.clear();
        self.pin_banner_index = 0;
        self.reset_compose_link();
        self.voice = None;
        self.search_sheet_query.clear();
        self.search_sheet_results.clear();
        self.is_searching_messages = false;
        self.is_loading_more = false;
        self.is_loading_newer = false;
        self.has_more = true;
        self.has_more_next = false;
        self.highlighted_message_id = None;
        self.messages_list_state.scroll_to_end();

        // Keep decoded chat media and thumbnails warm across chat switches;
        // `ImageAssetBudget` (96 MB LRU) and `ThumbnailCache` (48 entries LRU)
        // bound GPU/RAM usage without forcing a full re-decode on every switch.
        self.active_chat_media_urls.clear();
        let prev_info_urls = self.collect_info_media_urls(cx);
        if !prev_info_urls.is_empty() {
            self.image_assets.release_urls(prev_info_urls, Some(window), cx);
        }
        self.info_media.clear();
        self.info_docs.clear();
        self.info_links.clear();

        // Immediately paint cached messages for this chat (or clear the old
        // chat's rows so a spinner shows instead of stalling on stale bubbles).
        let cached_msgs = if cx.has_global::<ChatStore>() {
            let store = ChatStore::global_mut(cx);
            store.set_active_chat(&chat_id);
            store.messages_by_chat.get(&chat_id).map(|e| (e.messages.clone(), e.has_more))
        } else {
            None
        };
        if let Some((msgs, has_more)) = cached_msgs.filter(|(m, _)| !m.is_empty()) {
            self.has_more = has_more;
            self.rebuild_message_cache(&chat_id, &msgs);
        } else {
            self.cached_chat_id = Some(chat_id.clone());
            self.cached_render_messages.clear();
            self.messages_list_state.reset(0);
        }

        // Mark as read in the backend; its chat_update clears the badge, unless
        // read receipts are off, which keeps the chat unread.
        let base_url = if cx.has_global::<AuthState>() {
            AuthState::global(cx).base_url.clone()
        } else {
            "http://127.0.0.1:3000/api".to_string()
        };
        let cid_clone = chat_id.clone();
        cx.spawn(move |_this: WeakEntity<Self>, _cx: &mut AsyncApp| {
            async move {
                let client = HttpClient::new(&base_url);
                let _ = TOKIO_RT
                    .spawn(async move { client.mark_as_read(&cid_clone).await })
                    .await;
            }
        })
        .detach();

        self.load_messages(&chat_id, cx);
        self.load_pins(&chat_id, cx);
        if chat_id.ends_with("@g.us") {
            self.load_group_info(&chat_id, cx);
        }
        self.focus_composer(window, cx);
        cx.notify();
    }

    /// Rebuild cached render messages for 60fps smooth scrolling
    pub(crate) fn rebuild_message_cache(&mut self, chat_id: &str, msgs: &[Message]) {
        // First load, chat switch, or search jump: never play arrival animations.
        self.fresh_msgs.clear();
        let mut lookup = std::collections::HashMap::new();
        for m in msgs {
            let sender = if m.from == "me" {
                "You".to_string()
            } else {
                m.sender_name.clone().unwrap_or_else(|| "Sender".to_string())
            };
            let decoded = MessageBubbleHelper::decode_content(&m.content);
            let first_line = decoded.lines().find(|l| !l.trim().is_empty()).unwrap_or("").trim().to_string();
            lookup.insert(m.id.clone(), (sender, first_line));
        }

        self.cached_chat_id = Some(chat_id.to_string());
        self.cached_render_messages = msgs
            .iter()
            .map(|m| {
                let is_from_me = MessageBubbleHelper::is_from_me(m, "me");
                let content = MessageBubbleHelper::decode_content(&m.content);
                let time_str = Self::format_chat_time(m.timestamp);
                let ticks = MessageBubbleHelper::ticks(m, is_from_me);
                let quoted = m.reply_to_id.as_ref().and_then(|rid| lookup.get(rid).cloned());

                RenderMessage {
                    msg: m.clone(),
                    is_from_me,
                    content,
                    time_str,
                    ticks,
                    quoted,
                }
            })
            .collect();

        let total_items = if self.cached_render_messages.is_empty() { 0 } else { self.cached_render_messages.len() + 1 };
        self.messages_list_state.reset(total_items);
        self.messages_list_state.scroll_to_end();
    }

    /// Record a freshly landed (sent or received) message for settle + glow animations.
    pub(crate) fn record_fresh_message(&mut self, msg_id: &str) {
        let now = std::time::Instant::now();
        self.fresh_msgs
            .retain(|_, a| now.duration_since(a.arrived_at) < FRESH_MSG_TTL);
        self.fresh_msgs
            .entry(msg_id.to_string())
            .or_insert_with(|| FreshMessageArrival {
                arrived_at: now,
                anim_key: SharedString::from(msg_id.to_string()),
            });
    }

    /// Preserve an active arrival animation when an optimistic `temp-*` message
    /// id is reconciled with its authoritative server id.
    pub(crate) fn migrate_fresh_message_id(&mut self, old_id: &str, new_id: &str) {
        if old_id == new_id {
            return;
        }
        if let Some(arrival) = self.fresh_msgs.remove(old_id) {
            self.fresh_msgs.insert(new_id.to_string(), arrival);
        }
    }

    /// Return the stable animation key for a message still within its arrival window.
    pub(crate) fn fresh_arrival_key(&self, msg_id: &str) -> Option<SharedString> {
        self.fresh_msgs
            .get(msg_id)
            .filter(|a| a.arrived_at.elapsed() < FRESH_MSG_TTL)
            .map(|a| a.anim_key.clone())
    }

    /// Flag messages appended to the open conversation since the last build so
    /// their rows can ease in. Only a small tail append counts: a prepended
    /// history page, a swapped optimistic bubble (an id disappears) or a
    /// different chat is not "new".
    pub(crate) fn mark_fresh_messages(&mut self, chat_id: &str, msgs: &[Message]) {
        const MAX_FRESH: usize = 3;
        let now = std::time::Instant::now();
        self.fresh_msgs
            .retain(|_, a| now.duration_since(a.arrived_at) < FRESH_MSG_TTL);
        if self.cached_chat_id.as_deref() != Some(chat_id) || self.cached_render_messages.is_empty() {
            return;
        }
        let old_ids: HashSet<&str> = self
            .cached_render_messages
            .iter()
            .map(|m| m.msg.id.as_str())
            .collect();
        let new_ids: HashSet<&str> = msgs.iter().map(|m| m.id.as_str()).collect();
        let removed: Vec<&str> = old_ids
            .iter()
            .copied()
            .filter(|id| !new_ids.contains(id))
            .collect();
        if !removed.is_empty() {
            // If a single optimistic message was swapped by a WS echo, keep its
            // in-flight glow/settle animation running seamlessly without replay.
            if removed.len() == 1 {
                let added_ids: Vec<&str> = msgs
                    .iter()
                    .map(|m| m.id.as_str())
                    .filter(|id| !old_ids.contains(id))
                    .collect();
                if added_ids.len() == 1 && self.fresh_msgs.contains_key(removed[0]) {
                    let old_id = removed[0].to_string();
                    let new_id = added_ids[0].to_string();
                    self.migrate_fresh_message_id(&old_id, &new_id);
                }
            }
            return;
        }
        let added = msgs.iter().filter(|m| !old_ids.contains(m.id.as_str())).count();
        if added == 0 || added > MAX_FRESH {
            return;
        }
        // Must be a tail append, not messages slotted in earlier.
        let tail_start = msgs.len().saturating_sub(added);
        if msgs[..tail_start].iter().any(|m| !old_ids.contains(m.id.as_str())) {
            return;
        }
        for m in &msgs[tail_start..] {
            self.record_fresh_message(&m.id);
        }
    }

    /// Rebuild cached render messages without jumping to bottom (preserves scroll position)
    pub(crate) fn rebuild_message_cache_preserve_scroll(&mut self, chat_id: &str, msgs: &[Message]) {
        self.mark_fresh_messages(chat_id, msgs);
        let old_msgs = std::mem::take(&mut self.cached_render_messages);
        let old_ids: Vec<String> = old_msgs.iter().map(|m| m.msg.id.clone()).collect();
        let new_ids: Vec<String> = msgs.iter().map(|m| m.id.clone()).collect();
        let mut lookup = std::collections::HashMap::new();
        for m in msgs {
            let sender = if m.from == "me" {
                "You".to_string()
            } else {
                m.sender_name.clone().unwrap_or_else(|| "Sender".to_string())
            };
            let decoded = MessageBubbleHelper::decode_content(&m.content);
            let first_line = decoded.lines().find(|l| !l.trim().is_empty()).unwrap_or("").trim().to_string();
            lookup.insert(m.id.clone(), (sender, first_line));
        }

        self.cached_chat_id = Some(chat_id.to_string());
        self.cached_render_messages = msgs
            .iter()
            .map(|m| {
                let is_from_me = MessageBubbleHelper::is_from_me(m, "me");
                let content = MessageBubbleHelper::decode_content(&m.content);
                let time_str = Self::format_chat_time(m.timestamp);
                let ticks = MessageBubbleHelper::ticks(m, is_from_me);
                let quoted = m.reply_to_id.as_ref().and_then(|rid| lookup.get(rid).cloned());

                RenderMessage {
                    msg: m.clone(),
                    is_from_me,
                    content,
                    time_str,
                    ticks,
                    quoted,
                }
            })
            .collect();

        let total_items = if self.cached_render_messages.is_empty() { 0 } else { self.cached_render_messages.len() + 1 };

        let old_items = self.messages_list_state.item_count();

        // Splice only the changed message range. ListState adjusts the anchor
        // when rows are appended or prepended, so a tail follower stays at the
        // bottom and someone reading older messages stays at the same row.
        if old_items == 0 {
            if total_items > 0 {
                self.messages_list_state.splice(0..0, total_items);
            }
        } else if total_items == 0 {
            self.messages_list_state.splice(0..old_items, 0);
        } else {
            let mut prefix = 0;
            while prefix < old_ids.len().min(new_ids.len()) && old_ids[prefix] == new_ids[prefix] {
                prefix += 1;
            }
            let mut suffix = 0;
            while suffix < old_ids.len().saturating_sub(prefix).min(new_ids.len().saturating_sub(prefix))
                && old_ids[old_ids.len() - 1 - suffix] == new_ids[new_ids.len() - 1 - suffix]
            {
                suffix += 1;
            }

            let old_start = prefix + 1; // row zero is the in-flow date pill
            let old_end = old_ids.len() - suffix + 1;
            let new_count = new_ids.len() - prefix - suffix;
            if old_start != old_end || new_count != 0 {
                self.messages_list_state.splice(old_start..old_end, new_count);
            }

            // Only remeasure surviving rows whose content/metadata actually changed
            // instead of wiping measured heights across the whole list.
            for i in 0..prefix {
                if old_msgs[i].msg != self.cached_render_messages[i].msg
                    || old_msgs[i].quoted != self.cached_render_messages[i].quoted
                {
                    self.messages_list_state.remeasure_items((i + 1)..(i + 2));
                }
            }
            for s in 0..suffix {
                let old_ix = old_msgs.len() - 1 - s;
                let new_ix = self.cached_render_messages.len() - 1 - s;
                if old_msgs[old_ix].msg != self.cached_render_messages[new_ix].msg
                    || old_msgs[old_ix].quoted != self.cached_render_messages[new_ix].quoted
                {
                    self.messages_list_state.remeasure_items((new_ix + 1)..(new_ix + 2));
                }
            }
        }
    }

    /// Fetch messages for a specific chat from GET /api/chats/:id/messages
    pub fn load_messages(&mut self, chat_id: &str, cx: &mut Context<Self>) {
        let base_url = if cx.has_global::<AuthState>() {
            AuthState::global(cx).base_url.clone()
        } else {
            "http://127.0.0.1:3000/api".to_string()
        };
        let cid = chat_id.to_string();
        self.is_loading_messages = true;

        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let view_weak = this;
            let cx_handle = cx.clone();
            async move {
                let client = HttpClient::new(&base_url);
                let cid_fetch = cid.clone();
                let res = TOKIO_RT
                    .spawn(async move { client.get_messages(&cid_fetch, Some(100), None, None).await })
                    .await;

                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = view_weak.upgrade() {
                        view.update(cx, |this, cx| {
                            let is_current = this.selected_chat_id.as_deref() == Some(cid.as_str());
                            if is_current {
                                this.is_loading_messages = false;
                            }
                            if let Ok(Ok(msgs)) = res {
                                let has_more = msgs.len() >= 100;
                                if is_current {
                                    this.has_more = has_more;
                                    this.has_more_next = false;
                                    if this.cached_chat_id.as_deref() == Some(cid.as_str())
                                        && !this.cached_render_messages.is_empty()
                                    {
                                        this.rebuild_message_cache_preserve_scroll(&cid, &msgs);
                                    } else {
                                        this.rebuild_message_cache(&cid, &msgs);
                                    }
                                }
                                if cx.has_global::<ChatStore>() {
                                    ChatStore::global_mut(cx).set_messages(&cid, msgs, has_more);
                                }
                                // Opened from the starred list: now the message can be revealed.
                                if is_current
                                    && this.pending_jump.as_ref().is_some_and(|(chat, _)| *chat == cid)
                                {
                                    if let Some((_, message_id)) = this.pending_jump.take() {
                                        this.navigate_to_message(&message_id, cx);
                                    }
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

    /// Fetch the open chat's latest messages again without resetting the view:
    /// the store's version bump makes the next render rebuild its cache in
    /// place. Used when the backend re-resolves names.
    pub(crate) fn refresh_messages_in_place(&mut self, chat_id: &str, cx: &mut Context<Self>) {
        let base_url = if cx.has_global::<AuthState>() {
            AuthState::global(cx).base_url.clone()
        } else {
            "http://127.0.0.1:3000/api".to_string()
        };
        let cid = chat_id.to_string();
        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx_handle = cx.clone();
            async move {
                let client = HttpClient::new(&base_url);
                let cid_fetch = cid.clone();
                let res = TOKIO_RT
                    .spawn(async move { client.get_messages(&cid_fetch, Some(100), None, None).await })
                    .await;
                let _ = cx_handle.update(|cx: &mut App| {
                    if let (Ok(Ok(msgs)), Some(view)) = (res, this.upgrade()) {
                        let has_more = msgs.len() >= 100;
                        if cx.has_global::<ChatStore>() {
                            ChatStore::global_mut(cx).set_messages(&cid, msgs, has_more);
                        }
                        view.update(cx, |_, cx| cx.notify());
                    }
                });
            }
        })
        .detach();
    }

    /// Load older messages when scrolling near the top (paginating backwards)
    pub fn load_older_messages(&mut self, cx: &mut Context<Self>) {
        if self.is_loading_more || !self.has_more {
            return;
        }
        let chat_id = match &self.selected_chat_id {
            Some(id) => id.clone(),
            None => return,
        };
        let oldest_ts = self.cached_render_messages.first().map(|m| m.msg.timestamp).unwrap_or(0);
        if oldest_ts == 0 {
            return;
        }
        self.is_loading_more = true;
        let base_url = if cx.has_global::<AuthState>() {
            AuthState::global(cx).base_url.clone()
        } else {
            "http://127.0.0.1:3000/api".to_string()
        };
        let cid = chat_id.clone();

        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let view_weak = this;
            let cx_handle = cx.clone();
            let cid_fetch = cid.clone();
            let cid_async = cid_fetch.clone();
            async move {
                let client = HttpClient::new(&base_url);
                let res = TOKIO_RT
                    .spawn(async move { client.get_messages(&cid_async, Some(40), Some(oldest_ts), None).await })
                    .await;

                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = view_weak.upgrade() {
                        view.update(cx, |this, cx| {
                            this.is_loading_more = false;
                            if let Ok(Ok(older_msgs)) = res {
                                if older_msgs.is_empty() {
                                    this.has_more = false;
                                } else {
                                    this.has_more = older_msgs.len() >= 40;
                                    let mut all_msgs = older_msgs;
                                    for rm in &this.cached_render_messages {
                                        all_msgs.push(rm.msg.clone());
                                    }
                                    all_msgs.sort_by_key(|m| m.timestamp);
                                    all_msgs.dedup_by(|a, b| a.id == b.id);
                                    this.rebuild_message_cache_preserve_scroll(&cid_fetch, &all_msgs);
                                    if cx.has_global::<ChatStore>() {
                                        ChatStore::global_mut(cx).set_messages(&cid_fetch, all_msgs, this.has_more);
                                    }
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

    /// Load newer messages when scrolling near the bottom (after jumping to an older historical message)
    pub fn load_newer_messages(&mut self, cx: &mut Context<Self>) {
        if self.is_loading_newer || !self.has_more_next {
            return;
        }
        let chat_id = match &self.selected_chat_id {
            Some(id) => id.clone(),
            None => return,
        };
        let newest_ts = self.cached_render_messages.last().map(|m| m.msg.timestamp).unwrap_or(0);
        if newest_ts == 0 {
            return;
        }
        self.is_loading_newer = true;
        let base_url = if cx.has_global::<AuthState>() {
            AuthState::global(cx).base_url.clone()
        } else {
            "http://127.0.0.1:3000/api".to_string()
        };
        let cid = chat_id.clone();

        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let view_weak = this;
            let cx_handle = cx.clone();
            let cid_fetch = cid.clone();
            let cid_async = cid_fetch.clone();
            async move {
                let client = HttpClient::new(&base_url);
                let res = TOKIO_RT
                    .spawn(async move { client.get_messages(&cid_async, Some(40), None, Some(newest_ts)).await })
                    .await;

                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = view_weak.upgrade() {
                        view.update(cx, |this, cx| {
                            this.is_loading_newer = false;
                            if let Ok(Ok(newer_msgs)) = res {
                                if newer_msgs.is_empty() {
                                    this.has_more_next = false;
                                } else {
                                    this.has_more_next = newer_msgs.len() >= 40;
                                    let mut all_msgs: Vec<Message> = this.cached_render_messages.iter().map(|rm| rm.msg.clone()).collect();
                                    all_msgs.extend(newer_msgs);
                                    all_msgs.sort_by_key(|m| m.timestamp);
                                    all_msgs.dedup_by(|a, b| a.id == b.id);
                                    this.rebuild_message_cache_preserve_scroll(&cid_fetch, &all_msgs);
                                    if cx.has_global::<ChatStore>() {
                                        ChatStore::global_mut(cx).set_messages(&cid_fetch, all_msgs, this.has_more);
                                    }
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

    pub(crate) fn load_group_info(&mut self, group_id: &str, cx: &mut Context<Self>) {
        let group_id = group_id.to_string();
        let base_url = if cx.has_global::<AuthState>() {
            AuthState::global(cx).base_url.clone()
        } else {
            "http://127.0.0.1:3000/api".to_string()
        };
        self.is_loading_info_members = true;
        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let view_weak = this;
            let cx_handle = cx.clone();
            async move {
                let client = HttpClient::new(&base_url);
                let result = TOKIO_RT.spawn(async move { client.get_group(&group_id).await }).await;
                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = view_weak.upgrade() {
                        view.update(cx, |this, cx| {
                            if let Ok(Ok(info)) = result {
                                this.group_info = Some(info);
                                if this.is_info_sheet_open {
                                    this.load_join_requests(cx);
                                }
                            }
                            this.is_loading_info_members = false;
                            cx.notify();
                        });
                    }
                });
            }
        }).detach();
    }

}

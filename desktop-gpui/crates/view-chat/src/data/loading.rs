use crate::*;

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
        self.load_bots(cx);
        self.load_approvals(cx);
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
                let mut delay = 1;
                let result = loop {
                    let request = client.clone();
                    let result = wabot_core::runtime::spawn(async move { request.get_chats().await }).await;
                    if matches!(result, Ok(Ok(_))) {
                        break result;
                    }
                    eprintln!("[chats] Load failed, retrying in {delay}s: {result:?}");
                    cx_handle.background_executor().timer(std::time::Duration::from_secs(delay)).await;
                    if view_weak.upgrade().is_none() {
                        return;
                    }
                    if !cx_handle.update(|cx| Self::compose_base_url(cx) == base_url && cx.has_global::<ChatStore>()) {
                        break result;
                    }
                    delay = (delay * 2).min(30);
                };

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

    /// Fetch floating bot shortcuts from GET /api/bots and populate ChatStore.
    pub fn load_bots(&mut self, cx: &mut Context<Self>) {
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
                let result = wabot_core::runtime::spawn(async move { client.get_bots().await }).await;
                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = view_weak.upgrade() {
                        view.update(cx, |_this, cx| {
                            if let Ok(Ok(bots)) = result {
                                if cx.has_global::<ChatStore>() {
                                    ChatStore::global_mut(cx).set_bots(bots);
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

    /// Fetch pending Muse approvals from GET /api/approvals.
    pub fn load_approvals(&mut self, cx: &mut Context<Self>) {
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
                let result = wabot_core::runtime::spawn(async move { client.get_approvals().await }).await;
                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = view_weak.upgrade() {
                        view.update(cx, |_this, cx| {
                            if let Ok(Ok(approvals)) = result {
                                if cx.has_global::<ChatStore>() {
                                    ChatStore::global_mut(cx).set_approvals(approvals);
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

    /// Select a chat, mark as read, and load its messages
    pub fn select_chat(&mut self, chat_id: String, window: &mut Window, cx: &mut Context<Self>) {
        self.message_refresh = None;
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
                        let _ = wabot_core::runtime::spawn(async move { HttpClient::new(&url).subscribe_chat_presence(&chat).await })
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
        self.messages_list_state.set_follow_mode(FollowMode::Tail);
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
                let _ = wabot_core::runtime::spawn(async move { client.mark_as_read(&cid_clone).await })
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
        self.ai_reveal.clear();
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
        if self.has_more_next {
            self.messages_list_state.set_follow_mode(FollowMode::Normal);
        } else {
            self.messages_list_state.set_follow_mode(FollowMode::Tail);
            self.messages_list_state.scroll_to_end();
        }
    }

    /// Record a freshly landed (sent or received) message for settle + glow animations.
    pub(crate) fn record_fresh_message(&mut self, msg_id: &str) {
        let now = wabot_core::runtime::Instant::now();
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
        let now = wabot_core::runtime::Instant::now();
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
        let new_ids: Vec<&str> = msgs.iter().map(|m| m.id.as_str()).collect();
        let mut anchor = self.messages_list_state.logical_scroll_top();
        let following = self.messages_list_state.is_following_tail();
        let mut previous: std::collections::HashMap<_, _> = old_ids.iter()
            .map(String::as_str).zip(old_msgs).collect();
        let mut changed = Vec::new();
        // Only quoted targets need a preview. Reuse their decoded body when possible.
        let targets: HashSet<_> = msgs.iter().filter_map(|m| m.reply_to_id.as_deref()).collect();
        let mut lookup = std::collections::HashMap::new();
        for m in msgs.iter().filter(|m| targets.contains(m.id.as_str())) {
            let sender = if m.from == "me" {
                "You".to_string()
            } else {
                m.sender_name.clone().unwrap_or_else(|| "Sender".to_string())
            };
            let decoded;
            let body = if let Some(row) = previous.get(m.id.as_str()).filter(|r| r.msg.content == m.content) {
                row.content.as_str()
            } else {
                decoded = MessageBubbleHelper::decode_content(&m.content);
                decoded.as_str()
            };
            let line = body.lines().find(|l| !l.trim().is_empty()).unwrap_or("").trim();
            lookup.insert(m.id.as_str(), (sender, line.to_owned()));
        }

        self.cached_chat_id = Some(chat_id.to_string());
        self.cached_render_messages = msgs.iter().enumerate().map(|(i, m)| {
            let quote = m.reply_to_id.as_deref().and_then(|id| lookup.get(id));
            if let Some(row) = previous.remove(m.id.as_str()) {
                if row.msg == *m && row.quoted.as_ref() == quote {
                    return row;
                }
                changed.push(i);
            }
            let is_from_me = MessageBubbleHelper::is_from_me(m, "me");
            RenderMessage {
                msg: m.clone(),
                is_from_me,
                content: MessageBubbleHelper::decode_content(&m.content),
                time_str: Self::format_chat_time(m.timestamp),
                ticks: MessageBubbleHelper::ticks(m, is_from_me),
                quoted: quote.cloned(),
            }
        }).collect();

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

            let restore_anchor: Option<(String, Pixels)> = if anchor.item_ix == 0 {
                // Row 0 is the in-flow date pill before old_ids[0]. When older
                // messages are prepended at index 1, ListState::splice leaves
                // anchor.item_ix at 0, jumping to the new top and re-triggering
                // load_older_messages forever. Pin the previously oldest row.
                if prefix == 0
                    && !old_ids.is_empty()
                    && new_ids.first().copied() != Some(old_ids[0].as_str())
                {
                    Some((old_ids[0].clone(), px(0.)))
                } else {
                    None
                }
            } else if self.has_more_next && anchor.item_ix >= old_items {
                // Tail-follow anchor pointed past the end of a historical window
                // right before appending newer rows. Pin the first visible row.
                let vp_top = self.messages_list_state.viewport_bounds().top();
                (1..old_items).find_map(|ix| {
                    let b = self.messages_list_state.bounds_for_item(ix)?;
                    if b.bottom() > vp_top {
                        let offset = (vp_top - b.top()).max(px(0.));
                        old_ids.get(ix - 1).map(|id| (id.clone(), offset))
                    } else {
                        None
                    }
                })
            } else if !following && prefix == 0 && suffix == 0 {
                // A sliding window can change both ends at once. Restore the
                // visible message and pixel offset when the splice covered it.
                old_ids
                    .get(anchor.item_ix - 1)
                    .map(|id| (id.clone(), anchor.offset_in_item))
            } else {
                None
            };

            let old_start = prefix + 1; // row zero is the in-flow date pill
            let old_end = old_ids.len() - suffix + 1;
            let new_count = new_ids.len() - prefix - suffix;
            if old_start != old_end || new_count != 0 {
                self.messages_list_state.splice(old_start..old_end, new_count);
            }

            for i in changed {
                self.messages_list_state.remeasure_items((i + 1)..(i + 2));
            }
            if let Some((id, offset)) = restore_anchor {
                if let Some(i) = new_ids.iter().position(|new| *new == id.as_str()) {
                    anchor = ListOffset {
                        item_ix: i + 1,
                        offset_in_item: offset,
                    };
                    self.messages_list_state.scroll_to(anchor);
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
                let mut loaded_msgs: Option<Vec<Message>> = None;
                for attempt in 0..3 {
                    let cid_fetch = cid.clone();
                    let client_attempt = client.clone();
                    match wabot_core::runtime::spawn(async move {
                        client_attempt.get_messages(&cid_fetch, Some(100), None, None).await
                    })
                    .await
                    {
                        Ok(Ok(msgs)) => {
                            loaded_msgs = Some(msgs);
                            break;
                        }
                        Ok(Err(err)) => {
                            eprintln!("[messages] Load failed for {cid} (attempt {}): {err}", attempt + 1);
                        }
                        Err(err) => {
                            eprintln!("[messages] Task failed for {cid} (attempt {}): {err}", attempt + 1);
                            break;
                        }
                    }
                    if attempt < 2 {
                        let still_current = view_weak
                            .upgrade()
                            .map(|v| {
                                cx_handle.update(|cx: &mut App| {
                                    v.read(cx).selected_chat_id.as_deref() == Some(cid.as_str())
                                })
                            })
                            .unwrap_or(false);
                        if !still_current {
                            return;
                        }
                        let delay = if attempt == 0 { 1 } else { 2 };
                        cx_handle.background_executor().timer(std::time::Duration::from_secs(delay)).await;
                    }
                }

                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = view_weak.upgrade() {
                        view.update(cx, |this, cx| {
                            let is_current = this.selected_chat_id.as_deref() == Some(cid.as_str());
                            if is_current {
                                this.is_loading_messages = false;
                            }
                            if let Some(msgs) = loaded_msgs {
                                let has_more = msgs.len() >= 100;
                                if is_current {
                                    let was_has_more_next = this.has_more_next;
                                    this.has_more = has_more;
                                    this.has_more_next = false;
                                    if !was_has_more_next
                                        && this.cached_chat_id.as_deref() == Some(cid.as_str())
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
        let base_url = Self::compose_base_url(cx);
        let cid = chat_id.to_owned();
        // The task owns the pending refresh until success. Replacing it cancels
        // retries and prevents an older response from overwriting a newer one.
        self.message_refresh = Some(cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx = cx.clone();
            async move {
                let client = HttpClient::new(&base_url);
                let mut delay = 1;
                loop {
                    let current = || cx.update(|cx| {
                        this.upgrade().is_some_and(|view| {
                            view.read(cx).selected_chat_id.as_deref() == Some(cid.as_str())
                                && Self::compose_base_url(cx) == base_url
                                && cx.has_global::<ChatStore>()
                        })
                    });
                    if !current() {
                        return;
                    }
                    let request = client.clone();
                    let id = cid.clone();
                    let result = wabot_core::runtime::spawn(async move {
                        request.get_messages(&id, Some(100), None, None).await
                    }).await;
                    if !current() {
                        return;
                    }
                    match result {
                        Ok(Ok(msgs)) => {
                            cx.update(|cx| {
                                ChatStore::global_mut(cx).merge_refresh(&cid, msgs);
                                if let Some(view) = this.upgrade() {
                                    view.update(cx, |_, cx| cx.notify());
                                }
                            });
                            return;
                        }
                        Ok(Err(err)) => eprintln!("[messages] Refresh failed: {err}"),
                        Err(err) => eprintln!("[messages] Refresh task failed: {err}"),
                    }
                    cx.background_executor().timer(std::time::Duration::from_secs(delay)).await;
                    delay = (delay * 2).min(30);
                }
            }
        }));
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
        let Some(boundary) = self.cached_render_messages.first() else { return };
        let oldest_ts = boundary.msg.timestamp;
        let cursor = boundary.msg.id.clone();
        let expected = cursor.clone();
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
                let res = wabot_core::runtime::spawn(async move { client.get_message_page(&cid_async, Some(40), Some(oldest_ts), None, Some(&cursor)).await })
                    .await;

                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = view_weak.upgrade() {
                        view.update(cx, |this, cx| {
                            if this.selected_chat_id.as_deref() != Some(cid_fetch.as_str()) {
                                return;
                            }
                            this.is_loading_more = false;
                            if let Ok(Ok(older_msgs)) = res {
                                if cx.has_global::<ChatStore>() {
                                    let store = ChatStore::global_mut(cx);
                                    let (edge, has_new) = store
                                        .messages_by_chat
                                        .get(&cid_fetch)
                                        .map(|e| {
                                            let existing: HashSet<&str> =
                                                e.messages.iter().map(|m| m.id.as_str()).collect();
                                            let has_new = older_msgs
                                                .iter()
                                                .any(|m| !existing.contains(m.id.as_str()));
                                            (e.messages.first().map(|m| &m.id), has_new)
                                        })
                                        .unwrap_or((None, false));
                                    if edge == Some(&expected) {
                                        let has_more = has_new && older_msgs.len() >= 40;
                                        store.prepend_messages(&cid_fetch, older_msgs, has_more);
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
        let Some(boundary) = self.cached_render_messages.last() else { return };
        let newest_ts = boundary.msg.timestamp;
        let cursor = boundary.msg.id.clone();
        let expected = cursor.clone();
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
                let res = wabot_core::runtime::spawn(async move { client.get_message_page(&cid_async, Some(40), None, Some(newest_ts), Some(&cursor)).await })
                    .await;

                let _ = cx_handle.update(|cx: &mut App| {
                    if let Some(view) = view_weak.upgrade() {
                        view.update(cx, |this, cx| {
                            if this.selected_chat_id.as_deref() != Some(cid_fetch.as_str()) {
                                return;
                            }
                            this.is_loading_newer = false;
                            if let Ok(Ok(newer_msgs)) = res {
                                if cx.has_global::<ChatStore>() {
                                    let store = ChatStore::global_mut(cx);
                                    let (edge, has_new) = store
                                        .messages_by_chat
                                        .get(&cid_fetch)
                                        .map(|e| {
                                            let existing: HashSet<&str> =
                                                e.messages.iter().map(|m| m.id.as_str()).collect();
                                            let has_new = newer_msgs
                                                .iter()
                                                .any(|m| !existing.contains(m.id.as_str()));
                                            (e.messages.last().map(|m| &m.id), has_new)
                                        })
                                        .unwrap_or((None, false));
                                    if edge == Some(&expected) {
                                        store.append_messages(&cid_fetch, newer_msgs);
                                        if !has_new {
                                            if let Some(entry) =
                                                store.messages_by_chat.get_mut(&cid_fetch)
                                            {
                                                entry.has_more_next = false;
                                            }
                                        }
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
                let result = wabot_core::runtime::spawn(async move { client.get_group(&group_id).await }).await;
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

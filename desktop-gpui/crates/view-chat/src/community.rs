//! Communities: how the chat list groups them, and the data behind the
//! community sheet and its dialogs (drawn in `dialogs::community`).

use wabot_backend_client::dto::{Community, NamedMember};

use wabot_ui::components::ui::TextArea;
use crate::*;

/// A row of the chat list. Chats point into `cached_filtered_chats`.
#[derive(Debug, Clone, PartialEq)]
pub enum ChatListEntry {
    Chat { index: usize, in_community: bool },
    Community { jid: String, name: String, unread: u32, collapsed: bool },
    /// Empty row appended at the end so floating assistant buttons never cover
    /// the last conversation when scrolled to the bottom.
    BottomSpacer,
}

/// Turns the sorted chat list into rows: the groups of a community follow one
/// heading, at the place of the group with the newest message. Announcements
/// come first in it. Pinned chats stay where they are, in the pinned section.
pub(crate) fn group_by_community(chats: &[Chat], collapsed: &HashSet<String>) -> Vec<ChatListEntry> {
    struct Section {
        jid: String,
        name: String,
        unread: u32,
        members: Vec<usize>,
    }
    enum Row {
        Chat(usize),
        Section(usize),
    }

    let mut rows = Vec::with_capacity(chats.len());
    let mut sections: Vec<Section> = Vec::new();
    for (index, chat) in chats.iter().enumerate() {
        if chat.community_jid.is_empty() || chat.pinned_at.is_some() {
            rows.push(Row::Chat(index));
            continue;
        }
        let at = sections.iter().position(|s| s.jid == chat.community_jid).unwrap_or_else(|| {
            let name = if chat.community_name.is_empty() { "Community" } else { &chat.community_name };
            sections.push(Section {
                jid: chat.community_jid.clone(),
                name: name.to_string(),
                unread: 0,
                members: Vec::new(),
            });
            rows.push(Row::Section(sections.len() - 1));
            sections.len() - 1
        });
        let section = &mut sections[at];
        section.unread += chat.unread;
        if chat.is_announcement {
            section.members.insert(0, index);
        } else {
            section.members.push(index);
        }
    }

    let mut entries = Vec::with_capacity(chats.len() + sections.len());
    for row in rows {
        match row {
            Row::Chat(index) => entries.push(ChatListEntry::Chat { index, in_community: false }),
            Row::Section(at) => {
                let section = &sections[at];
                let collapsed = collapsed.contains(&section.jid);
                entries.push(ChatListEntry::Community {
                    jid: section.jid.clone(),
                    name: section.name.clone(),
                    unread: section.unread,
                    collapsed,
                });
                if !collapsed {
                    entries.extend(
                        section.members.iter().map(|&index| ChatListEntry::Chat { index, in_community: true }),
                    );
                }
            }
        }
    }
    entries
}

/// The announcement group carries the name of its community.
pub(crate) fn chat_title(chat: &Chat) -> &str {
    if chat.is_announcement {
        "Announcements"
    } else {
        &chat.name
    }
}

#[derive(Clone, Copy, PartialEq, Eq, Debug, Default)]
pub(crate) enum CommunityTab {
    #[default]
    Groups,
    Members,
}

/// The "Add existing groups" dialog.
#[derive(Default)]
pub(crate) struct AddGroups {
    pub selected: HashSet<String>,
    pub saving: bool,
}

/// The "New community" dialog.
pub(crate) struct NewCommunity {
    pub name: TextField,
    pub description: TextArea,
    pub selected: HashSet<String>,
    pub saving: bool,
}

#[derive(Default)]
pub(crate) struct CommunityState {
    /// The community whose sheet is open.
    pub open: Option<String>,
    pub info: Option<Community>,
    pub loading: bool,
    pub tab: CommunityTab,
    /// Loaded when the Members tab is first opened.
    pub members: Option<Vec<NamedMember>>,
    pub loading_members: bool,
    /// The group whose removal waits for a second click.
    pub confirm_remove: Option<String>,
    pub adding: Option<AddGroups>,
    pub creating: Option<NewCommunity>,
}

impl CommunityState {
    pub(crate) fn is_open(&self, jid: &str) -> bool {
        self.open.as_deref() == Some(jid)
    }
}

impl ChatView {
    /// Rows for the current filter. Search results and the archive stay a flat list.
    pub(crate) fn rebuild_chat_entries(&mut self) {
        let mut entries = if self.archived_mode || !self.search_query.trim().is_empty() {
            (0..self.cached_filtered_chats.len())
                .map(|index| ChatListEntry::Chat { index, in_community: false })
                .collect()
        } else {
            group_by_community(&self.cached_filtered_chats, &self.collapsed_communities)
        };
        if !entries.is_empty() && self.last_bot_fab_count > 0 {
            for _ in 0..self.last_bot_fab_count {
                entries.push(ChatListEntry::BottomSpacer);
            }
        }
        self.cached_chat_entries = entries;
    }

    pub(crate) fn toggle_community(&mut self, jid: &str, cx: &mut Context<Self>) {
        if !self.collapsed_communities.remove(jid) {
            self.collapsed_communities.insert(jid.to_string());
        }
        if let Ok(mut settings) = wabot_settings::DesktopSettings::load() {
            settings.collapsed_communities = self.collapsed_communities.iter().cloned().collect();
            settings.collapsed_communities.sort();
            let _ = settings.save();
        }
        self.rebuild_chat_entries();
        cx.notify();
    }

    pub(crate) fn open_community(&mut self, jid: String, cx: &mut Context<Self>) {
        self.chat_context_menu = None;
        self.group_settings.reset();
        self.community = CommunityState { open: Some(jid), ..Default::default() };
        self.load_community(cx);
        cx.notify();
    }

    pub(crate) fn close_community(&mut self, cx: &mut Context<Self>) {
        self.community = CommunityState::default();
        self.group_settings.reset();
        // The Group Info page may still be open below; its requests went with the reset.
        self.load_join_requests(cx);
        cx.notify();
    }

    pub(crate) fn load_community(&mut self, cx: &mut Context<Self>) {
        let Some(jid) = self.community.open.clone() else {
            return;
        };
        self.community.loading = true;
        let asked = jid.clone();
        Self::run_request(
            cx,
            move |client| async move { client.get_community(&asked).await },
            move |this, result, cx| {
                if !this.community.is_open(&jid) {
                    return;
                }
                this.community.loading = false;
                match result {
                    Ok(community) => this.community.info = Some(community),
                    Err(err) => toast::error(format!("Failed to load community: {err}"), cx),
                }
            },
        );
    }

    pub(crate) fn set_community_tab(&mut self, tab: CommunityTab, cx: &mut Context<Self>) {
        self.community.tab = tab;
        cx.notify();
        if tab != CommunityTab::Members || self.community.members.is_some() || self.community.loading_members {
            return;
        }
        let Some(jid) = self.community.open.clone() else {
            return;
        };
        self.community.loading_members = true;
        let asked = jid.clone();
        Self::run_request(
            cx,
            move |client| async move { client.get_community_participants(&asked).await },
            move |this, result, cx| {
                if !this.community.is_open(&jid) {
                    return;
                }
                this.community.loading_members = false;
                match result {
                    Ok(members) => this.community.members = Some(members),
                    Err(err) => toast::error(format!("Failed to load members: {err}"), cx),
                }
            },
        );
    }

    /// Show the community the server answered with after a change to its groups.
    pub(crate) fn apply_community(&mut self, community: Community, cx: &mut Context<Self>) {
        if self.community.is_open(&community.jid) {
            self.community.info = Some(community);
        }
        self.load_chats(cx);
    }

    pub(crate) fn open_community_group(&mut self, jid: String, window: &mut Window, cx: &mut Context<Self>) {
        let listed = cx.has_global::<ChatStore>() && ChatStore::global(cx).chats.iter().any(|chat| chat.id == jid);
        if !listed {
            toast::error("That chat is no longer in your list", cx);
            return;
        }
        self.close_community(cx);
        self.select_chat(jid, window, cx);
    }

    /// Removing a group asks for a second click first.
    pub(crate) fn remove_community_group(&mut self, group_id: String, cx: &mut Context<Self>) {
        if self.community.confirm_remove.as_deref() != Some(group_id.as_str()) {
            self.community.confirm_remove = Some(group_id);
            cx.notify();
            return;
        }
        self.community.confirm_remove = None;
        let Some(jid) = self.community.open.clone() else {
            return;
        };
        Self::run_request(
            cx,
            move |client| async move { client.remove_community_group(&jid, &group_id).await },
            |this, result, cx| match result {
                Ok(community) => {
                    toast::success("Group removed from the community", cx);
                    this.apply_community(community, cx);
                }
                Err(err) => toast::error(format!("Failed to remove group: {err}"), cx),
            },
        );
        cx.notify();
    }

    /// Groups that can still be put in a community.
    pub(crate) fn standalone_groups(cx: &App) -> Vec<Chat> {
        if !cx.has_global::<ChatStore>() {
            return Vec::new();
        }
        ChatStore::global(cx)
            .chats
            .iter()
            .filter(|chat| chat.is_group && chat.community_jid.is_empty() && !chat.archived)
            .cloned()
            .collect()
    }

    /// Links the picked groups one by one; those that fail stay picked.
    pub(crate) fn submit_add_groups(&mut self, cx: &mut Context<Self>) {
        let Some(jid) = self.community.open.clone() else {
            return;
        };
        let names: std::collections::HashMap<String, String> =
            Self::standalone_groups(cx).into_iter().map(|chat| (chat.id, chat.name)).collect();
        let Some(adding) = self.community.adding.as_mut() else {
            return;
        };
        if adding.saving || adding.selected.is_empty() {
            return;
        }
        adding.saving = true;
        let picked: Vec<String> = adding.selected.iter().cloned().collect();
        cx.notify();
        Self::run_request(
            cx,
            move |client| async move {
                let mut latest = None;
                let mut failed = Vec::new();
                for group_id in picked {
                    match client.link_community_group(&jid, &group_id).await {
                        Ok(community) => latest = Some(community),
                        Err(wabot_backend_client::ClientError::Api { message, .. }) => {
                            failed.push((group_id, message));
                        }
                        Err(err) => failed.push((group_id, err.to_string())),
                    }
                }
                Ok((latest, failed))
            },
            move |this, result, cx| {
                let (latest, failed) = match result {
                    Ok(outcome) => outcome,
                    Err(err) => {
                        if let Some(adding) = this.community.adding.as_mut() {
                            adding.saving = false;
                        }
                        toast::error(err, cx);
                        return;
                    }
                };
                for (group_id, err) in &failed {
                    let name = names.get(group_id).unwrap_or(group_id);
                    toast::error(format!("Failed to add {name}: {err}"), cx);
                }
                if failed.is_empty() {
                    toast::success("Groups added to the community", cx);
                    this.community.adding = None;
                } else if let Some(adding) = this.community.adding.as_mut() {
                    adding.saving = false;
                    adding.selected = failed.into_iter().map(|(group_id, _)| group_id).collect();
                }
                if let Some(community) = latest {
                    this.apply_community(community, cx);
                }
            },
        );
    }

    pub(crate) fn open_new_community(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.header_menu = None;
        let name = TextField::new("Community name", window, cx, |_: &mut Self, _, _, cx| cx.notify());
        let description =
            TextArea::new("Description (optional)", window, cx, |_: &mut Self, _, _, cx| cx.notify());
        name.focus(window, cx);
        self.community.creating = Some(NewCommunity {
            name,
            description,
            selected: HashSet::new(),
            saving: false,
        });
        cx.notify();
    }

    pub(crate) fn submit_new_community(&mut self, cx: &mut Context<Self>) {
        let Some(creating) = self.community.creating.as_ref() else {
            return;
        };
        if creating.saving {
            return;
        }
        let name = creating.name.value(cx).trim().to_string();
        let description = creating.description.value(cx).trim().to_string();
        let groups: Vec<String> = creating.selected.iter().cloned().collect();
        if name.is_empty() {
            toast::error("Community name is required", cx);
            return;
        }
        if let Some(creating) = self.community.creating.as_mut() {
            creating.saving = true;
        }
        cx.notify();
        Self::run_request(
            cx,
            move |client| async move { client.create_community(&name, &description, &groups).await },
            |this, result, cx| match result {
                Ok(created) => {
                    toast::success("Community created", cx);
                    for warning in created.warnings {
                        toast::error(warning, cx);
                    }
                    this.community.creating = None;
                    if let Some(community) = created.community {
                        this.open_community(community.jid, cx);
                    }
                    this.load_chats(cx);
                }
                Err(err) => {
                    if let Some(creating) = this.community.creating.as_mut() {
                        creating.saving = false;
                    }
                    toast::error(format!("Failed to create community: {err}"), cx);
                }
            },
        );
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn chat(id: &str, community: &str, extra: serde_json::Value) -> Chat {
        let mut json = serde_json::json!({
            "id": id, "name": id, "isGroup": true, "unread": 1,
            "communityJid": community, "communityName": community,
        });
        for (key, value) in extra.as_object().unwrap() {
            json[key] = value.clone();
        }
        serde_json::from_value(json).unwrap()
    }

    /// The rows as short text: `#name` for a heading, `-id` for a group in it.
    fn rows(chats: &[Chat], collapsed: &[&str]) -> Vec<String> {
        let collapsed = collapsed.iter().map(|jid| jid.to_string()).collect();
        group_by_community(chats, &collapsed)
            .into_iter()
            .map(|entry| match entry {
                ChatListEntry::Chat { index, in_community: true } => format!("-{}", chats[index].id),
                ChatListEntry::Chat { index, .. } => chats[index].id.clone(),
                ChatListEntry::Community { name, unread, .. } => format!("#{name} {unread}"),
                ChatListEntry::BottomSpacer => "spacer".to_string(),
            })
            .collect()
    }

    #[test]
    fn groups_gather_under_their_community_with_announcements_first() {
        let none = serde_json::json!({});
        let chats = [
            chat("pinned", "c1", serde_json::json!({ "pinnedAt": 5 })),
            chat("a", "c1", none.clone()),
            chat("friend", "", none.clone()),
            chat("news", "c1", serde_json::json!({ "isAnnouncement": true })),
            chat("b", "c2", none),
        ];
        assert_eq!(rows(&chats, &[]), ["pinned", "#c1 2", "-news", "-a", "friend", "#c2 1", "-b"]);
        assert_eq!(rows(&chats, &["c1"]), ["pinned", "#c1 2", "friend", "#c2 1", "-b"]);
    }
}

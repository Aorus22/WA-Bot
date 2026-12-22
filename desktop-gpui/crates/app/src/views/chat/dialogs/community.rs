//! The community sheet and the dialogs it opens, as modals of the chat view.

use wabot_backend_client::dto::{Community, CommunityGroup};

use crate::components::overlay::{modal_surface, Modal};
use crate::components::ui::boxed_list::boxed_list;
use crate::theme::surface::SurfaceExt;
use crate::views::chat::community::{AddGroups, CommunityTab};
use crate::views::chat::group_settings::jid_user;
use crate::views::chat::*;

/// Height of the group and member lists of the sheet.
const LIST_HEIGHT: f32 = 300.0;
/// Every member row has this height, as `uniform_list` needs.
const MEMBER_ROW_HEIGHT: f32 = 48.0;

/// The second line of a group in the community sheet.
fn group_hint(group: &CommunityGroup) -> String {
    if !group.joined {
        "Not joined".to_string()
    } else if group.participant_count > 0 {
        format!("{} members", group.participant_count)
    } else {
        "Joined".to_string()
    }
}

impl ChatView {
    /// Title row of a chat dialog, with its close button.
    fn dialog_header(
        icon: Option<&'static [u8]>,
        title: &'static str,
        close: impl Fn(&mut Self, &mut Context<Self>) + 'static,
        cx: &Context<Self>,
    ) -> Div {
        let theme = *cx.app_theme();
        let shape = cx.shape();
        h_flex()
            .justify_between()
            .items_center()
            .when(shape.styled, |header| header.h(px(shape.header_height)).bg(cx.surface().headerbar))
            .child(
                h_flex()
                    .items_center()
                    .gap_2()
                    .children(icon.map(|icon| svg().data(icon).size(px(18.0)).text_color(theme.primary)))
                    .child(div().text_lg().font_weight(FontWeight::BOLD).text_color(theme.foreground).child(title)),
            )
            .child(
                Self::icon_action("dialog-close", X_SVG, "Close", false, cx)
                    .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| close(this, cx))),
            )
    }

    /// Tick list of chats, used to pick contacts for a group or groups for a community.
    pub(crate) fn render_chat_picker(
        id: &'static str,
        chats: Vec<Chat>,
        selected: &HashSet<String>,
        empty: &'static str,
        toggle: fn(&mut Self, String),
        cx: &Context<Self>,
    ) -> AnyElement {
        let theme = *cx.app_theme();
        let shape = cx.shape();
        let surface = cx.surface();
        if chats.is_empty() {
            return div()
                .py_6()
                .text_center()
                .text_sm()
                .text_color(theme.muted_foreground)
                .child(empty)
                .into_any_element();
        }
        v_flex()
            .id(id)
            .max_h(px(220.0))
            .overflow_y_scroll()
            .child(boxed_list(
                cx,
                chats.into_iter().map(|chat| {
                    let is_checked = selected.contains(&chat.id);
                    let name = if chat.name.is_empty() { chat.id.clone() } else { chat.name };
                    let chat_id = chat.id;
                    h_flex()
                        .cursor_pointer()
                        .when(!shape.styled, |row| row.p_2().rounded_lg())
                        .items_center()
                        .justify_between()
                        .gap_2()
                        .bg(if is_checked { surface.card_shade } else { rgba(0x00000000).into() })
                        .hover(|s| s.bg(surface.dialog_row_hover))
                        .on_mouse_down(
                            MouseButton::Left,
                            cx.listener(move |this, _, _, cx| {
                                toggle(this, chat_id.clone());
                                cx.notify();
                            }),
                        )
                        .child(div().flex_1().min_w_0().truncate().text_sm().text_color(theme.foreground).child(name))
                        .child(
                            div()
                                .w(px(20.0))
                                .h(px(20.0))
                                .flex_shrink_0()
                                .rounded_md()
                                .border_1()
                                .border_color(theme.primary)
                                .bg(if is_checked { theme.primary } else { rgba(0x00000000).into() })
                                .flex()
                                .items_center()
                                .justify_center()
                                .children(
                                    is_checked
                                        .then(|| svg().data(CHECK_SVG).size(px(12.0)).text_color(rgb(0xffffff))),
                                ),
                        )
                }),
            ))
            .into_any_element()
    }

    /// Community info: details, invite link, groups and members.
    pub(crate) fn render_community_sheet(&mut self, cx: &mut Context<Self>) -> Option<AnyElement> {
        self.community.open.as_ref()?;
        let theme = *cx.app_theme();
        let entity = cx.entity().downgrade();
        let body = match self.community.info.as_ref() {
            Some(info) => self.render_community_info(info, cx),
            None => v_flex()
                .h(px(LIST_HEIGHT))
                .items_center()
                .justify_center()
                .text_sm()
                .text_color(theme.muted_foreground)
                .map(|el| {
                    if self.community.loading {
                        el.child(Spinner::new().color(theme.primary))
                    } else {
                        el.child("Community info unavailable")
                    }
                })
                .into_any_element(),
        };
        Some(
            Modal::new("community-sheet")
                .on_dismiss(move |_, cx| {
                    let _ = entity.update(cx, |this, cx| this.close_community(cx));
                })
                .render(
                    cx,
                    modal_surface(cx)
                        .w(px(440.0))
                        .p_5()
                        .gap_4()
                        .child(Self::dialog_header(Some(NETWORK_SVG), "Community info", Self::close_community_now, cx))
                        .child(body),
                ),
        )
    }

    fn close_community_now(&mut self, cx: &mut Context<Self>) {
        self.close_community(cx);
    }

    fn render_community_info(&self, info: &Community, cx: &Context<Self>) -> AnyElement {
        let theme = *cx.app_theme();
        let base_url = Self::compose_base_url(cx);
        let is_admin = info.is_admin();
        let editing = self.render_group_editor(&info.jid, &info.name, &info.description, is_admin, cx);
        let tab = |id: &'static str, label: &'static str, tab: CommunityTab| {
            let selected = self.community.tab == tab;
            div()
                .id(id)
                .flex_1()
                .cursor_pointer()
                .py_1p5()
                .rounded(px(cx.shape().radius_button))
                .text_center()
                .text_xs()
                .font_weight(if selected { FontWeight::BOLD } else { FontWeight::NORMAL })
                .bg(if selected { theme.primary.opacity(0.18) } else { rgba(0x00000000).into() })
                .text_color(if selected { theme.primary } else { theme.muted_foreground })
                .child(label)
                .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| this.set_community_tab(tab, cx)))
        };
        v_flex()
            .gap_4()
            .child(
                h_flex()
                    .items_center()
                    .gap_4()
                    .child(render_avatar(&info.jid, &info.name, &info.avatar, true, 56.0, &base_url, &theme))
                    .child(
                        v_flex()
                            .flex_1()
                            .min_w_0()
                            .child(
                                div()
                                    .truncate()
                                    .font_weight(FontWeight::BOLD)
                                    .text_color(theme.foreground)
                                    .child(info.name.clone()),
                            )
                            .child(
                                div()
                                    .text_xs()
                                    .text_color(theme.muted_foreground)
                                    .child(format!("{} groups", info.groups.len())),
                            ),
                    ),
            )
            .children((!info.description.trim().is_empty()).then(|| {
                div()
                    .id("community-description")
                    .max_h(px(90.0))
                    .overflow_y_scroll()
                    .text_sm()
                    .text_color(theme.muted_foreground)
                    .child(info.description.clone())
            }))
            .children(editing)
            .child(self.render_invite_buttons(&info.jid, is_admin, cx))
            .child(
                h_flex()
                    .gap_1()
                    .p_1()
                    .rounded(px(cx.shape().radius_button))
                    .bg(theme.muted.opacity(0.5))
                    .child(tab("community-tab-groups", "Groups", CommunityTab::Groups))
                    .child(tab("community-tab-members", "Members", CommunityTab::Members)),
            )
            .child(match self.community.tab {
                CommunityTab::Groups => self.render_community_groups(info, is_admin, cx),
                CommunityTab::Members => self.render_community_members(cx),
            })
            .into_any_element()
    }

    fn render_community_groups(&self, info: &Community, is_admin: bool, cx: &Context<Self>) -> AnyElement {
        let community_id = info.jid.clone();
        v_flex()
            .gap_3()
            .children(is_admin.then(|| {
                h_flex()
                    .gap_2()
                    .child(
                        Self::small_button("community-new-group", Some(PLUS_SVG), "New group", false, cx)
                            .flex_1()
                            .on_mouse_down(
                                MouseButton::Left,
                                cx.listener(move |this, _, window, cx| {
                                    cx.stop_propagation();
                                    this.open_new_group(Some(community_id.clone()), window, cx);
                                }),
                            ),
                    )
                    .child(
                        Self::small_button("community-add-groups", Some(LINK_SVG), "Add existing groups", false, cx)
                            .flex_1()
                            .on_mouse_down(
                                MouseButton::Left,
                                cx.listener(|this, _, _, cx| {
                                    this.community.adding = Some(AddGroups::default());
                                    cx.notify();
                                }),
                            ),
                    )
            }))
            .child(
                v_flex()
                    .id("community-groups-scroll")
                    .max_h(px(LIST_HEIGHT))
                    .overflow_y_scroll()
                    .child(boxed_list(
                        cx,
                        info.groups.iter().map(|group| self.render_community_group(group, is_admin, cx)),
                    )),
            )
            .into_any_element()
    }

    fn render_community_group(&self, group: &CommunityGroup, is_admin: bool, cx: &Context<Self>) -> Stateful<Div> {
        let theme = *cx.app_theme();
        let name = if group.is_announcement { "Announcements".to_string() } else { group.name.clone() };
        let confirming = self.community.confirm_remove.as_deref() == Some(group.jid.as_str());
        let (open_id, remove_id) = (group.jid.clone(), group.jid.clone());
        h_flex()
            .id(SharedString::from(format!("community-group-{}", group.jid)))
            .w_full()
            .items_center()
            .gap_3()
            .px_2()
            .py_2()
            .rounded_lg()
            .when(group.joined, |row| {
                let hover_bg = theme.muted.opacity(0.45);
                row.cursor_pointer().hover(move |s| s.bg(hover_bg)).on_mouse_down(
                    MouseButton::Left,
                    cx.listener(move |this, _, window, cx| this.open_community_group(open_id.clone(), window, cx)),
                )
            })
            .child(
                div()
                    .size(px(36.0))
                    .flex_shrink_0()
                    .rounded_full()
                    .bg(theme.primary.opacity(0.12))
                    .flex()
                    .items_center()
                    .justify_center()
                    .child(
                        svg()
                            .data(if group.is_announcement { MEGAPHONE_SVG } else { USERS_SVG })
                            .size(px(16.0))
                            .text_color(theme.primary),
                    ),
            )
            .child(
                v_flex()
                    .flex_1()
                    .min_w_0()
                    .child(div().truncate().text_sm().text_color(theme.foreground).child(name.clone()))
                    .child(div().text_xs().text_color(theme.muted_foreground).child(if confirming {
                        format!("Remove {name} from this community? The group itself remains.")
                    } else {
                        group_hint(group)
                    })),
            )
            .children((is_admin && !group.is_announcement).then(|| {
                let id = SharedString::from(format!("community-remove-{}", group.jid));
                let button = if confirming {
                    Self::small_button(id, None, "Remove", true, cx)
                } else {
                    Self::icon_action(id, UNLINK_SVG, "Remove from community", true, cx)
                };
                button.on_mouse_down(
                    MouseButton::Left,
                    cx.listener(move |this, _, _, cx| {
                        cx.stop_propagation();
                        this.remove_community_group(remove_id.clone(), cx);
                    }),
                )
            }))
    }

    /// A community can have thousands of members, so only the visible rows are built.
    fn render_community_members(&self, cx: &Context<Self>) -> AnyElement {
        let theme = *cx.app_theme();
        let Some(members) = self.community.members.as_ref() else {
            return v_flex()
                .h(px(LIST_HEIGHT))
                .items_center()
                .justify_center()
                .children(self.community.loading_members.then(|| Spinner::new().color(theme.primary)))
                .into_any_element();
        };
        let height = (members.len() as f32 * MEMBER_ROW_HEIGHT).min(LIST_HEIGHT);
        v_flex()
            .gap_1()
            .child(
                div()
                    .px_2()
                    .text_xs()
                    .text_color(theme.muted_foreground)
                    .child(format!("{} members", members.len())),
            )
            .child(
                uniform_list(
                    "community-members-scroll",
                    members.len(),
                    cx.processor(|this, range: Range<usize>, _, cx| {
                        let theme = *cx.app_theme();
                        let base_url = Self::compose_base_url(cx);
                        let members = this.community.members.as_deref().unwrap_or_default();
                        members
                            .get(range)
                            .unwrap_or_default()
                            .iter()
                            .map(|member| {
                                let name =
                                    if member.name.is_empty() { jid_user(&member.jid) } else { member.name.as_str() };
                                h_flex()
                                    .w_full()
                                    .h(px(MEMBER_ROW_HEIGHT))
                                    .items_center()
                                    .gap_3()
                                    .px_2()
                                    .child(render_avatar(&member.jid, name, "", false, 36.0, &base_url, &theme))
                                    .child(
                                        div()
                                            .flex_1()
                                            .min_w_0()
                                            .truncate()
                                            .text_sm()
                                            .text_color(theme.foreground)
                                            .child(name.to_string()),
                                    )
                            })
                            .collect::<Vec<_>>()
                    }),
                )
                .h(px(height)),
            )
            .into_any_element()
    }

    /// Pick groups to put in the open community.
    pub(crate) fn render_add_groups_dialog(&mut self, cx: &mut Context<Self>) -> Option<AnyElement> {
        let adding = self.community.adding.as_ref()?;
        let theme = *cx.app_theme();
        let entity = cx.entity().downgrade();
        let idle = !adding.saving && !adding.selected.is_empty();
        let close = |this: &mut Self, cx: &mut Context<Self>| {
            this.community.adding = None;
            cx.notify();
        };
        Some(
            Modal::new("community-add-groups-in")
                .on_dismiss(move |_, cx| {
                    let _ = entity.update(cx, |this, cx| close(this, cx));
                })
                .render(
                    cx,
                    modal_surface(cx)
                        .w(px(400.0))
                        .p_5()
                        .gap_4()
                        .child(Self::dialog_header(None, "Add existing groups", close, cx))
                        .child(
                            div()
                                .text_xs()
                                .text_color(theme.muted_foreground)
                                .child("You must be an admin of a group to add it to the community."),
                        )
                        .child(Self::render_chat_picker(
                            "community-add-groups-scroll",
                            Self::standalone_groups(cx),
                            &adding.selected,
                            "No groups to add",
                            |this, id| {
                                if let Some(adding) = this.community.adding.as_mut() {
                                    toggle_selected(&mut adding.selected, id);
                                }
                            },
                            cx,
                        ))
                        .child(
                            h_flex()
                                .justify_end()
                                .gap_2()
                                .child(
                                    Self::small_button("community-add-cancel", None, "Cancel", false, cx)
                                        .on_mouse_down(
                                            MouseButton::Left,
                                            cx.listener(move |this, _, _, cx| close(this, cx)),
                                        ),
                                )
                                .child(
                                    Self::small_button(
                                        "community-add-submit",
                                        None,
                                        format!("Add ({})", adding.selected.len()),
                                        true,
                                        cx,
                                    )
                                    .when(!idle, |el| el.opacity(0.6))
                                    .on_mouse_down(
                                        MouseButton::Left,
                                        cx.listener(|this, _, _, cx| this.submit_add_groups(cx)),
                                    ),
                                ),
                        ),
                ),
        )
    }

    pub(crate) fn render_new_community_dialog(&mut self, cx: &mut Context<Self>) -> Option<AnyElement> {
        let creating = self.community.creating.as_ref()?;
        let theme = *cx.app_theme();
        let entity = cx.entity().downgrade();
        let close = |this: &mut Self, cx: &mut Context<Self>| {
            this.community.creating = None;
            cx.notify();
        };
        Some(
            Modal::new("new-community-in")
                .on_dismiss(move |_, cx| {
                    let _ = entity.update(cx, |this, cx| close(this, cx));
                })
                .render(
                    cx,
                    modal_surface(cx)
                        .w(px(400.0))
                        .p_5()
                        .gap_4()
                        .child(Self::dialog_header(None, "New community", close, cx))
                        .child(div().text_xs().text_color(theme.muted_foreground).child(
                            "An announcement group is created with it. You can add groups you are an admin of now or later.",
                        ))
                        .child(creating.name.element(&theme, cx.shape(), None))
                        .child(Self::text_area_box(&creating.description, 64.0, cx))
                        .child(Self::render_chat_picker(
                            "new-community-groups-scroll",
                            Self::standalone_groups(cx),
                            &creating.selected,
                            "No groups to add",
                            |this, id| {
                                if let Some(creating) = this.community.creating.as_mut() {
                                    toggle_selected(&mut creating.selected, id);
                                }
                            },
                            cx,
                        ))
                        .child(
                            h_flex()
                                .justify_end()
                                .gap_2()
                                .child(
                                    Self::small_button("new-community-cancel", None, "Cancel", false, cx)
                                        .on_mouse_down(
                                            MouseButton::Left,
                                            cx.listener(move |this, _, _, cx| close(this, cx)),
                                        ),
                                )
                                .child(
                                    Self::small_button(
                                        "new-community-submit",
                                        Some(NETWORK_SVG),
                                        format!("Create ({})", creating.selected.len()),
                                        true,
                                        cx,
                                    )
                                    .when(creating.saving, |el| el.opacity(0.6))
                                    .on_mouse_down(
                                        MouseButton::Left,
                                        cx.listener(|this, _, _, cx| this.submit_new_community(cx)),
                                    ),
                                ),
                        ),
                ),
        )
    }
}

/// Tick or untick `id`.
pub(crate) fn toggle_selected(selected: &mut HashSet<String>, id: String) {
    if !selected.remove(&id) {
        selected.insert(id);
    }
}

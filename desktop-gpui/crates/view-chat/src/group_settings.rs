//! Settings of a group or a community: name, description, photo, invite link,
//! permissions, join requests and member roles. The Group Info page and the
//! community sheet both draw from here.

use wabot_backend_client::dto::{GroupParticipantInfo, NamedMember, UpdateGroupChanges};

use wabot_ui::components::ui::boxed_list::boxed_list;
use wabot_ui::components::ui::{Switch, TextArea};
use wabot_core::theme::surface::SurfaceExt;
use crate::*;

/// An open name and description editor.
pub(crate) struct GroupEdit {
    /// The group or community being edited.
    id: String,
    name: TextField,
    description: TextArea,
    old_name: String,
    old_description: String,
}

#[derive(Default)]
pub(crate) struct GroupSettingsState {
    edit: Option<GroupEdit>,
    /// A change is on its way to the server.
    saving: bool,
    /// People waiting to be let into the group with this id.
    join_requests: Option<(String, Vec<NamedMember>)>,
    /// The member whose admin actions are shown.
    open_member: Option<String>,
}

impl GroupSettingsState {
    pub(crate) fn reset(&mut self) {
        *self = Self::default();
    }
}

/// The part of a JID before the server, shown when nobody knows the name.
pub(crate) fn jid_user(jid: &str) -> &str {
    jid.split('@').next().unwrap_or(jid)
}

/// Whether `participant` created the group; admins cannot act on them.
fn is_owner(group: &GroupCache, participant: &GroupParticipantInfo) -> bool {
    group.owner.as_deref() == Some(participant.jid.as_str()) || participant.is_super_admin == Some(true)
}

/// Whether this account may add people to the group.
pub(crate) fn can_add_members(group: &GroupCache) -> bool {
    !group.is_announcement && (group.is_admin() || group.member_add_mode.as_deref() == Some("all_member_add"))
}

impl ChatView {
    /// Runs a request off the UI thread and hands the result to the view. The
    /// error is the message of the server, ready to be shown.
    #[cfg(not(target_arch = "wasm32"))]
    pub(crate) fn run_request<T, F>(
        cx: &mut Context<Self>,
        request: impl FnOnce(HttpClient) -> F,
        done: impl FnOnce(&mut Self, Result<T, String>, &mut Context<Self>) + 'static,
    ) where
        T: Send + 'static,
        F: std::future::Future<Output = wabot_backend_client::Result<T>> + Send + 'static,
    {
        let task = wabot_core::runtime::spawn(request(HttpClient::new(&Self::compose_base_url(cx))));
        cx.spawn(async move |this, cx| {
            let result = match task.await {
                Ok(Ok(value)) => Ok(value),
                Ok(Err(wabot_backend_client::ClientError::Api { message, .. })) => Err(message),
                Ok(Err(err)) => Err(err.to_string()),
                Err(err) => Err(err.to_string()),
            };
            this.update(cx, |this, cx| {
                done(this, result, cx);
                cx.notify();
            })
            .ok();
        })
        .detach();
    }

    #[cfg(target_arch = "wasm32")]
    pub(crate) fn run_request<T, F>(
        cx: &mut Context<Self>,
        request: impl FnOnce(HttpClient) -> F,
        done: impl FnOnce(&mut Self, Result<T, String>, &mut Context<Self>) + 'static,
    ) where
        T: 'static,
        F: std::future::Future<Output = wabot_backend_client::Result<T>> + 'static,
    {
        let task = wabot_core::runtime::spawn(request(HttpClient::new(&Self::compose_base_url(cx))));
        cx.spawn(async move |this, cx| {
            let result = match task.await {
                Ok(Ok(value)) => Ok(value),
                Ok(Err(wabot_backend_client::ClientError::Api { message, .. })) => Err(message),
                Ok(Err(err)) => Err(err.to_string()),
                Err(err) => Err(err.to_string()),
            };
            this.update(cx, |this, cx| {
                done(this, result, cx);
                cx.notify();
            })
            .ok();
        })
        .detach();
    }

    /// Small button used by the group and community pages.
    pub(crate) fn small_button(
        id: impl Into<ElementId>,
        icon: Option<&'static [u8]>,
        label: impl Into<SharedString>,
        primary: bool,
        cx: &App,
    ) -> Stateful<Div> {
        let theme = *cx.app_theme();
        let shape = cx.shape();
        let label: SharedString = label.into();
        let color: Hsla = if primary { rgb(0xffffff).into() } else { theme.foreground };
        h_flex()
            .id(id)
            .cursor_pointer()
            .justify_center()
            .items_center()
            .gap_1p5()
            .px_3()
            .py_1p5()
            .rounded(px(shape.radius_button))
            .text_xs()
            .font_weight(FontWeight::MEDIUM)
            .text_color(color)
            .map(|el| {
                if primary {
                    el.bg(theme.primary).hover(|s| s.opacity(0.9))
                } else {
                    let hover_bg = theme.muted.opacity(0.65);
                    el.border_1().border_color(cx.surface().border).hover(move |s| s.bg(hover_bg))
                }
            })
            .children(icon.map(|icon| svg().data(icon).size(px(13.0)).text_color(color)))
            .children((!label.is_empty()).then(|| div().child(label)))
    }

    /// Button of an icon alone, named by its tooltip.
    pub(crate) fn icon_action(
        id: impl Into<ElementId>,
        icon: &'static [u8],
        label: &'static str,
        danger: bool,
        cx: &App,
    ) -> Stateful<Div> {
        let theme = *cx.app_theme();
        let hover_bg = theme.muted.opacity(0.65);
        div()
            .id(id)
            .cursor_pointer()
            .flex_shrink_0()
            .p_1p5()
            .rounded(px(cx.shape().radius_button))
            .hover(move |s| s.bg(hover_bg))
            .tooltip(move |window, cx| Tooltip::new(label).build(window, cx))
            .child(svg().data(icon).size(px(14.0)).text_color(if danger {
                rgb(0xe5484d).into()
            } else {
                theme.muted_foreground
            }))
    }

    /// Multi-line input with the look of [`TextField::element`].
    pub(crate) fn text_area_box(field: &TextArea, height: f32, cx: &App) -> Div {
        let theme = *cx.app_theme();
        div()
            .w_full()
            .h(px(height))
            .rounded(px(cx.shape().radius_button))
            .bg(theme.muted.opacity(0.5))
            .border_1()
            .border_color(theme.border.opacity(0.3))
            .child(field.element().w_full().h_full().text_sm().text_color(theme.foreground))
    }

    // ---- actions -----------------------------------------------------------

    pub(crate) fn start_group_edit(
        &mut self,
        id: String,
        name: String,
        description: String,
        window: &mut Window,
        cx: &mut Context<Self>,
    ) {
        let name_field = TextField::new("Name", window, cx, |_: &mut Self, _, _, cx| cx.notify());
        let description_field = TextArea::new("Description", window, cx, |_: &mut Self, _, _, cx| cx.notify());
        name_field.set_value(name.clone(), window, cx);
        description_field.set_value(description.clone(), window, cx);
        name_field.focus(window, cx);
        self.group_settings.edit = Some(GroupEdit {
            id,
            name: name_field,
            description: description_field,
            old_name: name,
            old_description: description,
        });
        cx.notify();
    }

    fn save_group_edit(&mut self, cx: &mut Context<Self>) {
        let Some(edit) = self.group_settings.edit.as_ref() else {
            return;
        };
        if self.group_settings.saving {
            return;
        }
        let name = edit.name.value(cx).trim().to_string();
        let description = edit.description.value(cx).trim().to_string();
        if name.is_empty() {
            toast::error("Name is required", cx);
            return;
        }
        let changes = UpdateGroupChanges {
            name: (name != edit.old_name).then_some(name),
            description: (description != edit.old_description.trim()).then_some(description),
            ..Default::default()
        };
        if changes == UpdateGroupChanges::default() {
            self.group_settings.edit = None;
            cx.notify();
            return;
        }
        let id = edit.id.clone();
        self.group_settings.saving = true;
        cx.notify();
        Self::run_request(
            cx,
            move |client| async move { client.update_group(&id, &changes).await },
            |this, result, cx| {
                this.group_settings.saving = false;
                match result {
                    Ok(group) => {
                        this.group_settings.edit = None;
                        toast::success("Changes saved", cx);
                        this.apply_group(group, cx);
                    }
                    Err(err) => toast::error(format!("Failed to update group: {err}"), cx),
                }
            },
        );
    }

    fn change_group_photo(&mut self, id: String, cx: &mut Context<Self>) {
        if self.group_settings.saving {
            return;
        }
        let picked = cx.prompt_for_paths(PathPromptOptions {
            files: true,
            directories: false,
            multiple: false,
            prompt: Some("Change photo".into()),
        });
        cx.spawn(async move |this, cx| {
            let Ok(Ok(Some(paths))) = picked.await else {
                return;
            };
            let Some(path) = paths.into_iter().next() else {
                return;
            };
            this.update(cx, |this, cx| {
                this.group_settings.saving = true;
                Self::run_request(
                    cx,
                    move |client| async move {
                        let name = path
                            .file_name()
                            .map(|name| name.to_string_lossy().into_owned())
                            .unwrap_or_else(|| "photo.jpg".to_string());
                        let bytes = std::fs::read(&path)?;
                        client.set_group_photo(&id, bytes, &name).await
                    },
                    |this, result, cx| {
                        this.group_settings.saving = false;
                        match result {
                            Ok(group) => {
                                toast::success("Photo updated", cx);
                                this.apply_group(group, cx);
                            }
                            Err(err) => toast::error(format!("Failed to update group: {err}"), cx),
                        }
                    },
                );
                cx.notify();
            })
            .ok();
        })
        .detach();
    }

    /// Show the state the server answered with after a change.
    fn apply_group(&mut self, group: GroupCache, cx: &mut Context<Self>) {
        if self.community.is_open(&group.jid) {
            self.load_community(cx);
        } else if self.selected_chat_id.as_deref() == Some(group.jid.as_str()) {
            self.group_info = Some(group);
        }
    }

    fn update_group_setting(&mut self, id: String, changes: UpdateGroupChanges, cx: &mut Context<Self>) {
        Self::run_request(
            cx,
            move |client| async move { client.update_group(&id, &changes).await },
            |this, result, cx| match result {
                Ok(group) => this.apply_group(group, cx),
                Err(err) => toast::error(format!("Failed to update group: {err}"), cx),
            },
        );
    }

    fn copy_invite_link(&mut self, id: String, cx: &mut Context<Self>) {
        Self::run_request(
            cx,
            move |client| async move { client.get_group_invite_link(&id, false).await },
            |_, result, cx| match result {
                Ok(invite) => {
                    cx.write_to_clipboard(ClipboardItem::new_string(invite.link));
                    toast::success("Invite link copied", cx);
                }
                Err(err) => toast::error(format!("Failed to fetch invite link: {err}"), cx),
            },
        );
    }

    fn reset_invite_link(&mut self, id: String, cx: &mut Context<Self>) {
        Self::run_request(
            cx,
            move |client| async move { client.get_group_invite_link(&id, true).await },
            |_, result, cx| match result {
                Ok(_) => toast::success("Previous link revoked", cx),
                Err(err) => toast::error(format!("Failed to reset link: {err}"), cx),
            },
        );
    }

    /// Load who is waiting to join the open group. Only admins may ask, so this
    /// runs once the group is known.
    pub(crate) fn load_join_requests(&mut self, cx: &mut Context<Self>) {
        let Some(group) = self.group_info.as_ref().filter(|group| group.is_admin()) else {
            return;
        };
        let id = group.jid.clone();
        let asked = id.clone();
        Self::run_request(
            cx,
            move |client| async move { client.get_join_requests(&asked).await },
            move |this, result, _| {
                if let Ok(requests) = result {
                    this.group_settings.join_requests = Some((id, requests));
                }
            },
        );
    }

    fn answer_join_requests(&mut self, id: String, action: &'static str, jids: Vec<String>, cx: &mut Context<Self>) {
        if self.group_settings.saving {
            return;
        }
        self.group_settings.saving = true;
        let group_id = id.clone();
        let sent = jids.clone();
        Self::run_request(
            cx,
            move |client| async move { client.answer_join_requests(&group_id, action, &sent).await },
            move |this, result, cx| {
                this.group_settings.saving = false;
                match result {
                    Ok(_) => {
                        if let Some((_, requests)) =
                            this.group_settings.join_requests.as_mut().filter(|(group, _)| *group == id)
                        {
                            requests.retain(|request| !jids.contains(&request.jid));
                        }
                        if action == "approve" && this.selected_chat_id.as_deref() == Some(id.as_str()) {
                            this.load_group_info(&id, cx);
                        }
                    }
                    Err(err) => toast::error(format!("Failed to answer join request: {err}"), cx),
                }
            },
        );
    }

    fn member_action(&mut self, id: String, action: &'static str, jid: String, cx: &mut Context<Self>) {
        self.group_settings.open_member = None;
        Self::run_request(
            cx,
            move |client| async move { client.update_group_participants(&id, action, &[jid]).await },
            |this, result, cx| match result {
                Ok(group) => this.apply_group(group, cx),
                Err(err) => toast::error(format!("Failed to update member: {err}"), cx),
            },
        );
        cx.notify();
    }

    // ---- rendering ---------------------------------------------------------

    /// The name and description editor, or the buttons that open it. `None`
    /// when this account may not change the group.
    pub(crate) fn render_group_editor(
        &self,
        id: &str,
        name: &str,
        description: &str,
        editable: bool,
        cx: &Context<Self>,
    ) -> Option<AnyElement> {
        if !editable {
            return None;
        }
        if let Some(edit) = self.group_settings.edit.as_ref().filter(|edit| edit.id == id) {
            let theme = *cx.app_theme();
            return Some(
                v_flex()
                    .gap_2()
                    .child(edit.name.element(&theme, cx.shape(), None))
                    .child(Self::text_area_box(&edit.description, 84.0, cx))
                    .child(
                        h_flex()
                            .justify_end()
                            .gap_2()
                            .child(Self::small_button("group-edit-cancel", None, "Cancel", false, cx).on_mouse_down(
                                MouseButton::Left,
                                cx.listener(|this, _, _, cx| {
                                    this.group_settings.edit = None;
                                    cx.notify();
                                }),
                            ))
                            .child(
                                Self::small_button("group-edit-save", None, "Save", true, cx)
                                    .when(self.group_settings.saving, |el| el.opacity(0.6))
                                    .on_mouse_down(
                                        MouseButton::Left,
                                        cx.listener(|this, _, _, cx| this.save_group_edit(cx)),
                                    ),
                            ),
                    )
                    .into_any_element(),
            );
        }
        let (edit_id, photo_id) = (id.to_string(), id.to_string());
        let (name, description) = (name.to_string(), description.to_string());
        Some(
            h_flex()
                .gap_2()
                .child(
                    Self::small_button("group-edit-open", Some(EDIT_SVG), "Edit name & description", false, cx)
                        .flex_1()
                        .on_mouse_down(
                            MouseButton::Left,
                            cx.listener(move |this, _, window, cx| {
                                cx.stop_propagation();
                                this.start_group_edit(edit_id.clone(), name.clone(), description.clone(), window, cx);
                            }),
                        ),
                )
                .child(
                    Self::small_button("group-edit-photo", Some(IMAGE_SVG), "", false, cx)
                        .tooltip(|window, cx| Tooltip::new("Change photo").build(window, cx))
                        .when(self.group_settings.saving, |el| el.opacity(0.6))
                        .on_mouse_down(
                            MouseButton::Left,
                            cx.listener(move |this, _, _, cx| this.change_group_photo(photo_id.clone(), cx)),
                        ),
                )
                .into_any_element(),
        )
    }

    /// Copy and, for admins, revoke the invite link of a group or community.
    pub(crate) fn render_invite_buttons(&self, id: &str, is_admin: bool, cx: &Context<Self>) -> AnyElement {
        let (copy_id, reset_id) = (id.to_string(), id.to_string());
        h_flex()
            .gap_2()
            .child(
                Self::small_button("invite-copy", Some(COPY_SVG), "Copy invite link", false, cx)
                    .flex_1()
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(move |this, _, _, cx| this.copy_invite_link(copy_id.clone(), cx)),
                    ),
            )
            .children(is_admin.then(|| {
                Self::small_button("invite-reset", Some(REFRESH_CW_SVG), "", false, cx)
                    .tooltip(|window, cx| Tooltip::new("Revoke & regenerate").build(window, cx))
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(move |this, _, _, cx| this.reset_invite_link(reset_id.clone(), cx)),
                    )
            }))
            .into_any_element()
    }

    /// Everything an open group offers above its member list: editing, the
    /// invite link, permissions and join requests. The announcement group takes
    /// its name and settings from the community.
    pub(crate) fn render_group_settings(&self, group: &GroupCache, cx: &Context<Self>) -> Option<AnyElement> {
        let theme = *cx.app_theme();
        let is_admin = group.is_admin();
        let own_settings = !group.is_announcement;
        let editor = self.render_group_editor(
            &group.jid,
            &group.name,
            group.description.as_deref().unwrap_or_default(),
            own_settings && (is_admin || !group.locked),
            cx,
        );
        let invite = own_settings.then(|| self.render_invite_buttons(&group.jid, is_admin, cx));

        let switches = (is_admin && own_settings).then(|| {
            let row = |id: &'static str, label: &'static str, checked: bool, change: fn(bool) -> UpdateGroupChanges| {
                let gid = group.jid.clone();
                h_flex()
                    .w_full()
                    .items_center()
                    .justify_between()
                    .gap_3()
                    .px_2()
                    .py_2()
                    .child(div().flex_1().min_w_0().text_sm().text_color(theme.foreground).child(label))
                    .child(Switch::new(id).checked(checked).on_click(cx.listener(
                        move |this, checked: &bool, _, cx| {
                            this.update_group_setting(gid.clone(), change(*checked), cx);
                        },
                    )))
            };
            boxed_list(
                cx,
                [
                    row("group-locked", "Only admins can edit group info", group.locked, |on| UpdateGroupChanges {
                        locked: Some(on),
                        ..Default::default()
                    }),
                    row("group-announce", "Only admins can send messages", group.announce, |on| UpdateGroupChanges {
                        announce: Some(on),
                        ..Default::default()
                    }),
                    row("group-approval", "Approve new members", group.join_approval, |on| UpdateGroupChanges {
                        join_approval: Some(on),
                        ..Default::default()
                    }),
                ],
            )
        });
        let requests = is_admin.then(|| self.render_join_requests(&group.jid, cx)).flatten();

        if editor.is_none() && invite.is_none() && switches.is_none() && requests.is_none() {
            return None;
        }
        Some(
            v_flex()
                .gap_3()
                .children(editor)
                .children(invite)
                .children(switches)
                .children(requests)
                .into_any_element(),
        )
    }

    /// People waiting for an admin to let them in; hidden while there are none.
    fn render_join_requests(&self, group_id: &str, cx: &Context<Self>) -> Option<AnyElement> {
        let requests = self
            .group_settings
            .join_requests
            .as_ref()
            .filter(|(id, requests)| id == group_id && !requests.is_empty())
            .map(|(_, requests)| requests)?;
        let theme = *cx.app_theme();
        let all: Vec<String> = requests.iter().map(|request| request.jid.clone()).collect();
        let approve_all_id = group_id.to_string();
        Some(
            v_flex()
                .gap_1()
                .child(
                    h_flex()
                        .items_center()
                        .justify_between()
                        .px_2()
                        .child(
                            div()
                                .text_xs()
                                .text_color(theme.muted_foreground)
                                .child(format!("{} join requests", requests.len())),
                        )
                        .children((requests.len() > 1).then(|| {
                            Self::small_button("join-approve-all", None, "Approve all", false, cx).on_mouse_down(
                                MouseButton::Left,
                                cx.listener(move |this, _, _, cx| {
                                    this.answer_join_requests(approve_all_id.clone(), "approve", all.clone(), cx);
                                }),
                            )
                        })),
                )
                .child(boxed_list(
                    cx,
                    requests.iter().map(|request| {
                        let name = if request.name.is_empty() { jid_user(&request.jid) } else { &request.name };
                        let answer = |action: &'static str| {
                            let (gid, jid) = (group_id.to_string(), request.jid.clone());
                            cx.listener(move |this, _: &MouseDownEvent, _, cx| {
                                this.answer_join_requests(gid.clone(), action, vec![jid.clone()], cx);
                            })
                        };
                        h_flex()
                            .w_full()
                            .items_center()
                            .gap_2()
                            .px_2()
                            .py_2()
                            .child(
                                div()
                                    .flex_1()
                                    .min_w_0()
                                    .truncate()
                                    .text_sm()
                                    .text_color(theme.foreground)
                                    .child(name.to_string()),
                            )
                            .child(
                                Self::icon_action(
                                    SharedString::from(format!("join-approve-{}", request.jid)),
                                    CHECK_SVG,
                                    "Approve",
                                    false,
                                    cx,
                                )
                                .on_mouse_down(MouseButton::Left, answer("approve")),
                            )
                            .child(
                                Self::icon_action(
                                    SharedString::from(format!("join-reject-{}", request.jid)),
                                    X_SVG,
                                    "Reject",
                                    true,
                                    cx,
                                )
                                .on_mouse_down(MouseButton::Left, answer("reject")),
                            )
                    }),
                ))
                .into_any_element(),
        )
    }

    /// One member of the open group. Admins click it for the actions on it.
    pub(crate) fn render_group_member(
        &self,
        group: &GroupCache,
        participant: &GroupParticipantInfo,
        base_url: &str,
        cx: &Context<Self>,
    ) -> Stateful<Div> {
        let theme = *cx.app_theme();
        let name = participant
            .name
            .as_deref()
            .filter(|name| !name.trim().is_empty())
            .unwrap_or_else(|| jid_user(&participant.jid));
        let owner = is_owner(group, participant);
        let can_act = group.is_admin() && !owner;
        let open = can_act && self.group_settings.open_member.as_deref() == Some(participant.jid.as_str());
        let role = if owner {
            Some("Group owner")
        } else {
            participant.is_admin.then_some("Admin")
        };
        let action = |icon, label: &'static str, action: &'static str, danger| {
            let (gid, jid) = (group.jid.clone(), participant.jid.clone());
            Self::icon_action(SharedString::from(format!("member-{action}-{jid}")), icon, label, danger, cx)
                .on_mouse_down(
                    MouseButton::Left,
                    cx.listener(move |this, _, _, cx| {
                        cx.stop_propagation();
                        this.member_action(gid.clone(), action, jid.clone(), cx);
                    }),
                )
        };
        let jid = participant.jid.clone();
        h_flex()
            .id(SharedString::from(format!("member-{}", participant.jid)))
            .w_full()
            .items_center()
            .gap_3()
            .px_2()
            .py_2()
            .rounded_lg()
            .when(can_act, |row| {
                let hover_bg = theme.muted.opacity(0.45);
                row.cursor_pointer().hover(move |s| s.bg(hover_bg)).on_mouse_down(
                    MouseButton::Left,
                    cx.listener(move |this, _, _, cx| {
                        let open = &mut this.group_settings.open_member;
                        *open = if open.as_deref() == Some(jid.as_str()) { None } else { Some(jid.clone()) };
                        cx.notify();
                    }),
                )
            })
            .child(render_avatar(&participant.jid, name, "", false, 36.0, base_url, &theme))
            .child(
                v_flex()
                    .flex_1()
                    .min_w_0()
                    .child(div().truncate().text_sm().text_color(theme.foreground).child(name.to_string()))
                    .child(div().truncate().text_xs().text_color(theme.muted_foreground).child(participant.jid.clone())),
            )
            .children(role.filter(|_| !open).map(|role| {
                div()
                    .px_2()
                    .py(px(2.0))
                    .rounded_md()
                    .flex_shrink_0()
                    .text_size(px(10.5))
                    .text_color(theme.primary)
                    .bg(theme.primary.opacity(0.15))
                    .child(role)
            }))
            .children(open.then(|| {
                h_flex()
                    .gap_1()
                    .child(if participant.is_admin {
                        action(SHIELD_SVG, "Demote", "demote", false)
                    } else {
                        action(SHIELD_SVG, "Make admin", "promote", false)
                    })
                    .child(action(USER_MINUS_SVG, "Remove", "remove", true))
            }))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn group(json: serde_json::Value) -> GroupCache {
        serde_json::from_value(json).unwrap()
    }

    #[test]
    fn members_may_add_people_only_where_the_group_lets_them() {
        let member = |mode: &str, announcement: bool| {
            can_add_members(&group(serde_json::json!({
                "jid": "g@g.us", "name": "G", "ownRole": "member",
                "memberAddMode": mode, "isAnnouncement": announcement,
            })))
        };
        assert!(member("all_member_add", false));
        assert!(!member("admin_add", false));
        assert!(!member("all_member_add", true));
    }

    #[test]
    fn the_creator_is_the_owner() {
        let g = group(serde_json::json!({
            "jid": "g@g.us", "name": "G", "owner": "1@s.whatsapp.net",
            "participants": [
                { "jid": "1@s.whatsapp.net", "isAdmin": true },
                { "jid": "2@lid", "isAdmin": true, "isSuperAdmin": true },
                { "jid": "3@s.whatsapp.net", "isAdmin": true },
            ],
        }));
        let owners: Vec<bool> = g.participants.iter().map(|p| is_owner(&g, p)).collect();
        assert_eq!(owners, [true, true, false]);
    }
}

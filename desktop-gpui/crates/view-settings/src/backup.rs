//! Backup section of the Settings page: pick a folder, back up now, see the backups.

use gpui::*;
use gpui::prelude::FluentBuilder as _;

use wabot_ui::components::ui::{boxed_list::boxed_list, card_group, h_flex};
use wabot_core::theme::shape::ShapeExt;
use super::SettingsView;
use super::controls::{header, option_row, progress_bar, Palette};
use wabot_ui::components::ui::{ButtonVariant, action_button};

/// Backups kept per account after each run.
pub(super) const KEEP_BACKUPS: u32 = 5;

fn stage_label(stage: &str, restoring: bool) -> &'static str {
    match (stage, restoring) {
        ("chat", true) => "Reading chats from the backup",
        ("merge", _) => "Adding missing chats and messages",
        ("media", true) => "Adding missing media",
        _ => backup_stage_label(stage),
    }
}

fn backup_stage_label(stage: &str) -> &'static str {
    match stage {
        "snapshot" => "Checking the databases",
        "chat" => "Saving chats",
        "media" => "Saving media",
        "manifest" => "Finishing",
        _ => "Working",
    }
}

fn format_time(ms: i64) -> String {
    use chrono::TimeZone;
    chrono::Local
        .timestamp_millis_opt(ms)
        .single()
        .map(|t| t.format("%Y-%m-%d %H:%M").to_string())
        .unwrap_or_default()
}

impl SettingsView {
    pub(super) fn render_backup_section(&mut self, cx: &mut Context<Self>, p: Palette) -> Div {
        let shape = cx.shape();
        let restoring = self.is_restoring;
        let running = self.is_backing_up || restoring;
        let has_folder = self.backup_folder.is_some();

        let action = action_button(
            "backup-start",
            if restoring { "Restoring…" } else if running { "Backing up…" } else { "Back up now" },
            ButtonVariant::Primary,
            has_folder && !running,
            cx,
        )
        .on_click(cx.listener(|this, _, _, cx| this.start_backup(cx)));

        let folder = self.backup_folder.clone();
        let change = action_button(
            "backup-change-folder",
            if has_folder { "Change folder" } else { "Choose folder" },
            ButtonVariant::Secondary,
            !running,
            cx,
        )
            .on_click(cx.listener(|this, _, _, cx| {
                if !this.is_backing_up {
                    this.choose_backup_folder(cx);
                }
            }));

        let mut section = card_group(cx)
            .px_4()
            .py_4()
            .flex()
            .flex_col()
            .gap_4()
            .child(header(
                p,
                "Backup",
                "Back up chats and media locally (excludes login)",
                None,
                action,
            ))
            .child(option_row(
                p,
                "Backup folder",
                folder.unwrap_or_else(|| format!("No folder selected (keeps latest {KEEP_BACKUPS})")),
                change,
            ));

        let shown = if self.last_was_restore { self.restore_status.as_ref() } else { self.backup_status.as_ref() };
        if let Some(st) = shown {
            if running {
                let mut detail = stage_label(&st.stage, restoring).to_string();
                if st.total > 0 {
                    detail.push_str(&format!(" · {} of {}", st.done, st.total));
                } else if !st.item.is_empty() {
                    detail.push_str(&format!(" · {}", st.item));
                }
                let mut status = div()
                    .flex()
                    .flex_col()
                    .gap_1p5()
                    .pt_3()
                    .border_t_1()
                    .border_color(p.border)
                    .child(
                        div()
                            .text_size(rems(p.typography.caption_size))
                            .font_weight(FontWeight::MEDIUM)
                            .text_color(p.text)
                            .child(format!("{} · {}%", if restoring { "Restoring" } else { "Backing up" }, st.percent)),
                    )
                    .child(progress_bar(p, &[((st.percent.max(1) as f32) / 100.0, p.primary)]))
                    .child(div().text_size(rems(p.typography.caption_size)).text_color(p.muted).child(detail));
                if st.account_count > 1 {
                    status = status.child(
                        div()
                            .text_size(rems(p.typography.caption_size))
                            .text_color(p.muted)
                            .child(format!("Account {} of {}", st.account_index, st.account_count)),
                    );
                }
                section = section.child(status);
            } else if !st.error.is_empty() {
                section = section.child(
                    div().pt_3().border_t_1().border_color(p.border).text_size(rems(p.typography.caption_size)).text_color(rgb(0xef4444)).child(st.error.clone()),
                );
            } else if !st.summary.is_empty() {
                section = section.child(
                    div().pt_3().border_t_1().border_color(p.border).text_size(rems(p.typography.caption_size)).text_color(p.muted).child(st.summary.clone()),
                );
            }
        }

        if !self.backups.is_empty() {
            let mut newest: Vec<_> = self.backups.iter().collect();
            newest.sort_by(|a, b| b.created_at.cmp(&a.created_at));
            let rows = newest.into_iter().take(5).map(|b| {
                let (account, id) = (b.account.clone(), b.id.clone());
                let restore = action_button(
                    SharedString::from(format!("backup-restore-{}-{}", b.account, b.id)),
                    "Restore",
                    ButtonVariant::Secondary,
                    !running,
                    cx,
                )
                .on_click(cx.listener(move |this, _, _, cx| this.start_restore(account.clone(), id.clone(), cx)));
                h_flex()
                    .items_center()
                    .justify_between()
                    .text_size(rems(p.typography.caption_size))
                    .text_color(p.muted)
                    .child(format!("{}  ·  {}", format_time(b.created_at), b.account))
                    .child(restore)
            }).collect::<Vec<_>>();
            let backup_rows = boxed_list(cx, rows).when(!shape.styled, |list| list.gap_0p5());
            section = section.child(
                div()
                    .flex()
                    .flex_col()
                    .gap_2()
                    .pt_3()
                    .border_t_1()
                    .border_color(p.border)
                    .child(
                        div()
                            .flex()
                            .flex_col()
                            .gap_0p5()
                            .child(
                                div()
                                    .text_size(rems(p.typography.caption_size))
                                    .font_weight(FontWeight::MEDIUM)
                                    .text_color(p.text)
                                    .child(format!("{} backups in this folder", self.backups.len())),
                            )
                            .child(
                                div()
                                    .text_size(rems(p.typography.caption_size))
                                    .text_color(p.muted)
                                    .child("Merges missing items without overwriting current data"),
                            ),
                    )
                    .child(backup_rows),
            );
        }
        section
    }
}

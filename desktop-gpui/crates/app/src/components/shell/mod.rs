//! Main application shell view.

mod navigation_sidebar;

use gpui::{
    div, prelude::FluentBuilder as _, px, AnyElement, App, AppContext, Context, Entity, InteractiveElement, IntoElement, ParentElement, Render, Styled, Window,
};
use crate::components::ui::{h_flex, v_flex};
use crate::components::call_overlay::CallOverlayView;
use crate::components::connection_banner::{ConnectionBanner, ConnectionState};
use crate::components::motion;
use navigation_sidebar::NavigationSidebar;
use crate::theme::shape::ShapeExt;
use crate::components::titlebar::AppTitleBar;
use crate::router::{AppRoute, Router};
use crate::theme::manager::AppThemeExt;
use crate::theme::surface::SurfaceExt;
use crate::window_material;
use crate::state::auth::{AuthState, AuthStatus};
use crate::views::auth::login::LoginView;
use crate::views::bot::{CronView, TriggersView, WebhooksView};
use crate::views::calls::CallsView;
use crate::views::channels::ChannelsView;
use crate::views::chat::ChatView;
use crate::views::documentation::DocumentationView;
use crate::views::settings::SettingsView;
use crate::views::status::StatusView;

/// Fluent's content sheet corner: the content layer is rounded at the top left
/// where it meets the base layer. Pages paint their own square backgrounds, so the
/// rounded edge is made by painting the base color back over the corner outside the
/// arc, then stroking the arc.
fn content_corner(base: gpui::Hsla, stroke: gpui::Hsla) -> impl IntoElement {
    const RADIUS: f32 = 8.0;
    gpui::canvas(
        |_, _, _| (),
        move |bounds, _, window, _| {
            let origin = bounds.origin;
            let at = |x: f32, y: f32| gpui::point(origin.x + px(x), origin.y + px(y));
            let r = RADIUS - 0.5;
            let radii = gpui::point(px(r), px(r));
            let mut fill = gpui::PathBuilder::fill();
            fill.move_to(at(0.0, 0.0));
            fill.line_to(at(RADIUS, 0.5));
            fill.arc_to(radii, px(0.0), false, false, at(0.5, RADIUS));
            fill.close();
            if let Ok(path) = fill.build() {
                window.paint_path(path, base);
            }
            let mut line = gpui::PathBuilder::stroke(px(1.0));
            line.move_to(at(RADIUS, 0.5));
            line.arc_to(radii, px(0.0), false, false, at(0.5, RADIUS));
            if let Ok(path) = line.build() {
                window.paint_path(path, stroke);
            }
        },
    )
    .absolute()
    // Absolute children sit inside the 1px border; the arc starts at its outer edge.
    .top(px(-1.0))
    .left(px(-1.0))
    .w(px(RADIUS))
    .h(px(RADIUS))
}

pub struct AppShellView {
    _router_sub: gpui::Subscription,
    _conn_sub: gpui::Subscription,
    _auth_sub: gpui::Subscription,
    login_view: Entity<LoginView>,
    settings_view: Entity<SettingsView>,
    chat_view: Entity<ChatView>,
    status_view: Entity<StatusView>,
    channels_view: Entity<ChannelsView>,
    calls_view: Entity<CallsView>,
    triggers_view: Entity<TriggersView>,
    cron_view: Entity<CronView>,
    webhooks_view: Entity<WebhooksView>,
    documentation_view: Entity<DocumentationView>,
    call_overlay: Entity<CallOverlayView>,
    overlay_host: Entity<GlobalOverlayHost>,
}

/// Root-level host for all popovers, context menus, and modals across routes.
/// Mounted once at the top of `AppShellView` (full window bounds, outside
/// `router-outlet`'s clipping and split-pane dividers) so overlays render in
/// strict priority order (`popover < context menu < modal < toast`).
struct GlobalOverlayHost {
    _subs: Vec<gpui::Subscription>,
    chat_view: Entity<ChatView>,
    status_view: Entity<StatusView>,
    channels_view: Entity<ChannelsView>,
    settings_view: Entity<SettingsView>,
    triggers_view: Entity<TriggersView>,
    cron_view: Entity<CronView>,
    webhooks_view: Entity<WebhooksView>,
}

impl GlobalOverlayHost {
    fn new(
        chat_view: Entity<ChatView>,
        status_view: Entity<StatusView>,
        channels_view: Entity<ChannelsView>,
        settings_view: Entity<SettingsView>,
        triggers_view: Entity<TriggersView>,
        cron_view: Entity<CronView>,
        webhooks_view: Entity<WebhooksView>,
        cx: &mut Context<Self>,
    ) -> Self {
        let subs = vec![
            cx.observe_global::<Router>(|_, cx| cx.notify()),
            cx.observe_global::<AuthState>(|_, cx| cx.notify()),
            cx.observe(&chat_view, |_, _, cx| cx.notify()),
            cx.observe(&status_view, |_, _, cx| cx.notify()),
            cx.observe(&channels_view, |_, _, cx| cx.notify()),
            cx.observe(&settings_view, |_, _, cx| cx.notify()),
            cx.observe(&triggers_view, |_, _, cx| cx.notify()),
            cx.observe(&cron_view, |_, _, cx| cx.notify()),
            cx.observe(&webhooks_view, |_, _, cx| cx.notify()),
        ];
        Self {
            _subs: subs,
            chat_view,
            status_view,
            channels_view,
            settings_view,
            triggers_view,
            cron_view,
            webhooks_view,
        }
    }
}

impl Render for GlobalOverlayHost {
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let current_route = if cx.has_global::<Router>() {
            Router::global(cx).current_route.clone()
        } else {
            AppRoute::Chat
        };
        let unlinked = cx.has_global::<AuthState>()
            && AuthState::global(cx).status == AuthStatus::Unauthenticated;
        if unlinked && current_route.needs_whatsapp() {
            return div().into_any_element();
        }

        let overlays = match current_route {
            AppRoute::Chat | AppRoute::ChatDetail(_) => self
                .chat_view
                .update(cx, |view, cx| view.render_global_overlays(window, cx)),
            AppRoute::Status => self
                .status_view
                .update(cx, |view, cx| view.render_global_overlays(window, cx)),
            AppRoute::Channels => self
                .channels_view
                .update(cx, |view, cx| view.render_global_overlays(window, cx)),
            AppRoute::Settings => self
                .settings_view
                .update(cx, |view, cx| view.render_global_overlays(window, cx)),
            AppRoute::Triggers | AppRoute::TriggerDetail(_) | AppRoute::TriggerNew => self
                .triggers_view
                .update(cx, |view, cx| view.render_global_overlays(window, cx)),
            AppRoute::Cron | AppRoute::CronDetail(_) | AppRoute::CronNew => self
                .cron_view
                .update(cx, |view, cx| view.render_global_overlays(window, cx)),
            AppRoute::Webhooks
            | AppRoute::WebhookDetail(_)
            | AppRoute::WebhookNew
            | AppRoute::WebhookLogs => self
                .webhooks_view
                .update(cx, |view, cx| view.render_global_overlays(window, cx)),
            _ => Vec::new(),
        };

        if overlays.is_empty() {
            div().into_any_element()
        } else {
            div()
                .id("global-overlay-host")
                .absolute()
                .inset_0()
                .children(overlays)
                .into_any_element()
        }
    }
}

impl AppShellView {
    pub fn new(cx: &mut Context<Self>) -> Self {
        let router_sub = cx.observe_global::<Router>(|_this, cx| {
            cx.notify();
        });
        let conn_sub = cx.observe_global::<ConnectionState>(|_this, cx| {
            cx.notify();
        });
        let auth_sub = cx.observe_global::<AuthState>(|_this, cx| {
            cx.notify();
        });
        let login_view = cx.new(|cx| LoginView::new(cx));
        let settings_view = cx.new(|cx| SettingsView::new(cx));
        let chat_view = cx.new(|cx| ChatView::new(cx));
        let status_view = cx.new(|cx| StatusView::new(cx));
        let channels_view = cx.new(|cx| ChannelsView::new(cx));
        let calls_view = cx.new(|cx| CallsView::new(cx));
        let triggers_view = cx.new(|cx| TriggersView::new(cx));
        let cron_view = cx.new(|cx| CronView::new(cx));
        let webhooks_view = cx.new(|cx| WebhooksView::new(cx));
        let documentation_view = cx.new(|cx| DocumentationView::new(cx));
        // Mounted last so an active call paints above every route, like the
        // Web client's `fixed inset-0 z-[90]` overlay.
        let call_overlay = cx.new(|cx| CallOverlayView::new(cx));
        let overlay_host = cx.new(|cx| {
            GlobalOverlayHost::new(
                chat_view.clone(),
                status_view.clone(),
                channels_view.clone(),
                settings_view.clone(),
                triggers_view.clone(),
                cron_view.clone(),
                webhooks_view.clone(),
                cx,
            )
        });
        Self {
            _router_sub: router_sub,
            _conn_sub: conn_sub,
            _auth_sub: auth_sub,
            login_view,
            settings_view,
            chat_view,
            status_view,
            channels_view,
            calls_view,
            triggers_view,
            cron_view,
            webhooks_view,
            documentation_view,
            call_overlay,
            overlay_host,
        }
    }
}

impl Render for AppShellView {
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let theme = cx.app_theme();
        let current_route = if cx.has_global::<Router>() {
            Router::global(cx).current_route.clone()
        } else {
            AppRoute::Chat
        };
        // Keyed by section (not the full route) so moving between a list and
        // its detail page doesn't replay the transition.
        let route_key = current_route.path_prefix();

        // Pages with integrated headers (Chat, split-pane sidebars, and Bot script
        // workspaces) put the window controls directly into their own headers; other
        // pages keep the standard title bar. Without a linked account, WhatsApp
        // routes show the login view, which keeps the title bar.
        let unlinked = cx.has_global::<AuthState>() && AuthState::global(cx).status == AuthStatus::Unauthenticated;
        let chat_chrome = !crate::popover::is_popover(cx)
            && !(unlinked && current_route.needs_whatsapp())
            && matches!(
                current_route,
                AppRoute::Chat
                    | AppRoute::ChatDetail(_)
                    | AppRoute::Status
                    | AppRoute::Channels
                    | AppRoute::Calls
                    | AppRoute::Documentation
                    | AppRoute::Triggers
                    | AppRoute::TriggerDetail(_)
                    | AppRoute::TriggerNew
                    | AppRoute::Cron
                    | AppRoute::CronDetail(_)
                    | AppRoute::CronNew
                    | AppRoute::Webhooks
                    | AppRoute::WebhookDetail(_)
                    | AppRoute::WebhookNew
            );

        let surface = cx.surface();
        let framed = !crate::popover::is_popover(cx)
            && window_material::is_framed_window(window);
        let page_background = surface.page_background;

        h_flex()
            .id("app-shell")
            .relative()
            .size_full()
            .text_color(theme.foreground)
            .overflow_hidden()
            .child(NavigationSidebar::new())
            .child(
                v_flex()
                    .flex_1()
                    .min_w_0()
                    .h_full()
                    .overflow_hidden()
                    .when(!chat_chrome, |s| {
                        s.child(AppTitleBar::new().attached_to_sidebar())
                    })
                    .child(
                        v_flex()
                            .flex_1()
                            .min_h_0()
                            .w_full()
                            .overflow_hidden()
                            .relative()
                            // Fluent: the content layer is a sheet over the base layer,
                            // outlined on its left and top edges.
                            .when(cx.shape().winui, |s| {
                                s.border_l_1().border_t_1().border_color(cx.surface().card_stroke)
                            })
                            .child(ConnectionBanner::new())
                            .child(
                                div()
                                    .id("router-outlet")
                                    .flex_1()
                                    .min_h_0()
                                    .w_full()
                                    .bg(page_background)
                                    .when(framed, |s| {
                                        s.rounded_br(px(window_material::corner_radius(cx)))
                                            .when(chat_chrome, |s| {
                                                s.rounded_tr(px(window_material::corner_radius(cx)))
                                            })
                                    })
                                    .overflow_hidden()
                                    .child(motion::soft_fade_in(
                                        div()
                                            .size_full()
                                            .child(self.render_route_outlet(&current_route, window, cx)),
                                        route_key,
                                        motion::ROUTE_FADE_MS,
                                        0.85,
                                    )),
                            )
                            .when(cx.shape().winui, |s| {
                                s.child(content_corner(cx.surface().window_fill, cx.surface().card_stroke))
                            }),
                    ),
            )
            .child(self.call_overlay.clone())
            .when(chat_chrome, |s| s.child(crate::components::titlebar::controls_overlay(window, cx)))
            .child(self.overlay_host.clone())
    }
}

impl AppShellView {
    fn render_route_outlet(&self, route: &AppRoute, _window: &Window, cx: &App) -> AnyElement {
        // Without a linked account the pages that show WhatsApp data give way
        // to the login; the navigation and the other pages stay usable.
        let unlinked = cx.has_global::<AuthState>()
            && AuthState::global(cx).status == AuthStatus::Unauthenticated;
        if unlinked && route.needs_whatsapp() {
            return self.login_view.clone().into_any_element();
        }

        match route {
            AppRoute::Chat | AppRoute::ChatDetail(_) => {
                self.chat_view.clone().into_any_element()
            }
            AppRoute::Status => {
                self.status_view.clone().into_any_element()
            }
            AppRoute::Channels => {
                self.channels_view.clone().into_any_element()
            }
            AppRoute::Calls => {
                self.calls_view.clone().into_any_element()
            }
            AppRoute::Triggers | AppRoute::TriggerDetail(_) | AppRoute::TriggerNew => {
                self.triggers_view.clone().into_any_element()
            }
            AppRoute::Cron | AppRoute::CronDetail(_) | AppRoute::CronNew => {
                self.cron_view.clone().into_any_element()
            }
            AppRoute::Webhooks
            | AppRoute::WebhookDetail(_)
            | AppRoute::WebhookNew
            | AppRoute::WebhookLogs => self.webhooks_view.clone().into_any_element(),
            AppRoute::Documentation => self.documentation_view.clone().into_any_element(),
            AppRoute::Settings => {
                self.settings_view.clone().into_any_element()
            }
        }
    }
}

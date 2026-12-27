//! Capability-based design system tokens.
//!
//! Views and shell components read semantic roles from [`DesignSystem`]
//! (`cx.design_system()`) instead of branching on design-system names such as
//! `is_tahoe()`, `shape.adwaita`, or `shape.winui`. Adding a new design system
//! only requires defining a new [`AppearanceStyle`] variant and token set
//! here, in [`super::shape`], and in [`super::surface`].

use gpui::{BoxShadow, Hsla, rgb, rgba};

use super::manager::ActiveTokens;
use super::shape::{AppearanceStyle, dialog_shadow, flyout_shadow};
use super::surface::SurfaceTokens;

/// Selection indicator drawn on navigation rail items and list rows.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum SelectionIndicator {
    None,
    /// Full-height-ish leading bar flush to the edge (default stock rail).
    EdgeBar,
    /// Short rounded pill inset from the leading edge (Fluent / WinUI style).
    LeadingPill,
}

/// Visual geometry for custom window control buttons.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum WindowControlStyle {
    /// Edge-to-edge flat titlebar buttons.
    Plain,
    /// Circular button faces (Adwaita / libadwaita).
    Circular,
    /// Circular button faces with a hairline border (glass / Tahoe).
    CircularOutlined,
}

/// Elevation preset applied to floating menus, popovers, and dialogs.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum SurfaceElevation {
    /// Stock GPUI shadow utility (`shadow_xl` / `shadow_2xl`).
    Stock,
    /// Soft drop shadow (`shadow_sm`).
    Soft,
    /// Medium drop shadow (`shadow_md`).
    Medium,
    /// Key + ambient flyout shadow.
    Flyout,
    /// Deep dialog key + ambient shadow.
    Dialog,
}

impl SurfaceElevation {
    pub fn box_shadows(self) -> Option<Vec<BoxShadow>> {
        match self {
            Self::Flyout => Some(flyout_shadow()),
            Self::Dialog => Some(dialog_shadow()),
            Self::Stock | Self::Soft | Self::Medium => None,
        }
    }
}

/// Tokens governing the window chrome, navigation rail, and floating panels.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct ChromeTokens {
    /// True when the navigation rail and major panes float as inset rounded cards.
    pub floating_rail: bool,
    pub rail_inset: f32,
    pub rail_padding_y: f32,
    pub rail_radius: f32,
    pub rail_item_gap: f32,
    /// Fixed square item size when set; `None` uses padded sizing.
    pub nav_item_size: Option<f32>,
    pub nav_item_radius: f32,
    pub nav_item_bordered: bool,
    pub nav_item_rim: bool,
    pub nav_indicator: SelectionIndicator,
    pub window_controls: WindowControlStyle,
    /// Fixed button width for caption controls (`None` uses stock width).
    pub window_control_width: Option<f32>,
    /// Show desktop window controls in the rendered shell (hidden on web builds).
    pub show_window_controls: bool,
    /// Optional inset `(top, right, height)` for floating caption controls.
    pub controls_overlay_inset: Option<(f32, f32, f32)>,
    /// Draw a thin vertical separator before the caption controls.
    pub controls_separator: bool,
    /// Use compact small/normal typography for the titlebar app label.
    pub titlebar_compact_label: bool,
    /// Root container fills with `window_fill` and clips to window corner radius.
    pub root_fills_window: bool,
    /// Floating panel / header chrome (inset bars, rounded glass headers, sheet insets).
    pub floating_panels: bool,
    /// Horizontal inset used inside floating info sheets.
    pub sheet_inset: f32,
    /// Compact sidebar header padding/title size override.
    pub compact_sidebar_header: bool,
    /// Glass-styled capsule search field in the sidebar header.
    pub glass_search_field: bool,
    /// Use a subtle drop shadow under the message composer field.
    pub composer_shadow: bool,
    /// Card surface uses the secondary `card_stroke` token instead of `border`.
    pub card_uses_card_stroke: bool,
    /// Card surface draws a soft drop shadow when `shape.shadows` is enabled.
    pub card_drop_shadow: bool,
    /// Render each settings row as its own separated card (WinUI `SettingsCard`).
    pub split_settings_rows: bool,
    /// Use outlined bottom-edge accent underline on text fields (Fluent style).
    pub text_field_bottom_accent: bool,
    /// Elevation preset for modal dialogs.
    pub dialog_elevation: SurfaceElevation,
}

/// Tokens governing message context menus, popup menus, and reaction bars.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct MenuTokens {
    pub width: f32,
    pub reaction_size: f32,
    pub reaction_radius: f32,
    pub reaction_font_size: Option<f32>,
    /// When true, quick reactions sit inside the menu card above a divider.
    pub inline_reactions: bool,
    /// Insert hairline dividers between logical action groups.
    pub group_dividers: bool,
    /// Tint destructive actions with `theme.destructive` and a soft red hover.
    pub destructive_tinted: bool,
    /// Fill the `+` add-reaction button with `surface.control_fill`.
    pub add_reaction_filled: bool,
    /// Compact uniform padding on menu surfaces (`p(6)` vs `py_2`).
    pub compact_padding: bool,
    /// Compact row padding, height, and icon size.
    pub compact_rows: bool,
    pub row_icon_size: f32,
    /// Elevation for the message context menu and reaction bar.
    pub elevation: SurfaceElevation,
    /// Elevation for standard popup menus (`header_menu`, `text_menu`, etc.).
    pub surface_elevation: SurfaceElevation,
}

/// Tokens governing chat sidebar rows, archive row, bubbles, and unread indicators.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct ChatChromeTokens {
    pub row_radius: f32,
    pub archive_top_margin: f32,
    pub row_selection_uses_rim: bool,
    pub row_selection_indicator: SelectionIndicator,
    /// When true, archive/unread accents follow `theme.primary` instead of brand green.
    pub use_palette_accent: bool,
    /// Derive bubble colors from the active accent/card tokens instead of WhatsApp preset colors.
    pub palette_bubbles: bool,
    /// Round only the trailing/leading bottom corner to the tail radius.
    pub tail_corner: bool,
    /// Draw a hairline `surface.card_stroke` border around message bubbles.
    pub bubble_bordered: bool,
    /// Conversation pane uses `surface.page_background` instead of `conversation_background`.
    pub pane_uses_page_bg: bool,
}

impl ChatChromeTokens {
    pub fn accent(self, tokens: &ActiveTokens) -> Hsla {
        if self.use_palette_accent {
            tokens.primary
        } else {
            rgb(0x00a884).into()
        }
    }

    pub fn unread_badge_fg(self, tokens: &ActiveTokens) -> Hsla {
        if self.use_palette_accent {
            tokens.primary_foreground
        } else {
            rgb(0x111b21).into()
        }
    }

    pub fn archive_icon_bg(self, surface: &SurfaceTokens) -> Hsla {
        if self.use_palette_accent {
            surface.control_fill
        } else {
            rgba(0x00a88420).into()
        }
    }
}

/// Complete capability-based descriptor for the active design system.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct DesignSystem {
    pub style: AppearanceStyle,
    pub chrome: ChromeTokens,
    pub menu: MenuTokens,
    pub chat: ChatChromeTokens,
}

impl DesignSystem {
    pub const fn for_style(style: AppearanceStyle) -> Self {
        let show_window_controls = !cfg!(target_arch = "wasm32");
        match style {
            AppearanceStyle::Default => Self {
                style,
                chrome: ChromeTokens {
                    floating_rail: false,
                    rail_inset: 0.0,
                    rail_padding_y: 0.0,
                    rail_radius: 0.0,
                    rail_item_gap: 12.0,
                    nav_item_size: None,
                    nav_item_radius: 16.0,
                    nav_item_bordered: false,
                    nav_item_rim: false,
                    nav_indicator: SelectionIndicator::EdgeBar,
                    window_controls: WindowControlStyle::Plain,
                    window_control_width: None,
                    show_window_controls,
                    controls_overlay_inset: None,
                    controls_separator: true,
                    titlebar_compact_label: false,
                    root_fills_window: false,
                    floating_panels: false,
                    sheet_inset: 0.0,
                    compact_sidebar_header: false,
                    glass_search_field: false,
                    composer_shadow: false,
                    card_uses_card_stroke: false,
                    card_drop_shadow: true,
                    split_settings_rows: false,
                    text_field_bottom_accent: false,
                    dialog_elevation: SurfaceElevation::Stock,
                },
                menu: MenuTokens {
                    width: 224.0,
                    reaction_size: 34.0,
                    reaction_radius: 17.0,
                    reaction_font_size: None,
                    inline_reactions: false,
                    group_dividers: false,
                    destructive_tinted: false,
                    add_reaction_filled: false,
                    compact_padding: false,
                    compact_rows: false,
                    row_icon_size: 17.0,
                    elevation: SurfaceElevation::Stock,
                    surface_elevation: SurfaceElevation::Stock,
                },
                chat: ChatChromeTokens {
                    row_radius: 12.0,
                    archive_top_margin: 8.0,
                    row_selection_uses_rim: false,
                    row_selection_indicator: SelectionIndicator::None,
                    use_palette_accent: false,
                    palette_bubbles: false,
                    tail_corner: false,
                    bubble_bordered: false,
                    pane_uses_page_bg: false,
                },
            },
            AppearanceStyle::Adwaita => Self {
                style,
                chrome: ChromeTokens {
                    floating_rail: false,
                    rail_inset: 0.0,
                    rail_padding_y: 0.0,
                    rail_radius: 0.0,
                    rail_item_gap: 12.0,
                    nav_item_size: None,
                    nav_item_radius: 9.0,
                    nav_item_bordered: false,
                    nav_item_rim: false,
                    nav_indicator: SelectionIndicator::None,
                    window_controls: WindowControlStyle::Circular,
                    window_control_width: None,
                    show_window_controls,
                    controls_overlay_inset: None,
                    controls_separator: true,
                    titlebar_compact_label: false,
                    root_fills_window: false,
                    floating_panels: false,
                    sheet_inset: 0.0,
                    compact_sidebar_header: false,
                    glass_search_field: false,
                    composer_shadow: false,
                    card_uses_card_stroke: false,
                    card_drop_shadow: false,
                    split_settings_rows: false,
                    text_field_bottom_accent: false,
                    dialog_elevation: SurfaceElevation::Medium,
                },
                menu: MenuTokens {
                    width: 242.0,
                    reaction_size: 30.0,
                    reaction_radius: 15.0,
                    reaction_font_size: Some(19.0),
                    inline_reactions: true,
                    group_dividers: true,
                    destructive_tinted: true,
                    add_reaction_filled: true,
                    compact_padding: true,
                    compact_rows: true,
                    row_icon_size: 16.0,
                    elevation: SurfaceElevation::Medium,
                    surface_elevation: SurfaceElevation::Soft,
                },
                chat: ChatChromeTokens {
                    row_radius: 6.0,
                    archive_top_margin: 8.0,
                    row_selection_uses_rim: false,
                    row_selection_indicator: SelectionIndicator::None,
                    use_palette_accent: false,
                    palette_bubbles: true,
                    tail_corner: true,
                    bubble_bordered: false,
                    pane_uses_page_bg: false,
                },
            },
            AppearanceStyle::WinUi => Self {
                style,
                chrome: ChromeTokens {
                    floating_rail: false,
                    rail_inset: 0.0,
                    rail_padding_y: 0.0,
                    rail_radius: 0.0,
                    rail_item_gap: 12.0,
                    nav_item_size: None,
                    nav_item_radius: 4.0,
                    nav_item_bordered: false,
                    nav_item_rim: false,
                    nav_indicator: SelectionIndicator::LeadingPill,
                    window_controls: WindowControlStyle::Plain,
                    window_control_width: Some(46.0),
                    show_window_controls,
                    controls_overlay_inset: None,
                    controls_separator: false,
                    titlebar_compact_label: true,
                    root_fills_window: false,
                    floating_panels: false,
                    sheet_inset: 0.0,
                    compact_sidebar_header: false,
                    glass_search_field: false,
                    composer_shadow: false,
                    card_uses_card_stroke: true,
                    card_drop_shadow: false,
                    split_settings_rows: true,
                    text_field_bottom_accent: true,
                    dialog_elevation: SurfaceElevation::Dialog,
                },
                menu: MenuTokens {
                    width: 224.0,
                    reaction_size: 34.0,
                    reaction_radius: 4.0,
                    reaction_font_size: None,
                    inline_reactions: false,
                    group_dividers: false,
                    destructive_tinted: false,
                    add_reaction_filled: false,
                    compact_padding: false,
                    compact_rows: false,
                    row_icon_size: 17.0,
                    elevation: SurfaceElevation::Flyout,
                    surface_elevation: SurfaceElevation::Flyout,
                },
                chat: ChatChromeTokens {
                    row_radius: 4.0,
                    archive_top_margin: 8.0,
                    row_selection_uses_rim: false,
                    row_selection_indicator: SelectionIndicator::LeadingPill,
                    use_palette_accent: false,
                    palette_bubbles: false,
                    tail_corner: false,
                    bubble_bordered: false,
                    pane_uses_page_bg: false,
                },
            },
            AppearanceStyle::Tahoe => Self {
                style,
                chrome: ChromeTokens {
                    floating_rail: true,
                    rail_inset: 8.0,
                    rail_padding_y: 10.0,
                    rail_radius: 20.0,
                    rail_item_gap: 6.0,
                    nav_item_size: Some(40.0),
                    nav_item_radius: 9.0,
                    nav_item_bordered: true,
                    nav_item_rim: true,
                    nav_indicator: SelectionIndicator::None,
                    window_controls: WindowControlStyle::CircularOutlined,
                    window_control_width: None,
                    show_window_controls,
                    controls_overlay_inset: Some((8.0, 14.0, 46.0)),
                    controls_separator: true,
                    titlebar_compact_label: false,
                    root_fills_window: true,
                    floating_panels: true,
                    sheet_inset: 12.0,
                    compact_sidebar_header: true,
                    glass_search_field: true,
                    composer_shadow: true,
                    card_uses_card_stroke: false,
                    card_drop_shadow: false,
                    split_settings_rows: false,
                    text_field_bottom_accent: false,
                    dialog_elevation: SurfaceElevation::Medium,
                },
                menu: MenuTokens {
                    width: 242.0,
                    reaction_size: 30.0,
                    reaction_radius: 15.0,
                    reaction_font_size: Some(19.0),
                    inline_reactions: true,
                    group_dividers: true,
                    destructive_tinted: true,
                    add_reaction_filled: true,
                    compact_padding: true,
                    compact_rows: true,
                    row_icon_size: 16.0,
                    elevation: SurfaceElevation::Medium,
                    surface_elevation: SurfaceElevation::Soft,
                },
                chat: ChatChromeTokens {
                    row_radius: 9.0,
                    archive_top_margin: 0.0,
                    row_selection_uses_rim: true,
                    row_selection_indicator: SelectionIndicator::None,
                    use_palette_accent: true,
                    palette_bubbles: true,
                    tail_corner: true,
                    bubble_bordered: true,
                    pane_uses_page_bg: true,
                },
            },
        }
    }
}

impl Default for DesignSystem {
    fn default() -> Self {
        Self::for_style(AppearanceStyle::Default)
    }
}

pub trait DesignSystemExt {
    fn design_system(&self) -> DesignSystem;
}

impl DesignSystemExt for gpui::App {
    fn design_system(&self) -> DesignSystem {
        DesignSystem::for_style(super::manager::ThemeManager::global(self).surface.style)
    }
}

impl<T> DesignSystemExt for gpui::Context<'_, T> {
    fn design_system(&self) -> DesignSystem {
        DesignSystem::for_style(super::manager::ThemeManager::global(self).surface.style)
    }
}

# WA Bot project instructions

## Desktop releases

When the user asks for a WA Bot beta:

- Commit and push the requested changes to `develop`, then dispatch `.github/workflows/desktop-gpui-release.yml` with `channel=beta`.
- Give the commit a clear subject and include a complete bullet list of the changes in its body.
- After CI publishes the rolling beta, replace generic release notes with a complete bullet list describing every change.

When the user asks to promote changes to a stable WA Bot release:

- Squash the requested `develop` changes into one commit on `main`. Give the commit a clear subject and include a complete bullet list of the changes in its body.
- Keep the desktop workspace version in `desktop-gpui/Cargo.toml`, the matching `Cargo.lock` package versions, and the `vX.Y.Z` tag in sync.
- Build stable releases through `.github/workflows/desktop-gpui-release.yml` with
  `gh workflow run "Desktop GPUI Release" --ref main -f channel=stable -f tag=vX.Y.Z`.
  Do not push tags to trigger builds; no workflow in this repo runs on push or pull_request.
- After CI publishes the stable release, replace generic release notes with a complete bullet list describing every change. The commit body and published release notes must both explain what changed.

For either release channel:

- Every build is an explicit `gh workflow run` dispatch. Nothing is built automatically by a
  push. Before publishing an AppImage, run the CI gate by hand:
  `gh workflow run "Desktop GPUI" --ref <branch>`.
- Build release artifacts through CI only. Local development builds, Cargo checks, and tests are allowed. Limit parallel jobs on the resource-constrained development machine.
- Verify that CI succeeded and that the AppImage and `SHA256SUMS.txt` are attached. Report links to the release and AppImage.
- Do not install the release or switch, pull, reset, or otherwise update the user's local checkout unless they explicitly ask. The user prefers to update their local installation themselves.
- For `Aorus22/WA-Bot`, use the existing GitHub CLI authentication and the `Aorus22` account; switch accounts only if needed. Never ask the user to provide a token when `gh` is already authenticated.
- Keep the user's existing local changes untouched. Use a temporary clone for release operations when needed.

## GPUI Overlays (`desktop-gpui/`)

- Never build popovers, dropdowns, context menus, or modals with raw `div().absolute()`, inline `deferred(...)`, manual `.occlude()`, manual `on_any_mouse_down`/`on_mouse_up`/`on_scroll_wheel` event-swallowing workarounds, or per-view background opacity hacks.
- Always render overlays through the safe-by-default primitives in `desktop-gpui/crates/app/src/components/overlay.rs` (`Modal`, `modal_layer`, `positioned_overlay_layer`, `anchored_popover`, `pane_overlay`, `floating_surface`, `modal_surface`, `popover_surface`) and mount route-level overlays through `GlobalOverlayHost` (`render_global_overlays`).
- Preserve the z-order priority ladder (`POPOVER_PRIORITY < CONTEXT_MENU_PRIORITY < MODAL_PRIORITY < MODAL_CONTEXT_MENU_PRIORITY < DIALOG_LAYER_PRIORITY < TOAST_PRIORITY`) and source opaque overlay backgrounds exclusively from `theme/surface.rs` (`surface.popover`, `surface.dialog`, `surface.menu_surface`).


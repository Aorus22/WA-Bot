# Releasing the desktop app

Two channels, one workflow (`.github/workflows/desktop-gpui-release.yml`).

Every build is an explicit `gh workflow run` dispatch. No workflow in this repo triggers on
`push`, `pull_request` or a tag, so pushing code publishes nothing.

| Channel | How it is invoked | What ships | Who gets it |
|---|---|---|---|
| beta | `gh workflow run "Desktop GPUI Release" --ref develop -f channel=beta` | Rolling prerelease `beta`, version `X.Y.Z-beta.N` | You, by downloading the AppImage by hand. The updater never offers it. |
| stable | `gh workflow run "Desktop GPUI Release" --ref main -f channel=stable -f tag=vX.Y.Z` | Release `vX.Y.Z` | Everyone, through Settings, Version & Update |

Stable refuses to run unless it is dispatched from `main` and `tag` equals the version in
`desktop-gpui/Cargo.toml`. Beta warns (but still builds) if it is dispatched from a branch
other than `develop`.

## The CI gate

Before publishing anything, run the build/test/clippy gate by hand:

```bash
gh workflow run "Desktop GPUI" --ref develop   # or --ref main
```

It publishes nothing; it only reports pass or fail.

## Trying a new feature (beta)
1. Work on `develop`, push.
2. `gh workflow run "Desktop GPUI" --ref develop` and wait for it to pass.
3. `gh workflow run "Desktop GPUI Release" --ref develop -f channel=beta`.
4. Download `wa-bot_X.Y.Z-beta.N_x86_64.AppImage` from the `beta` release and run it.

## Shipping (stable)
1. Squash-merge `develop` into `main`.
2. Raise `version` in `desktop-gpui/Cargo.toml` (and `Cargo.lock`), commit.
3. `gh workflow run "Desktop GPUI Release" --ref main -f channel=stable -f tag=vX.Y.Z`.
   The tag must equal the Cargo version or the build fails at the version step.
4. Create the tag on the released commit so the release and the tag agree:
   `git tag vX.Y.Z && git push origin vX.Y.Z` (the tag alone triggers no build).
5. Reset `develop` to `main` so it does not diverge.

## Docker image
Manual too: `gh workflow run "Build and Deploy Docker Image" -f confirm=YES`.
Anything other than `confirm=YES` fails the run instead of silently doing nothing.

## How the updater works
Settings, Version & Update, "Check for updates" asks GitHub for `/releases/latest`
(prereleases are excluded, so beta is invisible). "Update now" downloads the
AppImage, checks it against `SHA256SUMS.txt`, replaces the running file atomically
and "Restart" relaunches it with `--popover`. It only works from an AppImage; set
`WABOT_UPDATE_API` to point the check at a mock server for testing.

# VibeDeck

![Version](https://img.shields.io/badge/version-1.3.0-3388BB?labelColor=162A42)

[简体中文](README.md) · [Releases](https://github.com/xiaomai1011/VibeDeck/releases) · [MIT License](LICENSE)

VibeDeck is a local-first desktop workbench for deciding what to work on next across your GitHub repositories. It brings repo activity, local Git status, and your own project notes into one workspace. The desktop interface is in Simplified Chinese.

![Maisei Planetarium in the light theme showing eight fictional repositories](docs/screenshots/planetarium-light.png)

- **Maisei Planetarium** maps repositories onto orbits by priority and recent activity. The porcelain light and obsidian dark themes include a focus strip for up to three repositories, with quick access to a bound editor or terminal.
- **README and local AI rules** share a sanitized reader with click-to-load images. Switch between detected files such as `CLAUDE.md` and `AGENTS.md`, or copy the selected rule.
- **Fork upstream status and health trends** show how far a fork has moved from its upstream and how verified maintenance scores have changed. Confirmed upstream updates appear in the inbox with a comparison link.
- **Spotlight-style command palette** opens with `Ctrl+K`. Use `Enter` for details, `Ctrl+E` for the editor, `Ctrl+T` for the terminal, and `Ctrl+F` to toggle focus.
- **Actionable Inbox** brings together blockers, missing or dirty local worktrees, upstream divergence, open issues and pull requests, stalled projects, and repositories missing from the remote list. Open the relevant tool directly or snooze a reminder until its status fingerprint changes.
- **Local Git integration** matches directories by their `origin` remote, checks worktree and branch status, and opens the bound directory in your editor or terminal.
- **Background sync** can run every 15, 30, 60, or 180 minutes while the app is running. ETag revalidation reuses verified responses on HTTP 304. A GitHub token can also enable sync for organization and collaborator repositories it can access.

## Quick start

Download the build for your platform from [GitHub Releases](https://github.com/xiaomai1011/VibeDeck/releases). Windows 10 and 11 require WebView2 Runtime. The app opens with eight fictional repositories so you can try it offline. In **Settings**, enter your GitHub username, save, and sync. For private repositories, use a token with access to the selected repositories and read-only Metadata and Contents permissions.

To develop or build locally, use Go 1.27.4 and a supported Node.js version (20.19+ or 22.13+).

```sh
npm ci
npm run dev
```

`npm run build` packages the app for the current platform. To target another desktop build, run `go tool mygo build -platform windows/amd64`, `go tool mygo build -platform darwin/universal`, or `go tool mygo build -platform linux/amd64`.

## Privacy and updates

VibeDeck stores your workspace and project notes on your device. App-managed GitHub tokens go into the OS credential store. JSON exports omit credentials, local paths, and the background sync schedule. Local Git inspection is read-only, and the sanitized README and AI Rules reader loads external images only when requested.

The built-in updater checks GitHub Releases. Installable updates are verified with an embedded Ed25519 public key before installation. Startup update checks can be disabled in Settings.

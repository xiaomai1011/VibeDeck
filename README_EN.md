# VibeDeck

[简体中文](README.md) · [Releases](https://github.com/xiaomai1011/VibeDeck/releases) · [MIT License](LICENSE)

VibeDeck is a local-first desktop workbench for deciding what to work on next across your GitHub repositories. It brings repo activity, local Git status, and your own project notes into one workspace. The desktop interface is in Simplified Chinese.

![Maisei Planetarium in the light theme showing eight fictional repositories](docs/screenshots/planetarium-light.png)

- **Maisei Planetarium** maps repositories onto orbits by priority and recent activity. Pick up to three projects for today's focus, highlight repositories by status, and recognize private repositories by their violet rings and lock icons.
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

VibeDeck stores your workspace and project notes on your device. App-managed GitHub tokens go into the OS credential store. JSON exports omit credentials, local paths, and the background sync schedule. Local Git inspection is read-only, and the sanitized README viewer loads external images only when requested.

The built-in updater checks GitHub Releases. Installable updates are verified with an embedded Ed25519 public key before installation. Startup update checks can be disabled in Settings.

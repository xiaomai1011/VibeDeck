# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

Solo software developers who build and maintain 5–30+ GitHub repositories simultaneously—especially AI-assisted ("vibe coding") builders whose projects spin up rapidly across experiments, tools, forks, and maintained releases. They open the app daily or several times a week on Windows desktop to decide what deserves attention right now and jump straight back into work.

## Product Purpose

VibeDeck is a local-first desktop project command center and lightweight decision layer for personal GitHub repositories. Instead of burying active work under GitHub's chronological activity feed or demanding heavy Jira-like project administration, VibeDeck brings remote repository facts (metadata, README, commits, releases, languages, open issues/PRs), local Git reality (bound working directory, branch, dirty files, ahead/behind, one-click open in folder/terminal/editor), and lightweight human curation (lifecycle stage, focus queue, next step, tags, notes, blocker flag) into one fast, trustworthy desk.

Success means opening VibeDeck takes under two minutes to answer:
1. What projects do I have, and which are truly mine vs. forks or archived experiments?
2. Which ones are active, drifting, blocked, or have uncommitted local work waiting?
3. What 1–3 concrete next moves should I make today—and can I launch or edit them in one click?

## Positioning

A zero-bloat, local-first desktop workbench (Go + MyGo + WebView2, no Electron tax, no cloud backend) that unifies verified GitHub repository telemetry with live local Git repository state and low-friction inline curation—with strict data-trust guarantees (partial sync failures never wipe old data, unknown metrics never masquerade as zero, credentials stay in the OS keychain, and README previews never auto-load remote resources).

## Operating Context

- Primary runtime: Windows 10/11 desktop app inside MyGo WebView2 (1040×680 minimum, ~1320×860 typical, responsive down to 720px narrow split-screen); also supports an offline isolated Electron/WASM preview build.
- Language: Simplified Chinese primary interface (`zh-CN`), mixed with English repository names, branch names, programming languages, SHAs, and technical labels.
- Daily workflow: launch from desktop or restore from system tray → scan focus queue & local dirty status → inline-edit a next step / stage / focus flag or open local folder/terminal/editor → drill into a repository's README + commits + releases → triage/filter the portfolio → periodically sync with GitHub or export/import a v2 workspace backup.
- Data safety invariants: single-writer OS file lock with read-only fallback banner, atomic saves with `.last-good` recovery, unsaved draft guard on route leave and app exit, explicit GitHub account ID binding, opt-in external token consent, and strict dual-layer README sanitization with click-to-load trusted GitHub images.

## Capabilities and Constraints

- Confirmed architecture: Go backend (`Service` bound to `src/mygo.ts`), Vite + TypeScript frontend without React/Vue/heavy UI frameworks, JSON v2 local persistence (`vibedeck.json`).
- Confirmed capabilities (current + approved in-flight backend increments):
  - GitHub REST sync with ETag/304 verification, bounded retries, per-field data quality (`confirmed` / `stale` / `unknown` / `not_applicable`), and D7 strict Contents probing for README 404 confirmation.
  - Project portfolio browsing, search, multi-facet filtering, sorting, command palette (`Ctrl+K`), deep detail view with sanitized Markdown README + Chinese/Unicode anchor navigation + commits + releases + inline notes/next-step/tags/stage/pin/focus/blocker curation.
  - Local Git workspace binding (auto-match by origin remote or pick folder), on-demand branch/dirty/ahead-behind inspection, and one-click open in Explorer / Terminal / Editor.
  - Settings for GitHub account binding, OS keychain / external token policy, fork inclusion, startup sync, Windows close-to-tray, and workspace JSON export/import.
  - Both light and dark themes must be supported cleanly.
- Technical constraints:
  - Must preserve all safety contracts: read-only mode disables mutating controls while keeping browsing/export available; unsaved edit draft guard (`#meta-form`, `#project-draft-dialog`, `resolve-project-keep`/`reload`) and exit guard must stay intact; README container `#readme` mounts sanitized passive DOM with click-to-load `.readme-image-link` buttons; no inline `onclick` or unescaped HTML injection.
  - Must remain offline-capable and crisp without requiring external CDN font downloads.

## Brand Commitments

- Name: **VibeDeck**.
- Primary UI language: Simplified Chinese (`zh-CN`).
- User-pinned visual world: **BanG Dream! It's MyGO!!!!!** (`《BanG Dream! It's MyGO!!!!!》`) — grounded in the official MyGO!!!!! band blue (`#3388BB`), 5-member image palette (Tomori `#77BBDD`, Anon `#FF8899`, Rāna `#77DD77`, Soyo `#FFDD88`, Taki `#7777AA`), Sunshine City aquarium/planetarium blues, Tomori's lyric notebook & band-aid mending motif, compass-star & `!!!!!` five-mark identity, and Meisekiha (`迷跡波`) waveform cadence, translated with restraint into a high-craft Operate desktop workbench (both light & dark modes).

## Evidence on Hand

- Live synthetic first-launch seed (`seed/repos.json`, 8 realistic fictional projects spanning all 6 stages, commits, releases, READMEs, and mixed data-quality states).
- Real local build and test toolchain (`go test -tags=headless`, `npm run typecheck`, `npm run build:web`, Electron policy tests, Edge Playwright README sanitizer regression).
- Prior screenshots in `docs/screenshots/` exist only as historical v1.0 anti-reference (not visual authority).

## Product Principles

1. **Action over vanity dashboards:** Every surface should reduce clicks between seeing project status and updating a next step, changing a stage, or launching local work.
2. **Honest evidence, never fake precision:** Visually distinguish confirmed data, stale snapshots, confirmed absence, and unknown fields; never show `0` when a value is unknown, and never conflate popularity (stars) with maintenance health.
3. **Calm density for daily operation:** High information density with crisp hierarchy and generous Chinese typographic legibility—built for fast scanning at desktop widths without decorative noise.
4. **Local-first trust and zero surprise:** Destructive or state-changing actions explain themselves clearly; unsaved edits, read-only locks, and partial syncs stay transparent and recoverable.
5. **Keyboard and flow continuity:** Search, command palette, quick triage, and README reading work smoothly with keyboard and mouse alike, with motion reserved purely for state feedback.

## Accessibility & Inclusion

- Full keyboard reachability across navigation, filters, project rows (avoiding nested interactive `role="button"` traps), modals, and `Ctrl+K` command palette focus trapping.
- Crisp Chinese UI typography (body/metadata legible on Windows ClearType at 100%–150% DPI), WCAG AA contrast in both light and dark modes, and full `prefers-reduced-motion` support.

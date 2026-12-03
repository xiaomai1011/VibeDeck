---
version: 2
name: VibeDeck
northStar: "Maisei Planetarium (迷星叫・星轨星盘)"
---

# Design System — VibeDeck (Maisei Planetarium Edition)

## Visual World & Aesthetic Direction
- **North Star:** *BanG Dream! It's MyGO!!!!!* — Tomori's Ikebukuro Planetarium translated into a zero-plastic, frameless Windows 11 desktop instrument.
- **Anti-Plastic Discipline:** Zero persistent sidebar bloat, zero 4-KPI icon walls, zero bubbly `11px` blue SaaS cards, zero drop-shadow clutter, zero nested box-in-box containers. Structure comes from crisp `1px` cartographic hairlines, matte tonal grounds, sharp `2px–4px` instrument radii, and real data-driven motion.

## Color System (`src/styles/tokens.css`)
- **Dark Ground (Planetarium Midnight):** `--bg: #060911`, `--surface: #0b101b`, `--surface-subtle: #111828`, `--fg: #eef2fa`, `--fg-muted: #7b8da8`, `--border: rgba(186,208,242,0.12)`.
- **Light Ground (Blueprint Star-Chart Paper):** `--bg: #f4f6fa`, `--surface: #ffffff`, `--surface-subtle: #eaf0f6`, `--fg: #101b2b`, `--fg-muted: #5c7085`, `--border: rgba(16,27,43,0.13)`.
- **Reticle & Focus Accent:** `--reticle: #e09858` (dark night-vision amber) / `#c45d31` (light copper-amber).
- **MyGO!!!!! Five-Member Mineral Semantic Pigments (strictly encode repository state):**
  - Anon Rose (`#ff7b8d` / `#c6384f`): Blocked or dirty local Git working tree
  - Tomori Sky (`#6ec0e8` / `#1c6ca1`): Building / active development
  - Rāna Pine (`#6ed48a` / `#1e7a45`): Released / verified clean local Git
  - Soyo Gold (`#e8bc62` / `#a66d0c`): Idea / prototype / ahead commits / stale warning
  - Taki Twilight (`#9a98d4` / `#595796`): Maintaining / private metadata

## Astronomical Data Encoding (`src/components/planetarium.ts`)
- **Orbit Distance (Concentric Tiers 0–3):** Innermost `聚焦轨` (focus, blocked, or local dirty) → `7日活跃` → `30日常规` → outermost dashed `外缘沉寂` (>30d / paused / archived).
- **Star Color:** Exact MyGO!!!!! mineral stage pigment (Anon Rose overrides for blocked/dirty).
- **Star Magnitude & Fill:** Radius scales with verified commits & health score; unverified/empty repos render honestly as hollow rings.
- **Orbiting Moon:** Present only on repositories bound to a local Git directory; pulses Anon Rose when dirty, shines Soyo Gold when ahead, rests Rāna Pine when clean.
- **Motion Semantics:** Active orbits drift smoothly; blocked stars stall with subtle tremor; syncing emits a radar sweep ring; locking a star swings the damped amber telescope reticle and reveals dashed constellation links to sibling repos sharing the same language or tags.

## Typography & Geometry
- **Typefaces:** Self-hosted offline `M PLUS 2` (UI & headings) + `JetBrains Mono` (tabular numerals, coordinates, Git metadata) under `src/assets/fonts/`.
- **Type Scale:** `10.5px`, `11px`, `11.5px`, `12px`, `13px`, `13.5px`, `14px`, `16.5px`, `20px`, `24px`.
- **Radius Scale:** `--radius-sm: 2px`, `--radius-md: 3px`, `--radius-lg: 4px`, pill `999px`.
- **Shell Geometry:** Single `46px` frameless topbar (`src/styles/shell.css`) with sculptural Planetarium emblem, 3-item center navigation (`星盘`, `全部`, `设置`), quick search/theme/sync actions, and flush `— □ ×` native WebView2 window controls.

## App Icon (`scripts/make_icon.py`)
- Sculptural flat-print **迷星星盘** emblem: matte `#070B14` sky plate, `#24314A` hairline rim, outer chalk-white orbit, inner dashed `#E09858` reticle, razor-sharp 4-point Polaris star, and orbiting amber + Tomori-sky companion stars. Exported as uncompressed 32-bit BGRA BMP-DIB frames (`16..128px`) + PNG (`256px`) to `resources/VibeDeck.ico`.

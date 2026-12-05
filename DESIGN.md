---
version: 3
name: VibeDeck
northStar: "Apple-Minimalist Maisei Planetarium (苹果式极简 · 温润天文馆)"
---

# VibeDeck Design System · v3 Maisei Planetarium

Tomori’s Ikebukuro Planetarium inspires the repository map. Porcelain and obsidian surfaces keep the workspace quiet so the stars, local Git state, and project notes can carry the color.

## Surfaces and color

- **Apple Porcelain Studio** uses `#f5f5f7` for the workspace, `#ffffff` for panels, `#ededf0` for recessed controls, and `#e5e5ea` for hover states. Translucent white glass pairs with ink hairlines and diffuse slate shadows.
- **Obsidian Astronomy Glass** uses `#0b0c10` for the workspace, `#14161d` for panels, `#1c1f29` for recessed controls, and `#242836` for hover states. Translucent obsidian glass pairs with white hairlines and a subtle inset highlight.
- `src/styles/tokens.css` defines glass fills, strokes, and optical elevation (`--shadow-sm`, `--shadow-md`, `--shadow-lg`). Use glass for the top bar, focus strip, floating dock, and command palette. Keep the content inside a panel on a single plane, using spacing and hairlines for structure.
- Use opaque semantic ink for status copy and target WCAG AA text contrast of at least 4.5:1 in both themes. Pair status colors with labels or distinct glyphs. Reserve gradient fills for the dial and charts. Use sentence case for heading labels and a uniform outline where a rounded notice needs a border.

## MyGO!!!!! mineral colors

- **Tomori Sky** (`#1c6ca1` light, `#6ec0e8` dark) marks active development and flat health trends.
- **Anon Rose** (`#c6384f` light, `#ff7b8d` dark) marks blocked projects and dirty local worktrees.
- **Rāna Pine** (`#1e7a45` light, `#6ed48a` dark) marks released projects, clean worktrees, and improving health scores.
- **Soyo Gold** (`#a66d0c` light, `#e8bc62` dark) marks ideas, prototypes, worktree drift, and stale evidence.
- **Taki Twilight** (`#595796` light, `#9a98d4` dark) marks maintenance and private metadata.

## Typography, geometry, and motion

- Self-host `M PLUS 2` for UI and headings and `JetBrains Mono` for code and Git metadata. Use tabular numerals for counts, measurements, and dates.
- Use radii of `8px`, `12px`, `16px`, and `20px` for compact controls, buttons, panels, and dialogs. Use `999px` for capsules and segmented controls. Active segments sit on the panel color with a small shadow.
- The `50px` top bar uses a `20px` blur. The dock uses an `18px` blur and a specular inset highlight. The centered command palette uses a `28px` blur.
- Use `cubic-bezier(0.22, 1, 0.36, 1)` for short fades and `cubic-bezier(0.32, 1.28, 0.6, 1)` for button press, toast, and dialog feedback. Respect reduced motion in CSS and the canvas, including orbit drift, reticle movement, twinkling, and sync sweeps.

## Repository map and evidence

- Four translucent orbits map priority, 7-day activity, 30-day activity, and dormant projects. Verified stars have a soft luminous core, and hollow marks indicate missing evidence. A violet ring marks a private repository. The orbiting moon shows the state of a bound local Git worktree.
- Selecting a star moves the amber reticle and shows the project in the floating dock. The focus strip appears for one to three explicitly focused projects. It selects stars and provides direct access to project details, the editor, and the terminal. Secondary row actions appear on hover and keyboard focus, and active focus indicators stay visible.
- The README and AI Rules tabs share a sanitized reader. The AI Rules tab appears when rule files are available. The reader displays file source and truncation status and loads eligible images on demand.
- Fork badges identify stale comparisons as old snapshots. Health sparklines require at least two comparable samples and a known delta. Detail views show the sampled dates.
- Use `Ctrl+K` to open the command palette. On a highlighted project, `Enter` opens details, `Ctrl+E` opens the editor, `Ctrl+T` opens the terminal, and `Ctrl+F` toggles focus when the workspace is writable.

## App icon

The Maisei Planetarium emblem uses a matte sky plate, chalk orbit, amber reticle, four-point Polaris star, and amber and Tomori-sky companion stars. `scripts/make_icon.py` exports the Windows icon frames to `resources/VibeDeck.ico`.

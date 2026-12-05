import type { LocalRepoStatus, ProjectCardEx, Stage } from "../bridge";
import { healthScore, projectTimestamp } from "../format";

export type OrbitTier = 0 | 1 | 2 | 3;
export type LegendFilter = "" | "inner" | "blocked" | "local" | "private" | "unverified";

export interface StarOrbitMeta {
  tier: OrbitTier;
  tierLabel: string;
  tierReason: string;
  colorDark: string;
  colorLight: string;
  roleLabel: string;
  magnitude: number; // pixel radius 3.4..8.4
  hollow: boolean;
  isPrivate: boolean;
  hasMoon: boolean;
  moonDirty: boolean;
  moonAhead: boolean;
  moonError: boolean;
  moonPending: boolean;
  stalled: boolean;
  remoteMissing: boolean;
  angularSpeed: number;
  baseAngle: number;
}

const STAGE_PIGMENTS: Record<Stage, { dark: string; light: string; label: string }> = {
  building: { dark: "#6ec0e8", light: "#1c6ca1", label: "开发中 · 碧天青" },
  released: { dark: "#6ed48a", light: "#1e7a45", label: "已发布 · 松绿" },
  idea: { dark: "#e8bc62", light: "#a66d0c", label: "构想 · 暖金" },
  prototype: { dark: "#e8bc62", light: "#a66d0c", label: "原型 · 暖金" },
  maintaining: { dark: "#9a98d4", light: "#595796", label: "维护中 · 暮紫" },
  paused: { dark: "#7d8ba3", light: "#647488", label: "已暂停 · 银灰" },
};

const ARCHIVED_PIGMENT = { dark: "#6b788e", light: "#7a8696", label: "已归档 · 银灰" };

const BLOCKED_PIGMENT = { dark: "#ff7b8d", light: "#c6384f", label: "阻塞/未提交 · 爱音绯" };

export const ORBIT_RADII: Record<OrbitTier, number> = {
  0: 0.25,
  1: 0.48,
  2: 0.71,
  3: 0.91,
};

export const ORBIT_NAMES: Record<OrbitTier, string> = {
  0: "优先",
  1: "7日",
  2: "30日",
  3: "沉寂",
};

export function matchesLegend(meta: StarOrbitMeta, filter: LegendFilter): boolean {
  if (!filter) return true;
  if (filter === "inner") return meta.tier === 0;
  if (filter === "blocked") return meta.stalled || meta.moonDirty || meta.moonError;
  if (filter === "local") return meta.hasMoon;
  if (filter === "private") return meta.isPrivate;
  if (filter === "unverified") return meta.hollow;
  return true;
}

function hashString(input: string): number {
  let h = 2166136261;
  for (let i = 0; i < input.length; i++) {
    h ^= input.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return Math.abs(h);
}

/**
 * Compute deterministic, 100% data-driven astronomical metadata for every repo:
 * - Orbit distance (tier 0..3): urgency & push recency (Focus/Blocked/Dirty -> 7d -> 30d -> Drifting)
 * - Color: MyGO!!!!! mineral stage pigment (Blocked/Dirty Rose overrides to guarantee attention)
 * - Size & solid/hollow: verified commit activity & health magnitude (unverified stays honest hollow ring)
 * - Moon: local Git working directory bound (pulsing rose = dirty, gold = ahead, pine = clean)
 * - Motion: active orbits smoothly, blocked stalls with subtle tremor, drifting nearly parked
 */
export function computeStarMap(
  projects: ProjectCardEx[],
  localMap: Map<number, LocalRepoStatus>,
): Map<number, StarOrbitMeta> {
  const now = Date.now();
  const dayMs = 86_400_000;

  const groupedByTier: Record<OrbitTier, ProjectCardEx[]> = { 0: [], 1: [], 2: [], 3: [] };
  const rawMeta = new Map<number, Omit<StarOrbitMeta, "baseAngle">>();

  // Group languages to give each tech stack a consistent celestial sector
  const langOrder = Array.from(new Set(projects.map((p) => (p.language || "未标注").toLowerCase()))).sort();

  for (const project of projects) {
    const local = localMap.get(project.id);
    const hasLocal = Boolean(project.localPath?.trim());
    const moonPending = Boolean(hasLocal && !local);
    const moonError = Boolean(hasLocal && local && (!local.exists || !local.isGit || local.error));
    const moonDirty = Boolean(hasLocal && local && local.exists && local.isGit && !local.error && local.dirty);
    const moonAhead = Boolean(
      hasLocal && local && local.exists && local.isGit && !local.error && (local.ahead > 0 || local.behind > 0),
    );
    const isBlocked = Boolean(project.blocked);
    const pushedTs = projectTimestamp(project.pushedAt);
    const ageDays = pushedTs !== null ? Math.max(0, (now - pushedTs) / dayMs) : 999;

    let tier: OrbitTier = 3;
    let tierReason = "超过 30 天未推送或归档";
    if (project.focus || isBlocked || moonDirty) {
      tier = 0;
      tierReason = isBlocked ? "阻塞项 · 内轨最高优先" : moonDirty ? "本地有未提交改动 · 内轨优先" : "今日聚焦 · 优先内轨";
    } else if (moonError) {
      tier = 0;
      tierReason = "本地目录异常 · 内轨待核查";
    } else if (!project.archived && project.stage !== "paused" && ageDays <= 7) {
      tier = 1;
      tierReason = "近 7 天有推送 · 活跃迭代轨";
    } else if (!project.archived && project.stage !== "paused" && ageDays <= 30) {
      tier = 2;
      tierReason = "近 30 天有更新 · 平稳维护轨";
    }

    const pigment =
      isBlocked || moonDirty
        ? BLOCKED_PIGMENT
        : project.archived
          ? ARCHIVED_PIGMENT
          : STAGE_PIGMENTS[project.stage] ?? STAGE_PIGMENTS.building;
    const commitsTotal = project.commitsQuality === "confirmed" ? project.activity.reduce((a, b) => a + b, 0) : 0;
    const score = project.healthQuality === "complete" ? healthScore(project) : null;
    const unverified = project.commitsQuality !== "confirmed" && score === null;

    // Magnitude scales honestly from verified activity/health
    const activityWeight = Math.min(1, Math.log2(commitsTotal + 1) / 6);
    const healthWeight = score !== null ? score / 100 : 0.3;
    const magnitude = unverified ? 4.2 : 4.6 + activityWeight * 2.6 + healthWeight * 1.4;

    const angularSpeed = isBlocked
      ? 0
      : tier === 0
        ? 0.16
        : tier === 1
          ? 0.12
          : tier === 2
            ? 0.055
            : 0.018;

    groupedByTier[tier].push(project);
    rawMeta.set(project.id, {
      tier,
      tierLabel: ORBIT_NAMES[tier],
      tierReason,
      colorDark: pigment.dark,
      colorLight: pigment.light,
      roleLabel: pigment.label,
      magnitude,
      hollow: unverified,
      isPrivate: Boolean(project.private),
      hasMoon: hasLocal,
      moonDirty,
      moonAhead,
      moonError,
      moonPending,
      stalled: isBlocked,
      remoteMissing: Boolean(project.remoteMissing),
      angularSpeed,
    });
  }

  const MERIDIAN_TOP = -Math.PI / 2;
  const MERIDIAN_KEEP_OUT: Record<OrbitTier, number> = {
    0: 0.44,
    1: 0.34,
    2: 0.3,
    3: 0.29,
  };
  const TIER_SLOT_BIAS: Record<OrbitTier, number> = {
    0: 0.28,
    1: 0.64,
    2: 0.38,
    3: 0.56,
  };
  const result = new Map<number, StarOrbitMeta>();
  ([0, 1, 2, 3] as OrbitTier[]).forEach((tier) => {
    const items = groupedByTier[tier];
    // Sort by primary language sector first so sibling stacks form readable constellations
    items.sort((a, b) => {
      const la = langOrder.indexOf((a.language || "未标注").toLowerCase());
      const lb = langOrder.indexOf((b.language || "未标注").toLowerCase());
      return la - lb || a.name.localeCompare(b.name, "zh-CN");
    });
    if (items.length === 0) return;
    // Keep initial star positions cleanly outside the 12 o'clock ring-label meridian
    const keepOut = MERIDIAN_KEEP_OUT[tier];
    const arcStart = MERIDIAN_TOP + keepOut;
    const usableSpan = Math.PI * 2 - keepOut * 2;
    const arcEnd = arcStart + usableSpan;
    const step = usableSpan / items.length;
    const slotBias = TIER_SLOT_BIAS[tier];
    items.forEach((p, idx) => {
      const jitter = ((hashString(p.fullName) % 100) / 100 - 0.5) * Math.min(0.18, step * 0.18);
      const rawAngle = arcStart + (idx + slotBias) * step + jitter;
      const baseAngle = Math.max(arcStart + 0.04, Math.min(arcEnd - 0.04, rawAngle));
      const base = rawMeta.get(p.id)!;
      result.set(p.id, {
        ...base,
        baseAngle,
      });
    });
  });

  return result;
}

export interface PlanetariumCallbacks {
  getProjects: () => ProjectCardEx[];
  getLocalMap: () => Map<number, LocalRepoStatus>;
  getSelectedId: () => number | null;
  getLegendFilter: () => LegendFilter;
  isSyncing: () => boolean;
  isDark: () => boolean;
  onSelect: (projectId: number) => void;
  onOpen: (projectId: number) => void;
}

export interface PlanetariumController {
  refreshData: () => void;
  triggerPulse: () => void;
  setExternalHover: (projectId: number | null) => void;
  dispose: () => void;
}

interface BgStar {
  nx: number;
  ny: number;
  r: number;
  phase: number;
}

interface RenderedStar {
  project: ProjectCardEx;
  meta: StarOrbitMeta;
  x: number;
  y: number;
  baseX: number;
  baseY: number;
  orbitR: number;
  color: string;
  radius: number;
  isSelected: boolean;
  isHovered: boolean;
  isFocusStar: boolean;
  dimmed: boolean;
  obstacleReach: number;
}

interface LabelRect {
  x1: number;
  y1: number;
  x2: number;
  y2: number;
}

function rectOverlapArea(a: LabelRect, b: LabelRect): number {
  const ox = Math.max(0, Math.min(a.x2, b.x2) - Math.max(a.x1, b.x1));
  if (ox <= 0) return 0;
  const oy = Math.max(0, Math.min(a.y2, b.y2) - Math.max(a.y1, b.y1));
  return ox * oy;
}

function rectTotalOverlap(rect: LabelRect, obstacles: LabelRect[]): number {
  let sum = 0;
  for (const box of obstacles) {
    sum += rectOverlapArea(rect, box);
  }
  return sum;
}

function outOfBoundsAmount(rect: LabelRect, width: number, height: number, pad: number): number {
  let excess = 0;
  if (rect.x1 < pad) excess += pad - rect.x1;
  if (rect.x2 > width - pad) excess += rect.x2 - (width - pad);
  if (rect.y1 < pad) excess += pad - rect.y1;
  if (rect.y2 > height - pad) excess += rect.y2 - (height - pad);
  return excess;
}

function fitLabelText(
  ctx: CanvasRenderingContext2D,
  rawName: string,
  maxWidthPx: number,
  maxChars = 26,
): { text: string; width: number } {
  const chars = Array.from(rawName);
  const capped = chars.length > maxChars ? `${chars.slice(0, maxChars - 1).join("")}…` : rawName;
  const fullW = ctx.measureText(capped).width;
  if (fullW <= maxWidthPx) return { text: capped, width: fullW };

  const base = chars.length > maxChars ? chars.slice(0, maxChars - 1) : chars;
  let lo = Math.min(4, base.length);
  let hi = base.length;
  let bestText = `${base.slice(0, lo).join("")}…`;
  let bestW = ctx.measureText(bestText).width;

  while (lo <= hi) {
    const mid = Math.floor((lo + hi) / 2);
    const candidate = `${base.slice(0, mid).join("")}…`;
    const w = ctx.measureText(candidate).width;
    if (w <= maxWidthPx) {
      bestText = candidate;
      bestW = w;
      lo = mid + 1;
    } else {
      hi = mid - 1;
    }
  }
  return { text: bestText, width: bestW };
}

export function mountPlanetarium(canvas: HTMLCanvasElement, cb: PlanetariumCallbacks): PlanetariumController {
  const ctx = canvas.getContext("2d");
  if (!ctx) {
    return { refreshData: () => {}, triggerPulse: () => {}, setExternalHover: () => {}, dispose: () => {} };
  }

  const motionPreference = window.matchMedia("(prefers-reduced-motion: reduce)");
  let disposed = false;
  let rafId = 0;
  let width = 560;
  let height = 390;
  let dpr = Math.min(window.devicePixelRatio || 1, 2);

  let starMap = computeStarMap(cb.getProjects(), cb.getLocalMap());
  const starAngles = new Map<number, number>();
  const starTiers = new Map<number, OrbitTier>();
  for (const [id, meta] of starMap) {
    starAngles.set(id, meta.baseAngle);
    starTiers.set(id, meta.tier);
  }
  type LabelSlot =
    | "outward"
    | "below"
    | "above"
    | "inward"
    | "outward-up"
    | "outward-down"
    | "outward-tight"
    | "below-tight"
    | "above-tight"
    | "inward-tight";
  const labelMemory = new Map<number, { slot: LabelSlot; changedAt: number; side: "left" | "right" }>();

  let hoveredId: number | null = null;
  let externalHoverId: number | null = null;
  let renderedStars: RenderedStar[] = [];

  let elapsed = 0;
  let lastFrame = performance.now();
  let lockX = 0;
  let lockY = 0;
  let lockReady = false;
  let pulseWave = 0; // 0..1 expanding wave on click or sync
  let pulseActive = false;

  const bgStars: BgStar[] = Array.from({ length: 76 }, (_, i) => ({
    nx: ((Math.sin(i * 12.9898) * 43758.5453) % 1 + 1) % 1,
    ny: ((Math.sin(i * 78.233) * 24634.6345) % 1 + 1) % 1,
    r: 0.55 + (i % 4) * 0.28,
    phase: i * 0.73,
  }));

  function resize(): void {
    const rect = canvas.getBoundingClientRect();
    if (rect.width < 40 || rect.height < 40) return;
    width = rect.width;
    height = rect.height;
    dpr = Math.min(window.devicePixelRatio || 1, 2);
    canvas.width = Math.round(width * dpr);
    canvas.height = Math.round(height * dpr);
    ctx!.setTransform(dpr, 0, 0, dpr, 0, 0);
  }

  const ro = typeof ResizeObserver !== "undefined" ? new ResizeObserver(() => resize()) : null;
  ro?.observe(canvas);
  resize();

  function findStarAt(px: number, py: number): RenderedStar | null {
    let best: RenderedStar | null = null;
    let bestDist = 20;
    for (const s of renderedStars) {
      const dist = Math.hypot(px - s.x, py - s.y);
      if (dist < bestDist) {
        bestDist = dist;
        best = s;
      }
    }
    return best;
  }

  function onPointerMove(ev: PointerEvent): void {
    const rect = canvas.getBoundingClientRect();
    const hit = findStarAt(ev.clientX - rect.left, ev.clientY - rect.top);
    const nextHover = hit ? hit.project.id : null;
    if (nextHover !== hoveredId) {
      hoveredId = nextHover;
      canvas.style.cursor = hit ? "pointer" : "crosshair";
    }
  }

  function onPointerLeave(): void {
    hoveredId = null;
    canvas.style.cursor = "crosshair";
  }

  function onClick(ev: MouseEvent): void {
    const rect = canvas.getBoundingClientRect();
    const hit = findStarAt(ev.clientX - rect.left, ev.clientY - rect.top);
    if (hit) {
      pulseWave = 0;
      pulseActive = true;
      cb.onSelect(hit.project.id);
    } else {
      pulseWave = 0;
      pulseActive = true;
    }
  }

  function onDoubleClick(ev: MouseEvent): void {
    const rect = canvas.getBoundingClientRect();
    const hit = findStarAt(ev.clientX - rect.left, ev.clientY - rect.top);
    if (hit) cb.onOpen(hit.project.id);
  }

  canvas.addEventListener("pointermove", onPointerMove);
  canvas.addEventListener("pointerleave", onPointerLeave);
  canvas.addEventListener("click", onClick);
  canvas.addEventListener("dblclick", onDoubleClick);

  function startLoop(): void {
    if (disposed || document.hidden || rafId !== 0) return;
    lastFrame = performance.now();
    rafId = requestAnimationFrame(drawFrame);
  }

  function stopLoop(): void {
    if (rafId !== 0) {
      cancelAnimationFrame(rafId);
      rafId = 0;
    }
  }

  function onVisibilityChange(): void {
    if (document.hidden) {
      stopLoop();
    } else {
      startLoop();
    }
  }

  document.addEventListener("visibilitychange", onVisibilityChange);

  function drawFrame(now: number): void {
    rafId = 0;
    if (disposed || document.hidden) return;
    const dt = Math.min(0.05, Math.max(0, (now - lastFrame) / 1000));
    lastFrame = now;
    const reducedMotion = motionPreference.matches;
    if (!reducedMotion) {
      elapsed += dt;
    }

    const dark = cb.isDark();
    const projects = cb.getProjects();
    const selectedId = cb.getSelectedId();
    const effectiveHoverId = hoveredId ?? externalHoverId;
    const legendFilter = cb.getLegendFilter();
    const syncing = cb.isSyncing();

    const cx = width * 0.5;
    const cy = height * 0.51;
    const maxR = Math.max(88, Math.min(width, height) * 0.43);

    const bgColor = dark ? "#0b0c10" : "#f5f5f7";

    // A diffuse reflection brings out the center of the dial.
    ctx!.clearRect(0, 0, width, height);
    const dialLight = ctx!.createRadialGradient(cx, cy, 0, cx, cy, maxR * 1.4);
    dialLight.addColorStop(0, dark ? "#191d2a" : "#ffffff");
    dialLight.addColorStop(1, bgColor);
    ctx!.fillStyle = dialLight;
    ctx!.fillRect(0, 0, width, height);

    // 2. Subtle ambient starfield (dark) or faint drafting dots (light)
    for (const s of bgStars) {
      const tw = reducedMotion ? 0.5 : 0.5 + 0.5 * Math.sin(elapsed * 1.15 + s.phase);
      ctx!.fillStyle = dark
        ? `rgba(218, 232, 250, ${(0.08 + tw * 0.16).toFixed(3)})`
        : `rgba(24, 52, 82, ${(0.05 + tw * 0.05).toFixed(3)})`;
      ctx!.fillRect(s.nx * width, s.ny * height, s.r, s.r);
    }

    // 3. Cartographic crosshairs & subtle degree ring
    const axisStroke = dark ? "rgba(186, 208, 242, 0.08)" : "rgba(16, 27, 43, 0.08)";
    ctx!.strokeStyle = axisStroke;
    ctx!.lineWidth = 1;
    ctx!.beginPath();
    ctx!.moveTo(cx - maxR - 20, cy);
    ctx!.lineTo(cx + maxR + 20, cy);
    ctx!.moveTo(cx, cy - maxR - 14);
    ctx!.lineTo(cx, cy + maxR + 14);
    ctx!.stroke();

    // Degree tick marks around outer circumference
    const tickR = maxR + 6;
    ctx!.strokeStyle = dark ? "rgba(186, 208, 242, 0.16)" : "rgba(16, 27, 43, 0.14)";
    for (let deg = 0; deg < 360; deg += 15) {
      const rad = (deg * Math.PI) / 180;
      const major = deg % 45 === 0;
      const len = major ? 6 : 3;
      ctx!.beginPath();
      ctx!.moveTo(cx + Math.cos(rad) * tickR, cy + Math.sin(rad) * tickR);
      ctx!.lineTo(cx + Math.cos(rad) * (tickR + len), cy + Math.sin(rad) * (tickR + len));
      ctx!.stroke();
    }

    // 4. Compute current positions of all repos before drawing ring labels so drifting stars fade passing labels
    renderedStars = [];
    for (const project of projects) {
      const meta = starMap.get(project.id);
      if (!meta) continue;
      const orbitR = maxR * ORBIT_RADII[meta.tier];
      const isSelected = project.id === selectedId;
      const isHovered = project.id === effectiveHoverId;
      const isFocused = isSelected || isHovered;
      let angle = starAngles.get(project.id);
      if (angle === undefined) {
        angle = meta.baseAngle;
      } else if (!reducedMotion) {
        angle += dt * meta.angularSpeed * (isFocused ? 0.18 : 1);
      }
      starAngles.set(project.id, angle);
      // Blocked projects stall with subtle horizontal tremor to communicate friction
      const tremorX = meta.stalled && !reducedMotion ? Math.sin(elapsed * 18 + project.id) * 1.15 : 0;
      const baseX = cx + Math.cos(angle) * orbitR;
      const baseY = cy + Math.sin(angle) * orbitR;
      const x = baseX + tremorX;
      const y = baseY;
      const color = dark ? meta.colorDark : meta.colorLight;
      const highlight = matchesLegend(meta, legendFilter);
      const dimmed = Boolean(legendFilter && !highlight);
      const radius = meta.magnitude * (isFocused ? 1.18 : 0.96);
      const isFocusStar = Boolean(project.focus);
      const bodyReach = Math.max(
        isFocusStar ? radius + 2.4 : radius,
        meta.isPrivate ? radius + 3.4 : 0,
        meta.stalled ? radius + 4.8 : 0,
        meta.remoteMissing ? radius + 7.2 : 0,
        meta.hasMoon ? radius + 9.2 : 0,
      );
      renderedStars.push({
        project,
        meta,
        x,
        y,
        baseX,
        baseY,
        orbitR,
        color,
        radius,
        isSelected,
        isHovered,
        isFocusStar,
        dimmed,
        obstacleReach: bodyReach + 5,
      });
    }

    // 5. Four meaningful concentric orbit rings with subtle Chinese labels
    const selectedMeta = selectedId !== null ? starMap.get(selectedId) : undefined;
    const reticleColor = dark ? "#e09858" : "#c45d31";
    const orbitFont = "10px 'JetBrains Mono', 'M PLUS 2', sans-serif";
    ctx!.font = orbitFont;
    const ringLabelBoxes: LabelRect[] = [];

    ([0, 1, 2, 3] as OrbitTier[]).forEach((tier) => {
      const r = maxR * ORBIT_RADII[tier];
      const highlightRing = legendFilter
        ? legendFilter === "inner" && tier === 0
        : Boolean(selectedMeta && selectedMeta.tier === tier);
      ctx!.beginPath();
      ctx!.arc(cx, cy, r, 0, Math.PI * 2);
      const track = ctx!.createLinearGradient(cx, cy - r, cx, cy + r);
      track.addColorStop(0, highlightRing ? `${reticleColor}7a` : dark ? "#c2d4f435" : "#4b5e782b");
      track.addColorStop(1, highlightRing ? `${reticleColor}2e` : dark ? "#c2d4f413" : "#4b5e7813");
      ctx!.strokeStyle = track;
      ctx!.lineWidth = highlightRing ? 1.2 : 1;
      if (tier === 3) ctx!.setLineDash([3, 5]);
      ctx!.stroke();
      ctx!.setLineDash([]);

      // Orbit ring label aligned cleanly along the 12 o'clock vertical meridian; gracefully fades when a star drifts near
      const labelText = ORBIT_NAMES[tier];
      const labelW = ctx!.measureText(labelText).width;
      const lx = cx;
      const lcy = cy - r;
      const ly = lcy + 3.5;
      ringLabelBoxes.push({
        x1: lx - labelW / 2 - 4,
        y1: lcy - 8,
        x2: lx + labelW / 2 + 4,
        y2: lcy + 7,
      });

      let minStarDist = Infinity;
      const spanHalf = labelW * 0.45;
      for (const s of renderedStars) {
        const nearestX = Math.max(lx - spanHalf, Math.min(lx + spanHalf, s.x));
        const d = Math.hypot(s.x - nearestX, s.y - lcy);
        if (d < minStarDist) minStarDist = d;
      }
      if (minStarDist < 28) return;

      ctx!.save();
      ctx!.textAlign = "center";
      ctx!.lineWidth = 4;
      ctx!.strokeStyle = bgColor;
      ctx!.strokeText(labelText, lx, ly);
      ctx!.fillStyle = highlightRing
        ? dark ? "#ebb07a" : "#8f401d"
        : dark ? "#a4b2c8" : "#4d5e72";
      ctx!.fillText(labelText, lx, ly);
      ctx!.restore();
      ctx!.textAlign = "left";
    });

    // 6. Radar sweep wave while syncing or after click pulse
    if (reducedMotion) {
      pulseActive = false;
      pulseWave = 0;
    } else if (syncing || pulseActive) {
      pulseWave += dt * (syncing ? 0.52 : 0.95);
      if (pulseWave >= 1) {
        pulseWave = 0;
        pulseActive = syncing;
      }
      const wr = maxR * pulseWave;
      const alpha = Math.max(0, (1 - pulseWave) * (syncing ? 0.42 : 0.32));
      ctx!.beginPath();
      ctx!.arc(cx, cy, wr, 0, Math.PI * 2);
      ctx!.strokeStyle = dark ? `rgba(110, 192, 232, ${alpha.toFixed(3)})` : `rgba(28, 108, 161, ${alpha.toFixed(3)})`;
      ctx!.lineWidth = 1.6;
      ctx!.stroke();
    }

    const activeStar =
      renderedStars.find((s) => s.project.id === effectiveHoverId) ??
      renderedStars.find((s) => s.project.id === selectedId) ??
      renderedStars[0] ??
      null;

    // 7. Center Polaris 4-point astrolabe anchor (echoes the Maisei Planetarium emblem)
    ctx!.save();
    ctx!.translate(cx, cy);
    ctx!.fillStyle = dark ? "rgba(238, 242, 250, 0.86)" : "rgba(16, 27, 43, 0.82)";
    ctx!.beginPath();
    ctx!.moveTo(0, -6.5);
    ctx!.lineTo(1.5, -1.5);
    ctx!.lineTo(6.5, 0);
    ctx!.lineTo(1.5, 1.5);
    ctx!.lineTo(0, 6.5);
    ctx!.lineTo(-1.5, 1.5);
    ctx!.lineTo(-6.5, 0);
    ctx!.lineTo(-1.5, -1.5);
    ctx!.closePath();
    ctx!.fill();
    ctx!.fillStyle = bgColor;
    ctx!.beginPath();
    ctx!.arc(0, 0, 1.15, 0, Math.PI * 2);
    ctx!.fill();
    ctx!.restore();

    // 8. Draw stars & local-Git orbiting moons
    const dimmedAlpha = dark ? 0.28 : 0.42;
    for (const s of renderedStars) {
      const { isSelected, isHovered, dimmed, radius, isFocusStar } = s;
      const starAlpha = dimmed ? dimmedAlpha : s.meta.remoteMissing ? 0.66 : 1;

      ctx!.save();
      ctx!.globalAlpha = starAlpha;

      if (isSelected || isHovered) {
        const g = ctx!.createRadialGradient(s.x, s.y, 1, s.x, s.y, radius * 3.4);
        g.addColorStop(0, `${s.color}${dark ? "55" : "2c"}`);
        g.addColorStop(1, `${s.color}00`);
        ctx!.fillStyle = g;
        ctx!.beginPath();
        ctx!.arc(s.x, s.y, radius * 3.4, 0, Math.PI * 2);
        ctx!.fill();
      }

      if (s.meta.isPrivate) {
        ctx!.strokeStyle = dark ? "rgba(154, 152, 212, 0.8)" : "rgba(89, 87, 150, 0.72)";
        ctx!.lineWidth = 1.15;
        ctx!.beginPath();
        ctx!.arc(s.x, s.y, radius + 3.0, 0, Math.PI * 2);
        ctx!.stroke();
      }

      // Blocked warning ring
      if (s.meta.stalled) {
        ctx!.strokeStyle = dark ? "rgba(255, 123, 141, 0.65)" : "rgba(198, 56, 79, 0.65)";
        ctx!.lineWidth = 1.1;
        ctx!.setLineDash([2.5, 2.2]);
        ctx!.beginPath();
        ctx!.arc(s.x, s.y, radius + 4.8, 0, Math.PI * 2);
        ctx!.stroke();
        ctx!.setLineDash([]);
      }

      // A repository missing from the remote list keeps a subtle dashed
      // warning ring and dimmed body instead of disappearing from the sky.
      if (s.meta.remoteMissing) {
        ctx!.strokeStyle = dark ? "rgba(232, 188, 98, 0.6)" : "rgba(166, 109, 12, 0.55)";
        ctx!.lineWidth = 1;
        ctx!.setLineDash([1.6, 3.2]);
        ctx!.beginPath();
        ctx!.arc(s.x, s.y, radius + 6.4, 0, Math.PI * 2);
        ctx!.stroke();
        ctx!.setLineDash([]);
      }

      let verifiedCore: CanvasGradient | undefined;
      if (!s.meta.hollow) {
        const reach = isFocusStar ? radius + 2.4 : radius;
        verifiedCore = ctx!.createRadialGradient(s.x - reach * 0.24, s.y - reach * 0.28, 0, s.x, s.y, reach);
        verifiedCore.addColorStop(0, dark || isSelected ? "#ffffff" : "#dce6f4");
        verifiedCore.addColorStop(0.58, s.color);
        verifiedCore.addColorStop(1, s.color);
      }

      // Star body:
      // - Focused: sculpted 4-point Polaris diamond
      // - Unverified: calibrated observatory reticle ring + central pinpoint + subtle cardinal ticks
      // - Verified: luminous mineral sphere
      if (isFocusStar) {
        const sr = radius + 2.4;
        const ir = radius * 0.42;
        ctx!.beginPath();
        ctx!.moveTo(s.x, s.y - sr);
        ctx!.lineTo(s.x + ir, s.y - ir);
        ctx!.lineTo(s.x + sr, s.y);
        ctx!.lineTo(s.x + ir, s.y + ir);
        ctx!.lineTo(s.x, s.y + sr);
        ctx!.lineTo(s.x - ir, s.y + ir);
        ctx!.lineTo(s.x - sr, s.y);
        ctx!.lineTo(s.x - ir, s.y - ir);
        ctx!.closePath();
        if (s.meta.hollow) {
          ctx!.fillStyle = bgColor;
          ctx!.fill();
          ctx!.strokeStyle = isSelected ? (dark ? "#eef2fa" : "#101b2b") : s.color;
          ctx!.lineWidth = 1.45;
          ctx!.stroke();
          ctx!.fillStyle = s.color;
          ctx!.beginPath();
          ctx!.arc(s.x, s.y, 1.3, 0, Math.PI * 2);
          ctx!.fill();
        } else {
          ctx!.fillStyle = verifiedCore ?? s.color;
          ctx!.fill();
          ctx!.fillStyle = bgColor;
          ctx!.beginPath();
          ctx!.arc(s.x, s.y, 1.2, 0, Math.PI * 2);
          ctx!.fill();
        }
      } else if (s.meta.hollow) {
        ctx!.fillStyle = bgColor;
        ctx!.beginPath();
        ctx!.arc(s.x, s.y, radius, 0, Math.PI * 2);
        ctx!.fill();
        ctx!.strokeStyle = isSelected ? (dark ? "#eef2fa" : "#101b2b") : s.color;
        ctx!.lineWidth = 1.45;
        ctx!.beginPath();
        ctx!.arc(s.x, s.y, radius, 0, Math.PI * 2);
        ctx!.stroke();
        // Central calibrated pinpoint so hollow survey markers read as precision astronomy marks
        ctx!.fillStyle = isSelected ? (dark ? "#eef2fa" : "#101b2b") : s.color;
        ctx!.beginPath();
        ctx!.arc(s.x, s.y, 1.2, 0, Math.PI * 2);
        ctx!.fill();
        // Micro cardinal hairlines
        ctx!.strokeStyle = s.color;
        ctx!.globalAlpha = starAlpha * 0.45;
        ctx!.lineWidth = 0.9;
        ctx!.beginPath();
        ctx!.moveTo(s.x, s.y - radius - 2.4);
        ctx!.lineTo(s.x, s.y - radius - 0.6);
        ctx!.moveTo(s.x, s.y + radius + 0.6);
        ctx!.lineTo(s.x, s.y + radius + 2.4);
        ctx!.moveTo(s.x - radius - 2.4, s.y);
        ctx!.lineTo(s.x - radius - 0.6, s.y);
        ctx!.moveTo(s.x + radius + 0.6, s.y);
        ctx!.lineTo(s.x + radius + 2.4, s.y);
        ctx!.stroke();
        ctx!.globalAlpha = starAlpha;
      } else {
        ctx!.fillStyle = verifiedCore ?? s.color;
        ctx!.beginPath();
        ctx!.arc(s.x, s.y, radius, 0, Math.PI * 2);
        ctx!.fill();
        if (isSelected && dark) {
          ctx!.strokeStyle = s.color;
          ctx!.lineWidth = 1.6;
          ctx!.stroke();
        }
      }

      // Orbiting Moon = Local Git Directory Bound
      if (s.meta.hasMoon) {
        const moonOrbit = radius + 6.5;
        const moonAngle =
          elapsed * (s.meta.moonDirty ? 2.4 : s.meta.moonError ? 0.65 : 1.15) + s.project.id * 1.3;
        const mx = s.x + Math.cos(moonAngle) * moonOrbit;
        const my = s.y + Math.sin(moonAngle) * moonOrbit;
        if (s.meta.moonError) {
          const warnStroke = dark ? "#ff7b8d" : "#c6384f";
          ctx!.fillStyle = bgColor;
          ctx!.beginPath();
          ctx!.arc(mx, my, 2.5, 0, Math.PI * 2);
          ctx!.fill();
          ctx!.strokeStyle = warnStroke;
          ctx!.lineWidth = 1.4;
          ctx!.beginPath();
          ctx!.arc(mx, my, 2.5, 0, Math.PI * 2);
          ctx!.stroke();
        } else {
          const moonColor = s.meta.moonPending
            ? dark
              ? "#7b8da8"
              : "#5c7085"
            : s.meta.moonDirty
              ? dark
                ? "#ff7b8d"
                : "#c6384f"
              : s.meta.moonAhead
                ? dark
                  ? "#e8bc62"
                  : "#a66d0c"
                : dark
                  ? "#6ed48a"
                  : "#1e7a45";
          ctx!.fillStyle = moonColor;
          ctx!.beginPath();
          ctx!.arc(mx, my, s.meta.moonDirty ? 2.6 : 2.1, 0, Math.PI * 2);
          ctx!.fill();
          if (s.meta.moonDirty && !reducedMotion) {
            const halo = 4 + Math.sin(elapsed * 5) * 1.8;
            ctx!.strokeStyle = moonColor;
            ctx!.globalAlpha = starAlpha * 0.45;
            ctx!.lineWidth = 1;
            ctx!.beginPath();
            ctx!.arc(mx, my, halo, 0, Math.PI * 2);
            ctx!.stroke();
            ctx!.globalAlpha = starAlpha;
          }
        }
      }

      ctx!.restore();
    }

    // 10. Damped rotating telescope reticle locking onto the selected/hovered star
    if (activeStar) {
      if (!lockReady || reducedMotion) {
        lockX = activeStar.x;
        lockY = activeStar.y;
        lockReady = true;
      } else {
        const ease = 1 - Math.exp(-15 * dt);
        lockX += (activeStar.x - lockX) * ease;
        lockY += (activeStar.y - lockY) * ease;
      }
      const reticleR = activeStar.meta.magnitude + 11;
      ctx!.save();
      if (activeStar.dimmed) ctx!.globalAlpha = 0.55;
      ctx!.translate(lockX, lockY);
      ctx!.rotate(reducedMotion ? 0.35 : 0.35 + elapsed * 0.22);
      ctx!.strokeStyle = `${reticleColor}27`;
      ctx!.lineWidth = 1;
      ctx!.beginPath();
      ctx!.arc(0, 0, reticleR, 0, Math.PI * 2);
      ctx!.stroke();
      ctx!.lineCap = "round";
      ctx!.strokeStyle = reticleColor;
      ctx!.lineWidth = 1.45;
      ctx!.beginPath();
      ctx!.arc(0, 0, reticleR, 0.22, 1.35);
      ctx!.stroke();
      ctx!.beginPath();
      ctx!.arc(0, 0, reticleR, Math.PI + 0.22, Math.PI + 1.35);
      ctx!.stroke();
      // Tiny outer crosshair ticks
      ctx!.lineWidth = 1;
      for (let i = 0; i < 4; i++) {
        const a = (i * Math.PI) / 2;
        ctx!.beginPath();
        ctx!.moveTo(Math.cos(a) * (reticleR + 2), Math.sin(a) * (reticleR + 2));
        ctx!.lineTo(Math.cos(a) * (reticleR + 6), Math.sin(a) * (reticleR + 6));
        ctx!.stroke();
      }
      ctx!.restore();
    }

    // 11. Dedicated zero-collision star name label pass (with per-star slot hysteresis to prevent flicker)
    const placedBoxes: LabelRect[] = [
      // Center Polaris emblem box
      { x1: cx - 13, y1: cy - 13, x2: cx + 13, y2: cy + 13 },
      // Orbit ring label boxes along 12 o'clock meridian
      ...ringLabelBoxes,
      // Every star body + moon bounding box using calm base coordinates (unaffected by tremorX)
      ...renderedStars.map((s) => ({
        x1: s.baseX - s.obstacleReach,
        y1: s.baseY - s.obstacleReach,
        x2: s.baseX + s.obstacleReach,
        y2: s.baseY + s.obstacleReach,
      })),
    ];

    const labelStars = renderedStars
      .filter((s) => s.isSelected || s.isHovered || s.meta.tier === 0 || projects.length <= 10)
      .sort((a, b) => {
        if (a.isSelected !== b.isSelected) return a.isSelected ? -1 : 1;
        if (a.isHovered !== b.isHovered) return a.isHovered ? -1 : 1;
        if (a.meta.tier !== b.meta.tier) return a.meta.tier - b.meta.tier;
        if (a.isFocusStar !== b.isFocusStar) return a.isFocusStar ? -1 : 1;
        return a.project.id - b.project.id;
      });

    const canvasPad = 8;
    type LabelAlign = "left" | "right" | "center";
    interface LabelCandidate {
      slot: LabelSlot;
      tx: number;
      ty: number;
      align: LabelAlign;
      text: string;
      rect: LabelRect;
      overlap: number;
      oob: number;
      score: number;
    }

    for (const s of labelStars) {
      const emphasized = s.isSelected || s.isHovered;
      const labelH = emphasized ? 14 : 13;
      ctx!.font = emphasized
        ? "600 11.5px 'M PLUS 2', 'Microsoft YaHei UI', sans-serif"
        : "10.5px 'M PLUS 2', 'Microsoft YaHei UI', sans-serif";

      const prevMem = labelMemory.get(s.project.id);
      let side: "left" | "right";
      if (prevMem) {
        side = prevMem.side === "left" ? (s.baseX > cx + 22 ? "right" : "left") : s.baseX < cx - 22 ? "left" : "right";
      } else {
        side = s.baseX < cx - 8 ? "left" : "right";
      }
      const onLeftHalf = side === "left";
      const hOffset = Math.max(s.radius + 10, s.obstacleReach + 2);
      const vBelow = Math.max(s.radius + 14, s.obstacleReach + labelH - 1);
      const vAbove = Math.max(s.radius + 8, s.obstacleReach + 4);

      const makeCandidate = (
        slot: LabelSlot,
        priorityIdx: number,
        align: LabelAlign,
        baseTx: number,
        ty: number,
        shrinkToFit = false,
      ): LabelCandidate => {
        const availableSideWidth =
          align === "left"
            ? width - canvasPad - baseTx
            : align === "right"
              ? baseTx - canvasPad
              : Math.min(185, width - canvasPad * 2);
        const maxWidth = shrinkToFit
          ? Math.min(185, Math.max(56, availableSideWidth))
          : Math.min(185, Math.max(108, availableSideWidth));
        const fitted = fitLabelText(ctx!, s.project.name, maxWidth, 26);
        let tx = baseTx;
        if (align === "center") {
          const halfW = fitted.width / 2;
          tx = Math.max(canvasPad + halfW, Math.min(width - canvasPad - halfW, baseTx));
        }
        const x1 =
          align === "left" ? tx - 2 : align === "right" ? tx - fitted.width - 2 : tx - fitted.width / 2 - 2;
        const x2 =
          align === "left" ? tx + fitted.width + 2 : align === "right" ? tx + 2 : tx + fitted.width / 2 + 2;
        const rect: LabelRect = {
          x1,
          y1: ty - labelH + 1,
          x2,
          y2: ty + 4,
        };
        const overlap = rectTotalOverlap(rect, placedBoxes);
        const oob = outOfBoundsAmount(rect, width, height, canvasPad);
        const score = oob * 10000 + overlap + priorityIdx * 0.5;
        return { slot, tx, ty, align, text: fitted.text, rect, overlap, oob, score };
      };

      const outwardAlign: LabelAlign = onLeftHalf ? "right" : "left";
      const outwardTx = onLeftHalf ? s.baseX - hOffset : s.baseX + hOffset;
      const inwardAlign: LabelAlign = onLeftHalf ? "left" : "right";
      const inwardTx = onLeftHalf ? s.baseX + hOffset : s.baseX - hOffset;

      const candidates: LabelCandidate[] = [
        makeCandidate("outward", 0, outwardAlign, outwardTx, s.baseY + 4),
        makeCandidate("below", 1, "center", s.baseX, s.baseY + vBelow),
        makeCandidate("above", 2, "center", s.baseX, s.baseY - vAbove),
        makeCandidate("inward", 3, inwardAlign, inwardTx, s.baseY + 4),
        makeCandidate("outward-up", 4, outwardAlign, outwardTx, s.baseY + 4 - 11),
        makeCandidate("outward-down", 5, outwardAlign, outwardTx, s.baseY + 4 + 11),
      ];
      const tightCandidates: LabelCandidate[] = [
        makeCandidate("outward-tight", 6, outwardAlign, outwardTx, s.baseY + 4, true),
        makeCandidate("below-tight", 7, "center", s.baseX, s.baseY + vBelow, true),
        makeCandidate("above-tight", 8, "center", s.baseX, s.baseY - vAbove, true),
        makeCandidate("inward-tight", 9, inwardAlign, inwardTx, s.baseY + 4, true),
      ];
      const allCandidates = [...candidates, ...tightCandidates];

      let best =
        candidates.find((c) => c.oob === 0 && c.overlap === 0) ??
        tightCandidates.find((c) => c.oob === 0 && c.overlap === 0) ??
        allCandidates.reduce((acc, cur) => (cur.score < acc.score ? cur : acc), allCandidates[0]!);

      let chosen = best;
      if (prevMem) {
        const sticky = allCandidates.find((c) => c.slot === prevMem.slot);
        if (sticky) {
          const heldMs = now - prevMem.changedAt;
          const stillClean = sticky.oob === 0 && sticky.overlap <= 28;
          const withinCooldown = heldMs < 750 && sticky.oob === 0 && sticky.overlap <= 120;
          const marginalGain = best.score + 56 >= sticky.score;
          if (stillClean || withinCooldown || marginalGain) {
            chosen = sticky;
          }
        }
      }

      if (!prevMem || prevMem.slot !== chosen.slot) {
        labelMemory.set(s.project.id, { slot: chosen.slot, changedAt: now, side });
      } else if (prevMem.side !== side) {
        prevMem.side = side;
      }

      placedBoxes.push(chosen.rect);

      ctx!.save();
      ctx!.textAlign = chosen.align;
      ctx!.lineWidth = 4;
      ctx!.strokeStyle = bgColor;
      ctx!.strokeText(chosen.text, chosen.tx, chosen.ty);
      ctx!.fillStyle = emphasized
        ? dark
          ? "#eef2fa"
          : "#101b2b"
        : dark
          ? (s.dimmed || s.meta.remoteMissing ? "#a4b2c8" : "#b6c8e0")
          : (s.dimmed || s.meta.remoteMissing ? "#4d5e72" : "#25384e");
      ctx!.fillText(chosen.text, chosen.tx, chosen.ty);
      ctx!.restore();
      ctx!.textAlign = "left";
    }

    if (!disposed && !document.hidden) {
      rafId = requestAnimationFrame(drawFrame);
    }
  }

  startLoop();

  return {
    refreshData() {
      starMap = computeStarMap(cb.getProjects(), cb.getLocalMap());
      for (const id of Array.from(starAngles.keys())) {
        if (!starMap.has(id)) {
          starAngles.delete(id);
          starTiers.delete(id);
          labelMemory.delete(id);
        }
      }
      for (const [id, meta] of starMap) {
        if (!starAngles.has(id) || starTiers.get(id) !== meta.tier) {
          starAngles.set(id, meta.baseAngle);
          starTiers.set(id, meta.tier);
          labelMemory.delete(id);
        }
      }
    },
    triggerPulse() {
      pulseWave = 0;
      pulseActive = true;
    },
    setExternalHover(projectId: number | null) {
      externalHoverId = projectId;
    },
    dispose() {
      disposed = true;
      stopLoop();
      document.removeEventListener("visibilitychange", onVisibilityChange);
      ro?.disconnect();
      canvas.removeEventListener("pointermove", onPointerMove);
      canvas.removeEventListener("pointerleave", onPointerLeave);
      canvas.removeEventListener("click", onClick);
      canvas.removeEventListener("dblclick", onDoubleClick);
    },
  };
}

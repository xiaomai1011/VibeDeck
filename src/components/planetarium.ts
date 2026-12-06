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

interface MineralTones {
  hi: string;
  mid: string;
  lo: string;
}

interface StarPigment {
  dark: MineralTones;
  light: MineralTones;
  label: string;
}

interface RenderableStarOrbitMeta extends StarOrbitMeta {
  tones: Pick<StarPigment, "dark" | "light">;
}

const STAGE_PIGMENTS: Record<Stage, StarPigment> = {
  building: {
    dark: { hi: "#9ad6f5", mid: "#6ec0e8", lo: "#3c8db8" },
    light: { hi: "#3b8ec4", mid: "#1c6ca1", lo: "#134d75" },
    label: "开发中 · 碧天青",
  },
  released: {
    dark: { hi: "#9be6b0", mid: "#6ed48a", lo: "#389c56" },
    light: { hi: "#349c60", mid: "#1e7a45", lo: "#135730" },
    label: "已发布 · 松绿",
  },
  idea: {
    dark: { hi: "#f5d388", mid: "#e8bc62", lo: "#b5882d" },
    light: { hi: "#c98b1e", mid: "#a66d0c", lo: "#784c06" },
    label: "构想 · 暖金",
  },
  prototype: {
    dark: { hi: "#f5d388", mid: "#e8bc62", lo: "#b5882d" },
    light: { hi: "#c98b1e", mid: "#a66d0c", lo: "#784c06" },
    label: "原型 · 暖金",
  },
  maintaining: {
    dark: { hi: "#bcbaf0", mid: "#9a98d4", lo: "#6664a1" },
    light: { hi: "#7876b8", mid: "#595796", lo: "#3f3d70" },
    label: "维护中 · 暮紫",
  },
  paused: {
    dark: { hi: "#9fb0c9", mid: "#7d8ba3", lo: "#556278" },
    light: { hi: "#8293a8", mid: "#647488", lo: "#495666" },
    label: "已暂停 · 银灰",
  },
};

const ARCHIVED_PIGMENT: StarPigment = {
  dark: { hi: "#8b98ad", mid: "#6b788e", lo: "#4b5669" },
  light: { hi: "#96a2b2", mid: "#7a8696", lo: "#5c6675" },
  label: "已归档 · 银灰",
};

const BLOCKED_PIGMENT: StarPigment = {
  dark: { hi: "#ffa4b1", mid: "#ff7b8d", lo: "#c9485b" },
  light: { hi: "#e0556c", mid: "#c6384f", lo: "#962438" },
  label: "阻塞/未提交 · 爱音绯",
};

const FROSTED_HALO_SCALE = 1.26;
const PRIVATE_RING_OFFSET = 3.6;
const STALLED_RING_OFFSET = 5.2;
const REMOTE_MISSING_RING_OFFSET = 6.8;
const MOON_ORBIT_OFFSET = 6.8;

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

const ORBIT_SPEEDS: Record<OrbitTier, number> = {
  0: 0.18,
  1: 0.12,
  2: -0.075,
  3: -0.042,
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

function shortestAngle(delta: number): number {
  const turn = Math.PI * 2;
  const wrapped = delta % turn;
  if (wrapped > Math.PI) return wrapped - turn;
  if (wrapped < -Math.PI) return wrapped + turn;
  return wrapped;
}

/**
 * Compute deterministic, 100% data-driven astronomical metadata for every repo:
 * - Orbit distance (tier 0..3): urgency & push recency (Focus/Blocked/Dirty -> 7d -> 30d -> Drifting)
 * - Color: MyGO!!!!! mineral stage pigment (Blocked/Dirty Rose overrides to guarantee attention)
 * - Size & solid/hollow: verified commit activity & health magnitude (unverified stays honest hollow ring)
 * - Moon: local Git working directory bound (pulsing rose = dirty, gold = ahead, pine = clean)
 * - Motion: inner tiers orbit clockwise, outer tiers counterclockwise, blocked stars stall
 */
export function computeStarMap(
  projects: ProjectCardEx[],
  localMap: Map<number, LocalRepoStatus>,
): Map<number, StarOrbitMeta> {
  return computeStarMapWithTones(projects, localMap);
}

function computeStarMapWithTones(
  projects: ProjectCardEx[],
  localMap: Map<number, LocalRepoStatus>,
): Map<number, RenderableStarOrbitMeta> {
  const now = Date.now();
  const dayMs = 86_400_000;

  const groupedByTier: Record<OrbitTier, ProjectCardEx[]> = { 0: [], 1: [], 2: [], 3: [] };
  const rawMeta = new Map<number, Omit<RenderableStarOrbitMeta, "baseAngle">>();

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

    const angularSpeed = isBlocked ? 0 : ORBIT_SPEEDS[tier];

    groupedByTier[tier].push(project);
    rawMeta.set(project.id, {
      tier,
      tierLabel: ORBIT_NAMES[tier],
      tierReason,
      colorDark: pigment.dark.mid,
      colorLight: pigment.light.mid,
      tones: pigment,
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
  const result = new Map<number, RenderableStarOrbitMeta>();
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
  brightness: number;
}

interface RenderedStar {
  project: ProjectCardEx;
  meta: RenderableStarOrbitMeta;
  x: number;
  y: number;
  baseX: number;
  baseY: number;
  orbitR: number;
  worldAngle: number;
  color: string;
  radius: number;
  isSelected: boolean;
  isHovered: boolean;
  isFocusStar: boolean;
  dimmed: boolean;
  starAlpha: number;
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

function tracePolaris(ctx: CanvasRenderingContext2D, x: number, y: number, outer: number, inner: number): void {
  ctx.beginPath();
  ctx.moveTo(x, y - outer);
  ctx.lineTo(x + inner, y - inner);
  ctx.lineTo(x + outer, y);
  ctx.lineTo(x + inner, y + inner);
  ctx.lineTo(x, y + outer);
  ctx.lineTo(x - inner, y + inner);
  ctx.lineTo(x - outer, y);
  ctx.lineTo(x - inner, y - inner);
  ctx.closePath();
}

function paintFrostedStar(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  radius: number,
  isFocusStar: boolean,
  { hi, mid, lo }: MineralTones,
  dark: boolean,
  selectedInDark: boolean,
  bgColor: string,
): void {
  const alpha = ctx.globalAlpha;
  if (isFocusStar) {
    const reach = radius + 2.4;
    tracePolaris(ctx, x, y, reach, radius * 0.42);
    const frost = ctx.createRadialGradient(x, y, reach * 0.12, x, y, reach);
    frost.addColorStop(0, lo);
    frost.addColorStop(0.72, mid);
    frost.addColorStop(1, hi);
    ctx.fillStyle = frost;
    ctx.globalAlpha = alpha * 0.94;
    ctx.fill();
    ctx.globalAlpha = alpha;
    ctx.strokeStyle = hi;
    ctx.lineWidth = 0.95;
    ctx.lineJoin = "round";
    ctx.stroke();
    ctx.fillStyle = bgColor;
    ctx.beginPath();
    ctx.arc(x, y, 1.15, 0, Math.PI * 2);
    ctx.fill();
    return;
  }

  ctx.fillStyle = mid;
  ctx.globalAlpha = alpha * (dark ? 0.18 : 0.15);
  ctx.beginPath();
  ctx.arc(x, y, radius * FROSTED_HALO_SCALE, 0, Math.PI * 2);
  ctx.fill();

  const frost = ctx.createRadialGradient(x, y, radius * 0.1, x, y, radius);
  frost.addColorStop(0, lo);
  frost.addColorStop(0.75, mid);
  frost.addColorStop(1, hi);
  ctx.fillStyle = frost;
  ctx.globalAlpha = alpha;
  ctx.beginPath();
  ctx.arc(x, y, radius, 0, Math.PI * 2);
  ctx.fill();
  ctx.strokeStyle = hi;
  ctx.globalAlpha = alpha * 0.65;
  ctx.lineWidth = 0.85;
  ctx.stroke();
  if (selectedInDark) {
    ctx.globalAlpha = alpha * 0.42;
    ctx.lineWidth = 1.25;
    ctx.beginPath();
    ctx.arc(x, y, radius + 1.5, 0, Math.PI * 2);
    ctx.stroke();
  }
  ctx.globalAlpha = alpha;
}

const LABEL_SLOTS = [
  "outward",
  "below",
  "above",
  "inward",
  "outward-up",
  "outward-down",
  "outward-tight",
  "below-tight",
  "above-tight",
  "inward-tight",
] as const;
type LabelSlot = (typeof LABEL_SLOTS)[number];

export function mountPlanetarium(canvas: HTMLCanvasElement, cb: PlanetariumCallbacks): PlanetariumController {
  const ctx = canvas.getContext("2d", { alpha: false }) ?? canvas.getContext("2d");
  if (!ctx) {
    return { refreshData: () => {}, triggerPulse: () => {}, setExternalHover: () => {}, dispose: () => {} };
  }

  const motionPreference = window.matchMedia("(prefers-reduced-motion: reduce)");
  const previousCursor = canvas.style.cursor;
  const previousTouchAction = canvas.style.touchAction;
  canvas.style.cursor = "grab";
  canvas.style.touchAction = "pinch-zoom";
  let disposed = false;
  let rafId = 0;
  let width = 560;
  let height = 390;
  let dpr = Math.min(window.devicePixelRatio || 1, 2);
  let backdropCanvas: HTMLCanvasElement | null = null;
  let backdropKey = "";
  const starSpriteCache = new Map<string, { canvas: HTMLCanvasElement; size: number }>();
  const measureCache = new Map<string, number>();
  const fitCache = new Map<string, { text: string; width: number }>();
  let currentFont = "";

  let starMap = computeStarMapWithTones(cb.getProjects(), cb.getLocalMap());
  const starAngles = new Map<number, number>();
  const moonAngles = new Map<number, number>();
  const starTiers = new Map<number, OrbitTier>();
  for (const [id, meta] of starMap) {
    starAngles.set(id, meta.baseAngle);
    starTiers.set(id, meta.tier);
  }
  const labelMemory = new Map<number, { slot: LabelSlot; changedAt: number; side: "left" | "right" }>();

  let hoveredId: number | null = null;
  let externalHoverId: number | null = null;
  let canvasHovered = false;
  let renderedStars: RenderedStar[] = [];

  let speedMul = 1;
  let dialOffset = 0;
  let targetDialOffset: number | null = null;
  let snapProjectId: number | null = null;
  let dialVel = 0;
  let prevSelectedId = cb.getSelectedId();

  let pointerId: number | null = null;
  let downX = 0;
  let downY = 0;
  let lastPointerAngle = 0;
  let lastPointerTime = 0;
  let dragging = false;
  let suppressNextClick = false;
  let clickResetTimer = 0;
  let lastClickStarId: number | null = null;
  let doubleClickStarId: number | null = null;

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
    brightness: 0.5 + 0.5 * Math.sin(i * 0.73),
  }));

  function setFont(font: string): void {
    if (currentFont === font) return;
    ctx!.font = font;
    currentFont = font;
  }

  function measureWidth(font: string, text: string): number {
    const key = `${font}|${text}`;
    const cached = measureCache.get(key);
    if (cached !== undefined) return cached;

    setFont(font);
    const measured = ctx!.measureText(text).width;
    if (measureCache.size >= 1000) measureCache.clear();
    measureCache.set(key, measured);
    return measured;
  }

  function fitLabelText(font: string, rawName: string, maxWidthPx: number, maxChars = 26): { text: string; width: number } {
    const widthBucket = Math.floor(maxWidthPx);
    const key = `${font}|${rawName}|${widthBucket}|${maxChars}`;
    const cached = fitCache.get(key);
    if (cached) return cached;

    // Reuse a fit only when every width in this pixel bucket takes the same fitting path.
    let stableFit = true;
    const fits = (measured: number): boolean => {
      if (measured > widthBucket && measured < widthBucket + 1) stableFit = false;
      return measured <= maxWidthPx;
    };

    const chars = Array.from(rawName);
    const base = chars.length > maxChars ? chars.slice(0, maxChars - 1) : chars;
    let text = base === chars ? rawName : `${base.join("")}…`;
    let measured = measureWidth(font, text);
    if (!fits(measured)) {
      let lo = Math.min(4, base.length);
      let hi = base.length;
      text = `${base.slice(0, lo).join("")}…`;
      measured = measureWidth(font, text);
      while (lo <= hi) {
        const mid = Math.floor((lo + hi) / 2);
        const candidate = `${base.slice(0, mid).join("")}…`;
        const candidateWidth = measureWidth(font, candidate);
        if (fits(candidateWidth)) {
          text = candidate;
          measured = candidateWidth;
          lo = mid + 1;
        } else {
          hi = mid - 1;
        }
      }
    }

    const fitted = { text, width: measured };
    if (stableFit) {
      if (fitCache.size >= 1000) fitCache.clear();
      fitCache.set(key, fitted);
    }
    return fitted;
  }

  function clearTextCaches(): void {
    measureCache.clear();
    fitCache.clear();
  }

  // Web fonts can replace the fallback faces after the first frames have already measured text.
  document.fonts?.addEventListener("loadingdone", clearTextCaches);

  function getStarSprite(s: RenderedStar, dark: boolean, bgColor: string) {
    const { isFocusStar, isSelected, radius } = s;
    const tones = dark ? s.meta.tones.dark : s.meta.tones.light;
    const selectedInDark = isSelected && dark;
    const radiusBucket = Math.round(radius * 2);
    const key = `${dark ? 1 : 0}|${tones.mid}|${isFocusStar ? 1 : 0}|${radiusBucket}|${selectedInDark ? 1 : 0}|${bgColor}`;
    const cached = starSpriteCache.get(key);
    if (cached) return cached;

    const spriteRadius = radiusBucket / 2;
    const reach = isFocusStar ? spriteRadius + 2.4 : Math.max(spriteRadius * FROSTED_HALO_SCALE, spriteRadius + 1.5);
    const pixels = Math.ceil((reach + 2) * dpr) * 2;
    const size = pixels / dpr;
    const spriteCanvas = document.createElement("canvas");
    spriteCanvas.width = pixels;
    spriteCanvas.height = pixels;
    const spriteCtx = spriteCanvas.getContext("2d");
    if (!spriteCtx) return null;

    spriteCtx.scale(dpr, dpr);
    paintFrostedStar(spriteCtx, size / 2, size / 2, spriteRadius, isFocusStar, tones, dark, selectedInDark, bgColor);
    const sprite = { canvas: spriteCanvas, size };
    if (starSpriteCache.size >= 64) starSpriteCache.clear();
    starSpriteCache.set(key, sprite);
    return sprite;
  }

  function paintBackdrop(
    target: CanvasRenderingContext2D,
    cx: number,
    cy: number,
    maxR: number,
    dark: boolean,
    bgColor: string,
    reticleColor: string,
    highlightTier: OrbitTier | -1,
  ): void {
    target.save();
    const dialLight = target.createRadialGradient(cx, cy, 0, cx, cy, maxR * 1.4);
    dialLight.addColorStop(0, dark ? "#191d2a" : "#ffffff");
    dialLight.addColorStop(1, bgColor);
    target.fillStyle = dialLight;
    target.fillRect(0, 0, width, height);

    target.fillStyle = dark ? "#dae8fa" : "#183452";
    for (const s of bgStars) {
      target.globalAlpha = dark ? 0.08 + s.brightness * 0.16 : 0.05 + s.brightness * 0.05;
      target.fillRect(s.nx * width, s.ny * height, s.r, s.r);
    }
    target.globalAlpha = 1;

    target.strokeStyle = dark ? "rgba(186, 208, 242, 0.08)" : "rgba(16, 27, 43, 0.08)";
    target.lineWidth = 1;
    target.beginPath();
    target.moveTo(cx - maxR - 20, cy);
    target.lineTo(cx + maxR + 20, cy);
    target.moveTo(cx, cy - maxR - 14);
    target.lineTo(cx, cy + maxR + 14);
    target.stroke();

    target.strokeStyle = reticleColor;
    target.globalAlpha = 0.24;
    target.lineWidth = 1.1;
    target.setLineDash([2, 3]);
    target.beginPath();
    target.moveTo(cx + 10, cy);
    target.lineTo(cx + maxR + 12, cy);
    target.stroke();
    target.setLineDash([]);
    target.fillStyle = reticleColor;
    target.globalAlpha = 0.78;
    target.beginPath();
    target.moveTo(cx + maxR + 16, cy);
    target.lineTo(cx + maxR + 10.5, cy - 3.2);
    target.lineTo(cx + maxR + 10.5, cy + 3.2);
    target.closePath();
    target.fill();
    target.globalAlpha = 1;

    for (const tier of [0, 1, 2, 3] as const) {
      const r = maxR * ORBIT_RADII[tier];
      const highlighted = tier === highlightTier;
      const track = target.createLinearGradient(cx, cy - r, cx, cy + r);
      track.addColorStop(0, highlighted ? `${reticleColor}7a` : dark ? "#c2d4f435" : "#4b5e782b");
      track.addColorStop(1, highlighted ? `${reticleColor}2e` : dark ? "#c2d4f413" : "#4b5e7813");
      target.strokeStyle = track;
      target.lineWidth = highlighted ? 1.2 : 1;
      if (tier === 3) target.setLineDash([3, 5]);
      target.beginPath();
      target.arc(cx, cy, r, 0, Math.PI * 2);
      target.stroke();
    }

    target.fillStyle = dark ? "rgba(238, 242, 250, 0.86)" : "rgba(16, 27, 43, 0.82)";
    tracePolaris(target, cx, cy, 6.5, 1.5);
    target.fill();
    target.fillStyle = bgColor;
    target.beginPath();
    target.arc(cx, cy, 1.15, 0, Math.PI * 2);
    target.fill();
    target.restore();
  }

  function resize(): void {
    const rect = canvas.getBoundingClientRect();
    if (rect.width < 40 || rect.height < 40) return;
    width = rect.width;
    height = rect.height;
    const nextDpr = Math.min(window.devicePixelRatio || 1, 2);
    if (nextDpr !== dpr) {
      dpr = nextDpr;
      starSpriteCache.clear();
    }
    canvas.width = Math.round(width * dpr);
    canvas.height = Math.round(height * dpr);
    ctx!.setTransform(canvas.width / width, 0, 0, canvas.height / height, 0, 0);
    currentFont = "";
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

  function snapStarToThreeOClock(projectId: number): void {
    if (motionPreference.matches) return;
    const base = starAngles.get(projectId) ?? starMap.get(projectId)?.baseAngle;
    if (base === undefined) return;
    const currentWorld = base + dialOffset;
    targetDialOffset = dialOffset + shortestAngle(-currentWorld);
    snapProjectId = projectId;
    dialVel = 0;
  }

  function pointerAngle(ev: PointerEvent, rect: DOMRect): number {
    return Math.atan2(ev.clientY - (rect.top + height * 0.51), ev.clientX - (rect.left + width * 0.5));
  }

  function updateHover(x: number, y: number): void {
    hoveredId = findStarAt(x, y)?.project.id ?? null;
    canvas.style.cursor = hoveredId === null ? "grab" : "pointer";
  }

  function onPointerEnter(ev: PointerEvent): void {
    canvasHovered = true;
    if (dragging) return;
    const rect = canvas.getBoundingClientRect();
    updateHover(ev.clientX - rect.left, ev.clientY - rect.top);
  }

  function onPointerLeave(): void {
    canvasHovered = false;
    if (dragging) return;
    hoveredId = null;
    canvas.style.cursor = "grab";
  }

  function onPointerDown(ev: PointerEvent): void {
    if (ev.button !== 0 || pointerId !== null) return;
    pointerId = ev.pointerId;
    downX = ev.clientX;
    downY = ev.clientY;
    lastPointerAngle = pointerAngle(ev, canvas.getBoundingClientRect());
    lastPointerTime = ev.timeStamp;
    dragging = false;
  }

  function onPointerMove(ev: PointerEvent): void {
    if (pointerId !== null && ev.pointerId !== pointerId) return;
    const rect = canvas.getBoundingClientRect();
    if (pointerId !== null && (dragging || Math.hypot(ev.clientX - downX, ev.clientY - downY) > 5)) {
      const curAngle = pointerAngle(ev, rect);
      if (!dragging) {
        dragging = true;
        targetDialOffset = null;
        snapProjectId = null;
        dialVel = 0;
        canvas.setPointerCapture(ev.pointerId);
        canvas.style.cursor = "grabbing";
        hoveredId = null;
        lastClickStarId = null;
        doubleClickStarId = null;
      } else {
        const delta = shortestAngle(curAngle - lastPointerAngle);
        dialOffset += delta;
        const moveDt = Math.max(0.001, (ev.timeStamp - lastPointerTime) / 1000);
        const pointerVel = Math.max(-6, Math.min(6, delta / moveDt));
        dialVel += (pointerVel - dialVel) * (1 - Math.exp(-24 * moveDt));
      }
      lastPointerAngle = curAngle;
      lastPointerTime = ev.timeStamp;
      return;
    }
    updateHover(ev.clientX - rect.left, ev.clientY - rect.top);
  }

  function onPointerEnd(ev: PointerEvent): void {
    if (ev.pointerId !== pointerId) return;
    pointerId = null;
    if (!dragging) return;

    dragging = false;
    if (canvas.hasPointerCapture(ev.pointerId)) canvas.releasePointerCapture(ev.pointerId);
    dialVel *= Math.pow(0.06, Math.max(0, (ev.timeStamp - lastPointerTime) / 1000));
    suppressNextClick = true;
    window.clearTimeout(clickResetTimer);
    clickResetTimer = window.setTimeout(() => {
      suppressNextClick = false;
      clickResetTimer = 0;
    }, 0);

    const rect = canvas.getBoundingClientRect();
    const x = ev.clientX - rect.left;
    const y = ev.clientY - rect.top;
    if (canvasHovered && x >= 0 && x < rect.width && y >= 0 && y < rect.height) {
      updateHover(x, y);
    } else {
      hoveredId = null;
      canvas.style.cursor = "grab";
    }
  }

  function starIdAtPointer(ev: MouseEvent): number | null {
    const rect = canvas.getBoundingClientRect();
    return findStarAt(ev.clientX - rect.left, ev.clientY - rect.top)?.project.id ?? null;
  }

  function onClick(ev: MouseEvent): void {
    if (suppressNextClick) {
      suppressNextClick = false;
      doubleClickStarId = null;
      return;
    }

    // A snap can move the first-click star before the second click arrives.
    const projectId = ev.detail > 1 && lastClickStarId !== null && starMap.has(lastClickStarId)
      ? lastClickStarId
      : starIdAtPointer(ev);
    lastClickStarId = projectId;
    doubleClickStarId = ev.detail > 1 ? projectId : null;
    pulseWave = 0;
    pulseActive = true;
    if (projectId !== null) {
      snapStarToThreeOClock(projectId);
      cb.onSelect(projectId);
    }
  }

  function onDoubleClick(): void {
    const projectId = doubleClickStarId;
    doubleClickStarId = null;
    if (projectId !== null && starMap.has(projectId)) cb.onOpen(projectId);
  }

  canvas.addEventListener("pointerenter", onPointerEnter);
  canvas.addEventListener("pointerleave", onPointerLeave);
  canvas.addEventListener("pointerdown", onPointerDown);
  canvas.addEventListener("pointermove", onPointerMove);
  canvas.addEventListener("lostpointercapture", onPointerEnd);
  window.addEventListener("pointerup", onPointerEnd);
  window.addEventListener("pointercancel", onPointerEnd);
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
    if (disposed || document.hidden) {
      rafId = 0;
      return;
    }
    rafId = requestAnimationFrame(drawFrame);
    if (Math.min(window.devicePixelRatio || 1, 2) !== dpr) resize();
    const dt = Math.min(0.05, Math.max(0, (now - lastFrame) / 1000));
    lastFrame = now;
    const reducedMotion = motionPreference.matches;
    if (!reducedMotion) {
      elapsed += dt;
    }

    const dark = cb.isDark();
    const projects = cb.getProjects();
    const selectedId = cb.getSelectedId();
    if (selectedId !== null && prevSelectedId !== null && selectedId !== prevSelectedId && !dragging) {
      snapStarToThreeOClock(selectedId);
    }
    prevSelectedId = selectedId;

    const brakeEase = 1 - Math.exp(-8.5 * dt);
    const shouldCruise = !reducedMotion && !canvasHovered && externalHoverId === null &&
      !dragging && targetDialOffset === null && Math.abs(dialVel) < 0.04;
    speedMul += ((shouldCruise ? 1 : 0) - speedMul) * brakeEase;
    if (speedMul < 0.001) speedMul = 0;
    else if (speedMul > 0.999) speedMul = 1;

    if (reducedMotion) {
      targetDialOffset = null;
      snapProjectId = null;
      dialVel = 0;
    } else if (!dragging) {
      if (targetDialOffset !== null) {
        const snapMeta = snapProjectId === null ? undefined : starMap.get(snapProjectId);
        // Follow the remaining orbital drift as the cruise brake settles.
        targetDialOffset -= dt * (snapMeta?.angularSpeed ?? 0) * speedMul;
        const diff = targetDialOffset - dialOffset;
        dialOffset += diff * brakeEase;
        if (Math.abs(diff) < 0.0015 && speedMul === 0) {
          dialOffset = targetDialOffset;
          targetDialOffset = null;
          snapProjectId = null;
        }
      } else if (Math.abs(dialVel) > 0.005) {
        dialOffset += dialVel * dt;
        dialVel *= Math.pow(0.06, dt);
      } else {
        dialVel = 0;
      }
    }

    const effectiveHoverId = hoveredId ?? externalHoverId;
    const legendFilter = cb.getLegendFilter();
    const syncing = cb.isSyncing();

    const cx = width * 0.5;
    const cy = height * 0.51;
    const maxR = Math.max(88, Math.min(width, height) * 0.43);

    const bgColor = dark ? "#0b0c10" : "#f5f5f7";
    const reticleColor = dark ? "#e09858" : "#c45d31";

    const selectedMeta = selectedId !== null ? starMap.get(selectedId) : undefined;
    const highlightTier = legendFilter === "inner" ? 0 : legendFilter ? -1 : (selectedMeta?.tier ?? -1);
    const nextBackdropKey = `${width}x${height}@${dpr}|${dark ? 1 : 0}|${highlightTier}`;
    if (nextBackdropKey !== backdropKey) {
      const layer = backdropCanvas ?? document.createElement("canvas");
      layer.width = Math.round(width * dpr);
      layer.height = Math.round(height * dpr);
      const layerCtx = layer.getContext("2d", { alpha: false }) ?? layer.getContext("2d");
      if (layerCtx) {
        layerCtx.setTransform(layer.width / width, 0, 0, layer.height / height, 0, 0);
        paintBackdrop(layerCtx, cx, cy, maxR, dark, bgColor, reticleColor, highlightTier);
      }
      backdropCanvas = layerCtx ? layer : null;
      backdropKey = nextBackdropKey;
    }
    if (backdropCanvas) {
      ctx!.drawImage(backdropCanvas, 0, 0, width, height);
    } else {
      paintBackdrop(ctx!, cx, cy, maxR, dark, bgColor, reticleColor, highlightTier);
    }

    // The outer scale follows the dial rotation.
    const tickR = maxR + 6;
    ctx!.strokeStyle = dark ? "rgba(186, 208, 242, 0.16)" : "rgba(16, 27, 43, 0.14)";
    ctx!.lineWidth = 1;
    ctx!.beginPath();
    for (let deg = 0; deg < 360; deg += 15) {
      const rad = (deg * Math.PI) / 180 + dialOffset;
      const len = deg % 45 === 0 ? 6 : 3;
      const dx = Math.cos(rad);
      const dy = Math.sin(rad);
      ctx!.moveTo(cx + dx * tickR, cy + dy * tickR);
      ctx!.lineTo(cx + dx * (tickR + len), cy + dy * (tickR + len));
    }
    ctx!.stroke();

    // 4. Compute current positions of all repos before drawing ring labels so drifting stars fade passing labels
    const dimmedAlpha = dark ? 0.28 : 0.42;
    renderedStars = [];
    for (const project of projects) {
      const meta = starMap.get(project.id);
      if (!meta) continue;
      const orbitR = maxR * ORBIT_RADII[meta.tier];
      const isSelected = project.id === selectedId;
      const isHovered = project.id === effectiveHoverId;
      const isFocused = isSelected || isHovered;
      let angle = starAngles.get(project.id) ?? meta.baseAngle;
      if (!reducedMotion) angle += dt * meta.angularSpeed * speedMul;
      starAngles.set(project.id, angle);
      const worldAngle = angle + dialOffset;
      // Blocked projects stall with subtle horizontal tremor to communicate friction
      const tremorX = meta.stalled && !reducedMotion ? Math.sin(elapsed * 18 + project.id) * 1.15 * speedMul : 0;
      const baseX = cx + Math.cos(worldAngle) * orbitR;
      const baseY = cy + Math.sin(worldAngle) * orbitR;
      const x = baseX + tremorX;
      const y = baseY;
      const color = dark ? meta.colorDark : meta.colorLight;
      const highlight = matchesLegend(meta, legendFilter);
      const dimmed = Boolean(legendFilter && !highlight);
      const radius = meta.magnitude * (isFocused ? 1.18 : 0.96);
      const isFocusStar = Boolean(project.focus);
      const bodyReach = Math.max(
        isFocusStar || meta.hollow ? radius + 2.4 : radius * FROSTED_HALO_SCALE,
        meta.isPrivate ? radius + PRIVATE_RING_OFFSET : 0,
        meta.stalled ? radius + STALLED_RING_OFFSET : 0,
        meta.remoteMissing ? radius + REMOTE_MISSING_RING_OFFSET : 0,
        meta.hasMoon ? radius + MOON_ORBIT_OFFSET + 2.6 : 0,
      );
      renderedStars.push({
        project,
        meta,
        x,
        y,
        baseX,
        baseY,
        orbitR,
        worldAngle,
        color,
        radius,
        isSelected,
        isHovered,
        isFocusStar,
        dimmed,
        starAlpha: dimmed ? dimmedAlpha : meta.remoteMissing ? 0.66 : 1,
        obstacleReach: bodyReach + 5,
      });
    }

    // Orbit labels stay on the 12 o'clock meridian and hide when a star passes nearby.
    const orbitFont = "10px 'JetBrains Mono', 'M PLUS 2', sans-serif";
    setFont(orbitFont);
    const ringLabelBoxes: LabelRect[] = [];

    for (const tier of [0, 1, 2, 3] as const) {
      const r = maxR * ORBIT_RADII[tier];
      const labelText = ORBIT_NAMES[tier];
      const labelW = measureWidth(orbitFont, labelText);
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
      if (minStarDist < 28) continue;

      ctx!.save();
      ctx!.textAlign = "center";
      ctx!.lineWidth = 4;
      ctx!.strokeStyle = bgColor;
      ctx!.strokeText(labelText, lx, ly);
      ctx!.fillStyle = tier === highlightTier
        ? dark ? "#ebb07a" : "#8f401d"
        : dark ? "#a4b2c8" : "#4d5e72";
      ctx!.fillText(labelText, lx, ly);
      ctx!.restore();
    }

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

    // Draw the orbital trails underneath the star bodies.
    if (!reducedMotion && speedMul > 0.015) {
      const segments = 6;
      ctx!.save();
      ctx!.lineCap = "round";
      for (const s of renderedStars) {
        const { angularSpeed, hollow, stalled, tier } = s.meta;
        if (hollow || stalled || angularSpeed === 0) continue;
        const dir = angularSpeed > 0 ? 1 : -1;
        const trailSpan = speedMul * (0.30 - tier * 0.055);
        const step = dir * trailSpan / segments;
        ctx!.strokeStyle = s.color;
        for (let i = 0; i < segments; i++) {
          const fade = i / (segments - 1);
          ctx!.globalAlpha = s.starAlpha * 0.24 * (1 - fade);
          ctx!.lineWidth = 1.5 - 0.75 * fade;
          ctx!.beginPath();
          ctx!.arc(cx, cy, s.orbitR, s.worldAngle - i * step, s.worldAngle - (i + 1) * step, dir > 0);
          ctx!.stroke();
        }
      }
      ctx!.restore();
    }

    // 8. Draw stars & local-Git orbiting moons
    for (const s of renderedStars) {
      const { isSelected, isHovered, radius, isFocusStar, starAlpha } = s;

      ctx!.save();
      ctx!.globalAlpha = starAlpha;

      if (s.meta.hollow && !isFocusStar && (isSelected || isHovered) && dark) {
        const g = ctx!.createRadialGradient(s.x, s.y, 1, s.x, s.y, radius * 3.4);
        g.addColorStop(0, `${s.color}55`);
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
        ctx!.arc(s.x, s.y, radius + PRIVATE_RING_OFFSET, 0, Math.PI * 2);
        ctx!.stroke();
      }

      // Blocked warning ring
      if (s.meta.stalled) {
        ctx!.strokeStyle = dark ? "rgba(255, 123, 141, 0.65)" : "rgba(198, 56, 79, 0.65)";
        ctx!.lineWidth = 1.1;
        ctx!.setLineDash([2.5, 2.2]);
        ctx!.beginPath();
        ctx!.arc(s.x, s.y, radius + STALLED_RING_OFFSET, 0, Math.PI * 2);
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
        ctx!.arc(s.x, s.y, radius + REMOTE_MISSING_RING_OFFSET, 0, Math.PI * 2);
        ctx!.stroke();
        ctx!.setLineDash([]);
      }

      if (!s.meta.hollow) {
        const sprite = getStarSprite(s, dark, bgColor);
        if (sprite) {
          const half = sprite.size / 2;
          ctx!.drawImage(sprite.canvas, s.x - half, s.y - half, sprite.size, sprite.size);
        } else {
          const tones = dark ? s.meta.tones.dark : s.meta.tones.light;
          paintFrostedStar(ctx!, s.x, s.y, radius, isFocusStar, tones, dark, isSelected && dark, bgColor);
        }
      } else if (isFocusStar) {
        tracePolaris(ctx!, s.x, s.y, radius + 2.4, radius * 0.42);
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
      }

      // Integrate local Git moon motion so braking never changes its accumulated phase.
      if (s.meta.hasMoon) {
        const moonOrbit = radius + MOON_ORBIT_OFFSET;
        let moonAngle = moonAngles.get(s.project.id) ?? s.project.id * 1.3;
        if (!reducedMotion) {
          const moonBaseSpeed = s.meta.moonDirty ? 1.45 : s.meta.moonError ? 0.45 : 0.68;
          const moonDir = s.meta.angularSpeed < 0 ? -1 : 1;
          const moonFactor = 0.08 + 0.92 * speedMul;
          moonAngle += dt * moonDir * moonBaseSpeed * moonFactor;
        }
        moonAngles.set(s.project.id, moonAngle);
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
      const font = emphasized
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

      const makeCandidate = (priorityIdx: number): LabelCandidate => {
        const slot = LABEL_SLOTS[priorityIdx]!;
        let align: LabelAlign = "center";
        let baseTx = s.baseX;
        let ty = s.baseY + 4;
        switch (slot) {
          case "below":
          case "below-tight":
            ty = s.baseY + vBelow;
            break;
          case "above":
          case "above-tight":
            ty = s.baseY - vAbove;
            break;
          case "inward":
          case "inward-tight":
            align = onLeftHalf ? "left" : "right";
            baseTx += onLeftHalf ? hOffset : -hOffset;
            break;
          default:
            align = onLeftHalf ? "right" : "left";
            baseTx += onLeftHalf ? -hOffset : hOffset;
            if (slot === "outward-up") ty -= 11;
            if (slot === "outward-down") ty += 11;
        }

        const availableSideWidth =
          align === "left"
            ? width - canvasPad - baseTx
            : align === "right"
              ? baseTx - canvasPad
              : Math.min(185, width - canvasPad * 2);
        const minWidth = slot.endsWith("-tight") ? 56 : 108;
        const maxWidth = Math.min(185, Math.max(minWidth, availableSideWidth));
        const fitted = fitLabelText(font, s.project.name, maxWidth);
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

      const stickyIdx = prevMem ? LABEL_SLOTS.indexOf(prevMem.slot) : -1;
      const sticky = stickyIdx >= 0 ? makeCandidate(stickyIdx) : null;
      let chosen: LabelCandidate;
      if (prevMem && sticky && sticky.oob === 0 &&
        (sticky.overlap <= 28 || (now - prevMem.changedAt < 750 && sticky.overlap <= 120))) {
        chosen = sticky;
      } else {
        // Scan in priority order and reach tight slots only if all primary slots conflict.
        let best = stickyIdx === 0 && sticky ? sticky : makeCandidate(0);
        for (let i = 1; i < LABEL_SLOTS.length; i++) {
          if (best.oob === 0 && best.overlap === 0) break;
          const candidate = i === stickyIdx && sticky ? sticky : makeCandidate(i);
          if ((candidate.oob === 0 && candidate.overlap === 0) || candidate.score < best.score) {
            best = candidate;
          }
        }
        chosen = sticky && best.score + 56 >= sticky.score ? sticky : best;
      }

      if (!prevMem || prevMem.slot !== chosen.slot) {
        labelMemory.set(s.project.id, { slot: chosen.slot, changedAt: now, side });
      } else if (prevMem.side !== side) {
        prevMem.side = side;
      }

      placedBoxes.push(chosen.rect);

      setFont(font);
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
    }
  }

  startLoop();

  return {
    refreshData() {
      starMap = computeStarMapWithTones(cb.getProjects(), cb.getLocalMap());
      if (snapProjectId !== null && !starMap.has(snapProjectId)) {
        targetDialOffset = null;
        snapProjectId = null;
      }
      for (const id of starAngles.keys()) {
        if (!starMap.has(id)) {
          starAngles.delete(id);
          moonAngles.delete(id);
          starTiers.delete(id);
          labelMemory.delete(id);
        }
      }
      for (const [id, meta] of starMap) {
        if (!meta.hasMoon) moonAngles.delete(id);
        if (!starAngles.has(id) || starTiers.get(id) !== meta.tier) {
          starAngles.set(id, meta.baseAngle);
          starTiers.set(id, meta.tier);
          labelMemory.delete(id);
          if (id === snapProjectId) snapStarToThreeOClock(id);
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
      backdropCanvas = null;
      starSpriteCache.clear();
      clearTextCaches();
      document.fonts?.removeEventListener("loadingdone", clearTextCaches);
      document.removeEventListener("visibilitychange", onVisibilityChange);
      ro?.disconnect();
      canvas.removeEventListener("pointerenter", onPointerEnter);
      canvas.removeEventListener("pointerleave", onPointerLeave);
      canvas.removeEventListener("pointerdown", onPointerDown);
      canvas.removeEventListener("pointermove", onPointerMove);
      canvas.removeEventListener("lostpointercapture", onPointerEnd);
      window.removeEventListener("pointerup", onPointerEnd);
      window.removeEventListener("pointercancel", onPointerEnd);
      canvas.removeEventListener("click", onClick);
      canvas.removeEventListener("dblclick", onDoubleClick);
      window.clearTimeout(clickResetTimer);
      if (pointerId !== null && canvas.hasPointerCapture(pointerId)) canvas.releasePointerCapture(pointerId);
      canvas.style.cursor = previousCursor;
      canvas.style.touchAction = previousTouchAction;
    },
  };
}

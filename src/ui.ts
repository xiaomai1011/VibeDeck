import type { ProjectCard, Stage, LanguageStat, HealthPart } from "./mygo";
import { icon, type IconName } from "./icons";

export const stageMeta: Record<Stage, { label: string; short: string; tone: string; description: string }> = {
  idea: { label: "想法", short: "想法", tone: "slate", description: "还没开工，先记下来" },
  prototype: { label: "原型", short: "原型", tone: "gold", description: "在验证一个方向" },
  building: { label: "开发中", short: "开发", tone: "lime", description: "正在写主要功能" },
  released: { label: "已发布", short: "发布", tone: "green", description: "有人可以用了" },
  maintaining: { label: "维护中", short: "维护", tone: "blue", description: "小步修整，保持健康" },
  paused: { label: "暂停", short: "暂停", tone: "muted", description: "先放下，等下一次" },
};

export function escapeHTML(value: string): string {
  return value
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#39;");
}

export function stageBadge(stage: Stage, extra = ""): string {
  const meta = stageMeta[stage] ?? stageMeta.building;
  return `<span class="stage stage-${meta.tone} ${extra}"><i></i>${meta.label}</span>`;
}

export function healthTone(score: number): string {
  if (score >= 85) return "a";
  if (score >= 70) return "b";
  if (score >= 55) return "c";
  if (score >= 40) return "d";
  return "e";
}

export function languageColor(name: string): string {
  const colors: Record<string, string> = {
    Go: "#00add8",
    TypeScript: "#3178c6",
    JavaScript: "#e8d44d",
    Python: "#4b8bbe",
    Rust: "#dea584",
    HTML: "#e34c26",
    CSS: "#7c5cbf",
    SCSS: "#c6538c",
    Shell: "#89e051",
    PowerShell: "#4b7bb5",
    "C++": "#f34b7d",
    C: "#6b7280",
    "C#": "#178600",
    Java: "#b07219",
    Ruby: "#cc342d",
    PHP: "#6a7ec2",
    Swift: "#f05138",
    Kotlin: "#a97bff",
    Vue: "#41b883",
    Svelte: "#ff3e00",
    Dart: "#00b4ab",
    "Jupyter Notebook": "#da5b0b",
    Dockerfile: "#4b6a75",
    Makefile: "#6d8a4a",
    Lua: "#5c6bc0",
    Nix: "#7e7eff",
    Haskell: "#5e5086",
    Zig: "#ec915c",
    MDX: "#1b1f24",
  };
  if (colors[name]) return colors[name];
  let hash = 0;
  for (const char of name) hash = (hash * 31 + char.codePointAt(0)!) % 360;
  return `hsl(${hash} 46% 48%)`;
}

export function monogram(name: string): string {
  const parts = name.split(/[-_.\s]+/).filter(Boolean);
  if (parts.length === 0) return "··";
  if (parts.length === 1) {
    const part = parts[0]!;
    return Array.from(part).slice(0, 2).join("").toUpperCase();
  }
  return parts
    .slice(0, 2)
    .map((part) => Array.from(part)[0] ?? "")
    .join("")
    .toUpperCase();
}

export function initials(name: string): string {
  const trimmed = name.trim();
  if (!trimmed) return "U";
  const parts = trimmed.split(/\s+/);
  if (parts.length > 1) return (parts[0]![0]! + parts[1]![0]!).toUpperCase();
  return Array.from(trimmed).slice(0, 2).join("").toUpperCase();
}

export function relativeTime(iso: string | null | undefined, now = new Date()): string {
  if (!iso) return "还没有";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return "未知";
  const diff = now.getTime() - date.getTime();
  const future = diff < -60_000;
  const abs = Math.abs(diff);
  const minute = 60_000;
  const hour = 60 * minute;
  const day = 24 * hour;
  const suffix = future ? "后" : "前";
  if (abs < minute) return future ? "马上" : "刚刚";
  if (abs < hour) return `${Math.round(abs / minute)} 分钟${suffix}`;
  if (abs < day) return `${Math.round(abs / hour)} 小时${suffix}`;
  if (abs < 2 * day) return future ? "明天" : "昨天";
  if (abs < 7 * day) return `${Math.round(abs / day)} 天${suffix}`;
  if (abs < 30 * day) return `${Math.round(abs / (7 * day))} 周${suffix}`;
  if (abs < 365 * day) return `${Math.round(abs / (30 * day))} 个月${suffix}`;
  return `${(abs / (365 * day)).toFixed(1)} 年${suffix}`;
}

export function longDate(date = new Date()): string {
  return new Intl.DateTimeFormat("zh-CN", { month: "long", day: "numeric", weekday: "long" }).format(date);
}

export function shortDate(iso: string): string {
  if (!iso) return "—";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return "—";
  return new Intl.DateTimeFormat("zh-CN", { year: "numeric", month: "2-digit", day: "2-digit" }).format(date);
}

export function greeting(date = new Date()): string {
  const hour = date.getHours();
  if (hour < 5) return "夜深了";
  if (hour < 11) return "早上好";
  if (hour < 13) return "中午好";
  if (hour < 18) return "下午好";
  return "晚上好";
}

export function formatNumber(value: number): string {
  if (value >= 10_000) return `${(value / 1000).toFixed(value >= 100_000 ? 0 : 1)}k`;
  return new Intl.NumberFormat("zh-CN").format(value);
}

export function formatBytes(kb: number): string {
  if (kb >= 1024 * 1024) return `${(kb / (1024 * 1024)).toFixed(1)} GB`;
  if (kb >= 1024) return `${(kb / 1024).toFixed(1)} MB`;
  return `${Math.max(1, Math.round(kb))} KB`;
}

export function truncate(text: string, max: number): string {
  const chars = Array.from(text);
  return chars.length > max ? `${chars.slice(0, max).join("")}…` : text;
}

export function daysSince(iso: string, now = new Date()): number {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return 9999;
  return Math.max(0, Math.floor((now.getTime() - date.getTime()) / 86_400_000));
}

export function attentionReason(p: ProjectCard): string {
  if (p.openIssues > 0) return `${p.openIssues} 个 issue 等你回复`;
  const days = daysSince(p.pushedAt);
  if (days > 60) return `已经 ${days} 天没有更新`;
  if (!p.hasReadme) return "还没有 README，别人看不懂";
  if (!p.description) return "缺一句项目简介";
  if (p.health < 60) return `健康度 ${p.health}，资料或活跃度偏低`;
  return "可以写下一个下一步了";
}

export function sparkline(values: number[], options: { width?: number; height?: number; className?: string } = {}): string {
  const width = options.width ?? 88;
  const height = options.height ?? 28;
  const series = values.length ? values : [0];
  const max = Math.max(1, ...series);
  const gap = 2.5;
  const barWidth = Math.max(2, (width - gap * (series.length - 1)) / series.length);
  const bars = series
    .map((value, index) => {
      const h = Math.max(2, (value / max) * (height - 2));
      const x = index * (barWidth + gap);
      const y = height - h;
      const opacity = 0.32 + (index / Math.max(1, series.length - 1)) * 0.68;
      const fill = index === series.length - 1 ? "var(--accent-ink)" : `color-mix(in srgb, var(--accent-ink) ${Math.round(opacity * 100)}%, transparent)`;
      return `<rect x="${x.toFixed(2)}" y="${y.toFixed(2)}" width="${barWidth.toFixed(2)}" height="${h.toFixed(2)}" rx="${Math.min(2.2, barWidth / 2).toFixed(2)}" fill="${fill}"/>`;
    })
    .join("");
  return `<svg class="sparkline ${options.className ?? ""}" width="${width}" height="${height}" viewBox="0 0 ${width} ${height}" aria-hidden="true">${bars}</svg>`;
}

export function healthRing(score: number, size = 64, options: { showGrade?: boolean; className?: string } = {}): string {
  const tone = healthTone(score);
  const stroke = 5;
  const radius = (size - stroke * 2) / 2;
  const circumference = 2 * Math.PI * radius;
  const clamped = Math.max(0, Math.min(100, score));
  const offset = circumference * (1 - clamped / 100);
  const center = size / 2;
  return `<svg class="health-ring health-${tone} ${options.className ?? ""}" width="${size}" height="${size}" viewBox="0 0 ${size} ${size}" role="img" aria-label="健康度 ${score} 分">
    <circle cx="${center}" cy="${center}" r="${radius}" fill="none" stroke="var(--ring-track)" stroke-width="${stroke}"/>
    <circle cx="${center}" cy="${center}" r="${radius}" fill="none" stroke="currentColor" stroke-width="${stroke}" stroke-linecap="round" stroke-dasharray="${circumference.toFixed(2)}" stroke-dashoffset="${offset.toFixed(2)}" transform="rotate(-90 ${center} ${center})" class="ring-value"/>
    <text x="${center}" y="${center + 1}" text-anchor="middle" dominant-baseline="middle" class="ring-score" style="font-size:${(size * 0.29).toFixed(1)}px">${score}</text>
    ${options.showGrade ? `<text x="${center}" y="${center + size * 0.2}" text-anchor="middle" class="ring-grade" style="font-size:${(size * 0.13).toFixed(1)}px">${tone.toUpperCase()}</text>` : ""}
  </svg>`;
}

export function healthBar(part: HealthPart): string {
  const percent = part.max > 0 ? Math.round((part.score / part.max) * 100) : 0;
  return `<div class="health-part">
    <div class="health-part-head"><span>${escapeHTML(part.label)}</span><b>${part.score}<small>/${part.max}</small></b></div>
    <div class="bar"><i style="width:${percent}%"></i></div>
    <p>${escapeHTML(part.detail)}</p>
  </div>`;
}

export function donut(languages: LanguageStat[], totalProjects: number, size = 172): string {
  const top = languages.slice(0, 5);
  const rest = languages.slice(5);
  const slices = [...top];
  if (rest.length > 0) {
    slices.push({
      name: "其他",
      bytes: rest.reduce((sum, item) => sum + item.bytes, 0),
      count: rest.reduce((sum, item) => sum + item.count, 0),
      percent: rest.reduce((sum, item) => sum + item.percent, 0),
    });
  }
  const total = slices.reduce((sum, item) => sum + item.count, 0) || totalProjects || 1;
  const stroke = 17;
  const radius = (size - stroke) / 2 - 2;
  const center = size / 2;
  const circumference = 2 * Math.PI * radius;
  let offset = 0;
  const segments = slices
    .map((item) => {
      const share = item.count / total;
      const length = Math.max(0, share * circumference - 2.5);
      const circle = `<circle cx="${center}" cy="${center}" r="${radius}" fill="none" stroke="${languageColor(item.name)}" stroke-width="${stroke}" stroke-dasharray="${length.toFixed(2)} ${(circumference - length).toFixed(2)}" stroke-dashoffset="${(-offset).toFixed(2)}" stroke-linecap="butt"/>`;
      offset += share * circumference;
      return circle;
    })
    .join("");
  const legend = slices
    .map(
      (item) => `<li><i style="background:${languageColor(item.name)}"></i><span>${escapeHTML(item.name)}</span><b>${Math.round((item.count / total) * 100)}%</b></li>`,
    )
    .join("");
  return `<div class="donut-wrap">
    <div class="donut">
      <svg width="${size}" height="${size}" viewBox="0 0 ${size} ${size}" role="img" aria-label="语言构成">
        <g transform="rotate(-90 ${center} ${center})">
          <circle cx="${center}" cy="${center}" r="${radius}" fill="none" stroke="var(--ring-track)" stroke-width="${stroke}"/>
          ${segments}
        </g>
      </svg>
      <div class="donut-center"><strong>${totalProjects}</strong><span>个项目</span></div>
    </div>
    <ul class="legend">${legend}</ul>
  </div>`;
}

export function iconButton(name: IconName, label: string, action: string, data = "", extra = ""): string {
  return `<button class="icon-btn ${extra}" type="button" aria-label="${escapeHTML(label)}" title="${escapeHTML(label)}" data-action="${action}" ${data}>${icon(name, 17)}</button>`;
}

export function externalLink(url: string, label: string, className = ""): string {
  return `<a class="external ${className}" href="${escapeHTML(url)}" target="_blank" rel="noreferrer" data-external>${escapeHTML(label)}${icon("external", 14)}</a>`;
}

export function emptyState(title: string, detail: string, action = ""): string {
  return `<div class="empty"><div class="empty-spark">${icon("spark", 24)}</div><h3>${escapeHTML(title)}</h3><p>${escapeHTML(detail)}</p>${action}</div>`;
}

import brandIcon from "./assets/icon.png";

export type IconName =
  | "overview"
  | "inbox"
  | "projects"
  | "insights"
  | "activity"
  | "settings"
  | "search"
  | "sync"
  | "star"
  | "fork"
  | "issue"
  | "clock"
  | "arrow"
  | "back"
  | "down"
  | "check"
  | "alert"
  | "spark"
  | "sun"
  | "moon"
  | "close"
  | "plus"
  | "command"
  | "github"
  | "note"
  | "external"
  | "trash"
  | "key"
  | "lock"
  | "download"
  | "laptop"
  | "folder"
  | "terminal"
  | "code"
  | "branch"
  | "focus"
  | "blocked"
  | "copy"
  | "compass"
  | "release"
  | "archive"
  | "unlink"
  | "edit"
  | "upload"
  | "bandaid"
  | "star-compass"
  | "chevron-right"
  | "legend-orbit"
  | "legend-alert"
  | "legend-moon"
  | "legend-private"
  | "legend-survey";

const paths: Record<IconName, string> = {
  overview:
    '<circle cx="12" cy="12" r="8.5"/><circle cx="12" cy="12" r="3.2"/><path d="M12 3.5V7M12 17v3.5"/>',
  inbox: '<path d="M4 13l3-7h10l3 7v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1v-5h5l1.25 2h3.5L15 13h5"/>',
  projects:
    '<path d="M3 7.5V18a1.5 1.5 0 0 0 1.5 1.5h15A1.5 1.5 0 0 0 21 18V9.5A1.5 1.5 0 0 0 19.5 8h-7.2L10.2 5.5H4.5A1.5 1.5 0 0 0 3 7.5z"/>',
  insights:
    '<path d="M4 19.5h16"/><path d="M7.5 16.5v-4"/><path d="M12 16.5V7.5"/><path d="M16.5 16.5v-6.5"/><circle cx="12" cy="4.6" r="1" fill="currentColor" stroke="none"/>',
  activity: '<path d="M3 12h3.2l2.3-5.5 3.8 11.5 2.4-6h6.3"/>',
  settings:
    '<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .34 1.88l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.7 1.7 0 0 0-1.88-.34 1.7 1.7 0 0 0-1.03 1.56V21a2 2 0 1 1-4 0v-.09A1.7 1.7 0 0 0 8.9 19.3a1.7 1.7 0 0 0-1.88.34l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06A1.7 1.7 0 0 0 4.7 15a1.7 1.7 0 0 0-1.56-1.03H3a2 2 0 1 1 0-4h.09A1.7 1.7 0 0 0 4.7 8.9a1.7 1.7 0 0 0-.34-1.88l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06A1.7 1.7 0 0 0 9 4.7h.09A1.7 1.7 0 0 0 10.1 3.14V3a2 2 0 1 1 4 0v.09A1.7 1.7 0 0 0 15.1 4.7a1.7 1.7 0 0 0 1.88-.34l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06A1.7 1.7 0 0 0 19.3 9v.09a1.7 1.7 0 0 0 1.56 1.03H21a2 2 0 1 1 0 4h-.09A1.7 1.7 0 0 0 19.4 15z"/>',
  search: '<circle cx="10.5" cy="10.5" r="6.5"/><path d="m15.3 15.3 4.2 4.2"/>',
  sync: '<path d="M19.5 8A8 8 0 0 0 5.8 6.5"/><path d="M19.5 4.5V8H16"/><path d="M4.5 16a8 8 0 0 0 13.7 1.5"/><path d="M4.5 19.5V16H8"/>',
  star: '<path d="m12 3.5 2.5 5.2 5.7.8-4.1 4 1 5.7L12 16.5 6.9 19.2l1-5.7-4.1-4 5.7-.8z"/>',
  fork: '<circle cx="6.5" cy="5.5" r="1.9"/><circle cx="17.5" cy="5.5" r="1.9"/><circle cx="12" cy="18.5" r="1.9"/><path d="M6.5 7.4v2.4a3 3 0 0 0 3 3h5a3 3 0 0 0 3-3V7.4"/><path d="M12 12.8v3.8"/>',
  issue: '<circle cx="12" cy="12" r="8.5"/><circle cx="12" cy="12" r="1.8" fill="currentColor" stroke="none"/>',
  clock: '<circle cx="12" cy="12" r="8.5"/><path d="M12 7.5V12l3 1.8"/>',
  arrow: '<path d="M5 12h13.5"/><path d="m13.5 7 5 5-5 5"/>',
  back: '<path d="M19 12H5.5"/><path d="m10.5 7-5 5 5 5"/>',
  down: '<path d="m6.5 9.5 5.5 5.5 5.5-5.5"/>',
  "chevron-right": '<path d="m9.5 6.5 5.5 5.5-5.5 5.5"/>',
  check: '<path d="m5 12.5 4.5 4.5L19 7.5"/>',
  alert: '<path d="M12 3.2 20.8 12 12 20.8 3.2 12z"/><path d="M12 8.4v4.4"/><circle cx="12" cy="15.8" r=".8" fill="currentColor" stroke="none"/>',
  spark: '<path d="M12 3 14.1 9.9 21 12l-6.9 2.1L12 21l-2.1-6.9L3 12l6.9-2.1z"/>',
  sun: '<circle cx="12" cy="12" r="3.6"/><path d="M12 3v2M12 19v2M3 12h2M19 12h2M5.6 5.6l1.4 1.4M17 17l1.4 1.4M18.4 5.6 17 7M7 17l-1.4 1.4"/>',
  moon: '<path d="M19.5 14.5A7.8 7.8 0 0 1 9.5 4.5a7.8 7.8 0 1 0 10 10z"/>',
  close: '<path d="M6.5 6.5 17.5 17.5M17.5 6.5 6.5 17.5"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  command:
    '<rect x="3.5" y="3.5" width="6.5" height="6.5" rx="1.2"/><rect x="14" y="3.5" width="6.5" height="6.5" rx="1.2"/><rect x="3.5" y="14" width="6.5" height="6.5" rx="1.2"/><path d="M17.25 14v6.5M14 17.25h6.5"/>',
  github:
    '<path d="M9 19c-4.5 1.5-4.5-2.5-6-3m12 5v-3.5c0-1 .1-1.4-.5-2 2.8-.3 5.5-1.4 5.5-6a4.6 4.6 0 0 0-1.3-3.2 4.2 4.2 0 0 0-.1-3.2s-1-.3-3.4 1.3a11.6 11.6 0 0 0-6 0C6.8 1.8 5.8 2.1 5.8 2.1a4.2 4.2 0 0 0-.1 3.2A4.6 4.6 0 0 0 4.4 8.5c0 4.6 2.7 5.7 5.5 6-.6.6-.6 1.2-.5 2V21"/>',
  note: '<path d="M5.5 4h8.5l4.5 4.5V20h-13z"/><path d="M14 4v4.5h4.5"/><path d="M9 13h6M9 16.5h4"/>',
  external: '<path d="M14 4.5h5.5V10"/><path d="M19.5 4.5 10.5 13.5"/><path d="M18.5 14v4.5a1 1 0 0 1-1 1h-12a1 1 0 0 1-1-1v-12a1 1 0 0 1 1-1H10"/>',
  trash: '<path d="M4.5 7h15M9.5 7V4.5h5V7M6.5 7l1 12.5h9L17.5 7"/><path d="M10.2 11v5M13.8 11v5"/>',
  key: '<circle cx="8" cy="15" r="3.6"/><path d="m10.8 12.2 8.7-8.7M16.5 3.5h3v3"/>',
  lock: '<rect x="5" y="11" width="14" height="9" rx="2"/><path d="M8 11V8a4 4 0 0 1 8 0v3"/>',
  download: '<path d="M12 3.5v11.5"/><path d="m7.5 10.5 4.5 4.5 4.5-4.5"/><path d="M4.5 19.5h15"/>',
  upload: '<path d="M12 15V3.5"/><path d="m7.5 8 4.5-4.5L16.5 8"/><path d="M4.5 19.5h15"/>',
  laptop: '<rect x="4" y="5" width="16" height="10.5" rx="1.5"/><path d="M2.5 19.5h19"/>',
  folder:
    '<path d="M3 7.5V18a1.5 1.5 0 0 0 1.5 1.5h15A1.5 1.5 0 0 0 21 18V9.5A1.5 1.5 0 0 0 19.5 8h-7.2L10.2 5.5H4.5A1.5 1.5 0 0 0 3 7.5z"/>',
  terminal: '<path d="m5.5 7.5 4.5 4.5-4.5 4.5"/><path d="M12 16.5h6.5"/>',
  code: '<path d="m8 8.5-3.5 3.5L8 15.5"/><path d="m16 8.5 3.5 3.5-3.5 3.5"/><path d="m13.5 6.5-3 11"/>',
  branch: '<circle cx="6.5" cy="6" r="2"/><circle cx="17.5" cy="6" r="2"/><circle cx="6.5" cy="18" r="2"/><path d="M6.5 8v8"/><path d="M17.5 8a5.5 5.5 0 0 1-5.5 5.5H6.5"/>',
  focus:
    '<path d="M12 3.5 14 10l6.5 2-6.5 2-2 6.5-2-6.5L3.5 12 10 10z"/><circle cx="12" cy="12" r="1.15" fill="currentColor" stroke="none"/>',
  blocked: '<circle cx="12" cy="12" r="8.5"/><path d="m7 7 10 10"/>',
  copy: '<rect x="9" y="9" width="10.5" height="10.5" rx="1.5"/><path d="M5.5 15H5a1.5 1.5 0 0 1-1.5-1.5V5A1.5 1.5 0 0 1 5 3.5h8.5A1.5 1.5 0 0 1 15 5v.5"/>',
  compass: '<circle cx="12" cy="12" r="8.5"/><polygon points="15.8 8.2 13.7 13.7 8.2 15.8 10.3 10.3 15.8 8.2"/>',
  release: '<path d="M20.2 13.4 12 21.6l-8.2-8.2A1.8 1.8 0 0 1 3.2 12V5a1.8 1.8 0 0 1 1.8-1.8H12a1.8 1.8 0 0 1 1.3.5l6.9 6.9a1.8 1.8 0 0 1 0 2.8z"/><circle cx="7.8" cy="7.8" r="1.1" fill="currentColor" stroke="none"/>',
  archive: '<rect x="3.5" y="4.5" width="17" height="3.8" rx="1"/><path d="M5.5 8.3V18a1.5 1.5 0 0 0 1.5 1.5h10a1.5 1.5 0 0 0 1.5-1.5V8.3"/><path d="M10 12.5h4"/>',
  unlink: '<path d="m18.5 12.2 1.7-1.7a3.8 3.8 0 0 0-5.4-5.4l-1.7 1.7"/><path d="m5.5 11.8-1.7 1.7a3.8 3.8 0 0 0 5.4 5.4l1.7-1.7"/><path d="m8.2 8.2 7.6 7.6"/>',
  edit: '<path d="M13.5 20H20"/><path d="M15.8 4.8a1.9 1.9 0 0 1 2.7 2.7L8.2 17.8 4.5 19l1.2-3.7z"/>',
  bandaid:
    '<rect x="3.2" y="8.4" width="17.6" height="7.2" rx="3.6" transform="rotate(-38 12 12)"/><path d="m9.5 9.5 5 5"/><path d="m14.5 9.5-5 5"/>',
  "star-compass":
    '<circle cx="12" cy="12" r="8.8" stroke-dasharray="2.4 2.8"/><path d="M12 3.4 13.8 10.2 20.6 12 13.8 13.8 12 20.6 10.2 13.8 3.4 12 10.2 10.2Z"/>',
  "legend-orbit":
    '<circle cx="12" cy="12" r="8.8" stroke-opacity="0.38"/><circle cx="12" cy="12" r="4.6"/><circle cx="12" cy="12" r="1.4" fill="currentColor" stroke="none"/>',
  "legend-alert":
    '<circle cx="12" cy="12" r="7.5" stroke-dasharray="3 2.5"/><path d="M12 7.2 13.4 10.6 16.8 12 13.4 13.4 12 16.8 10.6 13.4 7.2 12 10.6 10.6Z" fill="currentColor" stroke="none"/>',
  "legend-moon":
    '<circle cx="10.2" cy="13.2" r="4.2"/><circle cx="17.8" cy="6.6" r="2.2" fill="currentColor" stroke="none"/><path d="M14.2 5.4A7.6 7.6 0 0 0 6.5 7.6" stroke-opacity="0.45"/>',
  "legend-private":
    '<circle cx="12" cy="12" r="8.2"/><circle cx="12" cy="12" r="3.4" fill="currentColor" stroke="none"/>',
  "legend-survey":
    '<circle cx="12" cy="12" r="8.2" stroke-dasharray="2.6 3" stroke-opacity="0.55"/><circle cx="12" cy="12" r="3.8"/><circle cx="12" cy="12" r="1" fill="currentColor" stroke="none"/>',
};

export function icon(name: IconName, size = 16, className = ""): string {
  return `<svg class="icon ${className}" width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.45" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${paths[name]}</svg>`;
}

export function brandMark(size = 22): string {
  return `<img class="brand-mark" width="${size}" height="${size}" src="${brandIcon}" alt="" draggable="false">`;
}

/** Sculptural Maisei Planetarium astrolabe mark matching the app icon. */
export function mygoCompassEmblem(size = 24): string {
  return `<svg class="mygo-emblem" width="${size}" height="${size}" viewBox="0 0 28 28" fill="none" aria-hidden="true">
    <rect x="0.75" y="0.75" width="26.5" height="26.5" rx="6" fill="#070B14" stroke="#26344E" stroke-width="1.2"/>
    <circle cx="14" cy="14" r="9.2" stroke="rgba(238,242,250,0.24)" stroke-width="0.9"/>
    <circle cx="14" cy="14" r="5.4" stroke="#E09858" stroke-opacity="0.82" stroke-width="1" stroke-dasharray="2.6 2.1"/>
    <path d="M14 5.2L15.4 12.6L22.8 14L15.4 15.4L14 22.8L12.6 15.4L5.2 14L12.6 12.6Z" fill="#EEF2FA"/>
    <circle cx="14" cy="14" r="1.1" fill="#070B14"/>
    <circle cx="20.5" cy="7.5" r="2.1" fill="#E09858"/>
    <circle cx="7.5" cy="20.5" r="1.5" fill="#77BBDD"/>
  </svg>`;
}

/** Five tilted exclamation marks in the official 5 MyGO!!!!! member colors. */
export function mygoFiveMarks(extraClass = ""): string {
  return `<span class="mygo-marks ${extraClass}" aria-hidden="true" title="MyGO!!!!! 五人应援色：高松灯 · 千早爱音 · 要乐奈 · 长崎爽世 · 椎名立希">
    <i class="mk-1"></i><i class="mk-2"></i><i class="mk-3"></i><i class="mk-4"></i><i class="mk-5"></i>
  </span>`;
}

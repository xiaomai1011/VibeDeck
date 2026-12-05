import DOMPurify from "dompurify";

const readmeTags = [
  "a", "blockquote", "br", "code", "del", "div", "em", "h1", "h2", "h3", "h4", "h5", "h6",
  "hr", "li", "ol", "p", "pre", "span", "strong", "sup", "table", "tbody", "td", "th", "thead", "tr", "ul",
];
const readmeAttrs = [
  "align", "aria-checked", "aria-disabled", "class",
  "data-readme-badge", "data-readme-image",
  "href", "id", "role", "start", "title",
];
const imageHosts = new Set(["raw.githubusercontent.com", "user-images.githubusercontent.com", "avatars.githubusercontent.com"]);
const imageTypes = new Set(["image/avif", "image/gif", "image/jpeg", "image/png", "image/webp"]);
const maxImageBytes = 4 * 1024 * 1024;
const maxPreviewHTML = 2 * 1024 * 1024;

type ReadmeActions = {
  open: (url: string) => Promise<unknown>;
  notify: (message: string) => void;
  original: URL | null;
  unavailableMessage?: string;
};

function openReadmeLink(url: URL, actions: ReadmeActions): void {
  void actions.open(url.href).catch(() => actions.notify("无法打开链接。"));
}

export function webURL(raw: string | null): URL | null {
  if (!raw || raw.length > 4096 || !/^https?:\/\//i.test(raw) || /[\s\p{Cc}\\]/u.test(raw)) return null;
  try {
    const url = new URL(raw);
    return url.hostname && !url.username && !url.password && url.port !== "0" ? url : null;
  } catch {
    return null;
  }
}

function stripAnchorNoise(raw: string): string {
  return raw.replace(/\uFE0F/g, "");
}

function normalizeAnchorKey(raw: string): string {
  return stripAnchorNoise(raw.normalize("NFKC"))
    .toLowerCase()
    .replace(/^-+/, "");
}

function slugAnchorKey(raw: string): string {
  return normalizeAnchorKey(raw)
    .replace(/[^\p{L}\p{N}_-]+/gu, "")
    .replace(/^-+/, "");
}

// The detached fragment has no resource elements or active hrefs when it is
// mounted. Links and images become app-owned buttons with closed-over actions.
export function mountReadme(root: HTMLElement, markup: string, actions: ReadmeActions): () => void {
  const lifetime = new AbortController();
  const imageURLs = new Set<string>();
  const dispose = () => {
    lifetime.abort();
    for (const url of imageURLs) URL.revokeObjectURL(url);
  };
  try {
    if (!DOMPurify.isSupported || markup.length > maxPreviewHTML) throw new Error("README preview unavailable");
    const template = document.createElement("template");
    template.innerHTML = markup;
    const fragment = DOMPurify.sanitize(template.content, {
      ALLOWED_TAGS: readmeTags,
      ALLOWED_ATTR: readmeAttrs,
      ALLOW_ARIA_ATTR: false,
      ALLOW_DATA_ATTR: false,
      RETURN_DOM_FRAGMENT: true,
    });
    const anchors = new Map<string, HTMLElement>();
    const strippedAnchors = new Map<string, HTMLElement>();
    const normalizedAnchors = new Map<string, HTMLElement>();
    const slugAnchors = new Map<string, HTMLElement>();
    for (const element of fragment.querySelectorAll<HTMLElement>("[id]")) {
      if (element.id && /^(?:H[1-6]|LI|SUP)$/.test(element.tagName)) {
        if (!anchors.has(element.id)) anchors.set(element.id, element);
        const stripped = stripAnchorNoise(element.id);
        if (stripped && !strippedAnchors.has(stripped)) strippedAnchors.set(stripped, element);
        const normalized = normalizeAnchorKey(element.id);
        if (normalized && !normalizedAnchors.has(normalized)) normalizedAnchors.set(normalized, element);
        const slugged = slugAnchorKey(element.id);
        if (slugged && !slugAnchors.has(slugged)) slugAnchors.set(slugged, element);
      }
      element.removeAttribute("id");
    }
    for (const element of fragment.querySelectorAll<HTMLElement>("[class]")) {
      if (element.matches("span.readme-task-checkbox")) element.className = "readme-task-checkbox";
      else if (!(element.tagName === "CODE" && /^language-[a-z0-9_+-]{1,40}$/i.test(element.className))) element.removeAttribute("class");
    }
    for (const element of fragment.querySelectorAll<HTMLElement>("[role], [aria-checked], [aria-disabled]")) {
      if (element.matches("span.readme-task-checkbox") && element.getAttribute("aria-checked") === "true") {
        element.setAttribute("role", "checkbox");
        element.setAttribute("aria-disabled", "true");
      } else if (element.matches("span.readme-task-checkbox") && element.getAttribute("aria-checked") === "false") {
        element.setAttribute("role", "checkbox");
        element.setAttribute("aria-disabled", "true");
      } else {
        element.removeAttribute("role");
        element.removeAttribute("aria-checked");
        element.removeAttribute("aria-disabled");
      }
    }
    for (const anchor of fragment.querySelectorAll("a")) {
      const target = anchor.getAttribute("href");
      let section: HTMLElement | undefined;
      if (target?.startsWith("#")) {
        try {
          const decoded = decodeURIComponent(target.slice(1));
          const stripped = stripAnchorNoise(decoded);
          const normalized = normalizeAnchorKey(decoded);
          const slugged = slugAnchorKey(decoded);
          section =
            anchors.get(decoded) ??
            anchors.get(stripped) ??
            strippedAnchors.get(stripped) ??
            (normalized ? normalizedAnchors.get(normalized) : undefined) ??
            (slugged ? slugAnchors.get(slugged) : undefined);
        } catch {
          /* invalid fragment */
        }
      }
      const url = webURL(target);
      const label = anchor.textContent?.trim() || "查看链接";
      if (!section && !url) {
        anchor.replaceWith(document.createTextNode(label));
        continue;
      }
      const link = document.createElement("button");
      link.className = "readme-link";
      link.type = "button";
      link.textContent = label;
      const isImage = anchor.getAttribute("data-readme-image") === "1";
      const isBadge = anchor.getAttribute("data-readme-badge") === "1";
      if (isImage && url) {
        link.classList.add("readme-image-link");
        link.title = inlineImageAllowed(url) ? "加载 GitHub 图片" : "在系统浏览器中查看图片";
      } else if (isBadge && url) {
        link.classList.add("readme-badge-link");
        link.title = "在系统浏览器中打开链接";
      }
      link.addEventListener("click", () => {
        if (section) {
          section.tabIndex = -1;
          section.focus({ preventScroll: true });
          section.scrollIntoView({ block: "nearest" });
        } else if (url && isImage && inlineImageAllowed(url)) {
          void loadReadmeImage(link, url, label, lifetime.signal, imageURLs, actions);
        } else if (url) {
          openReadmeLink(url, actions);
        }
      });
      anchor.replaceWith(link);
    }
    root.replaceChildren(fragment);
  } catch {
    const notice = document.createElement("p");
    notice.textContent = actions.unavailableMessage ?? "README 暂时无法预览。";
    root.replaceChildren(notice);
    if (actions.original) {
      const original = actions.original;
      const link = document.createElement("button");
      link.type = "button";
      link.className = "readme-link";
      link.textContent = "在 GitHub 查看原文";
      link.addEventListener("click", () => openReadmeLink(original, actions));
      root.append(link);
    }
  }
  return dispose;
}

function inlineImageAllowed(url: URL): boolean {
  return url.protocol === "https:" && !url.port && !url.search && imageHosts.has(url.hostname) && !/\.svg$/i.test(url.pathname);
}

async function loadReadmeImage(
  trigger: HTMLButtonElement,
  url: URL,
  alt: string,
  signal: AbortSignal,
  imageURLs: Set<string>,
  actions: ReadmeActions,
): Promise<void> {
  trigger.disabled = true;
  trigger.setAttribute("aria-busy", "true");
  try {
    const response = await fetch(url.href, {
      credentials: "omit",
      redirect: "error",
      referrerPolicy: "no-referrer",
      signal: AbortSignal.any([signal, AbortSignal.timeout(10_000)]),
    });
    const type = (response.headers.get("content-type") ?? "").split(";", 1)[0].trim().toLowerCase();
    if (!response.ok || response.redirected || response.url !== url.href.split("#", 1)[0] || !imageTypes.has(type) || !response.body ||
        Number(response.headers.get("content-length")) > maxImageBytes) throw new Error("Image unavailable");
    const reader = response.body.getReader();
    const bytes = new Uint8Array(maxImageBytes);
    let length = 0;
    try {
      for (;;) {
        const { value, done } = await reader.read();
        if (done) break;
        if (length + value.length > maxImageBytes) throw new Error("Image exceeds preview limit");
        bytes.set(value, length);
        length += value.length;
      }
    } finally {
      void reader.cancel().catch(() => {});
      reader.releaseLock();
    }
    if (signal.aborted || !trigger.isConnected) return;
    const src = URL.createObjectURL(new Blob([bytes.subarray(0, length)], { type }));
    imageURLs.add(src);
    const image = document.createElement("img");
    image.alt = alt;
    image.decoding = "async";
    image.addEventListener("error", () => {
      image.replaceWith(trigger);
      imageURLs.delete(src);
      URL.revokeObjectURL(src);
      if (!signal.aborted) actions.notify("图片无法预览。可在 GitHub 查看原图。");
    }, { once: true });
    image.src = src;
    trigger.replaceWith(image);
  } catch {
    if (!signal.aborted) actions.notify("图片无法预览。可在 GitHub 查看原图。");
  } finally {
    trigger.disabled = false;
    trigger.removeAttribute("aria-busy");
  }
}

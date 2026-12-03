// Browser-level regression for the README sanitizer. Uses the locally
// installed Edge/WebView2 Chromium and bundles the real src/readme.ts entry.
import { build } from "vite";
import { createServer } from "node:http";
import { readFile } from "node:fs/promises";
import { createRequire } from "node:module";
import { resolve } from "node:path";
import { pathToFileURL } from "node:url";

const root = process.cwd();
const outDir = resolve(root, "build/readme-test");
await build({
  configFile: false,
  root,
  logLevel: "silent",
  build: {
    lib: { entry: resolve(root, "src/readme.ts"), formats: ["es"], fileName: "readme" },
    outDir,
    emptyOutDir: true,
    minify: false,
    rollupOptions: { output: { entryFileNames: "readme.mjs" } },
  },
});

const bundle = await readFile(resolve(outDir, "readme.mjs"));
const origin = await new Promise((resolveOrigin) => {
  const server = createServer((request, response) => {
    if (request.url === "/readme.mjs") {
      response.writeHead(200, { "content-type": "text/javascript", "cache-control": "no-store" });
      response.end(bundle);
      return;
    }
    response.writeHead(200, { "content-type": "text/html; charset=utf-8" });
    response.end('<!doctype html><meta charset="utf-8"><body></body>');
  });
  server.listen(0, "127.0.0.1", () => resolveOrigin({ server, url: `http://127.0.0.1:${server.address().port}/` }));
});
const requireFromStudyNext = createRequire(resolve(root, "../studynext/package.json"));
const { chromium } = requireFromStudyNext("playwright-core");
const browser = await chromium.launch({
  executablePath: "C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe",
  headless: true,
});

try {
  const page = await browser.newPage();
  await page.goto(origin.url);
  const result = await page.evaluate(async () => {
    const { mountReadme, webURL } = await import("/readme.mjs");
    const opened = [];
    const notices = [];
    const actions = { open: async (url) => opened.push(url), notify: (message) => notices.push(message), original: null };
    const hostile = document.createElement("div");
    mountReadme(hostile, `
      <h1 id="intro">Intro</h1>
      <script>window.__readmeScript = true</script>
      <img src=x onerror="window.__readmeImage = true">
      <a href="javascript:alert(1)">bad</a>
      <a href="https://github.com/example/repo">safe</a>
      <div style="background:url(javascript:alert(1))" onclick="alert(1)">styled</div>
      <iframe srcdoc="<script>alert(1)</script>"></iframe>
    `, actions);
    const safe = document.createElement("div");
    document.body.append(safe);
    mountReadme(safe, `
      <h1 id="intro">Intro</h1>
      <h2 id="-免责声明请先读这一段">免责声明</h2>
      <a href="#intro">jump</a>
      <a href="#%EF%B8%8F-免责声明请先读这一段">跳转免责声明</a>
      <a href="https://github.com/example/repo">GitHub</a>
      <a data-readme-image="1" href="https://raw.githubusercontent.com/example/repo/main/pic.png">pic</a>
      <a data-readme-badge="1" href="https://github.com/example/repo/blob/main/LICENSE">[License]</a>
    `, actions);
    const buttons = [...safe.querySelectorAll("button")];
    const vsAnchorBtn = buttons.find((btn) => btn.textContent === "跳转免责声明");
    const externalBtn = buttons.find((btn) => btn.textContent === "GitHub");
    const badgeBtn = safe.querySelector("button.readme-link.readme-badge-link");
    vsAnchorBtn?.click();
    const focusedHeadingText = document.activeElement?.tagName === "H2" ? document.activeElement.textContent : null;
    externalBtn?.click();
    badgeBtn?.click();
    await new Promise((resolve) => setTimeout(resolve, 0));
    return {
      hostileHTML: hostile.innerHTML,
      hostileHasScript: hostile.querySelectorAll("script,iframe,img").length,
      hostileHasEvent: /onerror|onclick|javascript:/i.test(hostile.innerHTML),
      hostileLinks: hostile.querySelectorAll("a").length,
      safeLinks: safe.querySelectorAll("a").length,
      safeButtons: buttons.length,
      safeImageButton: Boolean(safe.querySelector("button.readme-image-link")),
      safeBadgeButton: Boolean(badgeBtn),
      safeBadgeText: badgeBtn?.textContent ?? null,
      safeVsAnchorButton: Boolean(vsAnchorBtn),
      focusedHeadingText,
      opened,
      notices,
      webURL: {
        javascript: webURL("javascript:alert(1)"),
        data: webURL("data:text/html,x"),
        relative: webURL("/relative"),
        https: webURL("https://github.com/example/repo")?.href ?? null,
      },
    };
  });
  const fail = (message) => { throw new Error(message); };
  if (result.hostileHasScript !== 0 || result.hostileHasEvent || result.hostileLinks !== 0) fail("hostile README markup survived sanitization");
  if (result.safeLinks !== 0 || result.safeButtons !== 5 || !result.safeImageButton) fail("safe README controls were not converted");
  if (!result.safeBadgeButton || result.safeBadgeText !== "[License]") fail("README badge link was not rendered as button.readme-link.readme-badge-link");
  if (!result.safeVsAnchorButton || result.focusedHeadingText !== "免责声明") fail("variation-selector #anchor did not resolve to heading");
  if (result.opened[0] !== "https://github.com/example/repo") fail("safe external link did not use the app action");
  if (result.opened[1] !== "https://github.com/example/repo/blob/main/LICENSE") fail("README badge click did not invoke safe external action");
  if (result.webURL.javascript !== null || result.webURL.data !== null || result.webURL.relative !== null) fail("unsafe URL accepted");
  if (result.webURL.https !== "https://github.com/example/repo") fail("valid HTTPS URL rejected");
  console.log("PASS README sanitizer browser regression", JSON.stringify(result));
} finally {
  await browser.close();
  origin.server.close();
}

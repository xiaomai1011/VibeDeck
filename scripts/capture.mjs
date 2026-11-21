import net from "node:net";
import fs from "node:fs";

const [hash = "#/overview", file = "shots/page.png", theme = ""] = process.argv.slice(2);
fs.mkdirSync("shots", { recursive: true });

const socket = net.connect(9000, "127.0.0.1");
let buffer = "";
let nextId = 1;
const pending = new Map();
socket.setEncoding("utf8");
socket.on("data", (chunk) => {
  buffer += chunk;
  let i;
  while ((i = buffer.indexOf("\n")) >= 0) {
    const line = buffer.slice(0, i);
    buffer = buffer.slice(i + 1);
    if (!line.trim()) continue;
    const msg = JSON.parse(line);
    const done = pending.get(msg.id);
    if (done) {
      pending.delete(msg.id);
      done(msg);
    }
  }
});
function request(method, params) {
  return new Promise((resolve, reject) => {
    const id = nextId++;
    pending.set(id, (msg) => {
      if (msg.error) reject(new Error(`${method}: ${JSON.stringify(msg.error)}`));
      else resolve(msg.result ?? {});
    });
    socket.write(JSON.stringify({ id, method, params }) + "\n");
  });
}
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

socket.on("connect", async () => {
  try {
    const { windows } = await request("windows");
    const win = windows.find((w) => w.title?.includes("VibeDeck")) ?? windows[0];
    if (!win) throw new Error("no window");
    await request("eval", {
      window: win.id,
      script: `location.hash = ${JSON.stringify(hash)}; ${
        theme ? `document.documentElement.dataset.theme = ${JSON.stringify(theme)};` : ""
      } true`,
    });
    await sleep(700);
    await request("idle", { window: win.id, timeout: 5000 });
    const info = await request("eval", {
      window: win.id,
      script: `JSON.stringify({title: document.title, hash: location.hash, scrollHeight: document.documentElement.scrollHeight, text: document.body.innerText.slice(0, 260)})`,
    });
    const shot = await request("capture", { window: win.id });
    fs.writeFileSync(file, Buffer.from(shot.png, "base64"));
    console.log(file, shot.width, shot.height, info.value);
  } catch (error) {
    console.error("ERROR", error);
    process.exitCode = 1;
  } finally {
    socket.end();
  }
});
socket.on("error", (error) => {
  console.error(error);
  process.exit(1);
});

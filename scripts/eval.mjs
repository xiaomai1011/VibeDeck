import net from "node:net";

const script = process.argv[2] ?? "document.title";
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
    pending.set(id, (msg) => (msg.error ? reject(new Error(JSON.stringify(msg.error))) : resolve(msg.result ?? {})));
    socket.write(JSON.stringify({ id, method, params }) + "\n");
  });
}
socket.on("connect", async () => {
  try {
    const { windows } = await request("windows");
    const win = windows.find((w) => w.title?.includes("VibeDeck")) ?? windows[0];
    const result = await request("eval", { window: win.id, script });
    console.log(typeof result.value === "string" ? result.value : JSON.stringify(result.value, null, 2));
  } catch (error) {
    console.error(error);
    process.exitCode = 1;
  } finally {
    socket.end();
  }
});
socket.on("error", (error) => {
  console.error(error);
  process.exit(1);
});

import { fileURLToPath } from "node:url";
import { defineConfig, mergeConfig } from "vite";
import mygo from "./vite.config.ts";

export default defineConfig(mergeConfig(mygo, {
  resolve: {
    alias: [{
      find: "mygo-runtime",
      replacement: fileURLToPath(new URL("./src/electron-runtime.ts", import.meta.url)),
    }],
  },
}));

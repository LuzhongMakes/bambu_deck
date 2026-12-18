import { defineConfig, type Plugin } from "vite";
import vue from "@vitejs/plugin-vue";

// gcode-parser ships its pure parseLine and Node stream APIs in the same entry.
// Only its line parser is used here. Keep Node-only dependencies out of the browser worker.
function browserGcode(): Plugin {
  const virtual = "\0gcode-node-only";
  return {
    name: "gcode-browser",
    enforce: "pre",
    resolveId(id, importer) {
      if (importer?.split("\\").join("/").includes("/gcode-parser/dist/esm/") && ["fs", "events", "timers", "stream"].includes(id)) return virtual;
    },
    load(id) {
      if (id === virtual) return "export default {}; export class Transform {}";
    }
  };
}

export default defineConfig({
  plugins: [vue(), browserGcode()],
  optimizeDeps: { exclude: ["gcode-parser"] },
  worker: { plugins: () => [browserGcode()] },
  base: "/static/element-ui/",
  build: {
    outDir: "../static/element-ui",
    emptyOutDir: true,
    manifest: true,
    rollupOptions: {
      input: "src/main.ts"
    }
  },
  server: {
    host: "127.0.0.1",
    port: 5173,
    proxy: {
      "/api": "http://127.0.0.1:8020"
    }
  }
});

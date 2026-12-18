import { defineConfig } from "vite";
import uniModule from "@dcloudio/vite-plugin-uni";

const uni = (typeof uniModule === "function" ? uniModule : (uniModule as unknown as { default: typeof uniModule }).default);

export default defineConfig({
  plugins: [uni()],
  base: "/static/h5/",
  server: {
    host: "127.0.0.1",
    port: 5175,
    proxy: {
      "/api": "http://127.0.0.1:8020"
    }
  }
});

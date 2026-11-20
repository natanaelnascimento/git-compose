import { defineConfig } from "vite";
export default defineConfig({
  build: { outDir: "static", emptyOutDir: true },
  server: { proxy: { "/web": "http://127.0.0.1:8080" } },
});

import tailwindcss from "@tailwindcss/vite"
import react from "@vitejs/plugin-react"
import { defineConfig } from "vite"

export default defineConfig({
  plugins: [react(), tailwindcss()],
  build: {
    outDir: "../internal/webui/static",
    emptyOutDir: false,
    chunkSizeWarningLimit: 4096,
    license: { fileName: ".vite/licenses.md" },
  },
  server: {
    proxy: {
      "/api": { target: "http://localhost:8080", ws: true },
      "/mcp": "http://localhost:8080",
      "/media": "http://localhost:8080",
    },
  },
})

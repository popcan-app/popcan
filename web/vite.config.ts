import tailwindcss from "@tailwindcss/vite"
import react from "@vitejs/plugin-react"
import { defineConfig, type Plugin } from "vite"
import { isStartKey } from "./src/i18n/start"
import en from "./vendor/translations/locales/en"

const words = (start: boolean) =>
  `export default ${JSON.stringify(Object.fromEntries(Object.entries(en).filter(([key]) => isStartKey(key) === start)))}`

const splitWords: Plugin = {
  name: "popcan-split-words",
  enforce: "pre",
  transform(_, id) {
    if (id.endsWith("/vendor/translations/locales/en.ts")) return { code: words(true), map: null }
    if (id.endsWith("/src/i18n/later.ts")) return { code: words(false), map: null }
    return null
  },
}

export default defineConfig({
  plugins: [splitWords, react(), tailwindcss()],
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

import { join } from "node:path"
import { fileURLToPath } from "node:url"
import { build } from "vite"

const web = fileURLToPath(new URL("./", import.meta.url))

const result = await build({
  root: web,
  configFile: false,
  logLevel: "warn",
  publicDir: false,
  build: {
    write: false,
    rolldownOptions: {
      input: join(web, "src/push/worker.entry.ts"),
      output: { format: "iife", codeSplitting: false },
    },
  },
})
const bundle = Array.isArray(result) ? result[0] : result
if (!bundle || !("output" in bundle)) throw new Error("push worker: nothing was built")
const [script, ...rest] = bundle.output
if (script.type !== "chunk" || rest.length > 0) throw new Error("push worker: want one script")
await Bun.write(join(web, "../internal/webui/static/push-worker.js"), script.code)
console.log(`push-worker.js  ${script.code.length} bytes`)

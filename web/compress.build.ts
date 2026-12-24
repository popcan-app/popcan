import { fileURLToPath } from "node:url"
import { compressAssets } from "./compress"

const s = compressAssets(fileURLToPath(new URL("../internal/webui/static/assets", import.meta.url)))
if (s.files === 0) throw new Error("the panel has no assets to compress")
const kB = (n: number) => `${Math.round(n / 1000)} kB`
console.log(`${s.files} assets  ${kB(s.raw)}, Brotli ${kB(s.br)}, gzip ${kB(s.gzip)}`)

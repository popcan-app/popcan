import { readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs"
import { join } from "node:path"
import { brotliCompressSync, constants, gzipSync } from "node:zlib"

const TEXT = /\.(js|css|svg|json|wasm)$/

/** Puts a Brotli and a gzip copy in the place of every text file; the server unpacks the gzip one for a client that takes neither. */
export function compressAssets(dir: string): { files: number; raw: number; br: number; gzip: number } {
  const sum = { files: 0, raw: 0, br: 0, gzip: 0 }
  for (const name of readdirSync(dir)) {
    if (!TEXT.test(name)) continue
    const path = join(dir, name)
    const raw = readFileSync(path)
    const br = brotliCompressSync(raw, { params: { [constants.BROTLI_PARAM_SIZE_HINT]: raw.length } })
    const gzip = gzipSync(raw, { level: 9 })
    writeFileSync(`${path}.br`, br)
    writeFileSync(`${path}.gz`, gzip)
    rmSync(path)
    sum.files++
    sum.raw += raw.length
    sum.br += br.length
    sum.gzip += gzip.length
  }
  return sum
}

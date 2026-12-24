import { expect, test } from "bun:test"
import { mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs"
import { tmpdir } from "node:os"
import { join } from "node:path"
import { brotliDecompressSync, gunzipSync } from "node:zlib"
import { compressAssets } from "./compress"

test("text assets are kept only compressed, fonts stay as they are", () => {
  const dir = mkdtempSync(join(tmpdir(), "assets-"))
  try {
    const script = "export const words = 'the same words';\n".repeat(200)
    writeFileSync(join(dir, "index-abc.js"), script)
    writeFileSync(join(dir, "face.woff2"), "font")
    const sum = compressAssets(dir)
    expect(readdirSync(dir).toSorted()).toEqual(["face.woff2", "index-abc.js.br", "index-abc.js.gz"])
    expect(brotliDecompressSync(readFileSync(join(dir, "index-abc.js.br"))).toString()).toBe(script)
    expect(gunzipSync(readFileSync(join(dir, "index-abc.js.gz"))).toString()).toBe(script)
    expect(sum).toMatchObject({ files: 1, raw: script.length })
    expect(sum.br).toBeLessThan(sum.raw / 10)
    expect(compressAssets(dir).files).toBe(0)
  } finally {
    rmSync(dir, { recursive: true })
  }
})

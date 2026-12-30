import { expect, test } from "bun:test"
import type { SpeechAsset } from "../../api/api.gen"
import { Files, PART_BYTES, total, type FilesDeps, type Store } from "./files"
import { lineFree, runs } from "./busy"

const sha = (b: Uint8Array) => new Bun.CryptoHasher("sha256").update(b).digest("hex")
const bytes = (n: number, seed: number) => Uint8Array.from({ length: n }, (_, i) => (i * 31 + seed) % 251)
const asset = (file: string, b: Uint8Array): SpeechAsset => ({ file, bytes: b.length, sha256: sha(b) })

function setUp(served: Uint8Array[], answer?: (path: string, range: string) => Response | undefined) {
  const kept = new Map<string, Blob>()
  const asked: string[] = []
  const store = {
    match: (path: string) => Promise.resolve(kept.has(path) ? new Response(kept.get(path)) : undefined),
    put: async (path: string, r: Response) => void kept.set(path, await r.blob()),
    delete: (r: string | Request) =>
      Promise.resolve(kept.delete(typeof r === "string" ? r : r.url.replace("http://localhost", ""))),
    keys: () => Promise.resolve([...kept.keys()].map((path) => new Request(`http://localhost${path}`))),
  } as unknown as Store
  const deps: FilesDeps = {
    open: () => Promise.resolve(store),
    clear: () => Promise.resolve(kept.clear()),
    fetch: async (path, init) => {
      init.signal?.throwIfAborted()
      const range = (init.headers as Record<string, string>)["Range"]!
      asked.push(range)
      const other = answer?.(path, range)
      if (other) return other
      const [, from = "0", to = "0"] = /bytes=(\d+)-(\d+)/.exec(range) ?? []
      const file = served.find((b) => path.endsWith(sha(b)))
      if (!file) return new Response(null, { status: 404 })
      return new Response(file.slice(Number(from), Number(to) + 1), { status: 206 })
    },
    digest: (data) => crypto.subtle.digest("SHA-256", data),
    free: () => Promise.resolve(),
    sleep: () => Promise.resolve(),
    now: () => 0,
  }
  return { files: new Files(deps), kept, asked }
}

const failure = (p: Promise<unknown>) => p.then(() => "none", String)

const go = () => new AbortController().signal
const big = bytes(PART_BYTES + 10, 1)
const small = bytes(100, 2)
const list = [asset("model", big), asset("clip", small)]

test("files come in parts, are compared and stay whole", async () => {
  const { files, kept, asked } = setUp([big, small])
  const steps: number[] = []
  expect(await files.have(list)).toEqual({ bytes: 0, whole: false })
  await files.fetch(list, () => steps.push(kept.size), go())
  expect(asked).toEqual([`bytes=0-${PART_BYTES - 1}`, `bytes=${PART_BYTES}-${PART_BYTES + 9}`, "bytes=0-99"])
  expect(kept.size).toBe(2)
  expect(await files.have(list)).toEqual({ bytes: total(list), whole: true })
  expect(sha(new Uint8Array((await files.read(list[0]!))!))).toBe(list[0]!.sha256)
  await files.fetch(list, () => steps.push(0), go())
  expect(asked).toHaveLength(3)
})

test("after a break only what is missing comes", async () => {
  const stop = new AbortController()
  const { files, asked } = setUp([big, small])
  expect(await failure(files.fetch(list, () => stop.abort(), stop.signal))).toContain("abort")
  expect(await files.have(list)).toEqual({ bytes: PART_BYTES, whole: false })
  await files.fetch(list, () => {}, go())
  expect(asked.filter((r) => r.startsWith("bytes=0-4"))).toHaveLength(1)
  expect((await files.have(list)).whole).toBe(true)
})

test("a line that breaks is tried again, a file that is gone is not", async () => {
  let failures = 0
  const { files } = setUp([small], () => {
    if (failures++ < 2) throw new TypeError("network")
    return undefined
  })
  await files.fetch([list[1]!], () => {}, go())
  expect(failures).toBe(3)
  expect(await failure(files.fetch([list[0]!], () => {}, go()))).toContain("404")
})

test("a file with another checksum is not kept", async () => {
  const { files, kept } = setUp([small], () => new Response(bytes(100, 9), { status: 206 }))
  expect(await failure(files.fetch([list[1]!], () => {}, go()))).toContain("not the file")
  expect(kept.size).toBe(0)
})

test("a file the browser damaged counts as missing, and old files go", async () => {
  const { files, kept } = setUp([big, small])
  await files.fetch(list, () => {}, go())
  const path = [...kept.keys()][1]!
  kept.set(path, new Blob([bytes(100, 9)]))
  expect(await files.read(list[1]!)).toBeUndefined()
  expect((await files.have(list)).whole).toBe(false)
  await files.fetch([list[1]!], () => {}, go())
  expect([...kept.keys()]).toEqual([path])
})

test("a slow line waits while a call or the picture needs it", async () => {
  const signal = go()
  const done = runs("call")
  await lineFree(undefined, signal)
  await lineFree(1000, signal)
  let free = false
  runs("captions")()
  const waits = lineFree(10_000, signal).then(() => (free = true))
  await Bun.sleep(1)
  expect(free).toBe(false)
  done()
  await waits
  const stop = new AbortController()
  const other = runs("picture")
  const stopped = lineFree(10_000, stop.signal)
  stop.abort()
  expect(await failure(stopped)).toContain("abort")
  other()
})

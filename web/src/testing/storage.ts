import type {
  BucketCard,
  BucketDetail,
  BucketFile,
  BucketMove,
  BucketMoveBack,
  BucketMovePlan,
  BucketUpload,
  StorageAdd,
  StorageAsk,
  StorageCan,
  StorageCard,
  StorageOffer,
  StoragesPage,
  StorageTry,
} from "../api/api.gen"

export const GB = 2 ** 30
export const NOW = Math.floor(Date.now() / 1000)
const DAY = 86_400

export const can = (more: Partial<StorageCan> = {}): StorageCan => ({
  copyParts: "yes",
  ifMatch: "yes",
  ifNoneMatch: "yes",
  listBuckets: "yes",
  makeBuckets: "yes",
  parts: "yes",
  refusesHalf: "yes",
  tags: "yes",
  tried: NOW - 600,
  ...more,
})

export const home = (more: Partial<StorageCard> = {}): StorageCard => ({
  affected: [],
  buckets: 0,
  can: can(),
  free: 412 * GB,
  id: "sto_home",
  kind: "own",
  measured: NOW - 60,
  name: "Home storage",
  plain: false,
  since: NOW - DAY,
  state: "works",
  total: 600 * GB,
  used: 188 * GB,
  usual: true,
  ...more,
})

export const cloud = (more: Partial<StorageCard> = {}): StorageCard => ({
  ...home(),
  address: "https://acc.r2.example.com",
  free: 0,
  id: "sto_cloud",
  kind: "outside",
  name: "Cloud",
  provider: "r2",
  total: 0,
  used: 64 * GB,
  usual: false,
  warning: "no-backup",
  ...more,
})

export const bucket = (more: Partial<BucketCard> = {}): BucketCard => ({
  app: "karakeep",
  bytes: 38 * GB,
  files: 41_208,
  kind: "own",
  measured: NOW - 60,
  name: "karakeep-files",
  state: "works",
  storage: "sto_home",
  storageName: "Home storage",
  title: "Karakeep",
  ...more,
})

export const plan = (more: Partial<BucketMovePlan> = {}): BucketMovePlan => ({
  bad: [],
  badCount: 0,
  bytes: 38 * GB,
  endsBackup: true,
  files: 41_208,
  free: 0,
  largest: GB,
  marks: 312,
  needs: 42 * GB,
  older: 0,
  prices: "https://prices.example.com",
  reads: 38 * GB,
  requests: 41_500,
  seconds: 7_200,
  tags: false,
  ...more,
})

export const move = (more: Partial<BucketMove> = {}): BucketMove => ({
  again: 0,
  back: false,
  bucket: "karakeep-files",
  bytes: 38 * GB,
  canNow: false,
  doneBytes: 0,
  doneFiles: 0,
  files: 41_208,
  from: { dead: false, given: false, kind: "own", name: "Home storage", storage: "sto_home" },
  id: "mov_1",
  left: 0,
  noBackup: false,
  oldFiles: false,
  lossy: false,
  oldRemoves: false,
  paused: false,
  since: NOW - 60,
  step: "copy",
  switched: 0,
  to: { dead: false, given: false, kind: "outside", name: "Cloud", storage: "sto_cloud" },
  until: 0,
  uses: "from",
  waited: 0,
  ...more,
})

export const moved = (more: Partial<BucketMove> = {}): BucketMove =>
  move({
    step: "open",
    uses: "to",
    switched: NOW - 600,
    until: NOW + 7 * DAY,
    waited: 4_000,
    noBackup: true,
    oldFiles: true,
    ...more,
  })

export const tryOf = (more: Partial<StorageTry> = {}): StorageTry => ({
  buckets: [],
  can: can(),
  id: "try_1",
  left: [],
  results: [],
  status: "running",
  step: "reach",
  steps: ["reach", "write", "change", "large"],
  ...more,
})

export const passed = (more: Partial<StorageTry> = {}): StorageTry =>
  tryOf({
    status: "done",
    step: "large",
    results: (
      ["reach", "list", "make", "write", "delete", "changes", "if-none-match", "if-match", "parts", "half"] as const
    ).map((what) => ({ what, answer: "yes" })),
    ...more,
  })

export const offerOf = (s: StorageCard, more: Partial<StorageOffer> = {}): StorageOffer => ({
  free: s.free,
  id: s.id,
  kind: s.kind,
  name: s.name,
  usual: s.usual,
  ...(s.warning && { warning: s.warning }),
  ...(s.state === "away" && { why: "away" as const }),
  ...more,
})

export interface World {
  storages: StorageCard[]
  buckets: BucketCard[]
  page: Partial<StoragesPage>
  detail: Partial<BucketDetail>
  /** The files of every bucket, with their text */
  files: Record<string, { size: number; changed: number; text?: string }>
  /** What the next tests answer, the last one from then on */
  tries: StorageTry[]
  /** What the next look at a move answers */
  looks: BucketMove[]
  back: BucketMoveBack
  uploads: Record<string, BucketUpload>
  /** The most one part of an upload has here */
  part: number
}

export const world = (more: Partial<World> = {}): World => ({
  storages: [home({ buckets: 1 }), cloud()],
  buckets: [bucket()],
  page: {},
  detail: {},
  files: {},
  tries: [passed()],
  looks: [],
  back: { bytes: GB, changed: 12, dead: false, deleted: 5, free: 100 * GB, new: 31, room: true },
  uploads: {},
  part: 4,
  ...more,
})

export interface Sent {
  method: string
  path: string
  query: URLSearchParams
  body: unknown
  size: number
}

export class Refused {
  readonly status: number
  readonly code: string
  constructor(code: string, status = 409) {
    this.status = status
    this.code = code
  }
}

type Answer = (sent: Sent) => unknown

const PROVIDERS: StoragesPage["providers"] = [
  {
    id: "r2",
    name: "Cloudflare R2",
    needs: "account",
    form: "https://{account}.r2.example.com",
    keys: "https://keys.example.com/r2",
    prices: "https://prices.example.com/r2",
  },
  {
    id: "amazon",
    name: "Amazon S3",
    needs: "region",
    form: "https://s3.{region}.example.com",
    keys: "https://keys.example.com/amazon",
    prices: "https://prices.example.com/amazon",
  },
]

const next = <T>(list: T[]): T | undefined => (list.length > 1 ? list.shift() : list[0])

const fits = (pattern: string, asked: string) => {
  const want = pattern.split("/")
  const parts = asked.split("/")
  return want.length === parts.length && want.every((x, i) => x === "*" || x === parts[i])
}

/** The storages of a server in memory. `answers` stand before its own, `cut` breaks the line for as many requests that send bytes. */
export function storageServer(w: World, answers: Record<string, Answer> = {}) {
  const real = globalThis.fetch
  const sent: Sent[] = []
  const line = { cut: 0 }
  const bucketOf = (name: string) => w.buckets.find((b) => b.name === name)
  const change = (name: string, to: Partial<BucketMove>) => {
    const b = bucketOf(name)
    if (!b?.move) return new Refused("not-found", 404)
    b.move = { ...b.move, ...to }
    return b.move
  }
  const detail = (b: BucketCard): BucketDetail => ({
    access: b.gone ? [] : [{ kind: "app", name: b.title ?? "", used: NOW - 60, write: true }],
    askedOpen: false,
    backup: { possible: b.kind === "own", on: b.kind === "own", last: NOW - DAY / 2 },
    canMoveTo: w.storages.filter((s) => s.id !== b.storage).map((s) => offerOf(s)),
    removeable: b.gone !== undefined,
    ...b,
    ...w.detail,
  })
  const under = (folder: string, begins = "") => {
    const folders = new Set<string>()
    const files: BucketFile[] = []
    for (const [name, f] of Object.entries(w.files)) {
      if (!name.startsWith(folder + begins)) continue
      const cut = name.indexOf("/", folder.length)
      if (cut < 0) files.push({ name, size: f.size, changed: f.changed })
      else folders.add(name.slice(0, cut + 1))
    }
    return { folders: [...folders], files }
  }
  const chosen = (body: unknown) => {
    const { files = [], folders = [] } = body as { files?: string[]; folders?: string[] }
    return Object.keys(w.files).filter((n) => files.includes(n) || folders.some((f) => n.startsWith(f)))
  }
  const put = (name: string, size: number, over: boolean) => {
    if (w.files[name] && !over) return new Refused("exists")
    w.files[name] = { size, changed: NOW }
    return { name, size, changed: NOW }
  }
  const own: Record<string, Answer> = {
    "GET /shell": () => ({ storage: true, counts: {}, serverName: "Test", tasks: [] }),
    "GET /storages": () => ({ freeHere: 412 * GB, old: [], providers: PROVIDERS, storages: w.storages, ...w.page }),
    "GET /storages/*": ({ path }) => w.storages.find((s) => path.endsWith(`/${s.id}`)) ?? new Refused("not-found", 404),
    "POST /storages/tests": ({ body }) => {
      const { kind, id } = body as StorageAsk
      return tryOf({ ...(id && { storage: id }), ...(kind === "own" && { steps: ["pull", "start", "write"] }) })
    },
    "GET /storages/tests/*": () => next(w.tries) ?? new Refused("not-found", 404),
    "POST /storages/tests/*/stop": () => tryOf({ status: "stopped", code: "stopped" }),
    "POST /storages": ({ body }) => {
      const { name, usual = false, try: test } = body as StorageAdd
      if (w.storages.some((s) => s.name === name)) return new Refused("exists")
      const made = test
        ? cloud({ id: "sto_new", name, usual })
        : home({
            id: "sto_new",
            name,
            usual,
            used: 0,
            state: "making",
            making: tryOf({ step: "pull", steps: ["pull", "start", "write"] }),
          })
      w.storages.push(made)
      return made
    },
    "PATCH /storages/*": ({ path, body }) => {
      const s = w.storages.find((one) => path.endsWith(`/${one.id}`))
      if (!s) return new Refused("not-found", 404)
      const { name, usual } = body as { name?: string; usual?: boolean }
      Object.assign(s, { ...(name !== undefined && { name }), ...(usual !== undefined && { usual }) })
      return s
    },
    "DELETE /storages/*": ({ path }) => {
      w.storages = w.storages.filter((s) => !path.endsWith(`/${s.id}`))
      return undefined
    },
    "GET /buckets": () => w.buckets,
    "GET /buckets/*": ({ path }) => {
      const b = bucketOf(path.split("/")[2] ?? "")
      return b ? detail(b) : new Refused("not-found", 404)
    },
    "PATCH /buckets/*": ({ path, body }) => {
      const b = bucketOf(path.split("/")[2] ?? "")
      if (!b) return new Refused("not-found", 404)
      const { backup, side } = body as { backup?: boolean; side?: string }
      if (backup !== undefined) w.detail.backup = { possible: true, on: backup, last: 0 }
      if (side) b.state = "works"
      return detail(b)
    },
    "DELETE /buckets/*": ({ path }) => {
      w.buckets = w.buckets.filter((b) => !path.endsWith(`/${b.name}`))
      return undefined
    },
    "GET /buckets/*/files": ({ query }) => under(query.get("folder") ?? "", query.get("begins") ?? ""),
    "POST /buckets/*/files/count": ({ body }) => {
      const names = chosen(body)
      return { files: names.length, bytes: names.reduce((n, x) => n + (w.files[x]?.size ?? 0), 0), more: false }
    },
    "POST /buckets/*/files/delete": ({ body }) => {
      const names = chosen(body)
      for (const name of names) delete w.files[name]
      return { files: names.length, failed: [] }
    },
    "GET /buckets/*/files/content": ({ query }) => new Response(w.files[query.get("name") ?? ""]?.text ?? ""),
    "PUT /buckets/*/files/content": ({ query, size }) =>
      put(query.get("name") ?? "", size, query.get("over") === "true"),
    "POST /buckets/*/uploads": ({ body }) => {
      const { name, size, over } = body as { name: string; size: number; over?: boolean }
      if (w.files[name] && !over) return new Refused("exists")
      const id = `upl_${Object.keys(w.uploads).length + 1}`
      return (w.uploads[id] = { id, name, size, part: w.part, done: 0 })
    },
    "GET /buckets/*/uploads/*": ({ path }) => w.uploads[path.split("/")[4] ?? ""] ?? new Refused("not-found", 404),
    "PATCH /buckets/*/uploads/*": ({ path, query, size }) => {
      const u = w.uploads[path.split("/")[4] ?? ""]
      if (!u) return new Refused("not-found", 404)
      if (Number(query.get("at") ?? 0) !== u.done) return new Refused("changed")
      u.done += size
      return { ...u }
    },
    "POST /buckets/*/uploads/*/finish": ({ path }) => {
      const u = w.uploads[path.split("/")[4] ?? ""]
      return u ? put(u.name, u.size, true) : new Refused("not-found", 404)
    },
    "DELETE /buckets/*/uploads/*": ({ path }) => {
      delete w.uploads[path.split("/")[4] ?? ""]
      return undefined
    },
    "GET /buckets/*/move": ({ path }) => {
      const b = bucketOf(path.split("/")[2] ?? "")
      if (!b) return new Refused("not-found", 404)
      const look = next(w.looks)
      if (look && (!b.move || ["look", "planned", "ended"].includes(b.move.step))) b.move = look
      return b.move ?? new Refused("not-found", 404)
    },
    "POST /buckets/*/move/look": ({ path }) => {
      const b = bucketOf(path.split("/")[2] ?? "")
      if (!b) return new Refused("not-found", 404)
      return (b.move = move({ step: "look", look: "test" }))
    },
    "POST /buckets/*/move/start": ({ path }) => change(path.split("/")[2] ?? "", { step: "copy" }),
    "POST /buckets/*/move/pause": ({ path, body }) =>
      change(path.split("/")[2] ?? "", { paused: (body as { paused: boolean }).paused, code: undefined }),
    "POST /buckets/*/move/now": ({ path }) => change(path.split("/")[2] ?? "", { step: "switch", canNow: false }),
    "POST /buckets/*/move/stop": ({ path }) => change(path.split("/")[2] ?? "", { step: "ended" }),
    "GET /buckets/*/move/back": () => w.back,
    "GET /buckets/*/move/back/list": () => new Response("new one.jpg\n"),
    "POST /buckets/*/move/back": ({ path }) => {
      const now = bucketOf(path.split("/")[2] ?? "")?.move
      if (!now) return new Refused("not-found", 404)
      return change(path.split("/")[2] ?? "", { back: true, step: "copy", uses: "from", from: now.to, to: now.from })
    },
    "POST /buckets/*/move/clean": ({ path, body }) => {
      const name = path.split("/")[2] ?? ""
      const { move: id, remove } = body as { move: string; remove: boolean }
      const old = w.page.old ?? []
      if (!remove) for (const o of old) if (o.move === id) o.kept = true
      w.page.old = remove ? old.filter((o) => o.move !== id) : old
      return bucketOf(name)?.move
        ? change(name, remove ? { step: "ended", oldFiles: false } : {})
        : move({ bucket: name, step: "over" })
    },
  }
  const find = (routes: Record<string, Answer>, asked: string) =>
    routes[asked] ?? Object.entries(routes).find(([p]) => fits(p, asked))?.[1]

  globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(input instanceof Request ? input.url : String(input), "http://localhost/")
    const method = init?.method ?? "GET"
    const { body } = init ?? {}
    const bytes = body instanceof Blob
    const one: Sent = {
      method,
      path: url.pathname.replace("/api/v1", ""),
      query: url.searchParams,
      body: typeof body === "string" ? JSON.parse(body) : undefined,
      size: bytes ? body.size : 0,
    }
    if (bytes && line.cut > 0) {
      line.cut--
      throw new TypeError("the line is cut")
    }
    if (method !== "GET") sent.push(one)
    const asked = `${method} ${one.path}`
    const answer = await (find(answers, asked) ?? find(own, asked) ?? (() => new Refused("not-found", 404)))(one)
    if (answer instanceof Response) return answer
    const refused = answer instanceof Refused
    if (answer === undefined) return new Response(null, { status: 204 })
    return new Response(JSON.stringify(refused ? { code: answer.code, detail: answer.code } : answer), {
      status: refused ? answer.status : 200,
      headers: { "Content-Type": "application/json" },
    })
  }) as unknown as typeof fetch
  return {
    sent,
    line,
    /** What was sent to one address, in order */
    to: (asked: string) => sent.filter((s) => `${s.method} ${s.path}` === asked).map((s) => s.body),
    stop: () => {
      globalThis.fetch = real
    },
  }
}

import type {
  BackupClouds,
  BackupHost,
  BackupKeyFacts,
  BackupMove,
  BackupPhoneToo,
  BackupPlace,
  BackupPlaceInput,
  BackupPlaceTest,
  BackupPlan,
  BackupPlanChange,
  BackupRules,
  BackupSignIn,
  BackupSignInStart,
  BackupWork,
  OwnBackup,
  OwnBackupStatus,
} from "../api/api.gen"
import { Refusal, type Route } from "./server"

export const NOW = 1_798_200_000
const DAY = 86_400

const LIGHT: BackupRules = { keep: { last: 0, daily: 7, weekly: 0, monthly: 0 }, checkEvery: "month", checkParts: 4 }
const FULL: BackupRules = {
  keep: { last: 0, daily: 7, weekly: 4, monthly: 6 },
  checkEvery: "week",
  checkParts: 8,
  trialEvery: "month",
}

export const ownBackup = (over: Partial<OwnBackup> = {}): OwnBackup => ({
  id: "bk_1",
  trigger: "schedule",
  status: "done",
  created: NOW - DAY,
  finished: NOW - DAY + 20,
  size: 150_000_000,
  added: 7_000_000,
  parts: ["database", "stash", "skills"],
  contents: [],
  pinned: false,
  places: [{ place: "here", state: "done", at: NOW - DAY + 20 }],
  ...over,
})

export const backupPlace = (over: Partial<BackupPlace> = {}): BackupPlace => ({
  id: "here",
  kind: "here",
  used: true,
  sameDisk: (over.kind ?? "here") === "here",
  keepsAll: false,
  count: 1,
  waiting: 0,
  lost: 0,
  bytes: 60_000_000,
  lastOk: NOW - DAY,
  ...over,
})

export interface BackupState {
  items: OwnBackup[]
  places: BackupPlace[]
  placesBroken: boolean
  suggested: BackupPlace[]
  phone?: BackupPhoneToo
  move: BackupMove
  plan: BackupPlan
  key: BackupKeyFacts
  keyText: string
  oldKey?: string
  host: BackupHost
  clouds: BackupClouds
  /** The sign-in at a cloud that is going on. A test changes it as the cloud would. */
  signIn?: BackupSignIn
  /** What the next test of a place answers instead of passing. */
  fails?: Pick<BackupPlaceTest, "step" | "error">
  /** Laid over the status that follows from the rest. */
  status: Partial<OwnBackupStatus>
}

const last = (path: string) => path.split("/").at(-1) ?? ""
const before = (path: string) => path.split("/").at(-2) ?? ""
const busy = () => new Refusal(409, { code: "busy" })
const missing = () => new Refusal(404)

/**
 * Popcan's own backups in memory, for `serve`. Work begins with the request and ends with `finish()`, as the server does it
 * in the background. A test changes `state` to show anything else.
 */
export function backupsServer(over: Partial<BackupState> = {}) {
  const state: BackupState = {
    items: [ownBackup()],
    places: [backupPlace()],
    placesBroken: false,
    suggested: [],
    move: { state: "none", things: [], offered: ["popcan"] },
    plan: {
      preset: "light",
      schedule: "0 18 * * *",
      places: ["here"],
      sound: false,
      rules: LIGHT,
      light: LIGHT,
      full: FULL,
    },
    key: { id: "k1", created: NOW - 9 * DAY, saved: true, broken: false },
    keyText: "PCBK2-AAAAA-BBBBB-CCCCC-DDDDD-EEEEE-FFFFF-GGGGG",
    host: { hostKey: "ssh-ed25519 AAAAhost", fingerprint: "SHA256:host", publicKey: "ssh-ed25519 AAAApopcan popcan" },
    clouds: { items: [], own: false },
    status: {},
    ...over,
  }
  let made = 1
  let ends: (() => void) | undefined

  const status = (): OwnBackupStatus => {
    const good = state.items.filter((b) => b.status === "done")
    const used = state.places.filter((p) => p.used)
    const { finished: lastGood } = good[0] ?? {}
    return {
      count: good.length,
      bytes: state.places[0]?.bytes ?? 0,
      free: 10 * 1024 ** 3,
      needed: 200_000_000,
      places: used.length,
      placesGood: used.filter((p) => !p.error).length,
      oneDisk: used.every((p) => p.sameDisk),
      keySaved: state.key.saved,
      ...(state.items[0] ? { last: state.items[0] } : {}),
      ...(lastGood ? { lastGood } : {}),
      ...(state.plan.preset === "off" ? {} : { next: NOW + 3600 }),
      ...(state.key.broken ? { blocked: "key" as const } : {}),
      ...state.status,
    }
  }
  const begin = (work: BackupWork, end: () => void) => {
    if (work.kind === "check" || work.kind === "trial")
      state.places = state.places.map((p) => (p.id === work.place && p.id !== "here" ? { ...p, work } : p))
    if (!state.places.some((p) => p.work === work)) state.status.work = work
    ends = end
  }
  const change = (id: string, by: (b: OwnBackup) => OwnBackup) => {
    const old = state.items.find((b) => b.id === id)
    if (!old) return missing()
    const next = by(old)
    state.items = state.items.map((b) => (b.id === id ? next : b))
    return next
  }
  const place = (id: string, by: Partial<BackupPlace>) => {
    state.places = state.places.map((p) => (p.id === id ? { ...p, ...by } : p))
  }
  const save = (id: string | undefined, input: BackupPlaceInput): BackupPlaceTest | Refusal => {
    const old = state.places.find((p) => p.id === id)
    if (id && !old) return missing()
    if (state.fails) return state.fails
    const { password: _password, secret: _secret, signIn, ...shown } = input
    const { error: _error, ...kept } = old ?? {}
    const { account } = signIn ? (state.signIn ?? {}) : {}
    if (signIn && (state.signIn?.id !== signIn || (old?.account && old.account !== account)))
      return new Refusal(422, { errors: [{ location: "body.signIn", message: "no" }] })
    if (signIn) delete state.signIn
    const next = backupPlace({
      count: 0,
      bytes: 0,
      lastOk: NOW,
      ...kept,
      ...shown,
      ...(account ? { account } : {}),
      id: id ?? `pl_${++made}`,
    })
    state.places = old ? state.places.map((p) => (p === old ? next : p)) : [...state.places, next]
    if (!old) state.plan = { ...state.plan, places: [...state.plan.places, next.id] }
    return { place: next }
  }
  const known = (id: string, then: () => unknown) => (state.places.some((p) => p.id === id) ? then() : missing())
  const work =
    (then: Route): Route =>
    (body, asked) =>
      state.status.work ? busy() : then(body, asked)
  const newKey = (kind: "key" | "start-over", end: () => void) => {
    state.oldKey = state.keyText
    state.keyText = `PCBK2-NEW${++made}`
    state.key = {
      id: `k${made}`,
      created: NOW,
      saved: false,
      broken: false,
      change: { started: NOW, places: state.places.map((p) => ({ place: p.id, done: false })) },
    }
    begin({ kind }, () => {
      const open = state.places.filter((p) => p.error)
      end()
      const { change: _change, ...rest } = state.key
      if (open.length === 0) {
        delete state.oldKey
        state.key = rest
        return
      }
      const all = state.places.map(({ id, error }) => ({ place: id, done: !error, ...(error ? { error } : {}) }))
      state.key = { ...rest, change: { started: NOW, places: all } }
    })
    return state.key
  }

  const routes: Record<string, Route> = {
    "GET /backups-own/status": status,
    "GET /backups-own": () => ({ items: state.items }),
    "GET /backups-own/items/*": (_, a) => state.items.find((b) => b.id === last(a.path)) ?? missing(),
    "POST /backups-own": work(() => {
      if (status().blocked) return new Refusal(409, { code: status().blocked })
      const id = `bk_${++made}`
      const { finished: _finished, ...item } = ownBackup({ id, trigger: "manual", status: "running", created: NOW })
      state.items = [
        { ...item, places: state.plan.places.map((p) => ({ place: p, state: "waiting" })) },
        ...state.items,
      ]
      begin({ kind: "backup", backup: id }, () => {
        change(id, (b) => ({
          ...b,
          status: "done",
          finished: NOW + 20,
          places: b.places.map((s) => ({ ...s, state: "done", at: NOW + 20 })),
        }))
      })
      return state.items[0]
    }),
    "PUT /backups-own/items/*/pin": (body, a) =>
      change(before(a.path), (b) => ({ ...b, pinned: (body as { pinned: boolean }).pinned })),
    "DELETE /backups-own/items/*": work((_, a) => {
      const id = last(a.path)
      if (state.items.some((b) => b.id === id && b.pinned)) return new Refusal(409, { code: "pinned" })
      const gone = change(id, (b) => ({ ...b, status: "deleting" }))
      if (!(gone instanceof Refusal))
        begin({ kind: "delete", backup: id }, () => {
          state.items = state.items.filter((b) => b.id !== id)
        })
      return gone
    }),
    "POST /backups-own/items/*/restore": work((body, a) => {
      const id = before(a.path)
      if (!state.items.some((b) => b.id === id)) return missing()
      const from = (body as { place?: string } | undefined)?.place ?? "here"
      state.status.restoring = { id, place: from, step: "copy" }
      begin({ kind: "restore", backup: id, place: from }, () => {
        delete state.status.restoring
        state.status.pendingRestore = id
        state.status.lastRestore = { id, needsRestart: true, finished: NOW }
      })
      return state.status.restoring
    }),
    "DELETE /backups-own/restore": () => {
      delete state.status.pendingRestore
      return undefined
    },
    "GET /backups-plan": () => state.plan,
    "PUT /backups-plan": (body) => {
      const { rules, ...rest } = body as BackupPlanChange
      const own = rules ?? state.plan.rules
      const now = { light: LIGHT, full: FULL, off: state.plan.rules, own }[rest.preset]
      state.plan = { ...state.plan, ...rest, rules: now }
      state.places = state.places.map((p) => ({ ...p, used: rest.places.includes(p.id) }))
      return state.plan
    },
    "GET /backups-places": () => ({
      items: state.places,
      broken: state.placesBroken,
      suggested: state.suggested,
      ...(state.phone ? { phone: state.phone } : {}),
    }),
    "POST /backups-places-look": () => state.host,
    "GET /backups-places-clouds": () => state.clouds,
    "POST /backups-places-sign-in": (body) => {
      const { cloud } = body as BackupSignInStart
      state.signIn = {
        id: `si_${++made}`,
        cloud,
        state: "waiting",
        until: NOW + 1800,
        ...(cloud === "dropbox"
          ? { page: "https://www.dropbox.com/oauth2/authorize?client_id=x", paste: true }
          : { page: "https://www.google.com/device", code: "ABCD-EFGH" }),
      }
      return state.signIn
    },
    "GET /backups-places-sign-in/*": (_, a) => (state.signIn?.id === last(a.path) ? state.signIn : missing()),
    "POST /backups-places-sign-in/*/code": (body, a) => {
      if (state.signIn?.id !== before(a.path)) return missing()
      const good = (body as { code: string }).code === "good"
      state.signIn = good
        ? { ...state.signIn, state: "ready", account: "alex@example.com" }
        : { ...state.signIn, wrong: true }
      return state.signIn
    },
    "DELETE /backups-places-sign-in/*": () => {
      delete state.signIn
      return undefined
    },
    "POST /backups-places": (body) => save(undefined, body as BackupPlaceInput),
    "PUT /backups-places/*": (body, a) => save(last(a.path), body as BackupPlaceInput),
    "DELETE /backups-places/*": (_, a) =>
      known(last(a.path), () => {
        state.places = state.places.filter((p) => p.id !== last(a.path))
        state.plan = { ...state.plan, places: state.plan.places.filter((p) => p !== last(a.path)) }
        return undefined
      }),
    "POST /backups-places/*/test": (_, a) =>
      known(before(a.path), () => {
        if (state.fails) return state.fails
        const tried = state.places.find((p) => p.id === before(a.path))
        if (!tried) return missing()
        const { error: _error, since: _since, ...well } = tried
        const next = { ...well, lastOk: NOW }
        state.places = state.places.map((p) => (p === tried ? next : p))
        return { place: next }
      }),
    "POST /backups-places/*/check": work((body, a) =>
      known(before(a.path), () => {
        const id = before(a.path)
        const { part = 0 } = state.places.find((p) => p.id === id) ?? {}
        const all = (body as { all?: boolean } | undefined)?.all
        begin({ kind: "check", place: id }, () =>
          place(id, all ? { checked: NOW, whole: NOW } : { checked: NOW, part: (part % 4) + 1, parts: 4 }),
        )
        return undefined
      }),
    ),
    "POST /backups-places/*/try": work((_, a) =>
      known(before(a.path), () => {
        const id = before(a.path)
        begin({ kind: "trial", place: id }, () => place(id, { trial: { at: NOW, backup: state.items[0]?.id ?? "" } }))
        return undefined
      }),
    ),
    "POST /backups-places/*/accept": (_, a) => {
      const mine = state.suggested.find((p) => p.id === before(a.path))
      if (!mine) return missing()
      if (state.fails) return state.fails
      state.suggested = state.suggested.filter((p) => p !== mine)
      state.places = [...state.places, { ...mine, used: true }]
      return { place: mine }
    },
    "DELETE /backups-places-suggested": () => {
      state.suggested = []
      return undefined
    },
    "GET /backups-move": () => state.move,
    "POST /backups-move": work((body) => {
      const { backup = state.items[0]?.id, phone } = body as { backup?: string; phone?: boolean }
      const things = phone ? ["popcan", "phone"] : ["popcan"]
      state.move = { ...state.move, state: "making", id: "mv_1", step: "pack", backup }
      begin({ kind: "move", backup }, () => {
        state.move = {
          state: "ready",
          id: "mv_1",
          name: "popcan-2026-12-25.popcan",
          bytes: 420_000_000,
          backup,
          things,
          offered: state.move.offered,
        }
      })
      return state.move
    }),
    "DELETE /backups-move": () => {
      state.move = { state: "none", things: [], offered: state.move.offered }
      return undefined
    },
    "GET /backups-key": () => state.key,
    "POST /backups-key/reveal": () => ({
      id: state.key.id,
      key: state.keyText,
      old: state.oldKey ? [state.oldKey] : [],
    }),
    "POST /backups-key/compare": (body) => {
      const { key } = body as { key: string }
      if (key === state.keyText) {
        state.key = { ...state.key, saved: true }
        return { result: "current" }
      }
      if (key === state.oldKey) return { result: "old" }
      return { result: /^PCBK2(-[A-Z2-7]{5}){7}$/.test(key) ? "none" : "incomplete" }
    },
    "POST /backups-key/saved": () => {
      state.key = { ...state.key, saved: true }
      return undefined
    },
    "PUT /backups-key": (body) => {
      if ((body as { key: string }).key !== state.keyText) return new Refusal(409, { code: "key" })
      state.key = { ...state.key, broken: false, saved: true }
      return state.key
    },
    "POST /backups-key/change": work(() => newKey("key", () => undefined)),
    "POST /backups-start-over": work(() =>
      newKey("start-over", () => {
        state.items = [ownBackup({ id: `bk_${++made}`, trigger: "manual", created: NOW, finished: NOW + 20 })]
      }),
    ),
  }

  return {
    state,
    status,
    routes,
    /** Ends the work that goes on, well. */
    finish: () => {
      const end = ends
      ends = undefined
      delete state.status.work
      state.places = state.places.map(({ work: _work, ...p }) => p)
      end?.()
    },
  }
}

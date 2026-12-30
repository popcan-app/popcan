import type { BackupPart, BackupParts, BackupPartStart, BackupPartWork } from "../api/api.gen"
import { Refusal, type Route } from "./server"

const KEPT = 7 * 86_400

export const backupPart = (over: Partial<BackupPart> = {}): BackupPart => ({
  kind: "skill",
  what: "shop",
  name: "Shopping",
  bytes: 2_000_000,
  notes: ["draft"],
  ...over,
})

const idOf = (path: string) => path.split("/")[2] ?? ""

/** Parts of a backup in memory, for `serve`. What was asked for goes on until `finish()`, well or with an error. */
export function partsServer(now: number, items: BackupPart[] = [backupPart()]) {
  const state: BackupParts & { works: BackupPartWork[] } = { items, works: [] }
  const change = (id: string, by: Partial<BackupPartWork>) => {
    const old = state.works.find((w) => w.id === id)
    if (!old) return new Refusal(404)
    const next = { ...old, ...by }
    state.works = state.works.map((w) => (w === old ? next : w))
    return next
  }
  const routes: Record<string, Route> = {
    "GET /backups-parts/of/*": () => ({ items: state.items, ...(state.looks ? { looks: true } : {}) }),
    "GET /backups-parts": () => ({ items: state.works }),
    "POST /backups-parts": (body) => {
      const { backup, kind, what } = body as BackupPartStart
      const id = `pt_${state.works.length + 1}`
      const work: BackupPartWork = { id, backup, kind, what, state: "keeping", created: now }
      state.works = [work, ...state.works]
      return work
    },
    "POST /backups-parts/*/undo": (_, a) => change(idOf(a.path), { state: "undoing" }),
    "DELETE /backups-parts/*": (_, a) => {
      const left = state.works.filter((w) => w.id !== idOf(a.path))
      if (left.length === state.works.length) return new Refusal(404)
      state.works = left
      return undefined
    },
  }
  return {
    state,
    routes,
    finish: (error?: BackupPartWork["error"]) => {
      const work = state.works.find((w) => !["done", "undone", "failed"].includes(w.state))
      if (!work) return
      if (error) change(work.id, { state: "failed", error, finished: now })
      else if (work.state === "undoing") change(work.id, { state: "undone", finished: now, keptUntil: undefined })
      else change(work.id, { state: "done", finished: now, keptUntil: now + KEPT, keptBytes: 1_000 })
    },
  }
}

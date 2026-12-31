import { useRef, useState } from "react"
import {
  serverAppsCheck,
  serverAppsFilesCheck,
  serverAppsFilesList,
  type ServerAppCheck,
  type ServerAppDetail,
  type ServerAppEdit,
  type ServerAppFiles,
  type ServerAppOwnFile,
  type ServerAppOwnFiles,
} from "../../api/api.gen"
import { codeOf } from "../../api/problem"
import { sendOwnFile } from "../../api/server-files"
import { useHeld } from "../../lib/held"
import { useQuery } from "../../lib/use-query"
import { wishFor, type Uses } from "./include-model"
import { MB, nameFits, readOverride, sameFiles } from "./model"
import { topValue } from "./outline"
import {
  changesOf,
  forgetWork,
  heldWork,
  isWork,
  NO_WORK,
  ownNow,
  rebased,
  type OwnEdit,
  type OwnEdits,
  type OwnNow,
  type Work,
} from "./own-files"

const NONE: readonly ServerAppOwnFile[] = []
/** Stands for an app without a name yet while its files are only looked at. */
const NAMELESS = "new-app"
const LIMITS = { most: 10 * MB, mostFiles: 500, mostOne: 2 * MB }

/** What lies on the desk: the files of an app as they are kept, and what the owner changed since. */
export interface Desk {
  /** Empty for an app that is not kept yet */
  app: string
  files: ServerAppFiles
  now: readonly OwnNow[]
  edits: OwnEdits
  folders: readonly string[]
  limits: Pick<ServerAppOwnFiles, "most" | "mostFiles" | "mostOne">
  version: string
  /** The own files are not known, so none can be changed */
  blind: boolean
  error?: Error
  dirty: boolean
  /** Somebody else kept another version since the owner began */
  moved: boolean
  change: (next: Partial<Pick<Work, "files" | "own" | "folders">>) => void
  /** The same at this moment, for what waited since the page was drawn */
  latest: () => Pick<Desk, "files" | "now" | "edits" | "folders">
  keepMine: () => void
  drop: () => void
  reload: () => void
  /** What would become of the files */
  ask: (files: ServerAppFiles, uses?: Uses) => Promise<ServerAppCheck>
  /** What to send to keep own files too, or nothing when none changed */
  edit: (app: string, files: ServerAppFiles) => Promise<ServerAppEdit | undefined>
}

const appOf = (files: ServerAppFiles): string => {
  const own = readOverride(files.override)?.["name"]
  const name = typeof own === "string" ? own : (topValue(files.compose, "name") ?? "")
  return nameFits(name) ? name : NAMELESS
}

/** With hold the work stays while the owner looks at other pages. */
export function useDesk(first: ServerAppFiles, detail: ServerAppDetail | undefined, hold: boolean): Desk {
  const app = detail?.id ?? ""
  const all = useHeld(heldWork)
  const [local, setLocal] = useState<Work>(NO_WORK)
  const newest = useRef(local)
  const work = hold ? (all[app] ?? NO_WORK) : local
  const q = useQuery(`server-app-files:${app}:${detail?.draft?.hash ?? detail?.plan ?? ""}`, () =>
    hold && app ? serverAppsFilesList({ app }) : Promise.resolve(undefined),
  )
  const kept = q.data?.files ?? NONE
  const version = q.data?.version ?? ""
  const files = work.files ?? first
  const dirty = isWork(work) && (Object.keys(work.own).length > 0 || !sameFiles(files, first))

  const setMine = (next: Work) => {
    newest.current = next
    setLocal(next)
  }
  const set = (next: (now: Work) => Work) => {
    if (hold) heldWork.change((now) => ({ ...now, [app]: next(now[app] ?? NO_WORK) }))
    else setMine(next(newest.current))
  }
  const edit = async (to: string, wanted: ServerAppFiles): Promise<ServerAppEdit | undefined> => {
    if (Object.keys(work.own).length === 0) return undefined
    const own: Record<string, OwnEdit> = { ...work.own }
    for (const [id, e] of Object.entries(own)) {
      if (!e.blob || e.upload?.app === to) continue
      const { id: upload } = await sendOwnFile(to, e.blob)
      const sent: OwnEdit = { ...e, upload: { app: to, id: upload } }
      own[id] = sent
      set((w) =>
        w.own[id]?.blob === e.blob ? { ...w, own: { ...w.own, [id]: { ...w.own[id], upload: sent.upload } } } : w,
      )
    }
    const base = work.version ?? version
    return { ...(base && { base }), files: wanted, changes: changesOf(kept, own) }
  }
  return {
    app,
    files,
    now: ownNow(kept, work.own),
    edits: work.own,
    folders: work.folders,
    limits: q.data ?? LIMITS,
    version,
    blind: app !== "" && q.data === undefined,
    error: q.data ? undefined : q.error,
    dirty,
    moved: dirty && version !== "" && work.version !== undefined && work.version !== version,
    change: (next) =>
      set((w) => ({
        ...w,
        ...next,
        ...(next.files && { files: sameFiles(next.files, first) ? undefined : next.files }),
        ...(!isWork(w) && { version: version || undefined }),
      })),
    latest: () => {
      const w = hold ? (heldWork.get()[app] ?? NO_WORK) : newest.current
      return { files: w.files ?? first, now: ownNow(kept, w.own), edits: w.own, folders: w.folders }
    },
    keepMine: () => set((w) => ({ ...w, own: rebased(kept, w.own), version })),
    drop: () => {
      if (hold) forgetWork(app)
      else setMine(NO_WORK)
    },
    reload: q.reload,
    ask: async (wanted, uses = {}) => {
      const to = app || appOf(wanted)
      const changed = await edit(to, wanted)
      if (!changed) return serverAppsCheck({ ...wanted, ...wishFor(uses), app: detail?.id })
      try {
        return await serverAppsFilesCheck({ app: to }, changed)
      } catch (e) {
        if (codeOf(e) === "changed") q.reload()
        throw e
      }
    },
    edit,
  }
}

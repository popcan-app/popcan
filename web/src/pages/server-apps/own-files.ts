import type { FileTreeNode } from "@popcan/ui"
import type { ServerAppFileChange, ServerAppFiles, ServerAppOwnFile } from "../../api/api.gen"
import type { MessageKey } from "../../i18n"
import { held } from "../../lib/held"

export const COMPOSE = "compose.yaml"
export const FILES = "files"
export const MAX_NAME = 200

/** What the owner did to one file beside the compose file and did not keep yet. */
export interface OwnEdit {
  /** Its new name, or the name of a new file */
  path?: string
  removed?: boolean
  text?: string
  blob?: Blob
  run?: boolean
  upload?: { app: string; id: string }
}

/** By the name a file is kept under, or new:1 for one that is not kept yet. */
export type OwnEdits = Readonly<Record<string, OwnEdit>>

export interface OwnNow {
  id: string
  path: string
  size: number
  /** It can be shown and changed as text */
  text: boolean
  run: boolean
  used: boolean
  state: "kept" | "new" | "changed"
}

const NEW = "new:"
export const isNew = (id: string) => id.startsWith(NEW)

export function nextNew(edits: OwnEdits): string {
  const used = Object.keys(edits).flatMap((id) => (isNew(id) ? [Number(id.slice(NEW.length))] : []))
  return `${NEW}${Math.max(0, ...used) + 1}`
}

const sizeOf = (text: string) => new TextEncoder().encode(text).length
const hasContent = (e: OwnEdit) => e.text !== undefined || e.blob !== undefined

export const byPath = (a: { path: string }, b: { path: string }) => (a.path < b.path ? -1 : a.path > b.path ? 1 : 0)

/** The files as they would be once the changes are kept. */
export function ownNow(kept: readonly ServerAppOwnFile[], edits: OwnEdits): OwnNow[] {
  const now: OwnNow[] = []
  for (const f of kept) {
    const e = edits[f.path]
    if (e?.removed) continue
    now.push({
      id: f.path,
      path: e?.path ?? f.path,
      size: e?.text !== undefined ? sizeOf(e.text) : (e?.blob?.size ?? f.size),
      text: e?.text !== undefined || (e?.blob === undefined && f.text),
      run: e?.run ?? f.run,
      used: f.used,
      state: e ? "changed" : "kept",
    })
  }
  for (const [id, e] of Object.entries(edits)) {
    if (!isNew(id) || e.path === undefined) continue
    now.push({
      id,
      path: e.path,
      size: e.text !== undefined ? sizeOf(e.text) : (e.blob?.size ?? 0),
      text: e.blob === undefined,
      run: e.run ?? e.text?.startsWith("#!") ?? false,
      used: false,
      state: "new",
    })
  }
  return now.toSorted(byPath)
}

/** An edit without what says the same as the kept file. */
export function withEdit(edits: OwnEdits, id: string, change: OwnEdit): OwnEdits {
  const next: OwnEdit = { ...edits[id], ...change }
  if (change.text !== undefined) delete next.blob
  if (change.blob !== undefined) delete next.text
  if (hasContent(change)) delete next.upload
  if (next.path === id) delete next.path
  const { [id]: _, ...others } = edits
  return Object.keys(next).length === 0 ? others : { ...others, [id]: next }
}

export function withoutText(edits: OwnEdits, id: string): OwnEdits {
  const { [id]: edit, ...others } = edits
  if (!edit) return edits
  const { text: _text, blob: _blob, upload: _upload, ...rest } = edit
  return Object.keys(rest).length === 0 ? others : { ...others, [id]: rest }
}

export function withoutFile(edits: OwnEdits, id: string): OwnEdits {
  const { [id]: _, ...others } = edits
  return isNew(id) ? others : { ...others, [id]: { removed: true } }
}

const isIn = (path: string, folder: string) => path.startsWith(`${folder}/`)

/** The ids of a file, or of all in a folder. */
export const idsAt = (now: readonly OwnNow[], path: string) =>
  now.filter((f) => f.path === path || isIn(f.path, path)).map((f) => f.id)

export function renamed(edits: OwnEdits, now: readonly OwnNow[], from: string, to: string): OwnEdits {
  let next = edits
  for (const f of now) {
    if (f.path === from) next = withEdit(next, f.id, { path: to })
    else if (isIn(f.path, from)) next = withEdit(next, f.id, { path: to + f.path.slice(from.length) })
  }
  return next
}

/** What is sent to keep the edits: removals, then new names, then what stands in them. */
export function changesOf(kept: readonly ServerAppOwnFile[], edits: OwnEdits): ServerAppFileChange[] {
  const out: ServerAppFileChange[] = []
  const names = new Set(kept.map((f) => f.path))
  const waiting: { from: string; to: string }[] = []
  for (const f of kept) {
    const e = edits[f.path]
    if (e?.removed) {
      out.push({ do: "remove", path: f.path })
      names.delete(f.path)
    } else if (e?.path !== undefined) waiting.push({ from: f.path, to: e.path })
  }
  while (waiting.length > 0) {
    const free = waiting.findIndex((w) => !names.has(w.to))
    const [move] = waiting.splice(Math.max(0, free), 1)
    if (!move) break
    let to = move.to
    if (free < 0) {
      for (let n = 1; names.has(to); n++) to = `moving-${n}`
      waiting.push({ from: to, to: move.to })
    }
    out.push({ do: "rename", path: move.from, to })
    names.delete(move.from)
    names.add(to)
  }
  const bring = (path: string, e: OwnEdit) => {
    const run = e.run === undefined ? {} : { run: e.run }
    if (e.text !== undefined) out.push({ do: "put", path, text: e.text, ...run })
    else if (e.upload) out.push({ do: "put", path, upload: e.upload.id, ...run })
    else if (e.run !== undefined) out.push({ do: "mark", path, run: e.run })
  }
  for (const f of kept) {
    const e = edits[f.path]
    if (e && !e.removed) bring(e.path ?? f.path, e)
  }
  for (const [id, e] of Object.entries(edits)) if (isNew(id) && e.path !== undefined) bring(e.path, e)
  return out
}

/** The edits on top of files that somebody else changed meanwhile. What has a content of its own stays, as a new file if need be. */
export function rebased(kept: readonly ServerAppOwnFile[], edits: OwnEdits): OwnEdits {
  const there = new Set(kept.map((f) => f.path))
  const next: Record<string, OwnEdit> = {}
  for (const [id, e] of Object.entries(edits)) if (isNew(id) || there.has(id)) next[id] = e
  for (const [id, e] of Object.entries(edits)) {
    if (isNew(id) || there.has(id) || !hasContent(e)) continue
    next[nextNew(next)] = { ...e, path: e.path ?? id }
  }
  return next
}

const REFUSED = /[\\:*?"<>|$]/
const FOR_AGENTS =
  /^(?:(?:(?:agents|claude)(?:\.local)?|gemini|copilot-instructions|skill)\.md|\.(?:agents|claude|codex|copilot|cursor|gemini|opencode|antigravity|mcp\.json|cursorrules|windsurfrules))$/i

/** Why a file cannot have a name, before the server says so. */
export function nameFault(
  path: string,
  files: readonly string[],
  folders: readonly string[] = [],
): MessageKey | undefined {
  if (path === "" || path.endsWith("/")) return "serverapps.files.name.empty"
  if (path.length > MAX_NAME) return "serverapps.files.name.long"
  if (!/^[\x20-\x7e]*$/.test(path)) return "serverapps.files.name.letters"
  const parts = path.split("/")
  if (REFUSED.test(path) || parts.some((p) => p === "" || /^\.\.?$|[. ]$|^ /.test(p)))
    return "serverapps.files.name.signs"
  if (parts.some((p) => /^(?:\.git|node_modules$|\.popcan$)/i.test(p)) || parts.some((p) => FOR_AGENTS.test(p)))
    return "serverapps.files.name.kept"
  const low = path.toLowerCase()
  const lies = (p: string) => p.toLowerCase() === low || isIn(p.toLowerCase(), low)
  if (folders.some(lies) || files.some((p) => lies(p) || isIn(low, p.toLowerCase())))
    return "serverapps.files.name.taken"
  return undefined
}

/** The nearest name a file can have. */
export function cleanName(path: string): string {
  return path
    .normalize("NFKD")
    .replaceAll(/\p{M}/gu, "")
    .split("/")
    .map((part) =>
      part
        .replaceAll(/[^\x20-\x7e]+/g, "-")
        .replaceAll(/[\\:*?"<>|$]+/g, "-")
        .replace(/^ +/, "")
        .replace(/[. ]+$/, ""),
    )
    .filter((part) => part !== "")
    .join("/")
    .slice(0, MAX_NAME)
}

interface Folder {
  folders: Map<string, Folder>
  files: OwnNow[]
}

const make = (): Folder => ({ folders: new Map(), files: [] })

export function treeOf(now: readonly OwnNow[], folders: readonly string[]): FileTreeNode[] {
  const root = make()
  const into = (parts: readonly string[]) => {
    let at = root
    for (const name of parts) {
      const next = at.folders.get(name) ?? make()
      at.folders.set(name, next)
      at = next
    }
    return at
  }
  for (const path of folders) into(path.split("/"))
  for (const f of now) into(f.path.split("/").slice(0, -1)).files.push(f)
  const draw = (folder: Folder, above: string): FileTreeNode[] => [
    ...[...folder.folders]
      .toSorted(([a], [b]) => a.localeCompare(b, "en"))
      .map(([name, inner]): FileTreeNode => {
        const path = above + name
        return { id: folderId(path), name, kind: "folder", children: draw(inner, `${path}/`) }
      }),
    ...folder.files.map((f): FileTreeNode => {
      const status = f.state === "new" ? "added" : f.state === "changed" ? "modified" : undefined
      return { id: fileId(f.id), name: f.path.split("/").at(-1) ?? f.path, kind: "file", ...(status && { status }) }
    }),
  ]
  return draw(root, "")
}

export const fileId = (id: string) => `file/${id}`
export const folderId = (path: string) => `folder/${path}`
export const ownIdOf = (id: string) => (id.startsWith("file/") ? id.slice(5) : undefined)
export const folderOf = (id: string) => (id.startsWith("folder/") ? id.slice(7) : undefined)

/** What is open and not kept in the editor of an app. */
export interface Work {
  files?: ServerAppFiles
  own: OwnEdits
  /** New folders without a file. Git keeps none, so they are only here */
  folders: readonly string[]
  /** The version the edits were made on */
  version?: string
}

export const NO_WORK: Work = { own: {}, folders: [] }

export const isWork = (w: Work | undefined): w is Work =>
  w !== undefined && (w.files !== undefined || Object.keys(w.own).length > 0)

export const heldWork = held<Readonly<Record<string, Work>>>({}, (all) => Object.values(all).some(isWork))

export const forgetWork = (app: string) =>
  heldWork.change((all) => Object.fromEntries(Object.entries(all).filter(([id]) => id !== app)))

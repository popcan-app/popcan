import {
  fileExtension,
  fileKindOf,
  type BreadcrumbSegment,
  type FileEntry,
  type StorageFolder,
  type StorageSelection,
} from "@popcan/ui"
import type { AppJobs, FilesEntry } from "../api/api.gen"
import { t } from "../i18n"
import { jobText } from "./apps-model"

export const TEXT_PREVIEW_BYTES = 256 * 1024
export const IMAGE_PREVIEW_BYTES = 16 * 1024 * 1024
export const MAX_UPLOAD_BYTES = 2 * 1024 * 1024 * 1024
export const MAX_UPLOAD_FILES = 20
export const LIST_LIMIT = 1000

const imageTypes: Record<string, string> = {
  png: "image/png",
  jpg: "image/jpeg",
  jpeg: "image/jpeg",
  gif: "image/gif",
  webp: "image/webp",
  bmp: "image/bmp",
  avif: "image/avif",
}

export function joinPath(dir: string, name: string): string {
  return dir === "/" ? `/${name}` : `${dir}/${name}`
}

export function parentOf(path: string): string {
  const i = path.lastIndexOf("/")
  return i <= 0 ? "/" : path.slice(0, i)
}

export function nameOf(path: string): string {
  return path.slice(path.lastIndexOf("/") + 1)
}

export function topFolder(path: string): string | undefined {
  if (path === "/") return undefined
  const i = path.indexOf("/", 1)
  return i < 0 ? path : path.slice(0, i)
}

export function toEntry(e: FilesEntry, dir: string): FileEntry {
  const folder = e.type === "dir"
  return {
    id: joinPath(dir, e.name),
    name: e.name,
    kind: folder ? "folder" : fileKindOf(e.name),
    size: folder ? undefined : e.size,
    modifiedAt: e.mtime > 0 ? e.mtime : undefined,
    system: dir === "/" && e.name === "Android",
  }
}

export function segments(path: string, rootLabel: string): BreadcrumbSegment[] {
  const out: BreadcrumbSegment[] = [{ id: "/", label: rootLabel }]
  let cur = ""
  for (const part of path.split("/").filter(Boolean)) {
    cur += `/${part}`
    out.push({ id: cur, label: part })
  }
  return out
}

export function where(path: string, rootLabel: string): string {
  return path === "/" ? rootLabel : `${rootLabel} / ${path.slice(1).split("/").join(" / ")}`
}

export function imageType(name: string): string | undefined {
  return imageTypes[fileExtension(name)]
}

export type PreviewKind = "image" | "text" | "none"

export function previewKind(entry: FileEntry): PreviewKind {
  if (entry.kind === "text") return "text"
  if (entry.kind === "image" && imageType(entry.name) && (entry.size ?? 0) <= IMAGE_PREVIEW_BYTES) return "image"
  return "none"
}

export function selectionPath(s: StorageSelection): string {
  return s.folderId ?? "/"
}

export function conflicts(names: readonly string[], existing: readonly string[]): number {
  const there = new Set(existing)
  return names.filter((n) => there.has(n)).length
}

export function filesHref(path: string): string {
  if (path === "/") return "/files"
  return `/files?${new URLSearchParams({ path })}`
}

export interface FileText {
  text: string
  /** Whether saving the text back would keep the file: all of it was read and it is plain UTF-8. */
  editable: boolean
}

export function decodeText(buf: ArrayBuffer): FileText {
  try {
    const text = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true }).decode(buf)
    return { text, editable: buf.byteLength < TEXT_PREVIEW_BYTES && !/\0|\r(?!\n)/.test(text) }
  } catch {
    return { text: new TextDecoder("utf-8").decode(buf), editable: false }
  }
}

/** The text to write: a text field turns every line end into \n, so a file of \r\n gets its own back. */
export function textToSave(before: string, draft: string): string {
  const lf = draft.replaceAll("\r\n", "\n")
  return before.includes("\r\n") && !/(^|[^\r])\n/.test(before) ? lf.replaceAll("\n", "\r\n") : lf
}

export interface FileDraft {
  before: string
  text: string
  /** The version of the file the edit began from */
  version: string
}

/** Edits that are not saved yet, by the path of their file. */
export type FileDrafts = Readonly<Record<string, FileDraft>>

export function withFileDraft(drafts: FileDrafts, path: string, draft: FileDraft | undefined): FileDrafts {
  const { [path]: _, ...others } = drafts
  return draft ? { ...others, [path]: draft } : others
}

/** The drafts after a file or its folder got another path, or none when it was deleted. */
export function movedDrafts(drafts: FileDrafts, from: string, to: string | undefined): FileDrafts {
  const out: Record<string, FileDraft> = {}
  for (const [path, draft] of Object.entries(drafts)) {
    if (path !== from && !path.startsWith(`${from}/`)) out[path] = draft
    else if (to !== undefined) out[to + path.slice(from.length)] = draft
  }
  return out
}

export const THUMB_MAX_BYTES = 32 * 1024 * 1024
export const THUMB_SIDE = 256

export function thumbnailUrl(path: string, modifiedAt = 0): string {
  const q = new URLSearchParams({ path, side: String(THUMB_SIDE), v: String(modifiedAt) })
  return `/api/v1/files/thumbnail?${q}`
}

export function archiveUrl(paths: readonly string[], name: string): string {
  const q = new URLSearchParams()
  for (const p of paths) q.append("path", p)
  q.set("name", name.slice(0, 200))
  return `/api/v1/files/archive?${q}`
}

export function withThumbnails(entries: readonly FileEntry[]): FileEntry[] {
  return entries.map((e) =>
    e.kind === "image" && imageType(e.name) && (e.size ?? 0) > 0 && (e.size ?? 0) <= THUMB_MAX_BYTES
      ? { ...e, thumbnailSrc: thumbnailUrl(e.id, e.modifiedAt ?? 0) }
      : e,
  )
}

export function bulkDownload(
  ids: readonly string[],
  entries: readonly FileEntry[],
): { kind: "files"; ids: string[] } | { kind: "archive"; ids: string[] } {
  const chosen = entries.filter((e) => ids.includes(e.id))
  const [first] = chosen
  if (first && chosen.length === 1 && first.kind !== "folder") return { kind: "files", ids: [first.id] }
  return { kind: "archive", ids: chosen.map((e) => e.id) }
}

export function mergeFolders(top: readonly StorageFolder[], extra: readonly string[]): StorageFolder[] {
  const seen = new Set(top.map((f) => f.id))
  const out = [...top]
  for (const p of extra.toSorted((a, b) => a.localeCompare(b))) {
    if (seen.has(p) || p === "/") continue
    seen.add(p)
    out.push({ id: p, name: p.slice(1) })
  }
  return out.toSorted((a, b) => a.id.localeCompare(b.id))
}

export function folderChain(path: string): string[] {
  const parts = path.split("/").filter(Boolean)
  return parts.map((_, i) => `/${parts.slice(0, i + 1).join("/")}`)
}

export function gigabytes(bytes: number): string {
  const gb = bytes / 1024 ** 3
  return gb >= 10 ? String(Math.round(gb)) : String(Math.round(gb * 10) / 10)
}

/** What to say about an install that began here, and whether it is over. */
export function installOf(jobs: AppJobs, id: string): { text: string; ended: boolean } | undefined {
  const going = jobs.active.find((j) => j.id === id)
  if (going) return { text: jobText(going), ended: false }
  const over = jobs.last.find((j) => j.id === id)
  if (!over) return undefined
  return { text: over.status === "done" ? t("apps.install.done", { package: over.app }) : jobText(over), ended: true }
}

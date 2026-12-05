import { formatBytes } from "../data-display/files"
import type { SortState } from "../data-display/table"
import { hashName } from "../launcher/tint"

export type FileKind = "folder" | "text" | "image" | "pdf" | "apk" | "audio" | "video" | "archive" | "other"

export type FileActorKind = "you" | "agent" | "mcp" | "skill"

export interface FileActor {
  kind: FileActorKind
  label: string
}

export interface FileEntry {
  id: string
  name: string
  kind: FileKind
  size?: number
  modifiedAt?: number
  madeBy?: FileActor
  sensitive?: boolean
  system?: boolean
  thumbnailSrc?: string
}

export type FileSortColumn = "name" | "size" | "modified"

export const fileSortColumns: readonly FileSortColumn[] = ["name", "size", "modified"]

const maxExtension = 12

const extensionTable: Record<string, FileKind> = {
  txt: "text",
  md: "text",
  log: "text",
  csv: "text",
  json: "text",
  xml: "text",
  yaml: "text",
  yml: "text",
  ts: "text",
  js: "text",
  html: "text",
  css: "text",
  ini: "text",
  conf: "text",
  png: "image",
  jpg: "image",
  jpeg: "image",
  gif: "image",
  webp: "image",
  heic: "image",
  heif: "image",
  bmp: "image",
  avif: "image",
  svg: "image",
  pdf: "pdf",
  apk: "apk",
  apks: "apk",
  xapk: "apk",
  m4a: "audio",
  mp3: "audio",
  wav: "audio",
  ogg: "audio",
  opus: "audio",
  flac: "audio",
  aac: "audio",
  amr: "audio",
  mp4: "video",
  mkv: "video",
  webm: "video",
  mov: "video",
  "3gp": "video",
  zip: "archive",
  gz: "archive",
  tgz: "archive",
  tar: "archive",
  "7z": "archive",
  rar: "archive",
}

const extensionKinds = new Map<string, FileKind>(Object.entries(extensionTable))

function isExtensionChar(code: number): boolean {
  return (code >= 48 && code <= 57) || (code >= 65 && code <= 90) || (code >= 97 && code <= 122)
}

export function fileExtension(name: string): string {
  const end = name.length
  const start = Math.max(0, end - maxExtension - 1)
  for (let index = end - 1; index >= start; index -= 1) {
    const code = name.charCodeAt(index)
    if (code === 46) {
      if (index === 0 || index === end - 1) return ""
      const before = name.charCodeAt(index - 1)
      if (before === 47 || before === 92) return ""
      return name.slice(index + 1).toLowerCase()
    }
    if (!isExtensionChar(code)) return ""
  }
  return ""
}

export function fileKindOf(name: string): FileKind {
  return extensionKinds.get(fileExtension(name)) ?? "other"
}

export function extensionBadge(name: string): string {
  return fileExtension(name).slice(0, 3).toUpperCase()
}

export function formatSize(bytes: number | undefined): string {
  if (bytes === undefined) return "—"
  return formatBytes(bytes)
}

const monthNames = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"] as const

const dayMs = 86_400_000
const maxOffsetMinutes = 14 * 60

export interface FormatModifiedOptions {
  now: number
  offsetMinutes?: number
}

function pad(value: number): string {
  return String(value).padStart(2, "0")
}

export function formatModified(at: number | undefined, { now, offsetMinutes = 0 }: FormatModifiedOptions): string {
  if (at === undefined || !Number.isFinite(at) || Math.abs(at) > 8.64e15) return "—"
  const offset = Number.isFinite(offsetMinutes)
    ? Math.max(-maxOffsetMinutes, Math.min(maxOffsetMinutes, offsetMinutes)) * 60_000
    : 0
  const local = new Date(at + offset)
  const date = `${monthNames[local.getUTCMonth()] ?? ""} ${local.getUTCDate()}`
  if (!Number.isFinite(now) || Math.abs(now) > 8.64e15) return `${date}, ${local.getUTCFullYear()}`
  const today = Math.floor((now + offset) / dayMs)
  const day = Math.floor((at + offset) / dayMs)
  if (day === today) return `${pad(local.getUTCHours())}:${pad(local.getUTCMinutes())}`
  if (day === today - 1) return "Yesterday"
  const current = new Date(now + offset)
  if (local.getUTCFullYear() === current.getUTCFullYear()) return date
  return `${date}, ${local.getUTCFullYear()}`
}

function numberOrNull(value: number | undefined): number | null {
  return value !== undefined && Number.isFinite(value) ? value : null
}

function compareNullable(a: number | null, b: number | null): number {
  if (a === null && b === null) return 0
  if (a === null) return 1
  if (b === null) return -1
  return a - b
}

const collator = new Intl.Collator("en", { numeric: true, sensitivity: "base" })

function compareIds(a: string, b: string): number {
  if (a === b) return 0
  return a < b ? -1 : 1
}

export function compareFiles(a: FileEntry, b: FileEntry, sort?: SortState | null): number {
  const folders = (a.kind === "folder" ? 0 : 1) - (b.kind === "folder" ? 0 : 1)
  if (folders !== 0) return folders
  const sign = sort?.direction === "desc" ? -1 : 1
  let primary = 0
  if (sort?.column === "size") primary = compareNullable(numberOrNull(a.size), numberOrNull(b.size))
  else if (sort?.column === "modified")
    primary = compareNullable(numberOrNull(a.modifiedAt), numberOrNull(b.modifiedAt))
  else primary = collator.compare(a.name, b.name)
  if (primary !== 0) return primary * sign
  return collator.compare(a.name, b.name) || compareIds(a.name, b.name) || compareIds(a.id, b.id)
}

export function sortFiles(entries: readonly FileEntry[], sort?: SortState | null): FileEntry[] {
  return entries.toSorted((a, b) => compareFiles(a, b, sort))
}

const maxQuery = 256

export interface FileFilter {
  query?: string
  showSystem?: boolean
}

export function filterFiles(
  entries: readonly FileEntry[],
  { query = "", showSystem = false }: FileFilter,
): FileEntry[] {
  const needle = query.slice(0, maxQuery).trim().toLocaleLowerCase("en")
  return entries.filter(
    (entry) => (showSystem || !entry.system) && (needle === "" || entry.name.toLocaleLowerCase("en").includes(needle)),
  )
}

export const placeholderTones = ["primary", "agent", "ok", "warn", "danger"] as const

export type PlaceholderTone = (typeof placeholderTones)[number]

export function placeholderTone(name: string): PlaceholderTone {
  return placeholderTones[hashName(name) % placeholderTones.length] ?? "primary"
}

const maxPeaks = 64

export function waveformPeaks(seed: string, count = 40): number[] {
  const bars = Number.isFinite(count) ? Math.max(0, Math.min(maxPeaks, Math.floor(count))) : 0
  const base = hashName(seed)
  return Array.from({ length: bars }, (_, index) => 20 + ((index * 37 + base) % 71))
}

export function clampPeaks(peaks: readonly number[]): number[] {
  return peaks.slice(0, maxPeaks).map((peak) => (Number.isFinite(peak) ? Math.max(4, Math.min(100, peak)) : 4))
}

export interface BreadcrumbSegment {
  id: string
  label: string
}

export type ShownSegment = ({ type: "segment" } & BreadcrumbSegment) | { type: "gap" }

export function collapseSegments(segments: readonly BreadcrumbSegment[], maxSegments: number): ShownSegment[] {
  const max = Number.isFinite(maxSegments) ? Math.max(2, Math.floor(maxSegments)) : 2
  const all = segments.map((segment): ShownSegment => ({ type: "segment", ...segment }))
  if (all.length <= max) return all
  const first = all[0]
  const tail = all.slice(all.length - (max - 1))
  return first ? [first, { type: "gap" }, ...tail] : tail
}

import {
  diffLines,
  type CodeLanguage,
  type CodeProblem,
  type DiffLine,
  type FileTreeNode,
  type GitChange,
  type OutputLine,
  type PermissionItem,
  type RunResult,
  type RunSummary,
  type SkillCommit,
} from "@popcan/ui"
import type {
  Commit,
  DeclaredHook,
  File,
  Footprint,
  ReviewFile,
  ReviewSet,
  Skill,
  SkillArtifact,
  SkillReview,
  SkillRun,
  SkillsApproveRequest,
} from "../api/api.gen"
import { ApiError } from "../api/request"
import { type MessageKey, t } from "../i18n"
import { match } from "../lib/router"
import { describeHook } from "./tasks-model"

export const SLUG = /^[a-z][a-z0-9-]{0,63}$/

export function validSlug(slug: string, taken: readonly string[]): boolean {
  return SLUG.test(slug) && slug !== "types" && !taken.includes(slug)
}

export function template(slug: string): File[] {
  const name = slug
    .split("-")
    .filter(Boolean)
    .map((w) => w.charAt(0).toUpperCase() + w.slice(1))
    .join(" ")
  return [
    {
      path: "index.ts",
      content: `import { fn, s } from "popcan"

export const meta = {
  name: ${JSON.stringify(name)},
  version: "0.1.0",
  description: "",
  hosts: [],
  needs: [],
}

export const hello = fn(
  {
    why: "Say hello",
    params: s.object({ name: s.string({ maxLength: 80 }) }),
    returns: s.string(),
  },
  async ({ name }: { name: string }) => "Hello, " + name,
)
`,
    },
  ]
}

export type Statuses = ReadonlyMap<string, GitChange["status"]>

function insert(root: FileTreeNode[], prefix: string, parts: string[], statuses: Statuses) {
  const [head, ...rest] = parts
  if (head === undefined) return
  const id = `${prefix}/${head}`
  if (rest.length === 0) {
    root.push({ id, name: head, kind: "file", status: statuses.get(id) })
    return
  }
  let folder = root.find((n) => n.id === id && n.kind === "folder")
  if (!folder) {
    folder = { id, name: head, kind: "folder", children: [] }
    root.push(folder)
  }
  insert(folder.children as FileTreeNode[], id, rest, statuses)
}

function sortTree(nodes: FileTreeNode[]): FileTreeNode[] {
  return nodes
    .map((n) => (n.children ? { ...n, children: sortTree([...n.children]) } : n))
    .toSorted((a, b) => (a.kind === b.kind ? a.name.localeCompare(b.name) : a.kind === "folder" ? -1 : 1))
}

export function treeOf(
  skills: readonly Skill[],
  open: string | undefined,
  paths: readonly string[],
  statuses: Statuses,
  edits: Edits = {},
): FileTreeNode[] {
  const touched = new Set(Object.keys(edits).map((id) => splitId(id).slug))
  return skills
    .map((s) => {
      const children: FileTreeNode[] = []
      if (s.slug === open) for (const p of paths) insert(children, s.slug, p.split("/"), statuses)
      const status = s.slug !== open && touched.has(s.slug) ? ("modified" as const) : undefined
      return { id: s.slug, name: s.slug, kind: "folder" as const, children: sortTree(children), status }
    })
    .toSorted((a, b) => a.name.localeCompare(b.name))
}

export function splitId(id: string): { slug: string; path: string } {
  const i = id.indexOf("/")
  return i < 0 ? { slug: id, path: "" } : { slug: id.slice(0, i), path: id.slice(i + 1) }
}

const results: Record<SkillRun["status"], RunResult> = {
  queued: "running",
  running: "running",
  done: "ok",
  failed: "failed",
  cancelled: "cancelled",
  "queued-timeout": "cancelled",
  waiting: "running",
  continued: "ok",
}

const NAMED = new Set(["task", "token", "service"])

export function startedBy(r: Pick<SkillRun, "callerKind" | "caller" | "event" | "profile">): string {
  const kind = t("skillsp.runs.startedBy", { kind: r.callerKind === "task" && r.event ? "hook" : r.callerKind })
  const by = NAMED.has(r.callerKind) && r.caller ? t("skillsp.runs.named", { by: kind, name: r.caller }) : kind
  return r.profile > 0 ? t("skillsp.runs.inProfile", { by, profile: t("tasks.profile.item", { id: r.profile }) }) : by
}

export function runSummary(r: SkillRun, started: (at: number) => string): RunSummary {
  const begun = r.startedAt ?? r.queuedAt
  return {
    id: r.id,
    label: r.function,
    device: startedBy(r),
    startedText: started(begun),
    durationMs: r.finishedAt !== undefined && r.finishedAt >= begun ? (r.finishedAt - begun) * 1000 : null,
    result: results[r.status],
  }
}

export function outputOf(r: SkillRun | undefined): OutputLine[] {
  if (!r) return []
  const lines: OutputLine[] = r.logs.map((l, i) => ({
    id: String(i),
    text: l.text,
    level: l.level === "error" ? "error" : l.level === "warn" ? "warn" : "info",
  }))
  if (r.error) lines.push({ id: "error", text: r.error, level: "error" })
  return lines
}

export interface Edit {
  text: string
  base: string | null
}

export type Edits = Readonly<Record<string, Edit>>

export const MAX_MESSAGE = 200
export const MAX_FILE = 512 * 1024

export function editorText(s: string): string {
  return s.replace(/\r\n?/g, "\n")
}

function contents(files: readonly File[]): Map<string, string> {
  return new Map(files.map((f) => [f.path, f.content]))
}

function editsOf(edits: Edits, slug: string): { id: string; path: string; edit: Edit }[] {
  return Object.entries(edits)
    .map(([id, edit]) => ({ id, path: splitId(id).path, edit }))
    .filter(({ id }) => splitId(id).slug === slug)
    .toSorted((a, b) => (a.path < b.path ? -1 : 1))
}

export function dropEdit(edits: Edits, id: string): Edits {
  const { [id]: _gone, ...rest } = edits
  return rest
}

export function dropSkill(edits: Edits, slug: string): Edits {
  return Object.fromEntries(Object.entries(edits).filter(([id]) => splitId(id).slug !== slug))
}

export function editFile(edits: Edits, id: string, text: string, saved: string | undefined, saving = false): Edits {
  if (!saving && saved !== undefined && editorText(saved) === text) return dropEdit(edits, id)
  return { ...edits, [id]: { text, base: edits[id] ? edits[id].base : (saved ?? null) } }
}

export function changesOf(edits: Edits, slug: string, files: readonly File[]): GitChange[] {
  const now = contents(files)
  const out: GitChange[] = []
  for (const { path, edit } of editsOf(edits, slug)) {
    const saved = now.get(path)
    if (saved === undefined) out.push({ path, status: "added" })
    else if (editorText(saved) !== edit.text) out.push({ path, status: "modified" })
  }
  return out
}

export function conflictsOf(edits: Edits, slug: string, files: readonly File[]): string[] {
  const now = contents(files)
  return changesOf(edits, slug, files)
    .map((c) => c.path)
    .filter((path) => edits[`${slug}/${path}`]?.base !== (now.get(path) ?? null))
}

export function keepMine(edits: Edits, id: string, saved: string | undefined): Edits {
  const edit = edits[id]
  return edit ? { ...edits, [id]: { text: edit.text, base: saved ?? null } } : edits
}

export function mergeFiles(files: readonly File[], edits: Edits, slug: string): File[] {
  const out = contents(files)
  for (const { path } of changesOf(edits, slug, files)) out.set(path, edits[`${slug}/${path}`]?.text ?? "")
  return [...out].map(([path, content]) => ({ path, content })).toSorted((a, b) => (a.path < b.path ? -1 : 1))
}

export function afterSave(edits: Edits, slug: string, sent: readonly File[]): Edits {
  const now = contents(sent)
  const out = { ...edits }
  for (const { id, path, edit } of editsOf(edits, slug)) {
    const saved = now.get(path)
    if (saved === undefined) continue
    if (editorText(saved) === edit.text) delete out[id]
    else out[id] = { text: edit.text, base: saved }
  }
  return out
}

export function afterFailedSave(edits: Edits, slug: string, files: readonly File[]): Edits {
  const changed = new Set(changesOf(edits, slug, files).map((c) => `${slug}/${c.path}`))
  return Object.fromEntries(Object.entries(edits).filter(([id]) => splitId(id).slug !== slug || changed.has(id)))
}

export function capMessage(message: string): string {
  return Array.from(message).slice(0, MAX_MESSAGE).join("")
}

export type NewFileError = "name" | "taken"

export function newFilePath(folder: string, file: string): string {
  return `${folder.trim().replace(/\/+$/, "")}/${file.trim()}`
}

export function newFileError(folder: string, file: string, taken: readonly string[]): NewFileError | undefined {
  const path = newFilePath(folder, file)
  const parts = path.split("/")
  if (path.length > 200 || file.includes("/") || !parts.every((p) => /^[A-Za-z0-9_][A-Za-z0-9._-]*$/.test(p))) {
    return "name"
  }
  const clash = taken.some((x) => x === path || path.startsWith(`${x}/`) || x.startsWith(`${path}/`))
  return clash ? "taken" : undefined
}

export function starterOf(path: string): string {
  if (/\.[jt]s$/.test(path)) return "export {}\n"
  return path.endsWith(".json") ? "{}\n" : ""
}

export function foldersOf(id: string): string[] {
  const parts = id.split("/")
  return parts.slice(1, -1).map((_, i) => parts.slice(0, i + 2).join("/"))
}

export function languageOf(path: string): CodeLanguage {
  if (/\.[cm]?[jt]sx?$/.test(path)) return "typescript"
  if (path.endsWith(".json")) return "json"
  return path.endsWith(".md") ? "markdown" : "plain"
}

export interface Checked {
  files: readonly File[]
  problems: readonly CodeProblem[]
}

function isProblem(p: unknown): p is CodeProblem {
  if (typeof p !== "object" || p === null) return false
  const x = p as Record<string, unknown>
  return (
    typeof x.id === "string" &&
    typeof x.file === "string" &&
    typeof x.line === "number" &&
    typeof x.column === "number" &&
    typeof x.message === "string" &&
    (x.severity === "error" || x.severity === "warning")
  )
}

export function problemsIn(body: unknown): CodeProblem[] | undefined {
  const list = typeof body === "object" && body !== null ? (body as { problems?: unknown }).problems : undefined
  return Array.isArray(list) ? list.filter(isProblem) : undefined
}

function sameFiles(a: readonly File[], b: readonly File[]): boolean {
  return a.length === b.length && a.every((f, i) => f.path === b[i]?.path && f.content === b[i].content)
}

export function problemsOf(
  skill: Pick<Skill, "slug" | "treeHash" | "tests"> | undefined,
  checked: Checked | undefined,
  files: readonly File[],
): CodeProblem[] {
  if (!skill) return []
  const out: CodeProblem[] = []
  if (checked && sameFiles(checked.files, files)) {
    for (const p of checked.problems) out.push({ ...p, file: `${skill.slug}/${p.file}` })
  }
  const tests = skill.tests?.treeHash === skill.treeHash ? skill.tests : undefined
  if (tests?.error) out.push({ id: "tests", line: 1, severity: "error", message: tests.error })
  for (const [i, r] of (tests?.results ?? []).entries()) {
    if (r.ok) continue
    const path = r.name.split(" › ")[0] ?? ""
    const file = files.some((f) => f.path === path) ? `${skill.slug}/${path}` : undefined
    out.push({ id: `test:${i}`, line: 1, severity: "warning", message: `${r.name}: ${r.error ?? ""}`, file })
  }
  return out
}

export const REVIEW_LINES = 5000
const REVIEW_LINE_LENGTH = 4000

const REVIEW_CONTEXT = 20

function nearChanges(lines: readonly DiffLine[]): DiffLine[] {
  const keep = new Uint8Array(lines.length)
  let until = -1
  for (const [i, l] of lines.entries()) {
    if (l.kind !== "context") until = i + REVIEW_CONTEXT
    if (i <= until) keep[i] = 1
  }
  let from = lines.length
  for (let i = lines.length - 1; i >= 0; i -= 1) {
    if (lines[i]?.kind !== "context") from = i - REVIEW_CONTEXT
    if (i >= from) keep[i] = 1
  }
  return lines.filter((_, i) => keep[i] === 1)
}

export function reviewDiff(f: Pick<ReviewFile, "before" | "after">): { lines: DiffLine[]; partial: boolean } {
  const all = diffLines(f.before, f.after).lines
  const lines = all.length > REVIEW_LINES ? nearChanges(all) : all
  const long = lines.some((l) => l.kind !== "context" && l.text.length > REVIEW_LINE_LENGTH)
  return { lines, partial: lines.length > REVIEW_LINES || long }
}

export interface ReviewEntry {
  id: string
  label: string
  file: ReviewFile
}

export function reviewEntries(files: readonly ReviewFile[]): ReviewEntry[] {
  const groups = new Set(files.map((f) => f.functions.join(",")))
  return files.map((file, i) => ({
    id: String(i),
    label: groups.size > 1 ? `${file.path} (${file.functions.join(", ")})` : file.path,
    file,
  }))
}

export type ReviewBasis = "first" | "since" | "mixed"

export function reviewBasis(review: Pick<SkillReview, "functions">): ReviewBasis {
  const approved = review.functions.filter((f) => f.approvedAt !== undefined).length
  if (approved === 0) return "first"
  return approved === review.functions.length ? "since" : "mixed"
}

type Waiting = Pick<SkillReview, "slug" | "treeHash"> & { functions: readonly { name: string; approvedAt?: number }[] }

function waitingKey({ slug, treeHash, functions }: Waiting): string {
  if (functions.length === 0) return ""
  return [slug, treeHash, ...functions.map((f) => `${f.name}@${f.approvedAt ?? 0}`)].join(":")
}

type Reviewable = Pick<Skill, "slug" | "treeHash" | "functions">

export function reviewKey(skill: Reviewable | undefined): string {
  return skill ? waitingKey({ ...skill, functions: skill.functions.filter((f) => f.status === "pending") }) : ""
}

export function reviewFailed(waiting: string, query: { data: unknown; error: Error | undefined }): boolean {
  return waiting !== "" && query.data === undefined && query.error !== undefined
}

export function reviewOutdated(
  review: Waiting & Pick<SkillReview, "reviewHash">,
  skill: Reviewable,
  latest: Pick<SkillReview, "reviewHash"> | undefined,
): boolean {
  return latest ? latest.reviewHash !== review.reviewHash : reviewKey(skill) !== waitingKey(review)
}

export function unseenFor(
  entries: readonly ReviewEntry[],
  seen: ReadonlySet<string>,
  chosen: ReadonlySet<string>,
): number {
  return entries.filter((e) => !seen.has(e.id) && e.file.functions.some((f) => chosen.has(f))).length
}

export function approveBlocked(state: {
  outdated: boolean
  problems: number
  chosen: number
  unseen: number
}): string | undefined {
  if (state.outdated) return t("skillsp.review.changed")
  if (state.problems > 0) return t("skillsp.review.hidden")
  if (state.chosen === 0) return t("skillsp.review.chooseOne")
  return state.unseen > 0 ? t("skillsp.review.unseen", { count: state.unseen }) : undefined
}

export function approveRequest(
  review: Pick<SkillReview, "treeHash" | "reviewHash" | "functions">,
  chosen: ReadonlySet<string>,
): SkillsApproveRequest {
  return {
    functions: review.functions.map((f) => f.name).filter((name) => chosen.has(name)),
    treeHash: review.treeHash,
    reviewHash: review.reviewHash,
  }
}

function mergeSets(sets: readonly ReviewSet[]): ReviewSet {
  const all = (k: keyof ReviewSet) => [...new Set(sets.flatMap((s) => s[k]))].toSorted()
  const added = all("added")
  const unchanged = all("unchanged").filter((x) => !added.includes(x))
  return { added, unchanged, removed: all("removed").filter((x) => !added.includes(x) && !unchanged.includes(x)) }
}

export function permissionsFor(
  review: Pick<SkillReview, "functions" | "declared">,
  chosen: ReadonlySet<string>,
  hookWords: ReadonlyMap<string, string> = new Map(),
): Record<keyof ReviewSet, PermissionItem[]> {
  const functions = review.functions.filter((f) => chosen.has(f.name))
  const out = permissionsOf(mergeSets(functions.map((f) => f.needs)), mergeSets(functions.map((f) => f.hosts)))
  const items = (k: keyof ReviewSet) => [
    ...out[k],
    ...review.declared[k].map((text) => ({
      id: `declared:${text}`,
      label: k === "removed" ? text : (hookWords.get(text) ?? text),
    })),
  ]
  return { added: items("added"), removed: items("removed"), unchanged: items("unchanged") }
}

/** The owner's words for the lines about files that start a function. A line that fits more than one hook keeps the server's. */
export function fileHookWords(
  declared: ReviewSet,
  hooks: readonly DeclaredHook[],
  names: (app: string) => string,
): Map<string, string> {
  const lines = [...declared.added, ...declared.unchanged]
  const out = new Map<string, string>()
  for (const hook of hooks) {
    if (hook.on !== "file" || hooks.some((h) => h !== hook && h.run === hook.run)) continue
    const [line, more] = lines.filter((l) => l.startsWith(`Starts ${hook.run} on `))
    if (line && !more) out.set(line, t("skillsp.review.hook", { when: describeHook(hook, names), run: hook.run }))
  }
  return out
}

const risky = new Set(["devices.control", "devices.shell", "mail.send", "sms.send", "files.write"])

export const needKeys: Readonly<Record<string, MessageKey>> = {
  devices: "skillsp.need.devices",
  "devices.control": "skillsp.need.devicesControl",
  "devices.shell": "skillsp.need.devicesShell",
  web: "skillsp.need.web",
  net: "skillsp.need.net",
  image: "skillsp.need.image",
  db: "skillsp.need.db",
  kv: "skillsp.need.kv",
  storage: "skillsp.need.storage",
  artifacts: "skillsp.need.artifacts",
  widgets: "skillsp.need.widgets",
  notify: "skillsp.need.notify",
  ai: "skillsp.need.ai",
  keyboard: "skillsp.need.keyboard",
  camera: "skillsp.need.camera",
  mail: "skillsp.need.mail",
  "mail.send": "skillsp.need.mailSend",
  notifications: "skillsp.need.notifications",
  sms: "skillsp.need.sms",
  "sms.send": "skillsp.need.smsSend",
  calls: "skillsp.need.calls",
  codes: "skillsp.need.codes",
  traffic: "skillsp.need.traffic",
  "wallet.read": "skillsp.need.walletRead",
  wallet: "skillsp.need.wallet",
  "calendar.read": "skillsp.need.calendarRead",
  "calendar.free": "skillsp.need.calendarFree",
  "calendar.book": "skillsp.need.calendarBook",
  "files.read": "skillsp.need.filesRead",
  "files.write": "skillsp.need.filesWrite",
}

export function needItem(need: string): PermissionItem {
  const id = `need:${need}`
  if (need === "apps:*") return { id, label: t("skillsp.need.anyApp"), risky: true }
  if (need.startsWith("apps:")) return { id, label: t("skillsp.need.app", { app: need.slice(5) }) }
  if (need.startsWith("appdata:")) return { id, label: t("skillsp.need.appData", { app: need.slice(8) }), risky: true }
  if (need.startsWith("db:read:")) return { id, label: t("skillsp.need.dbRead", { skill: need.slice(8) }), risky: true }
  if (need.startsWith("mcp:")) return { id, label: t("skillsp.need.mcp", { server: need.slice(4) }), risky: true }
  if (need.startsWith("stash.otp:"))
    return { id, label: t("skillsp.need.stashOtp", { entry: need.slice(10) }), risky: true }
  const key = Object.hasOwn(needKeys, need) ? needKeys[need] : undefined
  return { id, label: key ? t(key) : need, risky: risky.has(need) }
}

function hostItem(host: string): PermissionItem {
  const label = host.startsWith("*.")
    ? t("skillsp.need.subdomains", { host: host.slice(2) })
    : t("skillsp.need.host", { host })
  return { id: `host:${host}`, label }
}

export function permissionsOf(needs: ReviewSet, hosts: ReviewSet): Record<keyof ReviewSet, PermissionItem[]> {
  const items = (k: keyof ReviewSet) => [...needs[k].map(needItem), ...hosts[k].map(hostItem)]
  return { added: items("added"), removed: items("removed"), unchanged: items("unchanged") }
}

const pushKinds = [
  "rejected",
  "hostKeyChanged",
  "changed",
  "running",
  "auth",
  "notFound",
  "timeout",
  "unreachable",
  "failed",
] as const

export type RemoteProblem =
  | (typeof pushKinds)[number]
  | "notConfigured"
  | "noCommits"
  | "invalidUrl"
  | "invalidBranch"
  | "stash"
  | "unknown"

export function remoteProblem(status: number, detail: string): RemoteProblem {
  const kind = pushKinds.find((k) => detail === k || detail.startsWith(`${k}:`))
  if (kind) return kind
  if (detail.startsWith("refused:")) return "auth"
  if (status === 409) return detail.includes("no commits") ? "noCommits" : "notConfigured"
  if (status === 422) return detail.includes("branch") ? "invalidBranch" : "invalidUrl"
  return status === 503 ? "stash" : "unknown"
}

export function skillError(err: unknown): string {
  return err instanceof Error && err.message ? err.message : t("app.error")
}

export function gateFailure(err: unknown): string | undefined {
  return err instanceof ApiError && err.status === 422 ? err.message || t("skillsp.review.gate.title") : undefined
}

export function reviewError(err: unknown): string {
  if (!(err instanceof ApiError) || err.status !== 409) return skillError(err)
  return t(err.message.includes("never approved") ? "skillsp.review.noReject" : "skillsp.review.changed")
}

export function remoteError(err: unknown): string {
  return t(`skillsp.remote.error.${err instanceof ApiError ? remoteProblem(err.status, err.message) : "unknown"}`)
}

export interface ArtifactData {
  text?: string
  image?: Blob
}

export function artifactData(kind: SkillArtifact["kind"], bytes: ArrayBuffer): ArtifactData {
  return kind === "png"
    ? { image: new Blob([bytes], { type: "image/png" }) }
    : { text: new TextDecoder().decode(bytes) }
}

export function showBlob(img: { src: string }, blob: Blob): () => void {
  const url = URL.createObjectURL(blob)
  img.src = url
  return () => URL.revokeObjectURL(url)
}

export function commitsOf(
  list: readonly (Commit & { authorKind?: "agent" | "person" })[],
  time: (at: number) => string,
  mirrored = false,
): SkillCommit[] {
  return list.map((c) => ({
    hash: c.hash,
    message: c.message,
    author: c.author,
    authorKind: c.authorKind ?? (c.author === "Owner" || c.author === "Popcan" ? "person" : "agent"),
    timeText: time(c.at),
    pushed: mirrored ? c.pushed : undefined,
  }))
}

export function skillPath(slug: string | undefined, file = ""): string {
  if (!slug) return "/skills"
  return ["/skills", slug, ...file.split("/").filter(Boolean)].map((p, i) => (i ? encodeURIComponent(p) : p)).join("/")
}

export function filePath(id: string): string {
  const { slug, path } = splitId(id)
  return skillPath(slug, path)
}

export function skillRoute(rest: string | undefined): string | undefined {
  const slug = rest?.split("/")[0]
  return slug && SLUG.test(slug) ? slug : undefined
}

/** The id of the file an address below /skills/ names. */
export function fileRoute(rest: string | undefined): string | undefined {
  return rest && skillRoute(rest) && splitId(rest).path ? rest : undefined
}

/** What an address of the panel says about the open skill and file; undefined outside /skills. */
export function placeOf(address: string): { slug?: string; file?: string } | undefined {
  const found = match("/skills/*", address)
  return found ? { slug: skillRoute(found.params["*"]), file: fileRoute(found.params["*"]) } : undefined
}

/** The skill a place shows: the named one, else the first. */
export function shownSkill(skills: readonly Skill[], slug: string | undefined): Skill | undefined {
  return skills.find((s) => s.slug === slug) ?? skills[0]
}

export interface Work {
  base: ReadonlyMap<string, string>
  current: readonly File[]
  changes: GitChange[]
  conflicts: string[]
  statuses: Statuses
}

/** The files of a skill with what is typed over them. */
export function workOf(slug: string, files: readonly File[], edits: Edits): Work {
  const changes = changesOf(edits, slug, files)
  return {
    base: new Map(files.map((f) => [`${slug}/${f.path}`, f.content])),
    current: mergeFiles(files, edits, slug),
    changes,
    conflicts: conflictsOf(edits, slug, files),
    statuses: new Map(changes.map((c) => [`${slug}/${c.path}`, c.status])),
  }
}

/** The file the editor shows and the tabs beside it: the one asked for, else the last one, else the start of the skill. */
export function openFiles(
  slug: string,
  files: readonly Pick<File, "path">[],
  tabs: readonly string[],
  wanted: string | undefined,
  last: string | undefined,
): { file: string | undefined; tabs: string[] } {
  const ids = new Set(files.map((f) => `${slug}/${f.path}`))
  const open = tabs.filter((id) => ids.has(id))
  if (wanted && ids.has(wanted)) return { file: wanted, tabs: open.includes(wanted) ? open : [...open, wanted] }
  if (last && open.includes(last)) return { file: last, tabs: open }
  if (open[0]) return { file: open[0], tabs: open }
  const start = ids.has(`${slug}/index.ts`) ? `${slug}/index.ts` : [...ids][0]
  return { file: start, tabs: start ? [start] : [] }
}

/** The tab that shows after one is closed. */
export function afterClose(tabs: readonly string[], closed: string): string | undefined {
  const at = tabs.indexOf(closed)
  const rest = tabs.filter((id) => id !== closed)
  return rest[Math.min(Math.max(at, 0), rest.length - 1)]
}

/** The display the phone beside the code shows: that of the newest run at work, else the phone's own. */
export function watchedRun(runs: readonly SkillRun[]): SkillRun | undefined {
  return runs.find((r) => r.status === "running")
}

/** The run whose output shows: the chosen one, the one just started while the list does not have it yet, else the newest. */
export function shownRun(
  runs: readonly SkillRun[],
  slug: string,
  id: string | undefined,
  started: SkillRun | undefined,
): SkillRun | undefined {
  const fresh = started && started.id === id && started.skill === slug ? started : undefined
  return runs.find((r) => r.id === id) ?? fresh ?? runs[0]
}

export function footprintLines(f: Footprint): string[] {
  const counts: [MessageKey, number][] = [
    ["skillsp.delete.functions", f.functions.length],
    ["skillsp.delete.drafts", f.drafts],
    ["skillsp.delete.tasks", f.tasks.length],
    ["skillsp.delete.walletItems", f.walletItems],
    ["skillsp.delete.sealedCodes", f.sealedCodes],
    ["skillsp.delete.widgets", f.widgets.length],
    ["skillsp.delete.assets", f.assets],
    ["skillsp.delete.data", f.data.length],
    ["skillsp.delete.storage", f.storage],
  ]
  return counts.filter(([, n]) => n > 0).map(([key, count]) => t(key, { count }))
}

const kindKeys: Readonly<Record<Skill["kind"], MessageKey>> = {
  app: "skillsp.kind.app",
  browser: "skillsp.kind.browser",
  workflow: "skillsp.kind.workflow",
  widget: "skillsp.kind.widget",
  service: "skillsp.kind.service",
}

export function kindLabel(s: Pick<Skill, "kind">): string {
  return t(kindKeys[s.kind])
}

export interface EditingNotice {
  title: string
  action: "take" | "end"
}

export function editingNotice(s: Skill): EditingNotice | undefined {
  const e = s.editing
  if (!e) return undefined
  if (e.actor === "owner") return { title: t("skillsp.editing.you"), action: "end" }
  return { title: t(e.background ? "skillsp.editing.repair" : "skillsp.editing.by", { name: e.by }), action: "take" }
}

export function stateNotice(s: Skill): string | undefined {
  if (!s.app || s.state === "active") return undefined
  return t(s.state === "held" ? "skillsp.state.held" : "skillsp.state.paused", { app: s.app })
}

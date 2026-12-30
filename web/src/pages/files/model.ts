import type { FileEntry } from "@popcan/ui"
import { filesSaved, type FilesEntry, type SavedFile, type ServerAppTaker } from "../../api/api.gen"
import { codeOf } from "../../api/problem"
import { t, type MessageKey } from "../../i18n"
import { stackKey } from "../data-model"
import { LIST_LIMIT, nameOf, parentOf, toEntry } from "../files-model"
import { refusal } from "../server-apps/model"

const SAVED_PAGE = 500

export type SavedKind = SavedFile["kind"]

export interface From {
  /** The app as its page is addressed; empty when the phone could not tell */
  app: string
  kind: SavedKind
}

/** A file of the phone and, where it is known, the app it came from. */
export type PhoneFile = FileEntry & { from?: From }

const kindKeys: Readonly<Record<SavedKind, MessageKey>> = {
  print: "files.kind.print",
  download: "files.kind.download",
  saved: "files.kind.saved",
}
const byKeys: Readonly<Record<SavedKind, MessageKey>> = {
  print: "files.by.print",
  download: "files.by.download",
  saved: "files.by.saved",
}

export const kindText = (kind: SavedKind) => t(kindKeys[kind])
export const byText = (kind: SavedKind) => t(byKeys[kind])

export function fromOf(saved: FilesEntry["saved"]): From | undefined {
  return saved && { app: saved.app && stackKey(saved.app, saved.profile), kind: saved.kind }
}

export function savedFile(f: SavedFile): PhoneFile {
  const entry = toEntry({ name: nameOf(f.path), type: "file", size: f.size, mtime: f.at }, parentOf(f.path))
  return { ...entry, from: fromOf(f) }
}

/** The Android profile whose storage holds the files of an app. */
export function profileOf(app: string | undefined): number {
  const user = /@(\d{1,3})$/.exec(app ?? "")?.[1]
  return user ? Number(user) : 0
}

export function appFilesHref(app: string): string {
  return `/files?${new URLSearchParams({ app })}`
}

export interface AppChoice {
  app: string
  name: string
}

/** The apps to choose from, by name; the chosen one is always among them. */
export function appChoices(
  apps: readonly string[],
  chosen: string | undefined,
  nameOfApp: (app: string) => string,
): AppChoice[] {
  return [...new Set(chosen ? [...apps, chosen] : apps)]
    .map((app) => ({ app, name: nameOfApp(app) }))
    .toSorted((a, b) => a.name.localeCompare(b.name) || a.app.localeCompare(b.app))
}

export type SendState = "sending" | "sent" | "waits" | "off" | "failed"

export interface Sending {
  path: string
  profile: number
  taker: ServerAppTaker
  state: SendState
  /** Why it failed, when the server said it in a way that has words */
  why?: string
}

/** An app that does not run is no fault of the file: it takes it once it is on. */
export function refusedBy(e: unknown): Pick<Sending, "state" | "why"> {
  return codeOf(e) === "state" ? { state: "off" } : { state: "failed", why: refusal(e) }
}

/** What an app saved, the newest first, as far as a list shows; total counts all of it. */
export async function savedBy(app: string): Promise<{ files: PhoneFile[]; total: number }> {
  const files: PhoneFile[] = []
  let page = await filesSaved({ app, limit: SAVED_PAGE })
  files.push(...page.files.map(savedFile))
  while (page.next && files.length < LIST_LIMIT) {
    page = await filesSaved({ app, limit: SAVED_PAGE, before: page.next })
    files.push(...page.files.map(savedFile))
  }
  const total = page.apps.find((a) => stackKey(a.app, a.profile) === app)?.files ?? 0
  return { files, total: Math.max(total, files.length) }
}

/** The apps that saved files, as their pages are addressed. */
export const savers = (): Promise<string[]> =>
  filesSaved({ limit: 1 }).then((l) => l.apps.filter((a) => a.app).map((a) => stackKey(a.app, a.profile)))

import { useEffect } from "react"
import { settingsPut, skillsFiles, skillsList, type File, type FilesOut, type Skill } from "../api/api.gen"
import { attempt } from "../lib/act"
import { held, useHeld } from "../lib/held"
import type { Arrangement } from "../lib/prefs"
import { debounce } from "../lib/use-debounced"
import { useQuery, type Query } from "../lib/use-query"
import { dropSkill, splitId, type Edits } from "./skills-model"

type BySkill<T> = Readonly<Record<string, T>>

const never = () => false

export const heldEdits = held<Edits>({}, (all) => Object.keys(all).length > 0)
export const heldMessages = held<BySkill<string>>({}, (all) => Object.values(all).some((m) => m.trim() !== ""))
export const heldParams = held<BySkill<string>>({}, never)
/** The function last chosen to run, by skill */
export const heldFunctions = held<BySkill<string>>({}, never)
export const heldTabs = held<readonly string[]>([], never)
export const heldActive = held<BySkill<string>>({}, never)
export const heldExpanded = held<readonly string[]>([], never)
/** Grows with every file somebody opens, so that opening the shown file again counts too. */
export const heldOpened = held(0, never)

/** What the owner changed since the panel was loaded, over what the settings hold. */
export const heldArrangement = held<Partial<Arrangement>>({}, never)

const SAVE_MS = 600
let unsaved: Partial<Arrangement> = {}
const save = debounce((put: typeof settingsPut) => {
  const changed = Object.entries(unsaved)
  unsaved = {}
  for (const [key, value] of changed) void attempt(() => put({ key: `develop.${key}` }, { value: String(value) }))
}, SAVE_MS)

export function arrange(next: Partial<Arrangement>, put = settingsPut) {
  const whole = { ...next }
  if (whole.panelHeight !== undefined) whole.panelHeight = Math.round(whole.panelHeight)
  if (whole.sideWidth !== undefined) whole.sideWidth = Math.round(whole.sideWidth)
  heldArrangement.change((now) => ({ ...now, ...whole }))
  unsaved = { ...unsaved, ...whole }
  save(put)
}

export const heldSnaps = held<BySkill<FilesOut>>({}, never)
const versions = new Map<string, number>()

export function keepFiles(slug: string, out: FilesOut) {
  versions.set(slug, (versions.get(slug) ?? 0) + 1)
  heldSnaps.change((all) => ({ ...all, [slug]: out }))
}

/** Reads the files of a skill; an answer that was on its way while they were saved is dropped. */
export async function readFiles(
  slug: string,
  fetch: (params: { slug: string }) => Promise<FilesOut> = skillsFiles,
): Promise<FilesOut> {
  const version = versions.get(slug) ?? 0
  const out = await fetch({ slug })
  if ((versions.get(slug) ?? 0) === version) keepFiles(slug, out)
  return out
}

export function forgetSkill(slug: string) {
  const { [slug]: _message, ...messages } = heldMessages.get()
  const { [slug]: _files, ...snaps } = heldSnaps.get()
  const { [slug]: _active, ...active } = heldActive.get()
  heldEdits.change((all) => dropSkill(all, slug))
  heldMessages.change(() => messages)
  heldSnaps.change(() => snaps)
  heldActive.change(() => active)
  heldTabs.change((all) => all.filter((id) => splitId(id).slug !== slug))
}

const asking = new Map<string, Promise<unknown>>()

/** One request for the page and the tree when both ask in the same moment. */
export function together<T>(key: string, ask: () => Promise<T>): Promise<T> {
  const now = asking.get(key) as Promise<T> | undefined
  if (now) return now
  const asked = ask()
  asking.set(key, asked)
  queueMicrotask(() => asking.delete(key))
  return asked
}

const readers = new Set<() => void>()

/** Makes the page and the tree read the skills again. */
export function skillsChanged() {
  for (const read of readers) read()
}

export function useSkills(): Query<Skill[]> {
  const list = useQuery("skills", () => together("skills", () => skillsList()), 30_000)
  const { reload } = list
  useEffect(() => {
    readers.add(reload)
    return () => {
      readers.delete(reload)
    }
  }, [reload])
  return list
}

export function useSnap(skill: Skill | undefined): { asked: Query<FilesOut | undefined>; snap: FilesOut | undefined } {
  const slug = skill?.slug ?? ""
  const asked = useQuery(`skills-files:${slug}:${skill?.commit ?? ""}`, () =>
    slug ? together(`files:${slug}`, () => readFiles(slug)) : Promise.resolve(undefined),
  )
  const snaps = useHeld(heldSnaps)
  return { asked, snap: slug ? snaps[slug] : undefined }
}

export const noFiles: readonly File[] = []

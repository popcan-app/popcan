import type { FileTreeNode } from "@popcan/ui"
import { useState } from "react"
import { skillsFiles, skillsList, type FilesOut, type Skill } from "../api/api.gen"
import { useHeld } from "../lib/held"
import { useQuery } from "../lib/use-query"
import { heldEdits } from "../pages/skills-edits"
import { changesOf, mergeFiles, treeOf, type Edits } from "../pages/skills-model"

type FilesBySkill = Readonly<Record<string, FilesOut>>

/** The files of every skill that was opened in the tree, with what is typed and not saved. */
export function skillNodes(skills: readonly Skill[], files: FilesBySkill, edits: Edits): FileTreeNode[] {
  return treeOf(skills, undefined, [], new Map(), edits).map((node) => {
    const known = files[node.id]
    const skill = skills.find((s) => s.slug === node.id)
    if (!known || !skill) return node
    const statuses = new Map(
      changesOf(edits, skill.slug, known.files).map((c) => [`${skill.slug}/${c.path}`, c.status]),
    )
    const paths = mergeFiles(known.files, edits, skill.slug).map((f) => f.path)
    return treeOf([skill], skill.slug, paths, statuses, edits)[0] ?? node
  })
}

export interface SkillTree {
  nodes: FileTreeNode[]
  expanded: readonly string[]
  setExpanded: (ids: readonly string[]) => void
  loading: boolean
  failed: boolean
  reload: () => void
}

export function useSkillTree(on: boolean, current: string | undefined): SkillTree {
  const list = useQuery(
    `shell-skills:${on}`,
    () => (on ? skillsList() : Promise.resolve([] as Skill[])),
    on ? 30_000 : 0,
  )
  const edits = useHeld(heldEdits)
  const [expanded, setExpanded] = useState<readonly string[]>([])
  const [shown, setShown] = useState<string>()
  if (current !== shown) {
    setShown(current)
    if (current) setExpanded([...new Set([...expanded, ...withParents(current)])])
  }
  const [files, setFiles] = useState<FilesBySkill>({})
  const skills = list.data ?? []
  const wanted = skills.filter((s) => expanded.includes(s.slug) && files[s.slug]?.treeHash !== s.treeHash)
  const load = useQuery(`shell-skill-files:${wanted.map((s) => `${s.slug}@${s.treeHash}`).join()}`, () =>
    Promise.all(wanted.map(async (s) => [s.slug, await skillsFiles({ slug: s.slug })] as const)),
  )
  const [taken, setTaken] = useState(load.data)
  if (load.data && load.data !== taken) {
    setTaken(load.data)
    if (load.data.length > 0) setFiles({ ...files, ...Object.fromEntries(load.data) })
  }
  return {
    nodes: skillNodes(skills, files, edits),
    expanded,
    setExpanded,
    loading: list.data === undefined && !list.error,
    failed: (list.error !== undefined && list.data === undefined) || load.error !== undefined,
    reload: () => {
      list.reload()
      load.reload()
    },
  }
}

/** The folders of a file, its skill first. */
export function withParents(id: string): string[] {
  const parts = id.split("/")
  return parts.slice(0, Math.max(1, parts.length - 1)).map((_, i) => parts.slice(0, i + 1).join("/"))
}

import type { CodeProblem, FileTreeNode, OutputLine, RunResult, RunSummary, SkillCommit } from "@popcan/ui"
import type { Commit, File, Skill, SkillRun, TestRun } from "../api/api.gen"

export const SLUG = /^[a-z][a-z0-9-]{0,39}$/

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

function insert(root: FileTreeNode[], prefix: string, parts: string[], dirty: ReadonlySet<string>) {
  const [head, ...rest] = parts
  if (head === undefined) return
  const id = `${prefix}/${head}`
  if (rest.length === 0) {
    root.push({ id, name: head, kind: "file", status: dirty.has(id) ? "modified" : undefined })
    return
  }
  let folder = root.find((n) => n.id === id && n.kind === "folder")
  if (!folder) {
    folder = { id, name: head, kind: "folder", children: [] }
    root.push(folder)
  }
  insert(folder.children as FileTreeNode[], id, rest, dirty)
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
  dirty: ReadonlySet<string>,
): FileTreeNode[] {
  return skills
    .map((s) => {
      const children: FileTreeNode[] = []
      if (s.slug === open) for (const p of paths) insert(children, s.slug, p.split("/"), dirty)
      return { id: s.slug, name: s.slug, kind: "folder" as const, children: sortTree(children) }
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
}

export function runSummary(r: SkillRun, started: (at: number) => string): RunSummary {
  const begun = r.startedAt ?? r.queuedAt
  return {
    id: r.id,
    label: r.function,
    device: r.device ?? "—",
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

export function problemsOf(checkError: string | undefined, tests: TestRun | undefined, file: string): CodeProblem[] {
  const out: CodeProblem[] = []
  if (checkError) out.push({ id: "check", line: 1, severity: "error", message: checkError, file })
  if (tests?.error) out.push({ id: "tests", line: 1, severity: "error", message: tests.error })
  for (const r of tests?.results ?? []) {
    if (!r.ok) out.push({ id: `test:${r.name}`, line: 1, severity: "warning", message: `${r.name}: ${r.error ?? ""}` })
  }
  return out
}

export function commitsOf(list: readonly Commit[], time: (at: number) => string): SkillCommit[] {
  return list.map((c) => ({
    hash: c.hash,
    message: c.message,
    author: c.author,
    authorKind: c.author === "Owner" || c.author === "Popcan" ? "person" : "agent",
    timeText: time(c.at),
  }))
}

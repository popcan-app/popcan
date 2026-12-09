import {
  BottomPanel,
  Button,
  CodeView,
  CommitList,
  Dialog,
  DialogContent,
  EditorTabs,
  Empty,
  Field,
  FileTree,
  GitPanel,
  IconButton,
  Input,
  InspectorGroup,
  KeyValueList,
  KeyValueRow,
  LoadError,
  OutputLog,
  ProblemList,
  RunList,
  SegmentedControl,
  SegmentedControlItem,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  Tag,
  Textarea,
  type BottomPanelTab,
  type GitChange,
} from "@popcan/ui"
import { CircleCheck, FlaskConical, Play, Plus, RotateCcw, ShieldCheck, ShieldOff, Trash2 } from "lucide-react"
import { useState } from "react"
import {
  runsList,
  runsStart,
  skillsApprove,
  skillsCheck,
  skillsDelete,
  skillsDiff,
  skillsFiles,
  skillsHistory,
  skillsList,
  skillsRevert,
  skillsRevoke,
  skillsSave,
  skillsTest,
  type File as SkillFile,
  type Skill,
} from "../api/api.gen"
import { t } from "../i18n"
import { when } from "../lib/format"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import { PageShell } from "../shell/page-shell"
import { commitsOf, outputOf, problemsOf, runSummary, splitId, template, treeOf, validSlug } from "./skills-model"
import { parseParams } from "./tasks-model"
import { kitProps } from "../i18n/kit.gen"

type Side = "info" | "git"

const errText = (err: unknown) => (err instanceof Error && err.message ? err.message : t("app.error"))

function FunctionRows({ skill, onChange }: { skill: Skill; onChange: () => void }) {
  const [error, setError] = useState<string>()
  const act = (p: Promise<unknown>) => {
    setError(undefined)
    p.then(onChange).catch((err: unknown) => setError(errText(err)))
  }
  return (
    <div className="grid min-w-0 gap-2">
      {skill.functions.map((f) => (
        <div key={f.name} className="grid min-w-0 gap-1 rounded-lg bg-surface p-2.5 inset-ring inset-ring-border">
          <div className="flex min-w-0 items-center gap-2">
            <b className="min-w-0 flex-1 truncate font-mono text-sm">{f.name}</b>
            <Tag tone={f.status === "approved" ? "ok" : "warn"}>{t(`skillsp.status.${f.status}`)}</Tag>
          </div>
          {f.why && (
            <p className="text-xs text-muted-foreground" dir="auto">
              {f.why}
            </p>
          )}
          {f.needs.length > 0 && (
            <div className="flex min-w-0 flex-wrap gap-1">
              {f.needs.map((n) => (
                <Tag key={n} tone={f.newNeeds.includes(n) ? "warn" : undefined}>
                  <span className="font-mono">{n}</span>
                </Tag>
              ))}
            </div>
          )}
          {(f.newNeeds.length > 0 || f.newHosts.length > 0) && (
            <p className="text-xs text-warn">
              {t("skillsp.newSinceApproval", {
                needs: f.newNeeds.join(", ") || "—",
                hosts: f.newHosts.join(", ") || "—",
              })}
            </p>
          )}
          <div className="flex min-w-0 flex-wrap gap-1.5">
            {f.status === "approved" ? (
              <Button
                size="sm"
                variant="ghost"
                onClick={() => act(skillsRevoke({ slug: skill.slug }, { function: f.name }))}
              >
                <ShieldOff aria-hidden />
                {t("skillsp.revoke")}
              </Button>
            ) : (
              <Button
                size="sm"
                onClick={() => act(skillsApprove({ slug: skill.slug }, { function: f.name, treeHash: skill.treeHash }))}
              >
                <ShieldCheck aria-hidden />
                {t("skillsp.approve")}
              </Button>
            )}
          </div>
        </div>
      ))}
      {skill.functions.some((f) => f.status === "pending") && skill.functions.length > 1 && (
        <Button onClick={() => act(skillsApprove({ slug: skill.slug }, { treeHash: skill.treeHash }))}>
          <CircleCheck aria-hidden />
          {t("skillsp.approveAll")}
        </Button>
      )}
      {error && (
        <p role="alert" className="text-sm text-danger">
          {error}
        </p>
      )}
    </div>
  )
}

function RunBox({ skill, onStarted }: { skill: Skill; onStarted: () => void }) {
  const [fn, setFn] = useState(skill.functions[0]?.name ?? "")
  const [params, setParams] = useState("{}")
  const [error, setError] = useState<string>()
  const parsed = parseParams(params)
  if (skill.functions.length === 0) return null
  return (
    <div className="grid min-w-0 gap-2">
      <Select value={fn} onValueChange={setFn}>
        <SelectTrigger aria-label={t("skillsp.function")} />
        <SelectContent>
          {skill.functions.map((f) => (
            <SelectItem key={f.name} value={f.name}>
              <span className="font-mono">{f.name}</span>
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <Field label={t("tasks.script.parameters")} error={parsed.ok ? undefined : t("tasks.edit.badParams")}>
        <Textarea
          className="font-mono"
          rows={3}
          maxLength={8000}
          value={params}
          onChange={(e) => setParams(e.target.value)}
        />
      </Field>
      <Button
        variant="primary"
        disabled={!fn || !parsed.ok}
        onClick={() => {
          if (!parsed.ok) return
          setError(undefined)
          runsStart({ slug: skill.slug, fn }, { params: parsed.value ?? {} })
            .then(onStarted)
            .catch((err: unknown) => setError(errText(err)))
        }}
      >
        <Play aria-hidden />
        {t("skillsp.run")}
      </Button>
      {error && (
        <p role="alert" className="text-sm text-danger">
          {error}
        </p>
      )}
    </div>
  )
}

function SkillInfo({ skill, onChange, onRan }: { skill: Skill; onChange: () => void; onRan: () => void }) {
  const [testing, setTesting] = useState(false)
  const [error, setError] = useState<string>()
  const tests = skill.tests
  return (
    <>
      <InspectorGroup>
        <KeyValueList>
          <KeyValueRow label={t("skillsp.name")} value={<span dir="auto">{skill.meta.name}</span>} />
          {skill.meta.version && <KeyValueRow label={t("skillsp.version")} value={skill.meta.version} mono />}
          <KeyValueRow label={t("skillsp.tree")} value={skill.treeHash.slice(0, 10)} mono />
          {skill.meta.hosts.length > 0 && (
            <KeyValueRow label={t("skillsp.hosts")} value={skill.meta.hosts.join(", ")} mono />
          )}
        </KeyValueList>
        {skill.meta.description && (
          <p className="mt-2 text-sm text-muted-foreground" dir="auto">
            {skill.meta.description}
          </p>
        )}
      </InspectorGroup>
      <InspectorGroup title={t("skillsp.functions")}>
        <FunctionRows skill={skill} onChange={onChange} />
      </InspectorGroup>
      <InspectorGroup title={t("skillsp.runTitle")}>
        <RunBox key={skill.treeHash} skill={skill} onStarted={onRan} />
      </InspectorGroup>
      <InspectorGroup title={t("skillsp.tests")}>
        <div className="grid min-w-0 gap-2">
          {tests ? (
            <p className="text-sm">
              {t("skillsp.testsResult", {
                passed: tests.results.filter((r) => r.ok).length,
                total: tests.results.length,
                current: tests.treeHash === skill.treeHash ? "yes" : "no",
              })}
            </p>
          ) : (
            <p className="text-sm text-muted-foreground">{t("skillsp.testsNone")}</p>
          )}
          <Button
            disabled={testing}
            onClick={() => {
              setTesting(true)
              setError(undefined)
              skillsTest({ slug: skill.slug })
                .then(onChange)
                .catch((err: unknown) => setError(errText(err)))
                .finally(() => setTesting(false))
            }}
          >
            <FlaskConical aria-hidden />
            {t("skillsp.runTests")}
          </Button>
          {error && (
            <p role="alert" className="text-sm text-danger">
              {error}
            </p>
          )}
        </div>
      </InspectorGroup>
    </>
  )
}

function GitSide({
  skill,
  changes,
  onCommit,
  committing,
  error,
  onReverted,
}: {
  skill: Skill
  changes: GitChange[]
  onCommit: (message: string) => void
  committing: boolean
  error: string | undefined
  onReverted: () => void
}) {
  const now = useNow(60_000)
  const [message, setMessage] = useState("")
  const [rev, setRev] = useState<string>()
  const [revertError, setRevertError] = useState<string>()
  const history = useQuery(`skills-history:${skill.slug}:${skill.commit}`, () =>
    skillsHistory({ slug: skill.slug, limit: 50 }),
  )
  const diff = useQuery(`skills-diff:${skill.slug}:${rev ?? ""}`, () =>
    rev ? skillsDiff({ slug: skill.slug, rev }) : Promise.resolve([]),
  )
  return (
    <>
      <InspectorGroup>
        <GitPanel
          {...kitProps.gitPanel}
          branch="main"
          changes={changes}
          message={message}
          onMessageChange={setMessage}
          onCommit={() => onCommit(message)}
          onPush={() => {}}
          committing={committing}
          error={error}
        />
      </InspectorGroup>
      <InspectorGroup title={t("skillsp.history")}>
        <CommitList
          {...kitProps.commitList}
          label={t("skillsp.history")}
          commits={commitsOf(history.data ?? [], (at) => when(at, now))}
          onSelect={setRev}
          loading={history.loading && !history.data}
        />
      </InspectorGroup>
      {rev && (
        <InspectorGroup title={t("skillsp.commit", { hash: rev.slice(0, 8) })}>
          <div className="grid min-w-0 gap-2">
            {(diff.data ?? []).map((d) => (
              <details key={d.path} className="min-w-0">
                <summary className="truncate font-mono text-xs">
                  {d.status} {d.path}
                </summary>
                <pre className="max-h-60 overflow-auto rounded-md bg-muted p-2 font-mono text-2xs whitespace-pre">
                  {d.patch}
                </pre>
              </details>
            ))}
            <Button
              onClick={() => {
                setRevertError(undefined)
                skillsRevert({ slug: skill.slug }, { rev })
                  .then(() => {
                    setRev(undefined)
                    onReverted()
                  })
                  .catch((err: unknown) => setRevertError(errText(err)))
              }}
            >
              <RotateCcw aria-hidden />
              {t("skillsp.revert")}
            </Button>
            {revertError && (
              <p role="alert" className="text-sm text-danger">
                {revertError}
              </p>
            )}
          </div>
        </InspectorGroup>
      )}
    </>
  )
}

function NewSkillDialog({
  open,
  onOpenChange,
  taken,
  onCreated,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  taken: string[]
  onCreated: (slug: string) => void
}) {
  const [slug, setSlug] = useState("")
  const [error, setError] = useState<string>()
  const ok = validSlug(slug, taken)
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent {...kitProps.dialogContent} title={t("skillsp.new.title")}>
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            if (!ok) return
            skillsSave({ slug }, { files: template(slug), message: t("skillsp.new.message") })
              .then(() => {
                setSlug("")
                setError(undefined)
                onOpenChange(false)
                onCreated(slug)
              })
              .catch((err: unknown) => setError(errText(err)))
          }}
        >
          <Field label={t("skillsp.new.slug")} description={t("skillsp.new.slugHint")} error={error}>
            <Input
              value={slug}
              maxLength={40}
              autoComplete="off"
              onChange={(e) => setSlug(e.target.value.toLowerCase())}
            />
          </Field>
          <div className="flex justify-end gap-2">
            <Button type="button" variant="ghost" onClick={() => onOpenChange(false)}>
              {t("common.action.cancel")}
            </Button>
            <Button type="submit" variant="primary" disabled={!ok}>
              {t("tasks.new.create")}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}

export default function SkillsPage() {
  const now = useNow(30_000)
  const list = useQuery("skills", () => skillsList(), 30_000)
  const [slug, setSlug] = useState<string>()
  const skills = list.data ?? []
  const skill = skills.find((s) => s.slug === slug) ?? skills[0]
  const files = useQuery(`skills-files:${skill?.slug ?? ""}:${skill?.commit ?? ""}`, () =>
    skill ? skillsFiles({ slug: skill.slug }) : Promise.resolve(undefined),
  )
  const runs = useQuery(
    `skills-runs:${skill?.slug ?? ""}`,
    () => (skill ? runsList({ skill: skill.slug, limit: 30 }) : Promise.resolve([])),
    4000,
  )
  const [expanded, setExpanded] = useState<readonly string[]>([])
  const [tabs, setTabs] = useState<string[]>([])
  const [active, setActive] = useState<string>()
  const [edits, setEdits] = useState<Record<string, string>>({})
  const [side, setSide] = useState<Side>("info")
  const [bottom, setBottom] = useState<BottomPanelTab>("runs")
  const [runId, setRunId] = useState<string>()
  const [checkError, setCheckError] = useState<string>()
  const [saveError, setSaveError] = useState<string>()
  const [saving, setSaving] = useState(false)
  const [newOpen, setNewOpen] = useState(false)

  const base = new Map((files.data?.files ?? []).map((f) => [`${skill?.slug}/${f.path}`, f.content]))
  const dirtyIds = Object.keys(edits).filter((id) => edits[id] !== base.get(id) && splitId(id).slug === skill?.slug)
  const dirty = new Set(dirtyIds)
  const tree = treeOf(
    skills,
    skill?.slug,
    (files.data?.files ?? []).map((f) => f.path),
    dirty,
  )
  const openTabs = tabs.filter((id) => splitId(id).slug === skill?.slug && base.has(id))
  const file =
    active && openTabs.includes(active)
      ? active
      : (openTabs[0] ?? (skill && base.has(`${skill.slug}/index.ts`) ? `${skill.slug}/index.ts` : undefined))
  const source = file ? (edits[file] ?? base.get(file) ?? "") : ""
  const run = (runs.data ?? []).find((r) => r.id === runId) ?? runs.data?.[0]

  const pickSkill = (s: string) => {
    setSlug(s)
    setCheckError(undefined)
    setSaveError(undefined)
    setRunId(undefined)
  }
  const open = (id: string) => {
    const { slug: s, path } = splitId(id)
    if (s !== skill?.slug) pickSkill(s)
    if (!path) {
      setExpanded(expanded.includes(id) ? expanded.filter((x) => x !== id) : [...expanded, id])
      return
    }
    if (!base.has(id)) return
    setActive(id)
    if (!tabs.includes(id)) setTabs([...tabs, id])
  }
  const merged = (): SkillFile[] =>
    (files.data?.files ?? []).map((f) => ({ path: f.path, content: edits[`${skill?.slug}/${f.path}`] ?? f.content }))
  const commit = (message: string) => {
    if (!skill) return
    setSaving(true)
    setSaveError(undefined)
    skillsSave({ slug: skill.slug }, { files: merged(), message: message.trim() || undefined })
      .then(() => {
        const rest = { ...edits }
        for (const id of dirtyIds) delete rest[id]
        setEdits(rest)
        setCheckError(undefined)
        list.reload()
      })
      .catch((err: unknown) => setSaveError(errText(err)))
      .finally(() => setSaving(false))
  }
  const check = () => {
    if (!skill) return
    setCheckError(undefined)
    skillsCheck({ slug: skill.slug }, { files: merged() })
      .then(() => setBottom("problems"))
      .catch((err: unknown) => {
        setCheckError(errText(err))
        setBottom("problems")
      })
  }
  const problems = problemsOf(checkError, skill?.tests, file ?? "")
  const pending = skills.reduce((n, s) => n + s.functions.filter((f) => f.status === "pending").length, 0)

  return (
    <PageShell
      section="skills"
      title={t("skillsp.title")}
      subtitle={t("skillsp.subtitle")}
      inspector={
        skill ? (
          <div className="grid min-w-0 content-start">
            <div className="flex min-h-9.5 min-w-0 items-center gap-2 border-b border-border px-3 py-1.5">
              <SegmentedControl
                aria-label={t("skillsp.inspector")}
                value={side}
                onValueChange={(v) => setSide(v as Side)}
              >
                <SegmentedControlItem value="info">{t("skillsp.side.info")}</SegmentedControlItem>
                <SegmentedControlItem value="git">{t("skillsp.side.git")}</SegmentedControlItem>
              </SegmentedControl>
              <span className="flex-1" />
              <IconButton
                label={t("common.action.delete")}
                size="sm"
                onClick={() => {
                  skillsDelete({ slug: skill.slug })
                    .then(() => {
                      setSlug(undefined)
                      list.reload()
                    })
                    .catch((err: unknown) => setSaveError(errText(err)))
                }}
              >
                <Trash2 aria-hidden />
              </IconButton>
            </div>
            {side === "info" ? (
              <SkillInfo key={skill.slug} skill={skill} onChange={list.reload} onRan={runs.reload} />
            ) : (
              <GitSide
                key={skill.slug}
                skill={skill}
                changes={dirtyIds.map((id) => ({ path: splitId(id).path, status: "modified" }))}
                onCommit={commit}
                committing={saving}
                error={saveError}
                onReverted={() => {
                  setEdits({})
                  list.reload()
                }}
              />
            )}
          </div>
        ) : undefined
      }
      inspectorLabel={t("skillsp.side.info")}
      status={t("skillsp.status", { count: skills.length, pending })}
    >
      <div className="flex h-full min-h-0 min-w-0">
        <nav
          aria-label={t("skillsp.files")}
          className="flex w-60 max-w-[40%] min-w-0 shrink-0 flex-col overflow-y-auto border-e border-border bg-background"
        >
          <div className="sticky top-0 z-10 flex min-h-9.5 min-w-0 items-center gap-1 border-b border-border bg-background px-3 py-1.5">
            <h2 className="min-w-0 flex-1 truncate text-xs font-semibold">{t("skillsp.title")}</h2>
            <IconButton label={t("skillsp.new.title")} size="sm" onClick={() => setNewOpen(true)}>
              <Plus aria-hidden />
            </IconButton>
          </div>
          {list.error && !list.data ? (
            <LoadError {...kitProps.loadError} onRetry={list.reload} />
          ) : (
            <FileTree
              {...kitProps.fileTree}
              label={t("skillsp.files")}
              nodes={tree}
              expanded={skill ? [...new Set([...expanded, skill.slug])] : expanded}
              onExpandedChange={(ids) => {
                setExpanded(ids)
                const opened = ids.find((id) => !expanded.includes(id) && !id.includes("/"))
                if (opened) pickSkill(opened)
              }}
              selectedId={file ?? skill?.slug}
              onSelect={open}
            />
          )}
        </nav>
        <div className="flex min-h-0 min-w-0 flex-1 flex-col">
          {skill && file ? (
            <>
              <EditorTabs
                {...kitProps.editorTabs}
                label={t("skillsp.openFiles")}
                tabs={(openTabs.length ? openTabs : [file]).map((id) => ({
                  id,
                  label: splitId(id).path.split("/").at(-1) ?? id,
                  title: id,
                  dirty: dirty.has(id),
                }))}
                value={file}
                onValueChange={setActive}
                onClose={(id) => setTabs(tabs.filter((x) => x !== id))}
                actions={
                  <div className="flex items-center gap-1.5">
                    <Button size="sm" variant="ghost" onClick={check}>
                      {t("skillsp.check")}
                    </Button>
                    <Button
                      size="sm"
                      variant="primary"
                      disabled={dirtyIds.length === 0 || saving}
                      onClick={() => commit("")}
                    >
                      {t("common.action.save")}
                    </Button>
                  </div>
                }
              />
              <div className="min-w-0 truncate border-b border-border px-3.5 py-1.5 font-mono text-2xs text-muted-foreground">
                {file.split("/").join(" › ")}
              </div>
              {saveError && side === "info" && (
                <p role="alert" className="border-b border-border px-3.5 py-1.5 text-sm text-danger">
                  {saveError}
                </p>
              )}
              <CodeView
                {...kitProps.codeView}
                key={file}
                className="min-h-0 flex-1"
                label={t("skillsp.source", { file })}
                value={source}
                onValueChange={(v) => setEdits({ ...edits, [file]: v })}
                problems={problems.filter((p) => p.file === file)}
                maxLength={512 * 1024}
              />
            </>
          ) : (
            <div className="grid min-h-0 flex-1 place-items-center">
              <Empty
                title={list.loading || files.loading ? t("app.loading") : t("skillsp.empty.title")}
                description={t("skillsp.empty.description")}
              />
            </div>
          )}
          <BottomPanel
            {...kitProps.bottomPanel}
            label={t("skillsp.bottom")}
            value={bottom}
            onValueChange={setBottom}
            className="h-47.5 shrink-0"
            runs={
              <RunList
                {...kitProps.runList}
                label={t("tasks.runs.title")}
                runs={(runs.data ?? []).map((r) => runSummary(r, (at) => when(at, now)))}
                onOpen={(id) => {
                  setRunId(id)
                  setBottom("output")
                }}
                empty={t("tasks.runs.none")}
              />
            }
            output={
              <OutputLog
                {...kitProps.outputLog}
                label={t("skillsp.output")}
                lines={outputOf(run)}
                live={run?.status === "running"}
                empty={t("skillsp.noOutput")}
              />
            }
            problems={
              <ProblemList
                {...kitProps.problemList}
                label={t("skillsp.problems")}
                problems={problems}
                empty={t("skillsp.noProblems")}
              />
            }
            problemCount={problems.length}
          />
        </div>
      </div>
      <NewSkillDialog
        open={newOpen}
        onOpenChange={setNewOpen}
        taken={skills.map((s) => s.slug)}
        onCreated={(s) => {
          list.reload()
          pickSkill(s)
        }}
      />
    </PageShell>
  )
}

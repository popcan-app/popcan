import {
  BottomPanel,
  Button,
  Callout,
  CodeEditor,
  DevelopFrame,
  DevelopSide,
  EditorTabs,
  Empty,
  InlineConfirm,
  LoadError,
  OutputLog,
  ProblemList,
  problemsToDiagnostics,
  RunList,
  type BottomPanelTab,
  type CodeProblem,
  type DevelopPart,
} from "@popcan/ui"
import { ListChecks, ListTree, Pencil, ScanEye, TriangleAlert, Undo2 } from "lucide-react"
import { useEffect, useMemo, useState } from "react"
import {
  runsList,
  skillsCheck,
  skillsFiles,
  skillsReview,
  skillsSave,
  skillsStatus,
  type File as SkillFile,
  type SkillReview,
  type SkillRun,
} from "../api/api.gen"
import { ApiError } from "../api/request"
import { t } from "../i18n"
import { kit, kitProps } from "../i18n/kit.gen"
import { when } from "../lib/format"
import { useHeld } from "../lib/held"
import { Loaded } from "../lib/loaded"
import { arrangement, PANEL_HEIGHT, SIDE_WIDTH } from "../lib/prefs"
import { Dock } from "../lib/page-parts"
import { navigate } from "../lib/router"
import { useNarrow } from "../lib/use-narrow"
import { useNow } from "../lib/use-now"
import { useQuery, type Query } from "../lib/use-query"
import type { RouteProps } from "../routes"
import { PageShell } from "../shell/page-shell"
import { useShellStatus } from "../shell/status"
import { WatchRun } from "../shell/watch-run"
import { RepairButton, RunTraceSheet } from "./automation"
import { asksForNew } from "./skills-address"
import {
  afterClose,
  afterFailedSave,
  afterSave,
  changesOf,
  conflictsOf,
  dropEdit,
  editFile,
  editorText,
  filePath,
  fileRoute,
  keepMine,
  languageOf,
  MAX_FILE,
  mergeFiles,
  openFiles,
  outputOf,
  problemsIn,
  problemsOf,
  reviewFailed,
  reviewKey,
  shownRun,
  runSummary,
  shownSkill,
  skillError,
  skillPath,
  skillRoute,
  splitId,
  watchedRun,
  workOf,
  type Checked,
  type Edits,
} from "./skills-model"
import { SkillPhone, useWide } from "./skills-phone"
import { ReviewPane } from "./skills-review"
import { RunButton } from "./skills-run"
import { GitSide, SkillInfo, SkillNotices } from "./skills-side"
import {
  arrange,
  forgetSkill,
  heldActive,
  heldArrangement,
  heldEdits,
  heldMessages,
  heldOpened,
  heldTabs,
  keepFiles,
  noFiles,
  skillsChanged,
  useSkills,
  useSnap,
} from "./skills-store"
import { NewSkillDialog } from "./skills-new"

const warnIcon = <TriangleAlert />

function SkillEditor({
  file,
  source,
  problems,
  narrow,
  reads,
  onChange,
  onSave,
}: {
  file: string
  source: string
  problems: CodeProblem[]
  narrow: boolean
  reads: boolean
  onChange: (text: string) => void
  onSave: (text: string) => void
}) {
  const diagnostics = useMemo(() => {
    const here = problems.filter((p) => p.file === file)
    return problemsToDiagnostics(source, here)
  }, [source, problems, file])
  return (
    <CodeEditor
      {...kitProps.codeEditor}
      className="min-h-0 flex-1"
      ariaLabel={t("skillsp.source", { file })}
      language={languageOf(file)}
      wrap={narrow || undefined}
      readOnly={reads}
      value={source}
      onChange={onChange}
      onSave={onSave}
      diagnostics={diagnostics}
      maxLength={MAX_FILE}
    />
  )
}

/** What stands in for an open file: loading and a failure come before the words for an empty place. */
export function NoFile({ list, files }: { list: Query<unknown>; files: Query<unknown> }) {
  const failed = [list, files].find((q) => q.error && !q.data)
  if (failed) return <LoadError {...kitProps.loadError} onRetry={failed.reload} />
  if (list.loading || files.loading) return <Empty title={t("app.loading")} />
  return <Empty title={t("skillsp.empty.title")} description={t("skillsp.empty.description")} />
}

const setEdits = heldEdits.change

export default function SkillsPage({ match }: RouteProps) {
  const now = useNow(30_000)
  const list = useSkills()
  const rest = match.params["*"]
  const slug = skillRoute(rest)
  const wanted = fileRoute(rest)
  const skills = list.data ?? []
  const skill = shownSkill(skills, slug)
  const here = skill?.slug ?? ""
  const { asked: files, snap } = useSnap(skill)
  const waiting = reviewKey(skill)
  const reviewQuery = useQuery(`skills-review:${waiting}`, () =>
    skill && waiting ? skillsReview({ slug: skill.slug }) : Promise.resolve(undefined),
  )
  const review = waiting ? reviewQuery.data : undefined
  const retryReview = reviewFailed(waiting, reviewQuery) ? reviewQuery.reload : undefined
  const remote = useQuery("skills-status", () => skillsStatus(), 30_000)
  const runs = useQuery(
    `skills-runs:${here}`,
    () => (skill ? runsList({ skill: skill.slug, limit: 30 }) : Promise.resolve([])),
    4000,
  )
  const edits = useHeld(heldEdits)
  const messages = useHeld(heldMessages)
  const heldOpen = useHeld(heldTabs)
  const active = useHeld(heldActive)
  const { side, bottom, panelOpen, panelHeight, sideWidth } = {
    ...arrangement(useShellStatus().data?.prefs),
    ...useHeld(heldArrangement),
  }
  const wide = useWide()
  const narrow = useNarrow()
  const [editing, setEditing] = useState(false)
  const [part, setPart] = useState<DevelopPart>("editor")
  const [checks, setChecks] = useState<Readonly<Record<string, Checked>>>({})
  const [errors, setErrors] = useState<Readonly<Record<string, string | undefined>>>({})
  const [saving, setSaving] = useState<string>()
  const [reviewing, setReviewing] = useState<SkillReview>()
  const [runId, setRunId] = useState<string>()
  const [started, setStarted] = useState<SkillRun>()
  const [tracing, setTracing] = useState<string>()

  const asked = `${rest ?? ""}#${useHeld(heldOpened)}`
  const [seen, setSeen] = useState(asked)
  if (seen !== asked) {
    setSeen(asked)
    if (wanted) {
      setReviewing(undefined)
      setPart("editor")
    }
  }

  const savedFiles = snap?.files ?? noFiles
  const { base, current, changes, conflicts, statuses } = useMemo(
    () => workOf(here, savedFiles, edits),
    [here, savedFiles, edits],
  )
  const problems = useMemo(() => problemsOf(skill, checks[here], current), [skill, checks, here, current])
  const { file, tabs } = openFiles(here, snap ? current : [], heldOpen, wanted, active[here])
  const kept = wanted !== undefined && wanted === file ? wanted : undefined
  useEffect(() => {
    if (!kept) return
    heldTabs.change((ids) => (ids.includes(kept) ? ids : [...ids, kept]))
    heldActive.change((all) => ({ ...all, [splitId(kept).slug]: kept }))
  }, [kept])

  const source = file ? editorText(edits[file]?.text ?? base.get(file) ?? "") : ""
  const saveError = errors[here]
  const conflict = file && conflicts.includes(splitId(file).path) ? splitId(file).path : conflicts[0]
  const shownReview = reviewing && reviewing.slug === here ? reviewing : undefined
  const allRuns = runs.data ?? []
  const run = shownRun(allRuns, here, runId, started)
  const sideShown = wide || part === "side"

  const open = (id: string) => {
    if (!base.has(id) && !statuses.has(id)) return
    heldOpened.change((n) => n + 1)
    navigate(filePath(id))
  }
  const close = (id: string) => {
    const next = afterClose(tabs, id)
    heldTabs.change((ids) => ids.filter((x) => x !== id))
    if (id !== file) return
    heldActive.change((all) => ({ ...all, [here]: next ?? "" }))
    navigate(next ? filePath(next) : skillPath(here), true)
  }
  const showPanel = (tab: BottomPanelTab) => {
    arrange({ bottom: tab, panelOpen: true })
    setPart("panel")
  }
  const reread = () => {
    skillsChanged()
    remote.reload()
  }
  const startReview = () => {
    if (!review || review.files.length === 0) return
    setPart("editor")
    setReviewing(review)
  }
  const setError = (at: string, error: string | undefined) => setErrors((e) => ({ ...e, [at]: error }))
  const refused = (at: string, sent: readonly SkillFile[], err: unknown) => {
    const found = err instanceof ApiError ? problemsIn(err.body) : undefined
    if (found) {
      setChecks((c) => ({ ...c, [at]: { files: sent, problems: found } }))
      showPanel("problems")
    }
    setError(at, skillError(err))
  }
  const commit = (all: Edits) => {
    if (!skill || !snap || saving !== undefined) return
    const at = skill.slug
    if (changesOf(all, at, snap.files).length === 0 || conflictsOf(all, at, snap.files).length > 0) return
    const sent = mergeFiles(snap.files, all, at)
    const message = messages[at] ?? ""
    const save = async () => {
      const server = await skillsFiles({ slug: at })
      if (server.treeHash !== snap.treeHash) {
        keepFiles(at, server)
        setEdits((e) => afterFailedSave(e, at, server.files))
        setError(at, t("skillsp.conflict.moved"))
        return
      }
      const done = await skillsSave({ slug: at }, { files: sent, message: message.trim() || undefined })
      keepFiles(at, { treeHash: done.treeHash, files: sent })
      setEdits((e) => afterSave(e, at, sent))
      heldMessages.change((m) => (m[at] === message ? { ...m, [at]: "" } : m))
    }
    setSaving(at)
    setError(at, undefined)
    save()
      .catch((err: unknown) => {
        setEdits((e) => afterFailedSave(e, at, snap.files))
        refused(at, sent, err)
      })
      .finally(() => {
        setSaving(undefined)
        reread()
      })
  }
  const check = () => {
    if (!skill || !snap) return
    const at = skill.slug
    const sent = [...current]
    setError(at, undefined)
    skillsCheck({ slug: at }, { files: sent })
      .then((out) => {
        setChecks((c) => ({ ...c, [at]: { files: sent, problems: out.problems } }))
        showPanel("problems")
      })
      .catch((err: unknown) => refused(at, sent, err))
  }

  const runButton = skill && (
    <RunButton
      key={skill.slug}
      skill={skill}
      unsaved={changes.length > 0}
      onStarted={(next) => {
        setStarted(next)
        setRunId(next.id)
        showPanel("output")
        runs.reload()
      }}
    />
  )
  const discard = file && statuses.has(file) && !shownReview && (
    <InlineConfirm
      {...kitProps.inlineConfirm}
      key={file}
      label={t("skillsp.discard.label")}
      question={t("skillsp.discard.question")}
      confirmLabel={t("skillsp.discard.confirm")}
      icon={<Undo2 aria-hidden />}
      disabled={saving === here}
      onConfirm={() => setEdits((e) => dropEdit(e, file))}
    />
  )
  const saveButton = (
    <Button
      size={narrow ? undefined : "sm"}
      variant={narrow ? "neutral" : undefined}
      loading={saving === here}
      disabled={changes.length === 0 || conflicts.length > 0 || saving !== undefined}
      onClick={() => {
        commit(edits)
        setEditing(false)
      }}
    >
      {t("common.action.save")}
    </Button>
  )
  const reads = narrow && !editing && !(file && statuses.has(file))
  const dock =
    !narrow || shownReview ? null : reads ? (
      runButton && <Dock>{runButton}</Dock>
    ) : (
      <Dock>
        {discard || <Button onClick={() => setEditing(false)}>{t("common.action.cancel")}</Button>}
        {saveButton}
      </Dock>
    )

  const editor =
    skill && file ? (
      <>
        {(!narrow || tabs.length > 1) && (
          <EditorTabs
            {...kitProps.editorTabs}
            label={t("skillsp.openFiles")}
            tabs={tabs.map((id) => ({
              id,
              label: splitId(id).path.split("/").at(-1) ?? id,
              title: id,
              dirty: statuses.has(id),
            }))}
            value={file}
            onValueChange={open}
            onClose={close}
            actions={narrow ? undefined : runButton}
          />
        )}
        {!narrow && (
          <div className="flex min-h-9 min-w-0 flex-wrap items-center gap-x-2 gap-y-1 border-b border-border px-3.5 py-1">
            <span className="min-w-24 flex-1 truncate font-mono text-2xs text-muted-foreground" title={file}>
              {file.split("/").join(" › ")}
            </span>
            {discard}
            <Button size="sm" variant="ghost" onClick={check}>
              {t("skillsp.check")}
            </Button>
            {saveButton}
          </div>
        )}
        <SkillNotices key={`notices:${skill.slug}`} skill={skill} onChange={reread} />
        {saveError && !(sideShown && side === "changes") && (
          <p role="alert" className="border-b border-border px-3.5 py-1.5 text-sm text-danger">
            {saveError}
          </p>
        )}
        {conflict && !shownReview && (
          <Callout
            className="m-2 shrink-0"
            tone="warn"
            icon={warnIcon}
            title={t("skillsp.conflict.title", { file: conflict })}
            actions={
              <>
                <Button
                  size="sm"
                  onClick={() => setEdits((e) => keepMine(e, `${here}/${conflict}`, base.get(`${here}/${conflict}`)))}
                >
                  {t("skillsp.conflict.mine")}
                </Button>
                <Button size="sm" onClick={() => setEdits((e) => dropEdit(e, `${here}/${conflict}`))}>
                  {t("skillsp.conflict.saved")}
                </Button>
              </>
            }
          >
            {t("skillsp.conflict.description")}
          </Callout>
        )}
        {files.error && !files.data && (
          <LoadError {...kitProps.loadError} className="m-2 shrink-0" onRetry={files.reload} />
        )}
        {retryReview && (
          <LoadError
            {...kitProps.loadError}
            className="m-2 shrink-0"
            title={t("skillsp.review.failed")}
            onRetry={retryReview}
          />
        )}
        {review && review.files.length > 0 && !shownReview && (
          <div className="flex min-w-0 flex-wrap items-center gap-2 border-b border-border px-3.5 py-1.5">
            <p className="min-w-0 flex-1 text-sm">{t("skillsp.review.offer")}</p>
            <Button size="sm" onClick={startReview}>
              <ScanEye aria-hidden />
              {t("skillsp.review.open")}
            </Button>
          </div>
        )}
        {shownReview ? (
          <ReviewPane
            key={`${here}:${shownReview.reviewHash}`}
            skill={skill}
            review={shownReview}
            latest={review}
            onLatest={(next) => setReviewing(next.files.length > 0 ? next : undefined)}
            onOpenFile={(path) => open(`${here}/${path}`)}
            onClose={() => setReviewing(undefined)}
            onDone={() => {
              setReviewing(undefined)
              reread()
            }}
            onStale={() => {
              skillsChanged()
              reviewQuery.reload()
            }}
          />
        ) : (
          <SkillEditor
            key={file}
            file={file}
            source={source}
            problems={problems}
            narrow={narrow}
            reads={reads}
            onChange={(v) => {
              if (saveError) setError(here, undefined)
              setEdits((e) => editFile(e, file, v, base.get(file), saving === here))
            }}
            onSave={(v) => {
              const next = editFile(edits, file, v, base.get(file), saving === here)
              setEdits(() => next)
              commit(next)
            }}
          />
        )}
        {dock}
      </>
    ) : (
      <>
        {skill && <SkillNotices key={`notices:${skill.slug}`} skill={skill} onChange={reread} />}
        <div className="grid min-h-0 flex-1 place-items-center">
          <NoFile list={list} files={files} />
        </div>
      </>
    )

  const panel = (
    <BottomPanel
      {...kitProps.bottomPanel}
      label={t("skillsp.bottom")}
      value={bottom}
      onValueChange={(tab) => arrange({ bottom: tab })}
      open={panelOpen}
      onOpenChange={(next) => arrange({ panelOpen: next })}
      actions={
        run && bottom === "output" && panelOpen ? (
          <div className="flex min-w-0 items-center gap-1.5">
            <WatchRun id={run.id} />
            <RepairButton key={run.id} run={run} onStarted={runs.reload} />
            {run.work && (
              <Button size="sm" variant="ghost" onClick={() => setTracing(run.id)}>
                <ListTree aria-hidden />
                {t("skillsp.trace.open")}
              </Button>
            )}
          </div>
        ) : undefined
      }
      runs={
        <Loaded q={runs}>
          {(all) => (
            <RunList
              {...kitProps.runList}
              headers={{ ...kit.runList.headers, device: t("tasks.run.startedBy") }}
              resultLabels={kit.runResultPill.resultLabels}
              label={t("tasks.runs.title")}
              runs={all.map((r) => runSummary(r, (at) => when(at, now)))}
              onOpen={(id) => {
                setRunId(id)
                showPanel("output")
              }}
              empty={t("tasks.runs.none")}
            />
          )}
        </Loaded>
      }
      output={
        <Loaded q={runs}>
          {() => (
            <OutputLog
              {...kitProps.outputLog}
              label={t("skillsp.output")}
              lines={outputOf(run)}
              live={run?.status === "running"}
              empty={t("skillsp.noOutput")}
            />
          )}
        </Loaded>
      }
      problems={
        <ProblemList
          {...kitProps.problemList}
          label={t("skillsp.problems")}
          severityLabels={kit.problemList.severityLabels}
          problems={problems}
          onSelect={(p) => p.file && open(p.file)}
          empty={t("skillsp.noProblems")}
        />
      }
      problemCount={problems.length}
    />
  )

  const besideCode = (
    <DevelopSide
      label={t("skillsp.side.label")}
      value={side}
      onValueChange={(next) => {
        if (next === "phone" || next === "changes" || next === "skill") arrange({ side: next })
      }}
      tabs={[
        {
          id: "phone",
          label: t("skillsp.side.phone"),
          content: sideShown ? <SkillPhone display={watchedRun(allRuns)?.display ?? 0} /> : null,
        },
        {
          id: "changes",
          label: t("skillsp.side.changes"),
          count: changes.length,
          countLabel: t("skillsp.side.changesCount", { count: changes.length }),
          content: skill ? (
            <GitSide
              key={skill.slug}
              skill={skill}
              changes={changes}
              message={messages[skill.slug] ?? ""}
              onMessageChange={(m) => heldMessages.change((all) => ({ ...all, [skill.slug]: m }))}
              onCommit={() => commit(edits)}
              committing={saving === skill.slug}
              blocked={conflicts.length > 0}
              error={conflict ? t("skillsp.conflict.title", { file: conflict }) : saveError}
              onOpenChange={(path) => open(`${skill.slug}/${path}`)}
              remote={remote}
              onRemoteChanged={remote.reload}
              onReverted={reread}
            />
          ) : null,
        },
        {
          id: "skill",
          label: t("skillsp.side.info"),
          content: skill ? (
            <SkillInfo
              key={skill.slug}
              skill={skill}
              runs={runs}
              review={review}
              onReview={startReview}
              onRetryReview={retryReview}
              onChange={() => {
                skillsChanged()
                reviewQuery.reload()
              }}
              onRan={runs.reload}
              saving={saving === skill.slug}
              onDeleted={() => {
                forgetSkill(skill.slug)
                navigate(skillPath(undefined))
                reread()
              }}
            />
          ) : null,
        },
      ]}
    />
  )

  return (
    <PageShell
      section="skills"
      title={narrow && file ? (splitId(file).path.split("/").at(-1) ?? file) : t("skillsp.title")}
      menu={
        narrow && file
          ? [
              {
                id: "edit",
                label: t("skillsp.edit"),
                icon: <Pencil aria-hidden />,
                disabled: !reads,
                onSelect: () => {
                  setPart("editor")
                  setEditing(true)
                },
              },
              { id: "check", label: t("skillsp.check"), icon: <ListChecks aria-hidden />, onSelect: check },
            ]
          : undefined
      }
    >
      <DevelopFrame
        {...kitProps.developFrame}
        part={part}
        onPartChange={setPart}
        panelOpen={panelOpen}
        onPanelOpenChange={(next) => arrange({ panelOpen: next })}
        panelSize={{
          value: panelHeight,
          onValueChange: (next) => arrange({ panelHeight: next }),
          resetValue: PANEL_HEIGHT,
        }}
        sideSize={{
          value: sideWidth,
          onValueChange: (next) => arrange({ sideWidth: next }),
          resetValue: SIDE_WIDTH,
        }}
        editor={editor}
        panel={panel}
        side={besideCode}
      />
      <NewSkillDialog
        open={asksForNew(match.query)}
        onOpenChange={(next) => {
          if (!next) navigate(skillPath(slug), true)
        }}
        taken={skills.map((s) => s.slug)}
        onCreated={(created) => {
          reread()
          navigate(skillPath(created, "index.ts"))
        }}
      />
      {run?.work && tracing === run.id && (
        <RunTraceSheet run={run} work={run.work} onClose={() => setTracing(undefined)} />
      )}
    </PageShell>
  )
}

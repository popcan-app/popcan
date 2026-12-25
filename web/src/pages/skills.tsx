import {
  AlertDialog,
  AlertDialogContent,
  BottomPanel,
  Button,
  Callout,
  CodeEditor,
  CommitList,
  Dialog,
  DialogContent,
  EditorTabs,
  Empty,
  Field,
  FileTree,
  GitPanel,
  IconButton,
  InlineConfirm,
  Input,
  InspectorGroup,
  KeyValueList,
  KeyValueRow,
  LoadError,
  OutputLog,
  PhoneLayout,
  ProblemList,
  problemsToDiagnostics,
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
  type CodeProblem,
  type GitChange,
} from "@popcan/ui"
import {
  FlaskConical,
  FolderPlus,
  ListTree,
  Play,
  Plus,
  RotateCcw,
  ScanEye,
  Settings2,
  ShieldOff,
  Trash2,
  TriangleAlert,
  Undo2,
} from "lucide-react"
import { useMemo, useState } from "react"
import {
  runsList,
  runsStart,
  skillsCheck,
  skillsDelete,
  skillsEditingEnd,
  skillsEditingTake,
  skillsDiff,
  skillsFiles,
  skillsHistory,
  skillsList,
  skillsPush,
  skillsRevert,
  skillsReview,
  skillsResume,
  skillsRevoke,
  viewsConfig,
  viewsList,
  skillsSave,
  skillsStatus,
  skillsTest,
  skillsVariantChoose,
  skillsVariants,
  type File as SkillFile,
  type FilesOut,
  type Footprint,
  type RemoteStatus,
  type RenderedView,
  type Skill,
  type SkillReview,
  type SkillRun,
} from "../api/api.gen"
import { ApiError } from "../api/request"
import { t, tOr } from "../i18n"
import { useAct } from "../lib/act"
import { when } from "../lib/format"
import { useHeld } from "../lib/held"
import { Loaded } from "../lib/loaded"
import { navigate } from "../lib/router"
import { useNow } from "../lib/use-now"
import { useQuery, type Query } from "../lib/use-query"
import { ViewSettingsDialog } from "../lib/view-settings-dialog"
import type { RouteProps } from "../routes"
import { useAskedRun, withAskedRun } from "../shell/asked-run"
import { RUN_QUERY } from "../shell/tasks"
import { WatchRun } from "../shell/watch-run"
import { PageShell } from "../shell/page-shell"
import { asksForNew, skillFileOf } from "./skills-address"
import { heldEdits } from "./skills-edits"
import { kit, kitProps } from "../i18n/kit.gen"
import { VariantsView } from "../cards/variants"
import { readVariantSet } from "../cards/variants-model"
import { PatchView, RepairButton, RunTraceSheet, SkillHealth } from "./automation"
import { SkillArtifacts } from "./skills-artifacts"
import {
  afterFailedSave,
  afterSave,
  capMessage,
  changesOf,
  commitsOf,
  conflictsOf,
  dropEdit,
  dropSkill,
  editFile,
  editorText,
  foldersOf,
  footprintLines,
  keepMine,
  languageOf,
  MAX_FILE,
  mergeFiles,
  newFileError,
  newFilePath,
  outputOf,
  problemsIn,
  problemsOf,
  remoteError,
  reviewError,
  reviewFailed,
  editingNotice,
  kindLabel,
  stateNotice,
  reviewKey,
  runSummary,
  skillError,
  splitId,
  starterOf,
  template,
  treeOf,
  validSlug,
  type Checked,
  type Edits,
  skillPath,
  skillRoute,
} from "./skills-model"
import { RemoteDialog } from "./skills-remote"
import { ReviewPane } from "./skills-review"
import { SkillSources } from "./skills-sources"
import { parseParams } from "./tasks-model"

type Side = "info" | "art" | "git"

const noFiles: readonly SkillFile[] = []
const warnIcon = <TriangleAlert />

function ViewState({ view }: { view: RenderedView | undefined }) {
  const now = useNow(60_000)
  return (
    <>
      <p className="text-xs text-muted-foreground">
        {view?.renderedAt ? t("skillsp.view.drawnAt", { time: when(view.renderedAt, now) }) : t("skillsp.view.never")}
      </p>
      {view?.error && (
        <p className="text-xs text-warn [overflow-wrap:anywhere]" dir="auto">
          {t("skillsp.view.error", { reason: view.error })}
        </p>
      )}
      {view?.advice?.map((a) => (
        <p key={a.function} className="text-xs text-muted-foreground [overflow-wrap:anywhere]">
          {t("skillsp.view.advice", { function: a.function, needs: a.needs.join(", ") })}
        </p>
      ))}
    </>
  )
}

function FunctionRows({
  skill,
  review,
  onReview,
  onRetryReview,
  onChange,
}: {
  skill: Skill
  review: SkillReview | undefined
  onReview: () => void
  onRetryReview: (() => void) | undefined
  onChange: () => void
}) {
  const [error, setError] = useState<string>()
  const pending = skill.functions.some((f) => f.status === "pending")
  const hasViews = skill.functions.some((f) => f.view)
  const drawn = useQuery(
    `skill-views:${skill.slug}:${hasViews}`,
    () => (hasViews ? viewsList({ skill: skill.slug }) : Promise.resolve([])),
    15_000,
  )
  const settings = useQuery(`skill-view-settings:${skill.slug}:${hasViews}`, () =>
    hasViews ? viewsConfig({ skill: skill.slug }) : Promise.resolve(undefined),
  )
  const [editing, setEditing] = useState(false)
  const act = (p: Promise<unknown>) => {
    setError(undefined)
    p.catch((err: unknown) => setError(reviewError(err))).finally(onChange)
  }
  return (
    <div className="grid min-w-0 gap-2">
      {skill.functions.map((f) => (
        <div key={f.name} className="grid min-w-0 gap-1 rounded-lg bg-surface p-2.5 inset-ring inset-ring-border">
          <div className="flex min-w-0 items-center gap-2">
            <b className="min-w-0 flex-1 truncate font-mono text-sm">{f.name}</b>
            {f.view && <Tag>{t(`skillsp.view.${f.view.kind}`)}</Tag>}
            <Tag tone={f.status === "approved" ? "ok" : "warn"}>{t(`skillsp.status.${f.status}`)}</Tag>
          </div>
          {f.why && (
            <p className="text-xs text-muted-foreground" dir="auto">
              {f.why}
            </p>
          )}
          {f.view && drawn.data && <ViewState view={drawn.data.find((v) => v.name === f.name)} />}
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
          {f.status === "approved" && (
            <div className="flex min-w-0 flex-wrap gap-1.5">
              <Button
                size="sm"
                variant="ghost"
                onClick={() => act(skillsRevoke({ slug: skill.slug }, { function: f.name }))}
              >
                <ShieldOff aria-hidden />
                {t("skillsp.revoke")}
              </Button>
            </div>
          )}
        </div>
      ))}
      {(settings.data?.fields.length ?? 0) > 0 && (
        <Button size="sm" variant="flat" className="justify-self-start" onClick={() => setEditing(true)}>
          <Settings2 aria-hidden />
          {t("views.settings.open")}
        </Button>
      )}
      <ViewSettingsDialog
        skill={editing ? skill.slug : undefined}
        name={skill.slug}
        onClose={() => setEditing(false)}
        onSaved={() => {
          drawn.reload()
          settings.reload()
        }}
      />
      {pending && (
        <Button variant="primary" disabled={!review && !onRetryReview} onClick={onRetryReview ?? onReview}>
          {onRetryReview ? <RotateCcw aria-hidden /> : <ScanEye aria-hidden />}
          {t(onRetryReview ? "skillsp.review.retry" : "skillsp.review.open")}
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
  const runnable = skill.functions.filter((f) => !f.view)
  const [fn, setFn] = useState(runnable[0]?.name ?? "")
  const [params, setParams] = useState("{}")
  const { busy, error, act } = useAct(onStarted)
  const parsed = parseParams(params)
  if (runnable.length === 0) return null
  return (
    <div className="grid min-w-0 gap-2">
      <Select value={fn} onValueChange={setFn}>
        <SelectTrigger aria-label={t("skillsp.function")} />
        <SelectContent>
          {runnable.map((f) => (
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
        loading={busy !== undefined}
        disabled={!fn || !parsed.ok || busy !== undefined}
        onClick={() => {
          if (!parsed.ok) return
          const value = parsed.value ?? {}
          act("run", () =>
            runsStart({ slug: skill.slug, fn }, { params: value }).catch((err: unknown) => {
              throw new Error(skillError(err), { cause: err })
            }),
          )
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

function SkillInfo({
  skill,
  runs,
  review,
  onReview,
  onRetryReview,
  onChange,
  onRan,
}: {
  skill: Skill
  runs: readonly SkillRun[]
  review: SkillReview | undefined
  onReview: () => void
  onRetryReview: (() => void) | undefined
  onChange: () => void
  onRan: () => void
}) {
  const [testing, setTesting] = useState(false)
  const [error, setError] = useState<string>()
  const tests = skill.tests
  const notice = stateNotice(skill)
  const [resuming, setResuming] = useState(false)
  const editing = editingNotice(skill)
  const [leasing, setLeasing] = useState(false)
  return (
    <>
      {notice && (
        <Callout
          className="m-2"
          tone="warn"
          icon={warnIcon}
          title={notice}
          actions={
            skill.state === "held" ? (
              <Button
                size="sm"
                disabled={resuming}
                onClick={() => {
                  setResuming(true)
                  setError(undefined)
                  skillsResume({ slug: skill.slug })
                    .then(onChange, (err: unknown) => setError(skillError(err)))
                    .finally(() => setResuming(false))
                }}
              >
                {t("skillsp.resume")}
              </Button>
            ) : undefined
          }
        />
      )}
      {editing && (
        <Callout
          className="m-2"
          tone="info"
          title={editing.title}
          actions={
            <Button
              size="sm"
              disabled={leasing}
              onClick={() => {
                setLeasing(true)
                setError(undefined)
                const act = editing.action === "take" ? skillsEditingTake : skillsEditingEnd
                act({ slug: skill.slug })
                  .then(onChange, (err: unknown) => setError(skillError(err)))
                  .finally(() => setLeasing(false))
              }}
            >
              {t(editing.action === "take" ? "skillsp.editing.take" : "skillsp.editing.end")}
            </Button>
          }
        />
      )}
      <InspectorGroup>
        <KeyValueList>
          <KeyValueRow label={t("skillsp.kind.label")} value={kindLabel(skill)} />
          <KeyValueRow label={t("skillsp.name")} value={<span dir="auto">{skill.meta.name}</span>} />
          {skill.app && <KeyValueRow label={t("skillsp.app")} value={skill.app} mono />}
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
        <FunctionRows
          skill={skill}
          review={review}
          onReview={onReview}
          onRetryReview={onRetryReview}
          onChange={onChange}
        />
      </InspectorGroup>
      {skill.functions.some((f) => f.source) && <SkillSources skill={skill} onRan={onRan} />}
      <SkillHealth slug={skill.slug} runs={runs} />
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
                .catch((err: unknown) => setError(skillError(err)))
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
  message,
  onMessageChange,
  onCommit,
  committing,
  blocked,
  error,
  onOpenChange,
  status,
  onRemoteChanged,
  onReverted,
}: {
  skill: Skill
  changes: GitChange[]
  message: string
  onMessageChange: (message: string) => void
  onCommit: () => void
  committing: boolean
  blocked: boolean
  error: string | undefined
  onOpenChange: (path: string) => void
  status: RemoteStatus | undefined
  onRemoteChanged: () => void
  onReverted: () => void
}) {
  const now = useNow(60_000)
  const [rev, setRev] = useState<string>()
  const [revertError, setRevertError] = useState<string>()
  const [remoteOpen, setRemoteOpen] = useState(false)
  const [pushing, setPushing] = useState(false)
  const [pushError, setPushError] = useState<string>()
  const history = useQuery(`skills-history:${skill.slug}:${skill.commit}`, () =>
    skillsHistory({ slug: skill.slug, limit: 50 }),
  )
  const diff = useQuery(`skills-diff:${skill.slug}:${rev ?? ""}`, () =>
    rev ? skillsDiff({ slug: skill.slug, rev }) : Promise.resolve([]),
  )
  const remoteChanged = () => {
    setPushError(undefined)
    history.reload()
    onRemoteChanged()
  }
  const push = () => {
    if (!status?.configured) {
      setRemoteOpen(true)
      return
    }
    setPushing(true)
    setPushError(undefined)
    skillsPush()
      .then(remoteChanged)
      .catch((err: unknown) => {
        setPushError(remoteError(err))
        onRemoteChanged()
      })
      .finally(() => setPushing(false))
  }
  const lastError = status?.lastError
    ? tOr(`skillsp.remote.error.${status.lastError}`, t("skillsp.remote.error.unknown"))
    : undefined
  return (
    <>
      <InspectorGroup>
        <GitPanel
          {...kitProps.gitPanel}
          statusLabels={kit.gitStatusMark.statusLabels}
          branch={status?.branch || "main"}
          ahead={status?.ahead ?? 0}
          changes={changes}
          message={message}
          onMessageChange={(m) => onMessageChange(capMessage(m))}
          onCommit={() => !blocked && onCommit()}
          onPush={push}
          onOpenChange={onOpenChange}
          committing={committing}
          pushing={pushing}
          error={error ?? pushError ?? lastError}
        />
        <div className="mt-2.5 flex min-w-0 flex-wrap items-center gap-2">
          <p className="min-w-0 flex-1 text-xs text-muted-foreground">
            {status?.configured
              ? status.lastPushedAt
                ? t("skillsp.remote.pushed", { time: when(status.lastPushedAt, now) })
                : t("skillsp.remote.notPushed")
              : t("skillsp.remote.none")}
          </p>
          <Button size="sm" onClick={() => setRemoteOpen(true)}>
            {t(status?.configured ? "skillsp.remote.settings" : "skillsp.remote.setUp")}
          </Button>
        </div>
        <RemoteDialog open={remoteOpen} onOpenChange={setRemoteOpen} onChanged={remoteChanged} />
      </InspectorGroup>
      <SkillVariants key={skill.slug} slug={skill.slug} onChosen={onRemoteChanged} />
      <InspectorGroup title={t("skillsp.history")}>
        <CommitList
          {...kitProps.commitList}
          label={t("skillsp.history")}
          commits={commitsOf(history.data ?? [], (at) => when(at, now), status?.configured)}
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
                <PatchView patch={d.patch} />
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
                  .catch((err: unknown) => setRevertError(skillError(err)))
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

/** Variants agents proposed for a widget module, for the owner to choose one; the choice becomes that agent's draft. */
function SkillVariants({ slug, onChosen }: { slug: string; onChosen: () => void }) {
  const sets = useQuery(`skills-variants:${slug}`, () => skillsVariants({ slug }))
  const [chosen, setChosen] = useState<{ n: number; actor: string }>()
  const read = (sets.data ?? []).map(readVariantSet).filter((v) => v !== undefined)
  if (read.length === 0 && !chosen) return null
  return (
    <InspectorGroup title={t("skillsp.variants")}>
      <div className="grid min-w-0 gap-4">
        {chosen && (
          <p role="status" className="text-sm">
            {t("skillsp.variantChosen", { n: chosen.n, actor: chosen.actor })}
          </p>
        )}
        {read.map((set) => (
          <div key={set.actor} className="grid min-w-0 gap-2">
            <p className="text-xs text-muted-foreground">{t("skillsp.variantsBy", { actor: set.actor })}</p>
            <VariantsView
              set={set}
              panel
              choose={(v) =>
                skillsVariantChoose({ slug }, { actor: set.actor, n: v.n, commit: v.commit }).then(() => {
                  setChosen({ n: v.n, actor: set.actor })
                  sets.reload()
                  onChosen()
                })
              }
            />
          </div>
        ))}
      </div>
    </InspectorGroup>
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
              .catch((err: unknown) => setError(skillError(err)))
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

function NewFolderDialog({
  open,
  onOpenChange,
  slug,
  taken,
  onCreate,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  slug: string
  taken: string[]
  onCreate: (path: string) => void
}) {
  const [folder, setFolder] = useState("")
  const [file, setFile] = useState("index.ts")
  const problem = newFileError(folder, file, taken)
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        {...kitProps.dialogContent}
        title={t("skillsp.folder.title")}
        description={t("skillsp.folder.description", { skill: slug })}
      >
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            if (problem) return
            onCreate(newFilePath(folder, file))
            setFolder("")
            setFile("index.ts")
            onOpenChange(false)
          }}
        >
          <Field label={t("skillsp.folder.name")}>
            <Input value={folder} maxLength={160} autoComplete="off" onChange={(e) => setFolder(e.target.value)} />
          </Field>
          <Field
            label={t("skillsp.folder.file")}
            error={folder.trim() && problem ? t(`skillsp.folder.error.${problem}`) : undefined}
          >
            <Input value={file} maxLength={100} autoComplete="off" onChange={(e) => setFile(e.target.value)} />
          </Field>
          <div className="flex justify-end gap-2">
            <Button type="button" variant="ghost" onClick={() => onOpenChange(false)}>
              {t("common.action.cancel")}
            </Button>
            <Button type="submit" variant="primary" disabled={problem !== undefined}>
              {t("tasks.new.create")}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function DeleteSkill({ slug, disabled, onDeleted }: { slug: string; disabled: boolean; onDeleted: () => void }) {
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const [footprint, setFootprint] = useState<Footprint>()
  const lines = footprint ? footprintLines(footprint) : []
  return (
    <>
      <IconButton
        label={t("skillsp.delete.title", { slug })}
        size="sm"
        disabled={disabled}
        onClick={() => {
          setError(undefined)
          setFootprint(undefined)
          setOpen(true)
          skillsDelete({ slug, dryRun: true }).then(setFootprint, (err: unknown) => setError(skillError(err)))
        }}
      >
        <Trash2 aria-hidden />
      </IconButton>
      <AlertDialog open={open} onOpenChange={(o) => !busy && setOpen(o)}>
        <AlertDialogContent
          {...kitProps.alertDialogContent}
          title={t("skillsp.delete.title", { slug })}
          description={t("skillsp.delete.description")}
          confirmLabel={t("common.action.delete")}
          confirming={busy}
          onConfirm={(e) => {
            e.preventDefault()
            setBusy(true)
            setError(undefined)
            skillsDelete({ slug })
              .then(() => {
                setOpen(false)
                onDeleted()
              })
              .catch((err: unknown) => setError(skillError(err)))
              .finally(() => setBusy(false))
          }}
        >
          {footprint
            ? lines.length > 0 && (
                <div className="grid gap-1 text-sm">
                  <p className="font-medium">{t("skillsp.delete.goes")}</p>
                  <ul className="list-disc ps-5">
                    {lines.map((l) => (
                      <li key={l}>{l}</li>
                    ))}
                  </ul>
                </div>
              )
            : !error && <p className="text-sm text-muted-foreground">{t("skillsp.delete.loading")}</p>}
          <p className="text-sm text-muted-foreground">{t("skillsp.delete.kept")}</p>
          {error && (
            <p role="alert" className="text-sm text-danger">
              {error}
            </p>
          )}
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}

function useSkillFiles(
  skill: Skill | undefined,
  saved: readonly SkillFile[],
  edits: Edits,
  checked: Checked | undefined,
) {
  return useMemo(() => {
    const slug = skill?.slug ?? ""
    const current = mergeFiles(saved, edits, slug)
    return {
      base: new Map(saved.map((f) => [`${slug}/${f.path}`, f.content])),
      current,
      problems: problemsOf(skill, checked, current),
    }
  }, [skill, saved, edits, checked])
}

function SkillEditor({
  file,
  source,
  problems,
  onChange,
  onSave,
}: {
  file: string
  source: string
  problems: CodeProblem[]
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

const setSlug = (next: string | undefined) => navigate(skillPath(next))

export default function SkillsPage({ match }: RouteProps) {
  const now = useNow(30_000)
  const list = useQuery("skills", () => skillsList(), 30_000)
  const slug = skillRoute(match.params["*"])
  const skills = list.data ?? []
  const skill = skills.find((s) => s.slug === slug) ?? skills[0]
  const files = useQuery(`skills-files:${skill?.slug ?? ""}:${skill?.commit ?? ""}`, () =>
    skill ? skillsFiles({ slug: skill.slug }).then((out) => ({ slug: skill.slug, out })) : Promise.resolve(undefined),
  )
  const [loaded, setLoaded] = useState(files.data)
  const [snaps, setSnaps] = useState<Readonly<Record<string, FilesOut>>>({})
  if (files.data && files.data !== loaded) {
    setLoaded(files.data)
    setSnaps({ ...snaps, [files.data.slug]: files.data.out })
  }
  const waiting = reviewKey(skill)
  const reviewQuery = useQuery(`skills-review:${waiting}`, () =>
    skill && waiting ? skillsReview({ slug: skill.slug }) : Promise.resolve(undefined),
  )
  const review = waiting ? reviewQuery.data : undefined
  const retryReview = reviewFailed(waiting, reviewQuery) ? reviewQuery.reload : undefined
  const remote = useQuery("skills-status", () => skillsStatus(), 30_000)
  const runs = useQuery(
    `skills-runs:${skill?.slug ?? ""}:${match.query.get(RUN_QUERY) ?? ""}`,
    () =>
      skill
        ? withAskedRun(runsList({ skill: skill.slug, limit: 30 }), match.query, (r) => r.skill === skill.slug)
        : Promise.resolve([]),
    4000,
  )
  const [listed, setListed] = useState(slug ? undefined : "")
  const [expanded, setExpanded] = useState<readonly string[]>([])
  const [tabs, setTabs] = useState<string[]>([])
  const [active, setActive] = useState<string>()
  const edits = useHeld(heldEdits)
  const setEdits = heldEdits.change
  const [messages, setMessages] = useState<Readonly<Record<string, string>>>({})
  const [checks, setChecks] = useState<Readonly<Record<string, Checked>>>({})
  const [errors, setErrors] = useState<Readonly<Record<string, string | undefined>>>({})
  const [saving, setSaving] = useState<string>()
  const [reviewing, setReviewing] = useState<SkillReview>()
  const [side, setSide] = useState<Side>("info")
  const [bottom, setBottom] = useState<BottomPanelTab>("runs")
  const [runId, setRunId] = useAskedRun(match.query)
  const [shownRun, setShownRun] = useState<string | null>(null)
  if (match.query.get(RUN_QUERY) !== shownRun) {
    setShownRun(match.query.get(RUN_QUERY))
    if (match.query.has(RUN_QUERY)) setBottom("output")
  }
  const [tracing, setTracing] = useState<string>()
  const [newOpen, setNewOpen] = useState(false)
  const [folderOpen, setFolderOpen] = useState(false)

  const here = skill?.slug ?? ""
  const snap = skill ? snaps[skill.slug] : undefined
  const savedFiles = snap?.files ?? noFiles
  const { base, current, problems } = useSkillFiles(skill, savedFiles, edits, checks[here])
  const changes = snap ? changesOf(edits, here, savedFiles) : []
  const conflicts = snap ? conflictsOf(edits, here, savedFiles) : []
  const statuses = new Map(changes.map((c) => [`${here}/${c.path}`, c.status]))
  const tree = treeOf(skills, skill?.slug, snap ? current.map((f) => f.path) : [], statuses, edits)
  const exists = (id: string) => base.has(id) || statuses.has(id)
  const openTabs = tabs.filter((id) => splitId(id).slug === here && exists(id))
  const file =
    active && openTabs.includes(active)
      ? active
      : (openTabs[0] ?? (exists(`${here}/index.ts`) ? `${here}/index.ts` : undefined))
  const source = file ? editorText(edits[file]?.text ?? base.get(file) ?? "") : ""
  const saveError = errors[here]
  const conflict = file && conflicts.includes(splitId(file).path) ? splitId(file).path : conflicts[0]
  const shownReview = reviewing && reviewing.slug === here ? reviewing : undefined
  const run = (runs.data ?? []).find((r) => r.id === runId) ?? runs.data?.[0]

  const pickSkill = (next: string) => {
    setSlug(next)
    setRunId(undefined)
  }
  const open = (id: string) => {
    if (!exists(id)) return
    setListed(undefined)
    setReviewing(undefined)
    setActive(id)
    setExpanded([...new Set([...expanded, ...foldersOf(id)])])
    if (!tabs.includes(id)) setTabs([...tabs, id])
  }
  const asked = skillFileOf(match.params["*"])
  const [taken, setTaken] = useState<string>()
  if (asked !== taken && (!asked?.includes("/") || exists(asked))) {
    setTaken(asked)
    if (asked?.includes("/")) open(asked)
  }
  const startReview = () => {
    if (!review || review.files.length === 0) return
    setListed(undefined)
    setReviewing(review)
  }
  const setError = (at: string, error: string | undefined) => setErrors((e) => ({ ...e, [at]: error }))
  const refused = (at: string, sent: readonly SkillFile[], err: unknown) => {
    const found = err instanceof ApiError ? problemsIn(err.body) : undefined
    if (found) {
      setChecks((c) => ({ ...c, [at]: { files: sent, problems: found } }))
      setBottom("problems")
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
        setSnaps((s) => ({ ...s, [at]: server }))
        setEdits((e) => afterFailedSave(e, at, server.files))
        setError(at, t("skillsp.conflict.moved"))
        return
      }
      const done = await skillsSave({ slug: at }, { files: sent, message: message.trim() || undefined })
      setSnaps((s) => ({ ...s, [at]: { treeHash: done.treeHash, files: sent } }))
      setEdits((e) => afterSave(e, at, sent))
      setMessages((m) => (m[at] === message ? { ...m, [at]: "" } : m))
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
        list.reload()
        remote.reload()
      })
  }
  const check = () => {
    if (!skill || !snap) return
    const at = skill.slug
    setError(at, undefined)
    skillsCheck({ slug: at }, { files: current })
      .then((out) => {
        setChecks((c) => ({ ...c, [at]: { files: current, problems: out.problems } }))
        setBottom("problems")
      })
      .catch((err: unknown) => refused(at, current, err))
  }
  const pending = skills.reduce((n, s) => n + s.functions.filter((f) => f.status === "pending").length, 0)

  return (
    <PageShell
      section="skills"
      title={t("skillsp.title")}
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
                <SegmentedControlItem value="art">{t("skillsp.side.artifacts")}</SegmentedControlItem>
                <SegmentedControlItem value="git">{t("skillsp.side.git")}</SegmentedControlItem>
              </SegmentedControl>
              <span className="flex-1" />
              <DeleteSkill
                key={skill.slug}
                slug={skill.slug}
                disabled={saving === skill.slug}
                onDeleted={() => {
                  setEdits((e) => dropSkill(e, skill.slug))
                  setSlug(undefined)
                  setListed("")
                  list.reload()
                  remote.reload()
                }}
              />
            </div>
            {side === "info" && (
              <SkillInfo
                key={skill.slug}
                skill={skill}
                runs={runs.data ?? []}
                review={review}
                onReview={startReview}
                onRetryReview={retryReview}
                onChange={() => {
                  list.reload()
                  reviewQuery.reload()
                }}
                onRan={runs.reload}
              />
            )}
            {side === "art" && <SkillArtifacts key={skill.slug} slug={skill.slug} />}
            {side === "git" && (
              <GitSide
                key={skill.slug}
                skill={skill}
                changes={changes}
                message={messages[skill.slug] ?? ""}
                onMessageChange={(m) => setMessages((all) => ({ ...all, [skill.slug]: m }))}
                onCommit={() => commit(edits)}
                committing={saving === skill.slug}
                blocked={conflicts.length > 0}
                error={conflict ? t("skillsp.conflict.title", { file: conflict }) : saveError}
                onOpenChange={(path) => open(`${skill.slug}/${path}`)}
                status={remote.data}
                onRemoteChanged={remote.reload}
                onReverted={() => {
                  list.reload()
                  remote.reload()
                }}
              />
            )}
          </div>
        ) : undefined
      }
      inspectorLabel={t("skillsp.side.info")}
      status={t("skillsp.summary", { count: skills.length, pending })}
    >
      <PhoneLayout
        {...kitProps.phoneLayout}
        view={listed === (slug ?? "") ? "list" : "detail"}
        onBack={() => setListed(slug ?? "")}
        backLabel={t("skillsp.files")}
        listWidth="min(15rem,40%)"
        listLabel={t("skillsp.files")}
        detailLabel={skill?.slug ?? t("skillsp.empty.title")}
        list={
          <div className="flex min-w-0 flex-col">
            <div className="sticky top-0 z-10 flex min-h-9.5 min-w-0 items-center gap-1 border-b border-border bg-background px-3 py-1.5">
              <h2 className="min-w-0 flex-1 truncate text-xs font-semibold">{t("skillsp.title")}</h2>
              <IconButton label={t("skillsp.new.title")} size="sm" onClick={() => setNewOpen(true)}>
                <Plus aria-hidden />
              </IconButton>
              <IconButton
                label={t("skillsp.folder.title")}
                size="sm"
                disabled={!snap}
                onClick={() => setFolderOpen(true)}
              >
                <FolderPlus aria-hidden />
              </IconButton>
            </div>
            {list.error && !list.data ? (
              <LoadError {...kitProps.loadError} onRetry={list.reload} />
            ) : !list.data ? (
              <p role="status" className="px-3 py-2 text-sm text-muted-foreground">
                {t("app.loading")}
              </p>
            ) : (
              <FileTree
                {...kitProps.fileTree}
                label={t("skillsp.files")}
                nodes={tree}
                statusLabels={kit.gitStatusMark.statusLabels}
                expanded={skill ? [skill.slug, ...expanded] : expanded}
                onExpandedChange={(ids) => {
                  setExpanded(ids.filter((id) => id.includes("/")))
                  const opened = ids.find((id) => !id.includes("/") && id !== skill?.slug)
                  if (opened) {
                    pickSkill(opened)
                    setListed(opened)
                  }
                }}
                selectedId={file ?? skill?.slug}
                onSelect={open}
              />
            )}
            {list.data && skills.length === 0 && (
              <div className="@3xl/phone-layout:hidden">
                <NoFile list={list} files={files} />
              </div>
            )}
          </div>
        }
        detail={
          <div className="flex h-full min-h-0 min-w-0 flex-col">
            {skill && file ? (
              <>
                <EditorTabs
                  {...kitProps.editorTabs}
                  label={t("skillsp.openFiles")}
                  tabs={(openTabs.length ? openTabs : [file]).map((id) => ({
                    id,
                    label: splitId(id).path.split("/").at(-1) ?? id,
                    title: id,
                    dirty: statuses.has(id),
                  }))}
                  value={file}
                  onValueChange={(id) => {
                    setReviewing(undefined)
                    setActive(id)
                  }}
                  onClose={(id) => setTabs(tabs.filter((x) => x !== id))}
                  actions={
                    <div className="flex items-center gap-1.5">
                      <Button size="sm" variant="ghost" onClick={check}>
                        {t("skillsp.check")}
                      </Button>
                      <Button
                        size="sm"
                        variant="primary"
                        loading={saving === here}
                        disabled={changes.length === 0 || conflicts.length > 0 || saving !== undefined}
                        onClick={() => commit(edits)}
                      >
                        {t("common.action.save")}
                      </Button>
                    </div>
                  }
                />
                <div className="flex min-h-8 min-w-0 items-center gap-2 border-b border-border px-3.5 py-1">
                  <span className="min-w-0 flex-1 truncate font-mono text-2xs text-muted-foreground">
                    {file.split("/").join(" › ")}
                  </span>
                  {statuses.has(file) && !shownReview && (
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
                  )}
                </div>
                {saveError && side !== "git" && (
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
                          onClick={() =>
                            setEdits((e) => keepMine(e, `${here}/${conflict}`, base.get(`${here}/${conflict}`)))
                          }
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
                      list.reload()
                      remote.reload()
                    }}
                    onStale={() => {
                      list.reload()
                      reviewQuery.reload()
                    }}
                  />
                ) : (
                  <SkillEditor
                    key={file}
                    file={file}
                    source={source}
                    problems={problems}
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
              </>
            ) : (
              <div className="grid min-h-0 flex-1 place-items-center">
                <NoFile list={list} files={files} />
              </div>
            )}
            <BottomPanel
              {...kitProps.bottomPanel}
              label={t("skillsp.bottom")}
              value={bottom}
              onValueChange={setBottom}
              className="h-47.5 shrink-0"
              actions={
                run && bottom === "output" ? (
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
                      label={t("tasks.runs.title")}
                      runs={all.map((r) => runSummary(r, (at) => when(at, now)))}
                      onOpen={(id) => {
                        setRunId(id)
                        setBottom("output")
                      }}
                      empty={t("tasks.runs.none")}
                    />
                  )}
                </Loaded>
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
                  severityLabels={kit.problemList.severityLabels}
                  problems={problems}
                  onSelect={(p) => p.file && open(p.file)}
                  empty={t("skillsp.noProblems")}
                />
              }
              problemCount={problems.length}
            />
          </div>
        }
      />
      {run?.work && tracing === run.id && (
        <RunTraceSheet run={run} work={run.work} onClose={() => setTracing(undefined)} />
      )}
      {skill && (
        <NewFolderDialog
          key={skill.slug}
          open={folderOpen}
          onOpenChange={setFolderOpen}
          slug={skill.slug}
          taken={current.map((f) => f.path)}
          onCreate={(path) => {
            const id = `${skill.slug}/${path}`
            setEdits((e) => editFile(e, id, starterOf(path), undefined))
            setListed(undefined)
            setReviewing(undefined)
            setActive(id)
            setTabs([...tabs, id])
            setExpanded([...new Set([...expanded, ...foldersOf(id)])])
          }}
        />
      )}
      <NewSkillDialog
        open={newOpen || asksForNew(match.query)}
        onOpenChange={(next) => {
          setNewOpen(next)
          if (!next && asksForNew(match.query)) navigate(skillPath(slug), true)
        }}
        taken={skills.map((s) => s.slug)}
        onCreated={(s) => {
          list.reload()
          pickSkill(s)
        }}
      />
    </PageShell>
  )
}

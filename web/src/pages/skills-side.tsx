import {
  AlertDialog,
  AlertDialogContent,
  Button,
  Callout,
  CommitList,
  GitPanel,
  InspectorGroup,
  KeyValueList,
  KeyValueRow,
  LoadError,
  Tag,
  type GitChange,
} from "@popcan/ui"
import { FlaskConical, RotateCcw, ScanEye, Settings2, ShieldOff, Trash2, TriangleAlert } from "lucide-react"
import { useState } from "react"
import {
  skillsDelete,
  skillsDiff,
  skillsEditingEnd,
  skillsEditingTake,
  skillsHistory,
  skillsPush,
  skillsResume,
  skillsRevert,
  skillsRevoke,
  skillsTest,
  skillsVariantChoose,
  skillsVariants,
  skillsSettings,
  viewsList,
  type Footprint,
  type RemoteStatus,
  type RenderedView,
  type Skill,
  type SkillReview,
  type SkillRun,
} from "../api/api.gen"
import { VariantsView } from "../cards/variants"
import { readVariantSet } from "../cards/variants-model"
import { t, tOr } from "../i18n"
import { kit, kitProps } from "../i18n/kit.gen"
import { when } from "../lib/format"
import { useNow } from "../lib/use-now"
import { Loaded } from "../lib/loaded"
import { useQuery, type Query } from "../lib/use-query"
import { ViewSettingsDialog } from "../lib/view-settings-dialog"
import { PatchView, SkillHealth } from "./automation"
import { PausedNotice, ShareSkill } from "./packs/links"
import { SkillArtifacts } from "./skills-artifacts"
import {
  capMessage,
  commitsOf,
  editingNotice,
  footprintLines,
  kindLabel,
  remoteError,
  reviewError,
  skillError,
  stateNotice,
} from "./skills-model"
import { RemoteDialog } from "./skills-remote"
import { SkillSources } from "./skills-sources"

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
  const settings = useQuery(`skill-settings:${skill.slug}`, () => skillsSettings({ slug: skill.slug }))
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
          {f.view && drawn.error && !drawn.data && <LoadError {...kitProps.loadError} onRetry={drawn.reload} />}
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
      {(settings.data?.length ?? 0) > 0 && (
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

/** Why the skill does not run and who edits it now, above the code so that no tab hides it. */
export function SkillNotices({ skill, onChange }: { skill: Skill; onChange: () => void }) {
  const [error, setError] = useState<string>()
  const notice = stateNotice(skill)
  const [resuming, setResuming] = useState(false)
  const editing = editingNotice(skill)
  const [leasing, setLeasing] = useState(false)
  return (
    <>
      {notice && (
        <Callout
          className="m-2 shrink-0"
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
      {skill.paused && <PausedNotice slug={skill.slug} why={skill.paused} />}
      {editing && (
        <Callout
          className="m-2 shrink-0"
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
      {error && (
        <p role="alert" className="px-3.5 py-1.5 text-sm text-danger">
          {error}
        </p>
      )}
    </>
  )
}

export function SkillInfo({
  skill,
  runs,
  review,
  onReview,
  onRetryReview,
  onChange,
  onRan,
  saving,
  onDeleted,
}: {
  skill: Skill
  runs: Query<SkillRun[]>
  review: SkillReview | undefined
  onReview: () => void
  onRetryReview: (() => void) | undefined
  onChange: () => void
  onRan: () => void
  saving: boolean
  onDeleted: () => void
}) {
  const [testing, setTesting] = useState(false)
  const [error, setError] = useState<string>()
  const tests = skill.tests
  return (
    <>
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
      <Loaded q={runs}>{(all) => <SkillHealth slug={skill.slug} runs={all} />}</Loaded>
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
      <SkillArtifacts slug={skill.slug} />
      <InspectorGroup>
        <ShareSkill slug={skill.slug} />
      </InspectorGroup>
      <InspectorGroup>
        <DeleteSkill slug={skill.slug} disabled={saving} onDeleted={onDeleted} />
      </InspectorGroup>
    </>
  )
}

export function GitSide({
  skill,
  changes,
  message,
  onMessageChange,
  onCommit,
  committing,
  blocked,
  error,
  onOpenChange,
  remote,
  onRemoteChanged,
  onReverted,
}: {
  skill: Skill
  changes: readonly GitChange[]
  message: string
  onMessageChange: (message: string) => void
  onCommit: () => void
  committing: boolean
  blocked: boolean
  error: string | undefined
  onOpenChange: (path: string) => void
  remote: Query<RemoteStatus>
  onRemoteChanged: () => void
  onReverted: () => void
}) {
  const now = useNow(60_000)
  const status = remote.data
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
        <Loaded q={remote}>
          {(at) => (
            <div className="mt-2.5 flex min-w-0 flex-wrap items-center gap-2">
              <p className="min-w-0 flex-1 text-xs text-muted-foreground">
                {at.configured
                  ? at.lastPushedAt
                    ? t("skillsp.remote.pushed", { time: when(at.lastPushedAt, now) })
                    : t("skillsp.remote.notPushed")
                  : t("skillsp.remote.none")}
              </p>
              <Button size="sm" onClick={() => setRemoteOpen(true)}>
                {t(at.configured ? "skillsp.remote.settings" : "skillsp.remote.setUp")}
              </Button>
            </div>
          )}
        </Loaded>
        <RemoteDialog open={remoteOpen} onOpenChange={setRemoteOpen} onChanged={remoteChanged} />
      </InspectorGroup>
      <SkillVariants key={skill.slug} slug={skill.slug} onChosen={onRemoteChanged} />
      <InspectorGroup title={t("skillsp.history")}>
        {history.error && !history.data ? (
          <LoadError {...kitProps.loadError} onRetry={history.reload} />
        ) : (
          <CommitList
            {...kitProps.commitList}
            label={t("skillsp.history")}
            commits={commitsOf(history.data ?? [], (at) => when(at, now), status?.configured)}
            onSelect={setRev}
            loading={history.loading && !history.data}
          />
        )}
      </InspectorGroup>
      {rev && (
        <InspectorGroup title={t("skillsp.commit", { hash: rev.slice(0, 8) })}>
          <div className="grid min-w-0 gap-2">
            {diff.error && !diff.data && <LoadError {...kitProps.loadError} onRetry={diff.reload} />}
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
  if (sets.error && !sets.data)
    return (
      <InspectorGroup title={t("skillsp.variants")}>
        <LoadError {...kitProps.loadError} onRetry={sets.reload} />
      </InspectorGroup>
    )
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

function DeleteSkill({ slug, disabled, onDeleted }: { slug: string; disabled: boolean; onDeleted: () => void }) {
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const [footprint, setFootprint] = useState<Footprint>()
  const lines = footprint ? footprintLines(footprint) : []
  return (
    <>
      <Button
        size="sm"
        variant="danger-ghost"
        disabled={disabled}
        onClick={() => {
          setError(undefined)
          setFootprint(undefined)
          setOpen(true)
          skillsDelete({ slug, dryRun: true }).then(setFootprint, (err: unknown) => setError(skillError(err)))
        }}
      >
        <Trash2 aria-hidden />
        {t("skillsp.delete.action")}
      </Button>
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

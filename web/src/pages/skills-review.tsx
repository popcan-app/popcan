import { Button, Callout, Checkbox, CommitList, EditorTabs, SkillReview as ReviewCard } from "@popcan/ui"
import { TriangleAlert } from "lucide-react"
import { useMemo, useState } from "react"
import { skillsApprove, skillsApproveAnyway, skillsReject, type Skill, type SkillReview } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { when } from "../lib/format"
import { useNow } from "../lib/use-now"
import { OriginLine } from "./packs/links"
import {
  approveBlocked,
  approveRequest,
  commitsOf,
  fileHookWords,
  gateFailure,
  permissionsFor,
  REVIEW_LINES,
  reviewBasis,
  reviewDiff,
  reviewEntries,
  reviewError,
  reviewOutdated,
  unseenFor,
} from "./skills-model"
import { usePhoneApps } from "./stash/apps"

const warnIcon = <TriangleAlert />

export function ReviewPane({
  skill,
  review,
  latest,
  onLatest,
  onOpenFile,
  onClose,
  onDone,
  onStale,
}: {
  skill: Skill
  review: SkillReview
  latest: SkillReview | undefined
  onLatest: (review: SkillReview) => void
  onOpenFile: (path: string) => void
  onClose: () => void
  onDone: () => void
  onStale: () => void
}) {
  const now = useNow(60_000)
  const apps = usePhoneApps()
  const entries = useMemo(() => reviewEntries(review.files), [review.files])
  const [id, setId] = useState(entries[0]?.id)
  const [seen, setSeen] = useState<ReadonlySet<string>>(new Set(entries.slice(0, 1).map((e) => e.id)))
  const [chosen, setChosen] = useState<ReadonlySet<string>>(new Set(review.functions.map((f) => f.name)))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const [gate, setGate] = useState<string>()
  const entry = entries.find((e) => e.id === id)
  const file = entry?.file
  const diff = useMemo(() => (file ? reviewDiff(file) : undefined), [file])
  if (!entry || !file || !diff) return null

  const outdated = reviewOutdated(review, skill, latest)
  const unseen = unseenFor(entries, seen, chosen)
  const firstProblem = review.problems[0]
  const commits = commitsOf(review.commits, (at) => when(at, now))
  const newest = commits[0]
  const act = (p: Promise<unknown>) => {
    setBusy(true)
    setError(undefined)
    setGate(undefined)
    p.then(onDone)
      .catch((err: unknown) => {
        const gated = gateFailure(err)
        if (gated) return setGate(gated)
        setError(reviewError(err))
        onStale()
      })
      .finally(() => setBusy(false))
  }

  return (
    <div className="min-h-0 min-w-0 flex-1 overflow-y-auto bg-background p-4">
      <div className="mx-auto grid max-w-3xl min-w-0 gap-3">
        <div className="flex min-w-0 items-center gap-2">
          <p className="min-w-0 flex-1 text-sm text-muted-foreground">
            {t(`skillsp.review.${reviewBasis(review)}`, {
              count: new Set(review.files.map((f) => f.path)).size,
            })}
          </p>
          <Button size="sm" variant="ghost" onClick={onClose}>
            {t("skillsp.review.close")}
          </Button>
        </div>
        {review.origin && <OriginLine origin={review.origin} />}
        {outdated && (
          <Callout
            tone="warn"
            icon={warnIcon}
            title={t("skillsp.review.changed")}
            actions={
              latest ? (
                <Button size="sm" onClick={() => onLatest(latest)}>
                  {t("skillsp.review.latest")}
                </Button>
              ) : undefined
            }
          />
        )}
        {error && !outdated && <Callout role="alert" tone="danger" icon={warnIcon} title={error} />}
        {gate && !outdated && (
          <Callout
            role="alert"
            tone="danger"
            icon={warnIcon}
            title={t("skillsp.review.gate.title")}
            actions={
              <Button
                size="sm"
                disabled={busy}
                onClick={() => act(skillsApproveAnyway({ slug: skill.slug }, approveRequest(review, chosen)))}
              >
                {t("skillsp.review.gate.anyway")}
              </Button>
            }
          >
            <span className="whitespace-pre-wrap [overflow-wrap:anywhere]" dir="auto">
              {gate}
            </span>
          </Callout>
        )}
        {firstProblem && (
          <Callout
            tone="danger"
            icon={warnIcon}
            title={t("skillsp.review.hidden")}
            actions={
              <Button size="sm" onClick={() => onOpenFile(firstProblem.file)}>
                {t("skillsp.review.openFile")}
              </Button>
            }
          >
            <ul dir="ltr" className="grid min-w-0 gap-0.5 font-mono text-xs [overflow-wrap:anywhere]">
              {review.problems.slice(0, 5).map((p) => (
                <li key={p.id}>{`${p.file}:${p.line}:${p.column} ${p.message}`}</li>
              ))}
            </ul>
          </Callout>
        )}
        {review.functions.length > 1 && (
          <fieldset className="grid min-w-0 gap-1" disabled={busy}>
            <legend className="mb-1 text-xs font-semibold text-muted-foreground">{t("skillsp.review.choose")}</legend>
            <div className="flex max-h-32 min-w-0 flex-wrap gap-x-3 gap-y-1 overflow-y-auto p-1">
              {review.functions.map((f) => (
                <label key={f.name} className="flex min-w-0 items-center gap-2 text-sm">
                  <Checkbox
                    checked={chosen.has(f.name)}
                    disabled={busy}
                    onCheckedChange={(v) => {
                      const next = new Set(chosen)
                      if (v === true) next.add(f.name)
                      else next.delete(f.name)
                      setChosen(next)
                    }}
                  />
                  <span dir="ltr" className="min-w-0 truncate font-mono">
                    {f.name}
                  </span>
                </label>
              ))}
            </div>
          </fieldset>
        )}
        {entries.length > 1 && (
          <EditorTabs
            {...kitProps.editorTabs}
            label={t("skillsp.review.files")}
            unsavedLabel={t("skillsp.review.notSeen")}
            tabs={entries.map((e) => ({ id: e.id, label: e.label, dirty: !seen.has(e.id) }))}
            value={entry.id}
            onValueChange={(next) => {
              setId(next)
              setSeen(new Set([...seen, next]))
            }}
          />
        )}
        {diff.partial && (
          <Callout
            tone="warn"
            icon={warnIcon}
            title={t("skillsp.review.partial")}
            actions={
              file.status === "deleted" ? undefined : (
                <Button size="sm" onClick={() => onOpenFile(file.path)}>
                  {t("skillsp.review.openFile")}
                </Button>
              )
            }
          />
        )}
        {review.missed.length > 0 && (
          <Callout tone="warn" icon={warnIcon} title={t("skillsp.review.missed")}>
            <ul className="grid min-w-0 gap-0.5 [overflow-wrap:anywhere]" dir="auto">
              {review.missed.map((m) => (
                <li key={m}>{m}</li>
              ))}
            </ul>
          </Callout>
        )}
        <ReviewCard
          {...kitProps.skillReview}
          key={entry.id}
          title={newest?.message ?? skill.meta.name}
          file={`${skill.slug}/${file.path}`}
          lines={diff.lines}
          maxLines={REVIEW_LINES}
          description={t("skillsp.review.for", { functions: file.functions.join(", ") })}
          meta={newest && t("skillsp.review.by", { author: newest.author, time: newest.timeText })}
          permissions={{
            ...kitProps.permissionsDelta,
            ...permissionsFor(
              review,
              chosen,
              outdated ? undefined : fileHookWords(review.declared, skill.meta.declared?.hooks ?? [], apps.nameOf),
            ),
            maxItems: 500,
          }}
          approving={busy}
          approveDisabledReason={approveBlocked({
            outdated,
            problems: review.problems.length,
            chosen: chosen.size,
            unseen,
          })}
          onApprove={() => act(skillsApprove({ slug: skill.slug }, approveRequest(review, chosen)))}
          onReject={
            review.reject && !outdated
              ? () =>
                  act(skillsReject({ slug: skill.slug }, { treeHash: review.treeHash, reviewHash: review.reviewHash }))
              : undefined
          }
        />
        {!review.reject && <p className="text-xs text-muted-foreground">{t("skillsp.review.noReject")}</p>}
        {review.reject && review.reject.notApproved.length > 0 && (
          <p className="text-xs [overflow-wrap:anywhere] text-muted-foreground">
            {t("skillsp.review.rejectTo", {
              time: when(review.reject.approvedAt, now),
              functions: review.reject.notApproved.join(", "),
            })}
          </p>
        )}
        {commits.length > 1 && (
          <section className="grid min-w-0 gap-2">
            <h3 className="text-xs font-semibold text-muted-foreground">{t("skillsp.review.commits")}</h3>
            <CommitList {...kitProps.commitList} label={t("skillsp.review.commits")} commits={commits} />
          </section>
        )}
      </div>
    </div>
  )
}

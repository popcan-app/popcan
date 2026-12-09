import { Button, Callout, CommitList, EditorTabs, SkillReview as ReviewCard } from "@popcan/ui"
import { TriangleAlert } from "lucide-react"
import { useMemo, useState } from "react"
import { skillsApprove, skillsReject, type Skill, type SkillReview } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { when } from "../lib/format"
import { useNow } from "../lib/use-now"
import {
  commitsOf,
  permissionsOf,
  REVIEW_LINES,
  reviewBasis,
  reviewDiff,
  reviewEntries,
  reviewError,
} from "./skills-model"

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
  const entries = useMemo(() => reviewEntries(review.files), [review.files])
  const [id, setId] = useState(entries[0]?.id)
  const [seen, setSeen] = useState<ReadonlySet<string>>(new Set(entries.slice(0, 1).map((e) => e.id)))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const entry = entries.find((e) => e.id === id)
  const file = entry?.file
  const diff = useMemo(() => (file ? reviewDiff(file) : undefined), [file])
  if (!entry || !file || !diff) return null

  const outdated = skill.treeHash !== review.treeHash || (latest !== undefined && latest.treeHash !== review.treeHash)
  const unseen = entries.filter((e) => !seen.has(e.id)).length
  const commits = commitsOf(review.commits, (at) => when(at, now))
  const newest = commits[0]
  const act = (p: Promise<unknown>) => {
    setBusy(true)
    setError(undefined)
    p.then(onDone)
      .catch((err: unknown) => {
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
        {outdated && (
          <Callout
            tone="warn"
            icon={warnIcon}
            title={t("skillsp.review.changed")}
            actions={
              latest && latest.treeHash !== review.treeHash ? (
                <Button size="sm" onClick={() => onLatest(latest)}>
                  {t("skillsp.review.latest")}
                </Button>
              ) : undefined
            }
          />
        )}
        {error && !outdated && <Callout role="alert" tone="danger" icon={warnIcon} title={error} />}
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
            ...permissionsOf(review.needs, review.hosts),
            maxItems: 500,
          }}
          approving={busy}
          approveDisabledReason={
            outdated
              ? t("skillsp.review.changed")
              : unseen > 0
                ? t("skillsp.review.unseen", { count: unseen })
                : undefined
          }
          onApprove={() => act(skillsApprove({ slug: skill.slug }, { treeHash: review.treeHash }))}
          onReject={
            review.reject && !outdated
              ? () => act(skillsReject({ slug: skill.slug }, { treeHash: review.treeHash }))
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

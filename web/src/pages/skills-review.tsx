import { Button, Callout, CommitList, EditorTabs, SkillReview as ReviewCard } from "@popcan/ui"
import { TriangleAlert } from "lucide-react"
import { useMemo, useState } from "react"
import { skillsApprove, skillsReject, type Skill, type SkillReview } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { when } from "../lib/format"
import { useNow } from "../lib/use-now"
import { commitsOf, permissionsOf, REVIEW_LINES, reviewDiff, reviewError } from "./skills-model"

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
  const [path, setPath] = useState(review.files[0]?.path)
  const [seen, setSeen] = useState<ReadonlySet<string>>(new Set(review.files.slice(0, 1).map((f) => f.path)))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const file = review.files.find((f) => f.path === path)
  const diff = useMemo(() => (file ? reviewDiff(file) : undefined), [file])
  if (!file || !diff) return null

  const outdated = skill.treeHash !== review.treeHash || (latest !== undefined && latest.treeHash !== review.treeHash)
  const unseen = review.files.filter((f) => !seen.has(f.path)).length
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
            {t(review.approvedTree ? "skillsp.review.since" : "skillsp.review.first", { count: review.files.length })}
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
        {review.files.length > 1 && (
          <EditorTabs
            {...kitProps.editorTabs}
            label={t("skillsp.review.files")}
            unsavedLabel={t("skillsp.review.notSeen")}
            tabs={review.files.map((f) => ({ id: f.path, label: f.path, dirty: !seen.has(f.path) }))}
            value={file.path}
            onValueChange={(next) => {
              setPath(next)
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
          key={file.path}
          title={newest?.message ?? skill.meta.name}
          file={`${skill.slug}/${file.path}`}
          lines={diff.lines}
          maxLines={REVIEW_LINES}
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
            review.approvedTree && !outdated
              ? () => act(skillsReject({ slug: skill.slug }, { treeHash: review.treeHash }))
              : undefined
          }
        />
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

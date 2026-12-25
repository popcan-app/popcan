import { Button } from "@popcan/ui"
import { CircleAlert } from "lucide-react"
import { useRef, useState, type ReactNode } from "react"
import {
  skillsApplyDiscard,
  skillsApplyTake,
  skillsApprove,
  skillsDelete,
  skillsReview,
  type McpServiceDraft,
  type SkillApply,
  type SkillReview,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { ErrorLine } from "../../lib/act"
import { ConfirmDialog } from "../../lib/confirm-dialog"
import { Loaded } from "../../lib/loaded"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { agentPath, chatPath } from "../addresses"
import { approveRequest, permissionsFor, reviewError, skillPath } from "../skills-model"
import { Started } from "./ask"
import { Attention, Page, rows, Section } from "./bits"
import { addedWords, draftTitle, servicePath, servicesPath } from "./model"

export const allOf = (review: SkillReview): ReadonlySet<string> => new Set(review.functions.map((f) => f.name))

/** What the code may use, in the words of the skill's own review. */
export function rightsIn(review: SkillReview, which: "added" | "all"): string[] {
  const set = permissionsFor(review, allOf(review))
  return (which === "added" ? set.added : [...set.added, ...set.unchanged]).map((p) => p.label)
}

export function Lines({ items, none }: { items: readonly string[]; none?: string }) {
  return (
    <ul className={rows}>
      {(items.length > 0 ? items : none ? [none] : []).map((text) => (
        <li key={text} className="flex min-h-13 items-center py-2.5 text-sm font-medium [overflow-wrap:anywhere]">
          {text}
        </li>
      ))}
    </ul>
  )
}

function Actions({
  draft,
  title,
  allow,
  disabled = false,
  onAllow,
  onDiscard,
}: {
  draft: McpServiceDraft
  title: string
  allow: string
  disabled?: boolean
  onAllow: () => Promise<unknown>
  onDiscard: () => Promise<unknown>
}) {
  const [busy, setBusy] = useState(false)
  const [asking, setAsking] = useState(false)
  const [error, setError] = useState<string>()
  const foot = useRef<HTMLDivElement>(null)
  const run = (what: () => Promise<unknown>) => {
    if (busy) return
    setBusy(true)
    setError(undefined)
    what()
      .catch((e: unknown) => setError(reviewError(e)))
      .finally(() => {
        setBusy(false)
        setAsking(false)
      })
  }
  return (
    <div className="grid min-w-0 gap-3">
      <div ref={foot} tabIndex={-1} className="flex flex-wrap items-center gap-2 outline-hidden max-md:grid">
        <Button variant="neutral" size="lg" loading={busy && !asking} disabled={disabled} onClick={() => run(onAllow)}>
          {allow}
        </Button>
        <Button
          variant="ghost"
          size="lg"
          onClick={() =>
            navigate(
              draft.chat
                ? chatPath(draft.chat)
                : agentPath(`${t("services.change.prompt", { name: draft.name, wish: "" })} `),
            )
          }
        >
          {t("services.draft.change")}
        </Button>
        <Button variant="ghost" size="lg" onClick={() => navigate(skillPath(draft.name))}>
          {t("services.draft.code")}
        </Button>
        <Button
          variant="danger-ghost"
          size="lg"
          className="max-md:mt-6 md:-me-4 md:ms-auto"
          onClick={() => setAsking(true)}
        >
          {t("services.draft.discard")}
        </Button>
      </div>
      <ErrorLine text={error} />
      <ConfirmDialog
        open={asking}
        title={t("services.draft.discardAsk", { title })}
        description={t("services.draft.discardAbout")}
        confirmLabel={t("services.draft.discard")}
        cancelLabel={t("services.draft.discardKeep")}
        busy={busy}
        fallback={foot}
        onConfirm={() => run(onDiscard)}
        onClose={() => setAsking(false)}
      />
    </div>
  )
}

function FirstReview({ draft, onChanged }: { draft: McpServiceDraft; onChanged: () => void }) {
  const q = useQuery(`skill-review:${draft.name}`, () => skillsReview({ slug: draft.name }))
  const title = draftTitle(draft)
  return (
    <Page title={t("services.draft.ready", { title })} short={title} lead={t("services.draft.readyAbout")}>
      <Loaded q={q}>
        {(review) => (
          <>
            <Section title={t("services.draft.tools")}>
              <Lines items={review.functions.map((f) => f.name)} />
            </Section>
            <Section title={t("services.draft.rights")}>
              <Lines items={rightsIn(review, "all")} none={t("services.draft.rightsNone")} />
              <p className="text-sm text-muted-foreground">{t("services.draft.rightsAfter")}</p>
            </Section>
            {review.problems.length > 0 && (
              <p role="alert" className="text-sm font-medium text-danger">
                {t("services.draft.hidden")}
              </p>
            )}
            <Actions
              draft={draft}
              title={title}
              allow={t("services.draft.allow")}
              disabled={review.problems.length > 0 || review.functions.length === 0}
              onAllow={() =>
                skillsApprove({ slug: draft.name }, approveRequest(review, allOf(review)))
                  .then(() => {
                    onChanged()
                    navigate(servicePath(draft.name))
                  })
                  .catch((e: unknown) => {
                    q.reload()
                    throw e
                  })
              }
              onDiscard={() =>
                skillsDelete({ slug: draft.name }).then(() => {
                  onChanged()
                  navigate(servicesPath)
                })
              }
            />
          </>
        )}
      </Loaded>
    </Page>
  )
}

function Proposed({
  draft,
  apply,
  onChanged,
}: {
  draft: McpServiceDraft
  apply: SkillApply | undefined
  onChanged: () => void
}) {
  const title = draftTitle(draft)
  const id = draft.proposal
  return (
    <Page title={t("services.draft.proposedTitle", { title })} short={title} lead={t("services.draft.proposedAbout")}>
      {apply?.note && (
        <blockquote
          className="border-s-2 border-border ps-4 text-sm [overflow-wrap:anywhere] text-muted-foreground"
          dir="auto"
        >
          {apply.note}
        </blockquote>
      )}
      {apply && addedWords(apply).length > 0 && (
        <Section title={t("services.draft.rights")}>
          <Lines items={addedWords(apply)} />
        </Section>
      )}
      {id && (
        <Actions
          draft={draft}
          title={title}
          allow={t("services.draft.take")}
          onAllow={() => skillsApplyTake({ id }).finally(onChanged)}
          onDiscard={() =>
            skillsApplyDiscard({ id }).then(() => {
              onChanged()
              navigate(servicesPath)
            })
          }
        />
      )}
    </Page>
  )
}

function Stuck({ title, why, children }: { title: string; why: string; children: ReactNode }) {
  return (
    <Page title={title}>
      <Attention
        icon={<CircleAlert />}
        title={why}
        actions={
          <Button variant="neutral" size="lg" onClick={() => navigate(servicesPath)}>
            {t("services.gone.back")}
          </Button>
        }
      >
        <p>{children}</p>
      </Attention>
    </Page>
  )
}

/** A service that has no address yet: written now, waiting for the owner, or kept from its address. */
export function Draft({
  draft,
  applies,
  now,
  onChanged,
}: {
  draft: McpServiceDraft
  applies: readonly SkillApply[]
  now: number
  onChanged: () => void
}) {
  if (draft.state === "writing")
    return (
      <Started
        title={t("services.started.title")}
        wish={draft.description || draft.title}
        chat={draft.chat}
        since={draft.updated}
        now={now}
      />
    )
  if (draft.state === "review") return <FirstReview draft={draft} onChanged={onChanged} />
  if (draft.state === "proposed")
    return <Proposed draft={draft} apply={applies.find((a) => a.id === draft.proposal)} onChanged={onChanged} />
  return (
    <Stuck title={draftTitle(draft)} why={t(`services.draft.${draft.state}`)}>
      {draft.state === "full" ? t("services.draft.fullAbout") : t("services.draft.takenAbout", { name: draft.name })}
    </Stuck>
  )
}

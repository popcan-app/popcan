import { cn, LoadError, Skeleton } from "@popcan/ui"
import { ChevronRight, TriangleAlert } from "lucide-react"
import type { ReactNode } from "react"
import type { PageInfo } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { dayTime } from "../../lib/day-time"
import { navigate } from "../../lib/router"
import type { Query } from "../../lib/use-query"
import { agentPath } from "../addresses"
import { pagePath } from "../pages-model"
import { Big, Column, Main, tap } from "./bits"
import { Cover } from "./cover"
import { SHARED_PATH } from "./shared-model"

export const askForPage = () => navigate(agentPath(`${t("pages.ask.new")} `))

function noteOf(page: PageInfo, now: number): string {
  const skill = page.skillName
  if (page.paused) return t("pages.own.state.paused", { skill })
  if (page.error) return t("pages.own.state.failed", { skill })
  if (page.renderedAt === undefined) return t("pages.own.state.new", { skill })
  return t("pages.own.state.ok", { skill, time: dayTime(page.renderedAt, now) })
}

function PageCard({ page, now }: { page: PageInfo; now: number }) {
  const failed = page.error !== undefined && !page.paused
  return (
    <li className="min-w-0">
      <button
        type="button"
        className="group grid w-full min-w-0 gap-3 rounded-widget text-start outline-hidden focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-ring"
        onClick={() => navigate(pagePath(page))}
      >
        <span className="block transition-transform duration-200 motion-safe:group-hover:-translate-y-0.5">
          <Cover page={page} />
        </span>
        <span className="grid min-w-0 gap-0.5 px-1 [overflow-wrap:anywhere]">
          <span className="line-clamp-2 text-base font-medium" dir="auto">
            {page.title}
          </span>
          {page.description && (
            <span className="line-clamp-2 text-sm text-muted-foreground" dir="auto">
              {page.description}
            </span>
          )}
          <span className={cn("flex items-start gap-1 text-sm", failed ? "text-warn" : "text-muted-foreground")}>
            {failed && <TriangleAlert aria-hidden className="mt-0.5 size-3.5 shrink-0" />}
            <span dir="auto">{noteOf(page, now)}</span>
          </span>
        </span>
      </button>
    </li>
  )
}

const IDEAS = ["pages.empty.idea.basket", "pages.empty.idea.parcels", "pages.empty.idea.spent"] as const

function OwnEmpty({ waits }: { waits: ReactNode }) {
  return (
    <Column width="max-w-140">
      <div className="grid gap-9 pt-[8vh] max-md:pt-4">
        <Big title={t("pages.empty.title")}>{t("pages.empty.description")}</Big>
        {waits}
        <ul className="grid min-w-0 border-t border-border">
          {IDEAS.map((idea) => (
            <li key={idea} className="border-b border-border">
              <button
                type="button"
                className="min-h-13 w-full rounded-lg px-2 py-2 text-start text-base outline-hidden hover:bg-hover focus-visible:outline-2 focus-visible:outline-ring"
                onClick={() => navigate(agentPath(t("pages.empty.idea.prompt", { idea: t(idea) })))}
              >
                {t(idea)}
              </button>
            </li>
          ))}
        </ul>
        <div>
          <Main onClick={askForPage}>{t("pages.ask.button")}</Main>
        </div>
      </div>
    </Column>
  )
}

export function OwnList({ q, waiting, now }: { q: Query<PageInfo[]>; waiting: number; now: number }) {
  if (q.error && !q.data)
    return (
      <Column width="max-w-140">
        <LoadError
          {...kitProps.loadError}
          title={t("pages.own.failed.title")}
          description={t("pages.own.failed.about")}
          onRetry={q.reload}
        />
      </Column>
    )
  if (!q.data)
    return (
      <Column width="max-w-225">
        <Skeleton className="h-40 w-full" />
      </Column>
    )
  const waits = waiting > 0 && (
    <button
      type="button"
      className={cn(
        "flex min-h-8 items-center gap-2 justify-self-start rounded-sm text-start text-base font-medium outline-hidden hover:underline hover:underline-offset-4 focus-visible:outline-2 focus-visible:outline-ring",
        tap,
      )}
      onClick={() => navigate(SHARED_PATH)}
    >
      <span aria-hidden className="size-2 shrink-0 rounded-full bg-warn" />
      {t("pages.own.waiting", { count: waiting })}
      <ChevronRight aria-hidden className="size-4 shrink-0 text-muted-foreground rtl:-scale-x-100" />
    </button>
  )
  if (q.data.length === 0) return <OwnEmpty waits={waits} />
  return (
    <Column width="max-w-225">
      <div className="grid gap-5">
        <Big title={t("pages.own.title")}>{t("pages.own.lead")}</Big>
        {waits}
      </div>
      <ul className="grid min-w-0 grid-cols-3 gap-x-5 gap-y-9 max-lg:grid-cols-2 max-md:gap-x-3 max-md:gap-y-6">
        {q.data.map((p) => (
          <PageCard key={pagePath(p)} page={p} now={now} />
        ))}
      </ul>
    </Column>
  )
}

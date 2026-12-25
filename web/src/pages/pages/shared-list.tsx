import { LoadError, Skeleton } from "@popcan/ui"
import { ChevronRight } from "lucide-react"
import type { SharedPage, SharedPages } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { navigate } from "../../lib/router"
import type { Query } from "../../lib/use-query"
import { agentPath } from "../addresses"
import { settingsPath } from "../settings/map"
import { Act, Big, Column, Main, OnlyHere, Part, StateWords } from "./bits"
import { linkWords, liveLinks, namesOf, sharedPath, shareState, shownUrl, waitingOf, wantedOf } from "./shared-model"

export const askToShare = () => navigate(agentPath(`${t("pages.ask.visitors")} `))

export function NeedAddress({ onBack }: { onBack?: () => void }) {
  return (
    <div className="grid gap-7">
      <Big title={t("pages.shared.address.title")}>{t("pages.shared.address.about")}</Big>
      <div className="flex flex-wrap gap-2">
        <Main onClick={() => navigate(settingsPath("address"))}>{t("pages.shared.address.open")}</Main>
        {onBack && (
          <Act className="min-h-9 bg-transparent px-4" onClick={onBack}>
            {t("pages.shared.address.later")}
          </Act>
        )}
      </div>
    </div>
  )
}

function Row({ page, address, now }: { page: SharedPage; address: boolean; now: number }) {
  const state = shareState(page)
  const url = liveLinks(page).find((l) => l.kind === "readable")?.url
  const waits = waitingOf(page)
  const links = linkWords(page, now)
  const { title } = page
  return (
    <li className="group relative grid min-h-13 min-w-0 content-center gap-1 border-b border-border py-1.5">
      <div className="flex min-w-0 items-center gap-4">
        <div className="grid min-w-0 flex-1 gap-0.5">
          <button
            type="button"
            dir="auto"
            className="min-w-0 rounded-sm text-start text-sm font-medium [overflow-wrap:anywhere] outline-hidden after:absolute after:inset-y-0 after:-inset-x-3 after:rounded-xl group-hover:after:bg-hover focus-visible:after:outline-2 focus-visible:after:outline-ring"
            onClick={() => navigate(sharedPath(page.name))}
          >
            {title}
          </button>
          <p className="flex min-w-0 flex-wrap gap-x-3 text-xs text-muted-foreground">
            {state !== "public" && <StateWords page={page} />}
            {links && <span>{links}</span>}
          </p>
        </div>
        {url && (
          <span className="max-w-[45%] min-w-0 truncate text-xs text-muted-foreground max-md:hidden" dir="ltr">
            {shownUrl(url)}
          </span>
        )}
        {state === "private" && address ? (
          <Act
            className="z-10"
            onClick={() => navigate(sharedPath(page.name, "share"))}
            aria-label={t("pages.shared.row.shareName", { title })}
          >
            {t("pages.shared.row.share")}
          </Act>
        ) : (
          <ChevronRight aria-hidden className="size-4 shrink-0 text-muted-foreground rtl:-scale-x-100" />
        )}
      </div>
      {waits && (
        <div className="flex min-w-0 items-center gap-x-4">
          <p className="min-w-0 flex-1 text-xs text-pretty [overflow-wrap:anywhere]">
            {waits === "rights"
              ? t("pages.shared.row.wants", { rights: namesOf(wantedOf(page)) })
              : t("pages.shared.row.update")}
            <span className="max-md:hidden">
              {" "}
              {t(waits === "rights" ? "pages.shared.row.wantsHint" : "pages.shared.row.updateHint")}
            </span>
          </p>
          <Act
            className="z-10"
            onClick={() => navigate(sharedPath(page.name, "review"))}
            aria-label={t(waits === "rights" ? "pages.shared.row.decideName" : "pages.shared.row.seeName", { title })}
          >
            {t(waits === "rights" ? "pages.shared.row.decide" : "pages.shared.row.see")}
          </Act>
        </div>
      )}
    </li>
  )
}

export function SharedList({ q, now }: { q: Query<SharedPages>; now: number }) {
  if (q.error && !q.data)
    return (
      <Column width="max-w-140">
        <LoadError
          {...kitProps.loadError}
          title={t("pages.shared.failed.title")}
          description={t("pages.shared.failed.about")}
          onRetry={q.reload}
        />
      </Column>
    )
  if (!q.data)
    return (
      <Column>
        <Skeleton className="h-40 w-full" />
      </Column>
    )
  const { pages } = q.data
  if (pages.length === 0)
    return (
      <Column width="max-w-140">
        <div className="grid gap-7 pt-[8vh] max-md:pt-4">
          <Big title={t("pages.shared.empty.title")}>{t("pages.shared.empty.about")}</Big>
          <div>
            <Main onClick={askToShare}>{t("pages.shared.empty.ask")}</Main>
          </div>
        </div>
      </Column>
    )
  const address = q.data.address !== undefined
  const online = pages.filter((p) => shareState(p) === "public")
  const rest = pages.filter((p) => shareState(p) !== "public")
  const rows = (items: readonly SharedPage[]) => (
    <ul>
      {items.map((p) => (
        <Row key={p.name} page={p} address={address} now={now} />
      ))}
    </ul>
  )
  return (
    <Column>
      {address ? (
        <Big title={t("pages.shared.count", { count: online.length })}>{t("pages.shared.intro")}</Big>
      ) : (
        <NeedAddress />
      )}
      <OnlyHere host={shownUrl(q.data.address ?? "")} />
      {online.length > 0 && <Part title={t("pages.shared.online")}>{rows(online)}</Part>}
      {rest.length > 0 && <Part title={t("pages.shared.offline")}>{rows(rest)}</Part>}
    </Column>
  )
}

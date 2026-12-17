import {
  AddAppTile,
  AppBoard,
  AppCard,
  AppCardSkeleton,
  AppHeader,
  AppTile,
  AppTileGrid,
  Button,
  Callout,
  groupApps,
  type AppGroupId,
} from "@popcan/ui"
import { useMemo, useState } from "react"
import { deviceStart, type AppOverview } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import {
  allRows,
  appPath,
  boardLine,
  jobShare,
  lineOf,
  LIST_PATH,
  liveDisplay,
  needsStart,
  phoneTrouble,
  shownApps,
  stateOf,
  troubleText,
} from "../apps-model"
import { lookOf } from "./look"
import { ErrorLine, Page, Title, useAct } from "./parts"

const BUSY = new Set<AppGroupId>(["needs-you", "in-use", "next"])
const PICTURE_MS = 15_000

function Picture({ display }: { display: number }) {
  const at = useNow(PICTURE_MS)
  const [broken, setBroken] = useState<number>()
  if (broken === at) return null
  const q = new URLSearchParams({ format: "jpeg", maxSize: "640", quality: "60", at: String(at) })
  return (
    <img
      src={`/api/v1/device/displays/${display}/screenshot?${q}`}
      alt=""
      loading="lazy"
      draggable={false}
      className="size-full object-cover object-top"
      onError={() => setBroken(at)}
    />
  )
}

export function PhoneNotice({ overview, reload }: { overview: AppOverview; reload: () => void }) {
  const { busy, error, act } = useAct(reload)
  const trouble = phoneTrouble(overview.phone)
  if (!trouble) return null
  const text = troubleText(trouble)
  return (
    <Callout
      role="status"
      tone={trouble === "failed" || trouble === "missing" ? "danger" : "neutral"}
      title={text.title}
      actions={
        needsStart(trouble) ? (
          <Button size="sm" loading={busy === "start"} onClick={() => act("start", () => deviceStart())}>
            {t("apps.phone.start")}
          </Button>
        ) : undefined
      }
    >
      {text.text}
      <ErrorLine text={error} />
    </Callout>
  )
}

export function Board({
  overview,
  error,
  reload,
}: {
  overview: AppOverview | undefined
  error: boolean
  reload: () => void
}) {
  const now = useNow(60_000)
  const rows = useMemo(() => (overview ? shownApps(allRows(overview), "yours", "") : []), [overview])
  const groups = useMemo(() => groupApps(rows.map((row) => ({ row, state: stateOf(row) }))), [rows])
  const busy = groups.filter((g) => BUSY.has(g.id)).flatMap((g) => g.apps)
  const quiet = groups.filter((g) => !BUSY.has(g.id)).flatMap((g) => g.apps)
  const icons = overview ? phoneTrouble(overview.phone) === undefined : false
  return (
    <>
      <AppHeader
        {...kitProps.appHeader}
        title={t("apps.list.yours")}
        subtitle={boardLine(rows)}
        back={{ onClick: () => navigate(LIST_PATH) }}
      />
      <Page>
        {overview ? (
          <>
            <PhoneNotice overview={overview} reload={reload} />
            {busy.length > 0 ? (
              <AppBoard>
                {busy.map(({ row, state }) => {
                  const display = icons ? liveDisplay(row) : undefined
                  return (
                    <AppCard
                      {...kitProps.appCard}
                      {...lookOf(row, icons)}
                      key={row.app}
                      state={state}
                      line={lineOf(row, now)}
                      screen={display === undefined ? undefined : <Picture key={display} display={display} />}
                      onClick={() => navigate(appPath(row.app))}
                    />
                  )
                })}
              </AppBoard>
            ) : null}
            <section className="grid min-w-0 gap-3">
              <Title>{t(rows.length > 0 ? "apps.board.ready" : "apps.board.first")}</Title>
              <AppTileGrid>
                {quiet.map(({ row, state }) => (
                  <AppTile
                    {...kitProps.appTile}
                    {...lookOf(row, icons)}
                    key={row.app}
                    state={state}
                    line={lineOf(row, now)}
                    unread={row.unread > 0 ? row.unread : undefined}
                    update={row.update !== undefined}
                    progress={state === "installing" && row.job ? jobShare(row.job) : undefined}
                    onClick={() => navigate(appPath(row.app))}
                  />
                ))}
                <AddAppTile {...kitProps.addAppTile} onClick={() => navigate("/apps/install")} />
              </AppTileGrid>
            </section>
          </>
        ) : error ? (
          <Callout tone="danger" role="alert" title={t("apps.load.title")}>
            {t("apps.load.text")}
            <Button size="sm" className="mt-2" onClick={reload}>
              {t("common.action.retry")}
            </Button>
          </Callout>
        ) : (
          <AppBoard aria-busy>
            <AppCardSkeleton />
            <AppCardSkeleton />
            <AppCardSkeleton />
          </AppBoard>
        )}
      </Page>
    </>
  )
}

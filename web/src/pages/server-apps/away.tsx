import { Empty, Field, Input, LoadError, MoreMenu, StatusDot } from "@popcan/ui"
import { useEffect, useState } from "react"
import {
  backupsPlacesList,
  serverAppsAwayBring,
  serverAppsAwayDelete,
  serverAppsAwayGet,
  serverAppsAwayKeep,
  serverAppsAwayList,
  type ServerAppAway,
  type ServerAppAwayDetail,
} from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { bytes, shortDate } from "../../lib/format"
import { followLink, navigate } from "../../lib/router"
import { useSettings } from "../../lib/settings"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { useServerEvents } from "../../lib/widget-events"
import { nameIn } from "../backups/words"
import { useServers } from "../machines/bits"
import { listed, machinesOn } from "../machines/model"
import { Act, Ask, Choose, ChooseField, Dlg, DlgActions, Group, Quiet, Row } from "../settings/quiet"
import { saidWhen } from "../settings/said"
import { askedAgain, awayDot, awayText, daysOptions, lastCopy, missedJob } from "./away-model"
import { Away, Icon, JOBS_EVENTS_PATH, Notice, tried } from "./bits"
import { onItsWay } from "./copies"
import { Head } from "./facts"
import { JobSteps } from "./job"
import { askText, whyText, works } from "./model"
import { awayPath, MINE_PATH, serverAppPath } from "./paths"
import { endOf, StorageStays } from "./storage-line"
import { useServerNames } from "./servers"

const SLOW = 30_000
const FAST = 2_000
const MINUTE = 60_000

export const useAways = (busy: boolean) => {
  const q = useQuery("server-apps-away", () => serverAppsAwayList(), busy ? FAST : SLOW)
  useServerEvents(JOBS_EVENTS_PATH, q.reload)
  return q
}

export function AwayRow({ app }: { app: ServerAppAway }) {
  const missed = missedJob(app)
  return (
    <li className="relative flex min-h-20 min-w-0 items-center gap-4 py-3">
      <Icon app={app} className="size-13 opacity-60 grayscale" />
      <div className="grid min-w-0 flex-1 gap-0.5">
        <h3 className="min-w-0">
          <a
            href={awayPath(app.id)}
            onClick={followLink}
            dir="auto"
            className="block truncate text-md font-medium outline-hidden after:absolute after:inset-0 focus-visible:after:outline-2 focus-visible:after:outline-ring"
          >
            {app.title || app.app}
          </a>
        </h3>
        <span className="inline-flex min-w-0 flex-wrap items-center gap-x-2 text-sm text-muted-foreground">
          <StatusDot status={awayDot(app)} label={null} />
          <span>{awayText(app)}</span>
          {app.size > 0 && <span>{bytes(app.size)}</span>}
          {!app.going && app.way === "" && app.until > 0 && (
            <span>{t("serverapps.away.until", { date: shortDate(app.until) })}</span>
          )}
          {missed && <span>{t("serverapps.away.failed")}</span>}
        </span>
      </div>
    </li>
  )
}

/** An app that is in no list any more. One that was put away has its page elsewhere. */
export function GoneApp({ app }: { app: string }) {
  const q = useQuery("server-apps-away", () => serverAppsAwayList())
  const to = q.data?.find((a) => a.app === app)?.id
  useEffect(() => {
    if (to) navigate(awayPath(to), true)
  }, [to])
  if (to || (!q.data && !q.error)) return null
  return (
    <Empty
      title={t("serverapps.app.gone")}
      action={<Act onClick={() => navigate(MINE_PATH)}>{t("serverapps.app.goneBack")}</Act>}
    />
  )
}

const BRING = "bring-away"

function BringDialog({ away, now, onClose }: { away: ServerAppAwayDetail; now: number; onClose: () => void }) {
  const servers = useServers(machinesOn(useSettings())).data ?? []
  const copies = away.copies.filter((c) => c.status === "done")
  const [copy, setCopy] = useState(copies.some((c) => c.id === away.copy) ? away.copy : (copies[0]?.id ?? ""))
  const at = servers.find((m) => (away.machine ? m.id === away.machine : m.main)) ?? servers.find((m) => m.main)
  const [machine, setMachine] = useState<string>()
  const [secrets, setSecrets] = useState<Record<string, string>>({})
  const asked = askedAgain(away.secrets)
  const bring = () => {
    onClose()
    void tried(() =>
      serverAppsAwayBring(
        { id: away.id },
        {
          ...(copy !== away.copy && { copy }),
          ...(machine !== undefined && machine !== at?.id && { machine }),
          ...(asked.length > 0 && { secrets }),
        },
      ).then(() => navigate(serverAppPath(away.app), true)),
    )
  }
  return (
    <Dlg
      onClose={onClose}
      title={t("serverapps.away.bringTitle", { title: away.title || away.app })}
      description={t("serverapps.away.bringText")}
      footer={
        <DlgActions
          onCancel={onClose}
          form={BRING}
          label={t("serverapps.away.bring")}
          disabled={asked.some((s) => !secrets[s.name])}
        />
      }
    >
      <form
        id={BRING}
        className="grid min-w-0 gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          bring()
        }}
      >
        {copies.length > 1 && (
          <Field label={t("serverapps.away.bringCopy")}>
            <ChooseField
              label={t("serverapps.away.bringCopy")}
              value={copy}
              onValueChange={setCopy}
              options={copies.map((c) => {
                const when = saidWhen(c.created, now)
                return {
                  value: c.id,
                  label: c.id === away.copy ? t("serverapps.away.bringLast", { when }) : when,
                }
              })}
            />
          </Field>
        )}
        {servers.length > 1 && (
          <Field label={t("serverapps.away.bringOn")}>
            <ChooseField
              label={t("serverapps.away.bringOn")}
              value={machine ?? at?.id ?? ""}
              onValueChange={setMachine}
              options={servers.map((m) => ({
                value: m.id,
                label: m.name,
                disabled: m.state !== "works",
              }))}
            />
          </Field>
        )}
        {asked.length > 0 && <Quiet>{t("serverapps.gone.text")}</Quiet>}
        {asked.map((s) => (
          <Field key={s.name} label={askText(s)}>
            <Input
              type="password"
              autoComplete="off"
              value={secrets[s.name] ?? ""}
              onChange={(e) => setSecrets({ ...secrets, [s.name]: e.target.value })}
            />
          </Field>
        ))}
      </form>
    </Dlg>
  )
}

function Trouble({ away, reload }: { away: ServerAppAwayDetail; reload: () => void }) {
  const missed = missedJob(away)
  if (away.taken)
    return (
      <Notice
        title={t("serverapps.away.taken")}
        end={<Act onClick={() => navigate(serverAppPath(away.app))}>{t("serverapps.asks.look")}</Act>}
      >
        {t("serverapps.away.takenText")}
      </Notice>
    )
  if (away.missing)
    return (
      <Notice
        title={t("serverapps.away.missing")}
        end={
          <>
            <Act variant="neutral" onClick={reload}>
              {t("common.action.retry")}
            </Act>
            <Act onClick={() => navigate("/backups")}>{t("serverapps.copies.toBackups")}</Act>
          </>
        }
      >
        {t("serverapps.away.missingText")}
      </Notice>
    )
  if (!missed) return null
  const why = whyText(missed.code, missed.missing, "", missed.kind)
  return (
    <Notice title={t("serverapps.away.failed")}>
      <p>{missed.code === "away" ? <Away>{why}</Away> : why}</p>
      <p>{t("serverapps.away.failedHint")}</p>
    </Notice>
  )
}

function Facts({ away, now, reload }: { away: ServerAppAwayDetail; now: number; reload: () => void }) {
  const places = useQuery("backups-places", () => backupsPlacesList()).data?.items ?? []
  const last = lastCopy(away)
  const names = last?.places.map((id) => nameIn(places, id)) ?? []
  const keep = (days: number) => void tried(() => serverAppsAwayKeep({ id: away.id }, { days }).finally(reload))
  return (
    <>
      <StorageStays buckets={away.buckets} />
      <Group>
        <Row
          label={t("serverapps.away.copied")}
          hint={t(away.proved ? "serverapps.away.proved" : "serverapps.away.unproved")}
          value={saidWhen(away.copied, now)}
        />
        {names.length > 0 && (
          <Row
            label={t("serverapps.away.where")}
            hint={last?.waiting.length ? onItsWay(last, places) : undefined}
            value={listed(names)}
          />
        )}
        {away.size > 0 && <Row label={t("serverapps.away.size")} value={bytes(away.size)} />}
        {away.shared.length > 0 && <Row label={t("serverapps.shared.title")} hint={t("serverapps.away.ask.shared")} />}
        <Row
          label={t("serverapps.away.ask.days")}
          hint={
            away.until > 0 &&
            `${t("serverapps.away.until", { date: shortDate(away.until) })}. ${t("serverapps.away.staysText")}`
          }
        >
          <Choose
            label={t("serverapps.away.ask.days")}
            value={String(away.days)}
            onValueChange={(v) => keep(Number(v))}
            options={daysOptions(away.days)}
          />
        </Row>
      </Group>
    </>
  )
}

function OneAway({ away, reload }: { away: ServerAppAwayDetail; reload: () => void }) {
  const now = useNow(MINUTE)
  const { nameOf } = useServerNames()
  const [asked, setAsked] = useState<"bring" | "delete">()
  const title = away.title || away.app
  const rests = away.way === "" && !away.going
  const copies = away.copies.some((c) => c.status === "done")
  return (
    <>
      <Head
        app={{ title, iconPath: away.iconPath }}
        chip={
          <span role="status" className="inline-flex items-center gap-2 text-base text-muted-foreground">
            <StatusDot status={awayDot(away)} label={null} />
            {awayText(away)}
          </span>
        }
      >
        {rests && copies && !away.taken && (
          <Act size="lg" variant="neutral" onClick={() => setAsked("bring")}>
            {t("serverapps.away.bring")}
          </Act>
        )}
        {rests && (
          <MoreMenu
            size="md"
            label={kitProps.pageHeader.moreLabel}
            className="max-md:size-11"
            items={[
              {
                id: "delete",
                label: t("serverapps.away.delete"),
                tone: "danger",
                onSelect: () => setAsked("delete"),
              },
            ]}
          />
        )}
      </Head>
      <Quiet>{t(away.going ? "serverapps.away.goingText" : "serverapps.away.text")}</Quiet>
      {away.way === "back" && (
        <Act className="justify-self-start" onClick={() => navigate(serverAppPath(away.app))}>
          {t("serverapps.away.look")}
        </Act>
      )}
      {away.way === "out" && works(away.job) && (
        <JobSteps
          job={away.job}
          title={title}
          from={nameOf(away.machine)}
          to={nameOf(away.machine)}
          here={!away.machine}
          reload={reload}
        />
      )}
      {rests && <Trouble away={away} reload={reload} />}
      {!away.going && <Facts away={away} now={now} reload={reload} />}
      {asked === "bring" && <BringDialog away={away} now={now} onClose={() => setAsked(undefined)} />}
      <Ask
        open={asked === "delete"}
        onClose={() => setAsked(undefined)}
        title={t("serverapps.away.deleteTitle", { title })}
        description={`${t("serverapps.away.deleteText")} ${endOf(away.buckets)}`.trim()}
        confirm={t("serverapps.away.delete")}
        onConfirm={() =>
          void tried(() =>
            serverAppsAwayDelete({ id: away.id }).then(
              () => navigate(MINE_PATH, true),
              (e: unknown) => {
                reload()
                throw e
              },
            ),
          )
        }
      />
    </>
  )
}

/** The page of an app that was put away: its last copy, how long it stays and the way back. */
export function useAwayPage(id: string) {
  const [busy, setBusy] = useState(false)
  const q = useQuery(`server-app-away:${id}`, () => serverAppsAwayGet({ id }), busy ? FAST : SLOW)
  useServerEvents(JOBS_EVENTS_PATH, q.reload)
  const working = q.data !== undefined && (q.data.going || q.data.way !== "")
  if (busy !== working) setBusy(working)
  const gone = q.error instanceof ApiError && q.error.status === 404
  const title = q.data && !gone ? q.data.title || q.data.app : undefined
  const body = gone ? (
    <Empty
      title={t("serverapps.away.done")}
      action={<Act onClick={() => navigate(MINE_PATH)}>{t("serverapps.app.goneBack")}</Act>}
    />
  ) : q.data ? (
    <OneAway away={q.data} reload={q.reload} />
  ) : q.error ? (
    <LoadError {...kitProps.loadError} onRetry={q.reload} />
  ) : null
  return { title, body }
}

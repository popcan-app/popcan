import { Progress, RadioGroup, RadioGroupItem } from "@popcan/ui"
import { useState, type ReactNode } from "react"
import {
  bucketMoveBack,
  bucketMoveBackLook,
  bucketMoveClean,
  bucketMoveGet,
  bucketMoveLook,
  bucketMoveNow,
  bucketMovePause,
  bucketMoveStart,
  bucketMoveStop,
  type BucketDetail,
  type BucketMove,
  type BucketMovePlan,
  type StorageOffer,
} from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { bytes, shortDate } from "../../lib/format"
import { download } from "../../lib/download"
import { Loaded } from "../../lib/loaded"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { Ask, Dlg, DlgActions } from "../settings/quiet"
import { saidWhen } from "../settings/said"
import { rows } from "./add"
import { Acts, Btn, Fold, Heads, List, Mark, Note, Out, Pairs, Part, Say, Sides, Steps, Tile, Top, tried } from "./bits"
import { about, appOf, filesText, percentOf, runs, stillText } from "./model"
import { ADD, bucketPath, storagePath } from "./paths"
import { lostUrl } from "./raw"

const LOOK = 1_000
const MINUTE = 60_000
const LOOKS = ["test", "count", "names", "speed"] as const

const WHY = {
  away: "storage.move.why.away",
  room: "storage.move.why.room",
  conditions: "storage.move.why.conditions",
  parts: "storage.move.why.parts",
  "one-bucket": "storage.move.why.oneBucket",
} as const

/** What a storage offers, or why it cannot be chosen. */
export const offerText = (o: StorageOffer, outside: string): string =>
  o.why ? t(WHY[o.why]) : o.kind === "outside" ? outside : t("storage.move.free", { size: bytes(o.free) })

/** One thing at a time, with the button of it at work. */
function useRun(after: () => void) {
  const [busy, setBusy] = useState("")
  const run = (id: string, work: () => Promise<unknown>) => {
    setBusy(id)
    void tried(() => work().finally(after)).then(() => setBusy(""))
  }
  return { busy, run }
}

function Choose({
  b,
  icon,
  to,
  busy,
  onLook,
}: {
  b: BucketDetail
  icon?: string
  to: string | undefined
  busy: boolean
  onLook: (to: string) => void
}) {
  const free = b.canMoveTo.filter((o) => !o.why)
  const [picked, setPicked] = useState(() => free.find((o) => o.id === to)?.id ?? free[0]?.id ?? "")
  const chosen = free.some((o) => o.id === picked) ? picked : ""
  if (b.canMoveTo.length === 0)
    return (
      <>
        <Top title={t("storage.move.none")} media={<Tile name={appOf(b)} src={icon} size="xl" />}>
          <p>{t("storage.move.noneText")}</p>
        </Top>
        <Acts>
          <Btn main to={ADD}>
            {t("storage.move.add")}
          </Btn>
        </Acts>
      </>
    )
  return (
    <>
      <Top title={t("storage.move.title")} media={<Tile name={appOf(b)} src={icon} size="xl" />}>
        <p>{t("storage.move.text", { size: bytes(b.bytes), name: b.storageName, app: appOf(b) })}</p>
      </Top>
      <RadioGroup
        variant="row"
        aria-label={t("storage.move.label")}
        value={chosen}
        onValueChange={setPicked}
        className={rows}
      >
        {b.canMoveTo.map((o) => (
          <RadioGroupItem
            key={o.id}
            value={o.id}
            label={o.name}
            description={offerText(o, t("storage.move.outside"))}
            disabled={o.why !== undefined}
          />
        ))}
      </RadioGroup>
      <Acts>
        <Btn main loading={busy} disabled={!chosen} onClick={() => onLook(chosen)}>
          {t("storage.move.look")}
        </Btn>
        <Btn plain to={ADD}>
          {t("storage.move.add")}
        </Btn>
      </Acts>
      <Note>{t("storage.move.note")}</Note>
    </>
  )
}

const BAD = {
  folder: "storage.plan.no.folder",
  slashes: "storage.plan.no.slashes",
  long: "storage.plan.no.long",
  cold: "storage.plan.no.coldName",
} as const

interface Cannot {
  title: string
  body: ReactNode
  /** Whether another look can end better */
  again?: boolean
  more?: ReactNode
}

function cannotOf(plan: BucketMovePlan, m: BucketMove, app: string): Cannot | undefined {
  const { name } = m.to
  const names = (
    <>
      {plan.bad.length > 0 && <List items={plan.bad.map((x) => t(BAD[x.why], { name: x.name }))} />}
      {plan.badCount > plan.bad.length && (
        <Note>{t("storage.plan.no.namesMore", { count: plan.badCount - plan.bad.length })}</Note>
      )}
    </>
  )
  switch (plan.no) {
    case undefined:
      return undefined
    case "names":
      return {
        title: t("storage.plan.no.names", { name }),
        again: true,
        body: (
          <>
            <Heads tone="danger" title={t("storage.plan.no.namesTitle", { count: plan.badCount })}>
              <p>{t("storage.plan.no.namesText")}</p>
            </Heads>
            {names}
          </>
        ),
      }
    case "room":
      return {
        title: t("storage.plan.no.room", { name }),
        again: true,
        body: (
          <Pairs
            rows={[
              [t("storage.plan.no.needs"), t("storage.plan.no.needsValue", { size: bytes(plan.needs) })],
              [t("storage.plan.no.free", { name }), bytes(plan.free)],
              [t("storage.plan.no.missing"), bytes(Math.max(0, plan.needs - plan.free))],
            ]}
          />
        ),
      }
    case "locked":
      return { title: t("storage.plan.no.locked"), again: true, body: <Say>{t("storage.plan.no.lockedText")}</Say> }
    case "cold":
      return {
        title: t("storage.plan.no.cold"),
        again: true,
        body: (
          <>
            <Say>{t("storage.plan.no.coldText")}</Say>
            {names}
          </>
        ),
      }
    case "conditions":
      return {
        title: t("storage.plan.no.conditions", { name }),
        body: <Say>{t("storage.plan.no.conditionsText", { app })}</Say>,
      }
    case "not-empty":
      return {
        title: t("storage.plan.no.notEmpty", { name }),
        again: true,
        body: <Say>{t("storage.plan.no.notEmptyText")}</Say>,
      }
    default:
      return {
        title: t("storage.plan.no.test", { name }),
        again: true,
        body: <Say>{t("storage.plan.no.testText")}</Say>,
        more: <Btn to={storagePath(m.to.storage)}>{t("storage.plan.no.testGo", { name })}</Btn>,
      }
  }
}

function Plan({
  b,
  m,
  plan,
  icon,
  busy,
  onStart,
  onAgain,
  onOther,
  onCancel,
}: {
  b: BucketDetail
  m: BucketMove
  plan: BucketMovePlan
  icon?: string
  busy: string
  onStart: () => void
  onAgain: () => void
  onOther: () => void
  onCancel: () => void
}) {
  const app = appOf(b)
  const { from, to } = m
  const media = <Tile name={app} src={icon} size="xl" />
  const cannot = cannotOf(plan, m, app)
  if (cannot)
    return (
      <>
        <Top title={cannot.title} media={media} />
        {cannot.body}
        <Acts>
          {cannot.again && (
            <Btn main loading={busy === "again"} onClick={onAgain}>
              {t("storage.plan.again")}
            </Btn>
          )}
          <Btn main={!cannot.again} loading={busy === "other"} onClick={onOther}>
            {t("storage.plan.other")}
          </Btn>
          {cannot.more}
          <Btn plain onClick={onCancel}>
            {t("storage.move.back")}
          </Btn>
        </Acts>
        <Note>{t("storage.plan.unchanged")}</Note>
      </>
    )
  const pays = to.kind === "outside"
  const stays = [
    ...(plan.older !== 0
      ? [plan.older < 0 ? t("storage.plan.olderSome") : t("storage.plan.older", { count: plan.older })]
      : []),
    ...(plan.marks > 0 ? [t("storage.plan.marks", { count: plan.marks })] : []),
    ...(plan.tags ? [t("storage.plan.tags", { name: to.name })] : []),
  ]
  return (
    <>
      <Top title={t("storage.plan.title", { name: to.name })} media={media} />
      <Sides
        label={t("storage.move.sides", { from: from.name, to: to.name })}
        app={app}
        from={[from.name, bytes(plan.bytes)]}
        to={[to.name, plan.free > 0 ? t("storage.move.free", { size: bytes(plan.free) }) : t("storage.plan.enough")]}
        use="from"
      />
      <Pairs
        rows={[
          [
            t("storage.plan.files"),
            t("storage.plan.filesValue", { count: filesText(plan.files), size: bytes(plan.bytes) }),
          ],
          [t("storage.plan.takes"), plan.seconds > 0 ? about(plan.seconds) : t("storage.plan.unknown")],
          [t("storage.plan.stop", { app }), t("storage.plan.stopValue")],
          [t("storage.plan.goBack"), t("storage.plan.goBackValue")],
        ]}
      />
      {plan.endsBackup && (
        <Heads title={t("storage.plan.ends")}>
          <p>{t("storage.plan.endsText", { name: to.name, app })}</p>
        </Heads>
      )}
      <Part title={t("storage.plan.know")}>
        <List
          items={[
            pays
              ? t("storage.plan.bothPay", { name: to.name, requests: plan.requests.toLocaleString("en") })
              : t("storage.plan.both"),
            ...(from.kind === "outside" ? [t("storage.plan.reads", { size: bytes(plan.reads), name: from.name })] : []),
            t("storage.plan.newDate"),
            t("storage.plan.only"),
          ]}
        />
      </Part>
      {stays.length > 0 && (
        <Fold title={t("storage.plan.stays")}>
          <List items={stays} />
        </Fold>
      )}
      <Acts>
        <Btn main loading={busy === "start"} onClick={onStart}>
          {t("storage.plan.start")}
        </Btn>
        {plan.prices && <Out href={plan.prices}>{t("storage.at.prices")}</Out>}
        <Btn plain onClick={onCancel}>
          {t("common.action.cancel")}
        </Btn>
      </Acts>
    </>
  )
}

const none = (e: unknown) => {
  if (e instanceof ApiError && e.status === 404) return null
  throw e
}

/** From the choice of a storage over the look to the plan. Nothing moves before the owner says yes. */
export function MoveSteps({
  b,
  icon,
  to,
  reload,
}: {
  b: BucketDetail
  icon?: string
  to?: string
  reload: () => void
}) {
  const { name } = b
  const now = useNow(MINUTE)
  const [looks, setLooks] = useState(false)
  const q = useQuery(`bucket-move:${name}`, () => bucketMoveGet({ bucket: name }).catch(none), looks ? LOOK : 0)
  const { busy, run } = useRun(q.reload)
  const m = q.data
  if (looks !== (m?.step === "look")) setLooks(!looks)
  const look = (id: string) => bucketMoveLook({ bucket: name }, { to: id })
  const stop = () => bucketMoveStop({ bucket: name })
  const leave = () =>
    run("leave", () =>
      stop().then(() => {
        reload()
        navigate(bucketPath(name), true)
      }),
    )
  if (b.gone || (b.state !== "works" && b.state !== "no-writes"))
    return (
      <>
        <Top title={t("storage.move.impossible")} media={<Tile name={appOf(b)} src={icon} faded size="xl" />}>
          <p>{t("storage.move.impossibleText")}</p>
        </Top>
        <Acts>
          <Btn main to={bucketPath(name)}>
            {t("storage.move.back")}
          </Btn>
        </Acts>
      </>
    )
  return (
    <Loaded q={q}>
      {() => {
        if (m?.step === "look")
          return (
            <>
              <Top title={t("storage.move.looking")} media={<Tile name={appOf(b)} src={icon} size="xl" />}>
                {m.code && <p role="status">{stillText(m, appOf(b), now)}</p>}
              </Top>
              <Steps
                label={t("storage.move.looking")}
                items={LOOKS.map((id) => t(`storage.move.step.${id}`, { name: m.to.name }))}
                at={Math.max(0, LOOKS.indexOf(m.look ?? "test"))}
                failed={m.code !== undefined}
              />
              <Acts>
                <Btn plain loading={busy === "leave"} onClick={leave}>
                  {t("common.action.cancel")}
                </Btn>
              </Acts>
            </>
          )
        if (m?.step === "planned" && m.plan)
          return (
            <Plan
              b={b}
              m={m}
              plan={m.plan}
              icon={icon}
              busy={busy}
              onStart={() =>
                run("start", () =>
                  bucketMoveStart({ bucket: name }, { move: m.id }).then(() => {
                    reload()
                    navigate(bucketPath(name), true)
                  }),
                )
              }
              onAgain={() => run("again", () => stop().then(() => look(m.to.storage)))}
              onOther={() => run("other", stop)}
              onCancel={leave}
            />
          )
        return <Choose b={b} icon={icon} to={to} busy={busy === "look"} onLook={(id) => run("look", () => look(id))} />
      }}
    </Loaded>
  )
}

interface CardLook {
  title: string
  mark: "ok" | "off" | "warn" | "error" | "busy"
  /** Under the name of the side the files go to */
  there: string
  value?: number
  note?: string
  children?: ReactNode
  acts?: ReactNode
}

function Card({ m, app, title, mark, there, value, note, children, acts }: CardLook & { m: BucketMove; app: string }) {
  return (
    <section
      aria-label={title}
      className="squircle grid min-w-0 gap-5 rounded-3xl bg-surface-2 p-6 max-md:-mx-1 max-md:p-4"
    >
      <h2 className="flex min-w-0 items-center gap-3 text-xl font-medium tracking-tight max-md:text-title">
        <Mark of={mark} />
        <span className="min-w-0 [overflow-wrap:anywhere]">{title}</span>
      </h2>
      <Sides
        label={t("storage.move.sides", { from: m.from.name, to: m.to.name })}
        app={app}
        from={[m.from.name, bytes(m.bytes)]}
        to={[m.to.name, there]}
        use={m.uses}
        dead={(m.uses === "to" ? m.to : m.from).dead}
      />
      {value !== undefined && (
        <div className="grid gap-2">
          <Progress
            value={value}
            label={title}
            valueText={t("storage.going.percent", { percent: value })}
            className="bg-foreground/12"
          />
          {note && (
            <p role="status" className="text-sm text-muted-foreground tabular-nums">
              {note}
            </p>
          )}
        </div>
      )}
      {children && (
        <div className="grid max-w-[64ch] gap-1.5 text-base text-pretty text-muted-foreground">{children}</div>
      )}
      {acts && <Acts>{acts}</Acts>}
    </section>
  )
}

function lookOf(m: BucketMove, app: string, now: number): CardLook {
  const { name, kind } = m.to
  const value = percentOf(m)
  const amount = t("storage.going.filesOf", { done: m.doneFiles, count: m.files })
  const again = m.again > 0 ? ` ${t("storage.going.again", { count: m.again })}` : ""
  const copied = m.back
    ? t("storage.going.toCopy", { size: bytes(m.bytes) })
    : t("storage.going.copied", { size: bytes(m.doneBytes) })
  const all = t("storage.going.copiedAll", { size: bytes(m.bytes) })
  if (m.code)
    return {
      title: t("storage.going.still"),
      mark: "error",
      there: copied,
      value,
      note: amount,
      children: (
        <>
          <p>{stillText(m, app, now)}</p>
          <p>{t("storage.going.stillWorks", { app, name: m.from.name })}</p>
        </>
      ),
    }
  if (m.paused)
    return {
      title: t("storage.going.paused"),
      mark: "off",
      there: copied,
      value,
      note: amount,
      children: <p>{t(kind === "outside" ? "storage.going.pausedPay" : "storage.going.pausedText", { app })}</p>,
    }
  if (m.canNow)
    return {
      title: t("storage.going.late", { app }),
      mark: "warn",
      there: all,
      children: (
        <p>
          {t("storage.going.lateText")}
          {m.busy && m.busy.uploads > 0 && (
            <> {t("storage.going.lateUpload", { size: bytes(m.busy.bytes), when: saidWhen(m.busy.since, now) })}</>
          )}
        </p>
      ),
    }
  switch (m.step) {
    case "compare":
      return {
        title: t("storage.going.compare"),
        mark: "busy",
        there: all,
        value,
        note: `${t("storage.going.compareNote", { files: amount })}${again}`,
        children: <p>{t("storage.going.compareText", { app })}</p>,
      }
    case "wait":
      return {
        title: t("storage.going.wait"),
        mark: "busy",
        there: all,
        children: <p>{t("storage.going.waitText", { app })}</p>,
      }
    case "switch":
      return {
        title: t("storage.going.switch"),
        mark: "busy",
        there: all,
        children: <p role="status">{t("storage.going.switchText", { app })}</p>,
      }
    default:
      return {
        title: t(m.back ? "storage.going.back" : "storage.going.copy", { name }),
        mark: "busy",
        there: copied,
        value,
        note: `${m.left > 0 ? t("storage.going.left", { files: amount, time: about(m.left) }) : amount}${again && `.${again}`}`,
        children: <p>{t("storage.going.works", { app })}</p>,
      }
  }
}

function Running({
  b,
  m,
  reload,
  onSaid,
}: {
  b: BucketDetail
  m: BucketMove
  reload: () => void
  onSaid: (it: Ended) => void
}) {
  const now = useNow(MINUTE)
  const [asked, setAsked] = useState<"stop" | "now">()
  const { busy, run } = useRun(reload)
  const { name } = b
  const app = appOf(b)
  const close = () => setAsked(undefined)
  const look = lookOf(m, app, now)
  const stands = m.code !== undefined || m.paused
  const stop = () => {
    close()
    run("stop", () => bucketMoveStop({ bucket: name }).then(() => onSaid({ name: m.from.name, back: m.back })))
  }
  return (
    <>
      <Card
        {...look}
        m={m}
        app={app}
        acts={
          m.step !== "switch" && (
            <>
              {stands && (
                <Btn
                  main
                  loading={busy === "pause"}
                  onClick={() => run("pause", () => bucketMovePause({ bucket: name }, { paused: false }))}
                >
                  {t("storage.going.goOn")}
                </Btn>
              )}
              {!stands && m.canNow && (
                <Btn main loading={busy === "now"} onClick={() => setAsked("now")}>
                  {t("storage.going.lateNow")}
                </Btn>
              )}
              {!stands && m.step === "copy" && !m.back && (
                <Btn
                  loading={busy === "pause"}
                  onClick={() => run("pause", () => bucketMovePause({ bucket: name }, { paused: true }))}
                >
                  {t("storage.going.pause")}
                </Btn>
              )}
              <Btn plain loading={busy === "stop"} onClick={() => setAsked("stop")}>
                {m.back ? t("storage.going.stay", { name: m.from.name }) : t("storage.going.stop")}
              </Btn>
            </>
          )
        }
      />
      {asked === "stop" && (
        <Dlg
          onClose={close}
          title={t("storage.going.stopTitle")}
          footer={
            <>
              <Btn small onClick={close}>
                {t("storage.going.stopKeep")}
              </Btn>
              <Btn small main onClick={stop}>
                {t("storage.going.stopDo")}
              </Btn>
            </>
          }
        >
          {m.back ? (
            <Say strong>{t("storage.going.stopBackText", { app, name: m.from.name })}</Say>
          ) : (
            <>
              <Say strong>{t("storage.going.stopText", { app, name: m.from.name })}</Say>
              <Say>{t("storage.going.stopCopy", { name: m.to.name })}</Say>
            </>
          )}
        </Dlg>
      )}
      {asked === "now" && (
        <Dlg
          onClose={close}
          title={t("storage.going.nowTitle")}
          footer={
            <>
              <Btn small onClick={close}>
                {t("storage.going.nowWait")}
              </Btn>
              <Btn
                small
                main
                onClick={() => {
                  close()
                  run("now", () => bucketMoveNow({ bucket: name }))
                }}
              >
                {t("storage.going.lateNow")}
              </Btn>
            </>
          }
        >
          <Say strong>{t("storage.going.nowText", { app })}</Say>
          <Say>{t("storage.going.nowMore")}</Say>
        </Dlg>
      )}
    </>
  )
}

/** Asks before going back, with what that means. Without the side the app is on, new files stay behind. */
function BackDialog({
  b,
  m,
  onBack,
  onClose,
}: {
  b: BucketDetail
  m: BucketMove
  onBack: (lossy: boolean) => void
  onClose: () => void
}) {
  const q = useQuery(`bucket-back:${b.name}`, () => bucketMoveBackLook({ bucket: b.name }))
  const app = appOf(b)
  const to = m.from.name
  const x = q.data
  if (x?.dead)
    return (
      <Dlg
        onClose={onClose}
        title={t("storage.back.lossyTitle")}
        footer={<DlgActions danger onCancel={onClose} onDo={() => onBack(true)} label={t("storage.back.lossyDo")} />}
      >
        <Say strong>{t("storage.back.lossyMissing", { count: x.new, changed: x.changed })}</Say>
        <Say>{t("storage.back.lossyText", { name: m.to.name })}</Say>
        <div>
          <Btn small onClick={() => void tried(() => download(lostUrl(b.name), t("storage.back.listName")))}>
            {t("storage.back.list")}
          </Btn>
        </div>
      </Dlg>
    )
  const quiet = x && x.new + x.changed + x.deleted === 0
  return (
    <Dlg
      onClose={onClose}
      title={t("storage.back.title", { name: to })}
      footer={
        <DlgActions onCancel={onClose} onDo={() => onBack(false)} disabled={!x?.room} label={t("storage.back.do")} />
      }
    >
      {!x ? (
        <p role="status" className="text-base text-muted-foreground">
          {t(q.error ? "storage.back.failed" : "storage.back.looking")}
        </p>
      ) : x.room ? (
        <>
          <Say strong>
            {quiet
              ? t("storage.back.nothing")
              : t("storage.back.changes", {
                  news: t("storage.back.news", { count: x.new }),
                  changed: t("storage.back.changed", { count: x.changed }),
                  deleted: t("storage.back.deleted", { count: x.deleted }),
                })}
          </Say>
          <Say>
            {t("storage.back.text", { app })} {m.noBackup && t("storage.back.backup")}
          </Say>
          {m.from.given && <Say>{t("storage.back.given", { name: to })}</Say>}
        </>
      ) : (
        <Say strong>{t("storage.back.noRoom", { name: to, size: bytes(x.bytes), free: bytes(x.free) })}</Say>
      )}
    </Dlg>
  )
}

function Moved({
  b,
  m,
  reload,
  onSaid,
}: {
  b: BucketDetail
  m: BucketMove
  reload: () => void
  onSaid: (it: Ended | undefined) => void
}) {
  const now = useNow(MINUTE)
  const [asks, setAsks] = useState(false)
  const { busy, run } = useRun(reload)
  const app = appOf(b)
  const dead = m.to.dead
  const seconds = Math.ceil(m.waited / 1000)
  const back = (lossy: boolean) => {
    setAsks(false)
    run("back", () => bucketMoveBack({ bucket: b.name }, { ...(lossy && { lossy }) }).then(() => onSaid(undefined)))
  }
  return (
    <>
      {dead ? (
        <Card
          m={m}
          app={app}
          title={t("storage.dead.title", { name: m.to.name })}
          mark="error"
          there={bytes(b.bytes)}
          acts={
            <>
              <Btn main onClick={reload}>
                {t("storage.dead.again")}
              </Btn>
              <Btn loading={busy === "back"} onClick={() => setAsks(true)}>
                {t("storage.dead.without")}
              </Btn>
            </>
          }
        >
          <p>{t("storage.dead.text", { when: saidWhen(m.since, now), app, other: m.from.name })}</p>
        </Card>
      ) : (
        <Card
          m={m}
          app={app}
          title={t("storage.done.title", { name: m.to.name })}
          mark="ok"
          there={bytes(b.bytes)}
          acts={
            <Btn loading={busy === "back"} onClick={() => setAsks(true)}>
              {t("storage.done.goBack", { name: m.from.name })}
            </Btn>
          }
        >
          <p>
            {seconds > 0 ? t("storage.done.waited", { app, count: seconds }) : t("storage.done.waitedNone", { app })}{" "}
            {t("storage.done.until", { name: m.from.name, date: shortDate(m.until) })}
          </p>
          {m.noBackup && <p>{t("storage.done.noBackup")}</p>}
        </Card>
      )}
      {asks && <BackDialog b={b} m={m} onBack={back} onClose={() => setAsks(false)} />}
    </>
  )
}

/** What the page itself saw end. The server does not keep it. */
export interface Ended {
  name: string
  back: boolean
}

/** The move of a bucket above its files: how far it is, what stands in its way, the way back and what it left. */
export function MoveCard({ b, reload }: { b: BucketDetail; reload: () => void }) {
  const [said, setSaid] = useState<Ended>()
  const [asks, setAsks] = useState(false)
  const { busy, run } = useRun(reload)
  const m = b.move
  if (runs(m)) return <Running b={b} m={m} reload={reload} onSaid={setSaid} />
  if (m?.step === "open") return <Moved b={b} m={m} reload={reload} onSaid={setSaid} />
  if (m?.step === "ended" && m.code)
    return (
      <Heads tone="off" title={t("storage.going.stopped")}>
        <p>{t("storage.going.stoppedLost", { name: m.to.name })}</p>
      </Heads>
    )
  if (said)
    return (
      <Heads tone="off" title={t("storage.going.stopped")}>
        <p>{t(said.back ? "storage.going.stoppedBack" : "storage.going.stoppedText", { name: said.name })}</p>
      </Heads>
    )
  if (m?.step !== "over" || !(m.oldFiles || m.oldRemoves)) return null
  if (m.oldRemoves)
    return (
      <Heads tone="off" title={t("storage.done.removing")}>
        <p>{t("storage.done.removingText", { name: m.from.name })}</p>
      </Heads>
    )
  const clean = () => run("clean", () => bucketMoveClean({ bucket: b.name }, { move: m.id, remove: true }))
  if (m.back && m.lossy)
    return (
      <>
        <Card
          m={m}
          app={appOf(b)}
          title={t("storage.done.lossy", { name: m.to.name })}
          mark="warn"
          there={bytes(b.bytes)}
          acts={
            <Btn loading={busy === "clean"} onClick={() => setAsks(true)}>
              {t("storage.done.lossyDelete", { name: m.from.name })}
            </Btn>
          }
        >
          <p>{t("storage.done.lossyText", { app: appOf(b), name: m.from.name })}</p>
        </Card>
        <Ask
          open={asks}
          onClose={() => setAsks(false)}
          title={t("storage.done.lossyTitle")}
          description={
            <>
              {t("storage.done.lossyAsk", { name: m.from.name })}{" "}
              {m.from.given && t("storage.old.deleteGiven", { name: m.from.name })}
            </>
          }
          confirm={t("storage.set.removeDo")}
          tone="danger"
          onConfirm={clean}
        />
      </>
    )
  if (m.back)
    return (
      <Card
        m={m}
        app={appOf(b)}
        title={t("storage.done.backTitle", { name: m.to.name })}
        mark="ok"
        there={bytes(b.bytes)}
        acts={
          <Btn loading={busy === "clean"} onClick={clean}>
            {t("storage.done.deleteCopy", { name: m.from.name })}
          </Btn>
        }
      >
        <p>
          {t("storage.done.backText", { name: m.from.name })} {b.backup.on && t("storage.done.backBackup")}
        </p>
        {m.from.given && <p>{t("storage.done.backGiven")}</p>}
      </Card>
    )
  return (
    <Heads
      tone="off"
      title={t("storage.old.title", { name: m.from.name })}
      end={<Btn to={bucketPath(b.name, "old", { move: m.id })}>{t("storage.line.look")}</Btn>}
    />
  )
}

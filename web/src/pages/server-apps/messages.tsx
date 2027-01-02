import { ContactAvatar, CopyField, SegmentedControl, SegmentedControlItem, Switch } from "@popcan/ui"
import { useEffect, useRef, useState, type ReactNode } from "react"
import {
  serverAppsMessages,
  serverAppsMessagesSet,
  serverAppsMessagesSetup,
  serverAppsMessagesTry,
  serverJobsGet,
  type AppPostHand,
  type AppPostJob,
  type AppPostWay,
  type ServerAppDetail,
  type ServerAppMessages,
  type ServerAppMessagesChange,
} from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { useCopied } from "../../lib/clipboard"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { atText } from "../requests/app-post-model"
import { Act } from "../settings/quiet"
import { tried } from "./bits"
import { MESSAGES_PART } from "./messages-path"
import { isDiskAway, lacksData, works } from "./model"

const SLOW_MS = 30_000
const JOB_MS = 2_000
const PLACES = ["phone", "inbox", "off"] as const

type Kind = "messages" | "mail"
type Place = ServerAppMessages["place"]

const isPlace = (v: string): v is Place => PLACES.some((p) => p === v)
const arrives = (way: AppPostWay) => way.state === "working" || way.state === "waiting"

const Part = ({ title, children }: { title?: string; children: ReactNode }) => (
  <div className="grid min-w-0 justify-items-start gap-3 rounded-2xl bg-surface-2 p-4 text-sm">
    {title && <h4 className="text-base font-medium">{title}</h4>}
    {children}
  </div>
)

const Calm = ({ children }: { children: ReactNode }) => (
  <p className="max-w-[62ch] text-pretty text-muted-foreground">{children}</p>
)

function Where({ place, busy, onChange }: { place: Place; busy: boolean; onChange: (place: Place) => void }) {
  return (
    <Part title={t("appposts.where.title")}>
      <SegmentedControl
        aria-label={t("appposts.where.title")}
        value={place}
        disabled={busy}
        onValueChange={(v) => isPlace(v) && onChange(v)}
        className="w-full max-w-120 *:flex-1 max-md:*:min-h-11 max-md:*:px-1.5"
      >
        {PLACES.map((p) => (
          <SegmentedControlItem key={p} value={p}>
            <span className="min-w-0 whitespace-normal [overflow-wrap:anywhere]">
              {t(`appposts.where.choice.${p}`)}
            </span>
          </SegmentedControlItem>
        ))}
      </SegmentedControl>
      <Calm>{t("appposts.where.offHint")}</Calm>
    </Part>
  )
}

function Readers({
  title,
  people,
  busy,
  onChange,
}: {
  title: string
  people: ServerAppMessages["people"]
  busy: boolean
  onChange: (people: string[]) => void
}) {
  if (people.length < 2) return null
  const flip = (id: string, on: boolean) => onChange(people.filter((p) => (p.id === id ? on : p.on)).map((p) => p.id))
  return (
    <>
      <p className="font-medium">{t("appposts.setup.who")}</p>
      <ul aria-label={t("appposts.setup.who")} className="grid w-full min-w-0 grid-cols-2 gap-2 max-md:grid-cols-1">
        {people.map((p) => {
          const name = p.id === "" ? t("appposts.setup.you") : p.name
          return (
            <li key={p.id} className="flex min-h-11 min-w-0 items-center gap-2.5 rounded-xl bg-surface px-3 py-2">
              <ContactAvatar name={p.name || name} size="sm" />
              <span dir="auto" className="min-w-0 flex-1 [overflow-wrap:anywhere]">
                {name}
              </span>
              <Switch
                aria-label={name}
                checked={p.on}
                disabled={busy}
                onCheckedChange={(on) => flip(p.id, on)}
                className="max-md:before:-inset-3.5"
              />
            </li>
          )
        })}
      </ul>
      <Calm>{t("appposts.setup.whoText", { app: title })}</Calm>
    </>
  )
}

const WORDS = {
  messages: {
    title: "appposts.setup.messages",
    waits: "appposts.setup.messagesWait",
    failed: "appposts.setup.messagesFailed",
    silent: "appposts.setup.silentMessage",
  },
  mail: {
    title: "appposts.setup.mail",
    waits: "appposts.setup.mailWaits",
    failed: "appposts.setup.mailFailed",
    silent: "appposts.setup.silentMail",
  },
} as const

function Way({
  kind,
  way,
  title,
  busy,
  onAgain,
  children,
}: {
  kind: Kind
  way: AppPostWay
  title: string
  busy: boolean
  onAgain: () => void
  /** Goes with one that works or waits */
  children?: ReactNode
}) {
  const now = useNow(60_000)
  const words = WORDS[kind]
  if (way.state === "none" || way.state === "hand") return null
  return (
    <Part title={t(words.title)}>
      {way.state === "working" && (
        <p className="-mt-2 font-medium text-ok">
          {way.came ? t("appposts.setup.working", { when: atText(way.came, now) }) : null}
        </p>
      )}
      {way.state === "waiting" && <p className="-mt-2 font-medium text-warn">{t(words.waits)}</p>}
      {way.state === "yours" && <Calm>{t("appposts.setup.yours")}</Calm>}
      {way.state === "failed" && (
        <>
          <p className="text-base font-medium text-danger">{t(words.failed)}</p>
          <p className="max-w-[62ch] text-pretty">
            {t(way.why === "refused" ? "appposts.setup.refused" : words.silent, { app: title })}
          </p>
          <Act variant="neutral" disabled={busy} onClick={onAgain}>
            {t("common.action.retry")}
          </Act>
        </>
      )}
      {arrives(way) && children}
    </Part>
  )
}

function Value({ label, value, copies = true }: { label: string; value: string; copies?: boolean }) {
  const { copied, onCopy } = useCopied()
  return (
    <div className="grid min-w-0 grid-cols-[8rem_minmax(0,1fr)] items-center gap-x-3 gap-y-1 max-md:grid-cols-1">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="min-w-0">
        {copies ? (
          <CopyField
            {...kitProps.copyField}
            wrap
            label={label}
            value={value}
            copied={copied === value}
            onCopy={onCopy}
          />
        ) : (
          <span className="inline-flex min-h-11 items-center rounded-xl bg-surface-2 px-3 font-mono">{value}</span>
        )}
      </dd>
    </div>
  )
}

function Steps({ hand, title }: { hand: AppPostHand; title: string }) {
  const { mailHost: host, mailPort, mailTo: to } = hand
  return (
    <div className="grid min-w-0 gap-4 text-sm">
      <ol className="grid min-w-0 list-decimal gap-3 ps-5 marker:font-medium marker:text-muted-foreground">
        <li>{t("appposts.setup.hand.open", { app: title })}</li>
        <li>
          {t("appposts.setup.hand.choose")}
          <dl className="grid min-w-0 gap-2 pt-2">
            <Value label={t("appposts.setup.hand.url")} value={hand.messages} />
            <Value label={t("appposts.setup.hand.token")} value={hand.token} />
            <Value label={t("appposts.setup.hand.priority")} value={String(hand.priority)} copies={false} />
          </dl>
        </li>
        <li>{t("appposts.setup.hand.test")}</li>
      </ol>
      <p className="max-w-[62ch] text-pretty text-muted-foreground select-text [overflow-wrap:anywhere]">
        {t("appposts.setup.hand.mail", { app: title, host, port: String(mailPort), to })}
      </p>
    </div>
  )
}

/** A step Popcan does for the app, followed until it ends. */
function useStep(reload: () => void) {
  const [step, setStep] = useState<{ job: string; kind: "setup" | "test" }>()
  const [asked, setAsked] = useState<"setup" | "test">()
  const look = async () => {
    if (!step) return
    const job = await serverJobsGet({ id: step.job }).catch((e: unknown) => {
      if (e instanceof ApiError && e.status === 404) return undefined
      throw e
    })
    if (works(job)) return
    setStep(undefined)
    reload()
  }
  useQuery(`app-messages-job:${step?.job ?? ""}`, look, step ? JOB_MS : 0)
  const go = (kind: "setup" | "test", ask: () => Promise<AppPostJob>) => {
    setAsked(kind)
    void tried(() => ask().then(({ job }) => setStep({ job, kind }))).then(() => setAsked(undefined))
  }
  return { doing: asked ?? step?.kind, go }
}

function Ways({
  page,
  app,
  title,
  change,
  busy,
  still,
  step: { doing, go },
}: {
  page: ServerAppMessages
  app: string
  title: string
  busy: boolean
  still: boolean
  change: (change: ServerAppMessagesChange) => void
  step: ReturnType<typeof useStep>
}) {
  const { messages, mail, hand } = page
  const ways = [messages, mail]
  const is = (state: AppPostWay["state"]) => ways.some((w) => w.state === state)
  const live = ways.some(arrives)
  const setup = () => go("setup", () => serverAppsMessagesSetup({ app }))
  const test = () => go("test", () => serverAppsMessagesTry({ app }))
  if (still)
    return (
      <>
        <Where place={page.place} busy={busy} onChange={(place) => change({ place })} />
        {arrives(messages) && page.people.length > 1 && (
          <Part title={t("appposts.setup.messages")}>
            <Readers title={title} people={page.people} busy={busy} onChange={(people) => change({ people })} />
          </Part>
        )}
      </>
    )
  if (doing === "setup" || is("begun")) return <p role="status">{t("appposts.setup.begun")}</p>
  if (is("elsewhere")) return <Calm>{t("appposts.setup.elsewhere", { app: title })}</Calm>
  if (ways.every((w) => w.state === "none")) return <Calm>{t("appposts.setup.none", { app: title })}</Calm>
  if (is("new"))
    return (
      <div className="grid justify-items-start gap-3">
        <p className="max-w-[62ch] text-pretty">
          {t(hand ? "appposts.setup.hand.new" : "appposts.setup.new", { app: title })}
        </p>
        <Act variant="neutral" onClick={setup}>
          {t(hand ? "appposts.setup.hand.start" : "appposts.setup.newDo")}
        </Act>
      </div>
    )
  const again = (way: AppPostWay) => (way.why === "silent" && way.tests ? test : setup)
  return (
    <>
      {live && <Where place={page.place} busy={busy} onChange={(place) => change({ place })} />}
      <Way kind="messages" way={messages} title={title} busy={doing !== undefined} onAgain={again(messages)}>
        <Readers title={title} people={page.people} busy={busy} onChange={(people) => change({ people })} />
      </Way>
      <Way kind="mail" way={mail} title={title} busy={doing !== undefined} onAgain={again(mail)}>
        <Calm>{t("appposts.setup.mailText")}</Calm>
      </Way>
      {hand && !live && (
        <>
          <p className="max-w-[62ch] text-pretty">{t("appposts.setup.hand.lead", { app: title })}</p>
          <Steps hand={hand} title={title} />
          <p role="status" className="rounded-xl bg-warn-soft px-3 py-2.5 font-medium text-warn">
            {t("appposts.setup.hand.waits", { app: title })}
          </p>
        </>
      )}
      {hand && live && (
        <details className="min-w-0">
          <summary className="min-h-8 cursor-pointer py-1 font-medium max-md:min-h-11">
            {t("appposts.setup.hand.fold", { app: title })}
          </summary>
          <div className="pt-3">
            <Steps hand={hand} title={title} />
          </div>
        </details>
      )}
      {doing === "test" ? (
        <p role="status" className="text-muted-foreground">
          {t("appposts.setup.testing", { app: title })}
        </p>
      ) : (
        ways.some((w) => w.tests && arrives(w)) && (
          <div>
            <Act onClick={test}>{t("appposts.setup.test")}</Act>
          </div>
        )
      )}
    </>
  )
}

/** Whether what an app writes reaches Popcan, where it goes and who gets it. */
export function AppMessages({ detail }: { detail: Pick<ServerAppDetail, "id" | "title"> & { code?: string } }) {
  const { id: app } = detail
  // Without its disk or its data an app can neither be set up nor asked for a test.
  const still = isDiskAway(detail) || lacksData(detail)
  const q = useQuery(`server-app-messages:${app}`, () => serverAppsMessages({ app }), SLOW_MS)
  const step = useStep(q.reload)
  const [busy, setBusy] = useState(false)
  const [answer, setAnswer] = useState<{ page: ServerAppMessages; at: number | undefined }>()
  const section = useRef<HTMLElement>(null)
  const page = answer && answer.at === q.updated ? answer.page : q.data
  const ready = page !== undefined
  useEffect(() => {
    if (ready && window.location.hash === `#${MESSAGES_PART}`) section.current?.scrollIntoView({ block: "start" })
  }, [ready])
  if (!page || (still && ![page.messages, page.mail].some(arrives))) return null
  const change = (to: ServerAppMessagesChange) => {
    setBusy(true)
    void tried(() => serverAppsMessagesSet({ app }, to).then((next) => setAnswer({ page: next, at: q.updated }))).then(
      () => setBusy(false),
    )
  }
  return (
    <section
      ref={section}
      id={MESSAGES_PART}
      aria-label={t("appposts.setup.both")}
      className="grid min-w-0 scroll-mt-4 gap-3 text-sm"
    >
      <h3 className="text-title font-medium">{t("appposts.setup.both")}</h3>
      <Ways page={page} app={app} title={detail.title || app} change={change} busy={busy} still={still} step={step} />
    </section>
  )
}

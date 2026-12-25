import { CallAction, CallActions, CallCard, CallFace, CallSound, TextButton } from "@popcan/ui"
import { Headphones, Mic, MicOff, Phone, PhoneOff } from "lucide-react"
import { useEffect, useRef, useState, type ReactNode } from "react"
import { callsList, numbersOverview } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import type { Call } from "../../lib/call-wire"
import type { PhoneAct, PhoneClient, PhoneSnapshot } from "../../lib/phone"
import { navigate, useLocation } from "../../lib/router"
import { useNarrow } from "../../lib/use-narrow"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { dialRefusal } from "../../pages/calls/calls-model"
import { linePath, talkPath } from "../../pages/calls/paths"
import { settingsPath } from "../../pages/settings/map"
import { Captions } from "./captions"
import { CodeCall } from "./code"
import { lasted, LiveCall, QuietCall, Refused, solid } from "./live"
import {
  canCallAgain,
  choose,
  endedText,
  follow,
  forget,
  leavesAlone,
  needsLine,
  noMemory,
  placeOf,
  problemAgain,
  problemLine,
  problemText,
  type EndedCall,
  type Main,
} from "./model"
import { Corner, Dismiss, Face, Head, nameOf, Say, Smaller, Timer, useLater, type CallProps } from "./parts"

const ASK_MS = 500
const LEAVE_MS = 6000
const BACK_MS = 3000
const FIRST_NAME = 9

type LineOf = (id: string | undefined) => string

/** Whether the browser keeps the microphone closed because the page came without https. */
const insecure = () => !globalThis.isSecureContext

/** The one card of calls over every page. It says one thing at a time and grows only when the owner asks. */
export function Calls({ client, snapshot }: { client: PhoneClient; snapshot: PhoneSnapshot }) {
  const [memory, setMemory] = useState(() => follow(noMemory, snapshot))
  const [seen, setSeen] = useState(snapshot)
  if (seen !== snapshot) {
    setSeen(snapshot)
    setMemory(follow(memory, snapshot))
  }
  const used = snapshot.calls.length + snapshot.waits.length + memory.ended.length > 0
  if (!used && !snapshot.confirm && !snapshot.error && !snapshot.stopped && !snapshot.pending) return null
  return <Card client={client} snapshot={snapshot} memory={memory} onForget={(id) => setMemory((m) => forget(m, id))} />
}

function Card({
  client,
  snapshot,
  memory,
  onForget,
}: {
  client: PhoneClient
  snapshot: PhoneSnapshot
  memory: ReturnType<typeof follow>
  onForget: (id: string) => void
}) {
  const now = useNow(1000) + snapshot.clockMs
  const narrow = useNarrow()
  const location = useLocation()
  const [asked, setAsked] = useState(false)
  const [focus, setFocus] = useState<string>()
  const [sizes, setSizes] = useState<Readonly<Record<string, boolean>>>({})
  const [given, setGiven] = useState<readonly string[]>([])
  const lines = useQuery("phone:lines", () => numbersOverview())
  const card = useRef<HTMLElement>(null)
  const pressed = useRef(false)
  const asking = snapshot.asking !== undefined
  useLater(asking && !asked, ASK_MS, () => setAsked(true))
  if (!asking && asked) setAsked(false)

  const { main, second, rest } = choose(snapshot, memory, { focus, asked, now })
  const lineOf: LineOf = (id) => {
    const line = lines.data?.lines.find((l) => l.id === id)
    return line ? line.label.trim() || line.number : t("callcard.line")
  }
  useEffect(() => {
    if (pressed.current && document.activeElement === document.body) card.current?.focus({ preventScroll: true })
  })
  if (!main) return null

  const act = main.kind === "microphone" && main.act.why !== "dial" ? main.act.call : undefined
  const shown = main.kind === "call" ? main.call : undefined
  const sizeKey = shown ? `${shown.id}|${shown.by?.kind ?? ""}|${second?.id ?? ""}` : ""
  const talking = narrow && location.startsWith("/calls/talk/")
  const usual =
    shown?.by?.kind === "voicemail" ||
    (shown?.by?.you === true && shown.state === "active" && !shown.wait && (second !== undefined || talking))
  const props = (call: Call): CallProps => ({
    client,
    snapshot,
    call,
    line: lineOf(call.line),
    small: sizes[sizeKey] ?? usual,
    onSmall: (small) => setSizes((s) => ({ ...s, [sizeKey]: small })),
  })
  const code = (call: Call) => ({
    given: given.includes(call.id),
    onGiven: () => setGiven((g) => [...g, call.id]),
    wait: memory.live[call.id]?.wait,
  })
  return (
    <div className="pointer-events-none fixed inset-0 z-50">
      <CallCard
        {...kitProps.callCard}
        ref={card}
        floating
        onClickCapture={() => {
          pressed.current = true
        }}
        className={location.startsWith("/calls") ? "pointer-events-auto md:bottom-20" : "pointer-events-auto"}
      >
        {second && <Second client={client} snapshot={snapshot} call={second} line={lineOf(second.line)} />}
        <Body
          main={main}
          mic={act ? snapshot.calls.find((c) => c.id === act) : undefined}
          client={client}
          snapshot={snapshot}
          secure={lines.data?.hookOrigin}
          known={lines.data !== undefined}
          lineOf={lineOf}
          props={props}
          code={code}
          onForget={(id) => {
            onForget(id)
            setFocus(undefined)
          }}
        />
        {rest.length > 0 && <Rest calls={rest} onShow={setFocus} onDismiss={onForget} />}
      </CallCard>
    </div>
  )
}

function Second({
  client,
  snapshot,
  call,
  line,
}: {
  client: PhoneClient
  snapshot: PhoneSnapshot
  call: Call
  line: string
}) {
  const first = call.name?.split(" ")[0] ?? ""
  return (
    <div className="-mx-4 grid gap-3 border-b border-border px-4 pb-4">
      <Head
        face={<Face call={call} ring="calling" />}
        name={nameOf(call)}
        status={<span role="status">{t("callcard.also", { line })}</span>}
      />
      <CallActions>
        {call.may.includes("decline") && (
          <CallAction onClick={() => client.decline(call.id)}>{t("callcard.decline")}</CallAction>
        )}
        <CallAction
          variant="neutral"
          className="flex-[1.8]"
          disabled={snapshot.pending !== undefined}
          onClick={() => void client.answer(call.id)}
        >
          {first && first.length < FIRST_NAME
            ? t("callcard.endAndAnswerName", { name: first })
            : t("callcard.endAndAnswer")}
        </CallAction>
      </CallActions>
    </div>
  )
}

function restText(call: Call): string {
  const name = nameOf(call)
  if (call.by?.you) return t("callcard.other.mine", { name })
  if (call.by?.kind === "agent") return t("callcard.other.agent", { name })
  if (call.by?.kind === "device") return t("callcard.other.device", { name })
  if (call.by?.kind === "voicemail") return t("callcard.other.voicemail", { name })
  return call.wait ? t("callcard.other.wait", { name }) : t("callcard.other.ring", { name })
}

function Rest({
  calls,
  onShow,
  onDismiss,
}: {
  calls: readonly Call[]
  onShow: (id: string | undefined) => void
  onDismiss: (id: string) => void
}) {
  const [all, setAll] = useState(false)
  return (
    <ul aria-label={t("callcard.other.label")} className="-mx-4 -mb-3 border-t border-border py-1 ps-5 pe-3">
      {(all ? calls : calls.slice(0, 1)).map((call) => (
        <li key={call.id} className="flex min-h-11 min-w-0 items-center gap-2 text-sm text-muted-foreground">
          <span className="flex min-w-0 flex-1 flex-wrap items-center gap-x-1">
            <TextButton
              tone="inherit"
              className="min-h-11 text-pretty [overflow-wrap:anywhere]"
              onClick={() => onShow(call.by?.you ? undefined : call.id)}
            >
              {restText(call)}
            </TextButton>
            {!all && calls.length > 1 && (
              <TextButton className="min-h-11" onClick={() => setAll(true)}>
                {t("callcard.other.more", { count: calls.length - 1 })}
              </TextButton>
            )}
          </span>
          {!call.by?.you && (
            <Dismiss label={t("callcard.dismissOne", { name: nameOf(call) })} onClick={() => onDismiss(call.id)} />
          )}
        </li>
      ))}
    </ul>
  )
}

interface BodyProps {
  main: Main
  mic: Call | undefined
  client: PhoneClient
  snapshot: PhoneSnapshot
  secure: string | undefined
  known: boolean
  lineOf: LineOf
  props: (call: Call) => CallProps
  code: (call: Call) => { given: boolean; onGiven: () => void; wait: EndedCall["wait"] }
  onForget: (id: string) => void
}

function Body({ main, mic, client, snapshot, secure, known, lineOf, props, code, onForget }: BodyProps): ReactNode {
  switch (main.kind) {
    case "confirm":
      return <Cost client={client} snapshot={snapshot} lineOf={lineOf} />
    case "microphone":
      return <Microphone client={client} act={main.act} asks={main.asks} call={mic} secure={secure} known={known} />
    case "dialling":
      return (
        <>
          <Head
            face={<Face call={{ number: main.to }} ring="working" />}
            name={main.to}
            status={<span role="status">{t("callcard.calling", { line: lineOf(main.line) })}</span>}
          />
          <CallActions>
            <CallAction variant="danger-ghost" onClick={() => client.cancelDial()}>
              <PhoneOff aria-hidden />
              {t("callcard.stopCalling")}
            </CallAction>
          </CallActions>
        </>
      )
    case "error":
      return <Problem client={client} snapshot={snapshot} code={main.code} />
    case "tab":
      return <Tab client={client} why={main.why} />
    case "ended": {
      const { call, wait } = main.ended
      if (wait && !(call.by?.you && wait.for === "owner"))
        return (
          <CodeCall
            key={call.id}
            client={client}
            snapshot={snapshot}
            call={call}
            line={lineOf(call.line)}
            small={false}
            onSmall={() => {}}
            {...code(call)}
            wait={wait}
            onClose={() => onForget(call.id)}
          />
        )
      return <Ended key={call.id} client={client} ended={main.ended} onClose={() => onForget(call.id)} />
    }
    default:
      return (
        <Live
          key={main.call.id}
          {...props(main.call)}
          code={code(main.call)}
          secure={secure}
          known={known}
          onClose={() => onForget(main.call.id)}
        />
      )
  }
}

function micHelp(secure: string | undefined, asks: boolean, dials: boolean): string {
  if (insecure()) return t(secure?.startsWith("https:") ? "callcard.mic.httpsAbout" : "callcard.mic.httpsNone")
  if (asks) return t(dials ? "callcard.mic.askCall" : "callcard.mic.askAbout")
  return t(dials ? "callcard.mic.blockedCall" : "callcard.mic.blockedAbout")
}

function Live({
  code,
  secure,
  known,
  onClose,
  ...props
}: CallProps & {
  code: ReturnType<BodyProps["code"]>
  secure: string | undefined
  known: boolean
  onClose: () => void
}) {
  const { client, snapshot, call, line, small, onSmall } = props
  const place = placeOf(call, snapshot.silent)
  const [lost, setLost] = useState(false)
  const [back, setBack] = useState(false)
  if (place === "lost" && !lost) setLost(true)
  if (place === "active" && lost) {
    setLost(false)
    setBack(true)
  }
  useLater(back, BACK_MS, () => setBack(false))
  switch (place) {
    case "ringing":
      return <Ringing {...props} />
    case "connecting":
      return (
        <>
          <Head
            face={<Face call={call} ring="working" />}
            name={nameOf(call)}
            status={
              <span role="status">
                {call.direction === "out" ? t("callcard.calling", { line }) : t("callcard.connecting")}
              </span>
            }
            detail={call.name ? call.number : undefined}
          />
          <CallActions>
            <CallAction variant="danger-ghost" onClick={() => client.hangup(call.id)}>
              <PhoneOff aria-hidden />
              {call.direction === "out" ? t("callcard.stopCalling") : t("callcard.hangUp")}
            </CallAction>
          </CallActions>
        </>
      )
    case "active":
      return <LiveCall {...props} back={back} {...code} />
    case "lost":
      return <QuietCall client={client} snapshot={snapshot} call={call} silent={false} />
    case "silent":
      return (
        <QuietCall
          client={client}
          snapshot={snapshot}
          call={call}
          silent
          micText={snapshot.error === "microphone" && (known || !insecure()) ? micHelp(secure, false, true) : undefined}
        />
      )
    case "code":
      return (
        <CodeCall
          client={client}
          snapshot={snapshot}
          call={call}
          line={line}
          small={small}
          onSmall={onSmall}
          {...code}
          onClose={onClose}
        />
      )
    default:
      return <Held {...props} onClose={onClose} />
  }
}

function Ringing({ client, snapshot, call, line, small, onSmall }: CallProps) {
  const busy = snapshot.pending !== undefined
  const answer = () => void client.answer(call.id)
  const decline = call.may.includes("decline") ? () => client.decline(call.id) : undefined
  const face = <Face call={call} ring={busy ? "working" : "calling"} />
  const about = snapshot.about
  const refused = about && about.why !== "dial" && about.call === call.id ? snapshot.error : undefined
  if (small && !refused)
    return (
      <Head
        face={face}
        name={nameOf(call)}
        onOpen={() => onSmall(false)}
        status={<span role="status">{t("callcard.incomingApp")}</span>}
        end={
          <>
            {decline && (
              <Corner label={t("callcard.decline")} onClick={decline} className="bg-hover text-foreground">
                <PhoneOff aria-hidden />
              </Corner>
            )}
            <Corner label={t("callcard.answer")} disabled={busy} onClick={answer} className={solid}>
              <Phone aria-hidden />
            </Corner>
          </>
        }
      />
    )
  return (
    <>
      <Head
        face={face}
        name={nameOf(call)}
        status={
          <span role="status">
            {busy ? t("callcard.connecting") : call.line ? t("callcard.incoming", { line }) : t("callcard.incomingApp")}
          </span>
        }
        detail={call.name ? call.number : call.number ? t("callcard.notInContacts") : t("callcard.hidesNumber")}
        end={refused ? undefined : <Smaller onClick={() => onSmall(true)} />}
      />
      <Refused client={client} code={refused} />
      <CallActions>
        {decline && <CallAction onClick={decline}>{t("callcard.decline")}</CallAction>}
        <CallAction variant="neutral" loading={snapshot.pending === "answer"} disabled={busy} onClick={answer}>
          <Phone aria-hidden />
          {t("callcard.answer")}
        </CallAction>
      </CallActions>
    </>
  )
}

function heldText(call: Call, line: string): string {
  if (call.by?.kind === "voicemail") return t("callcard.voicemail")
  if (call.by?.kind === "agent")
    return call.by.site ? t("callcard.taskSite", { site: call.by.site }) : t("callcard.task")
  if (call.by?.name) return t("callcard.elsewhereNamed", { device: call.by.name })
  return call.by ? t("callcard.elsewhere") : t("callcard.voicemailOn", { line })
}

/** A call that voicemail, a task or another device has. */
function Held({ client, snapshot, call, line, small, onSmall, onClose }: CallProps & { onClose: () => void }) {
  const can = (a: Call["may"][number]) => call.may.includes(a)
  const busy = snapshot.pending !== undefined
  const hearing = snapshot.hearing === call.id
  const voicemail = call.by?.kind === "voicemail"
  const engaged = snapshot.calls.some((c) => c.by?.you && c.state !== "ended")
  const listen = !engaged && can("listen")
  const take = !engaged && can("take")
  const text = heldText(call, line)
  if (small && !hearing)
    return (
      <Head
        face={<Face call={call} />}
        name={nameOf(call)}
        onOpen={() => onSmall(false)}
        status={<span role="status">{text}</span>}
        end={
          <>
            {listen && (
              <Corner
                label={t("callcard.listen")}
                disabled={busy}
                onClick={() => {
                  onSmall(false)
                  void client.listen(call.id)
                }}
                className="bg-hover text-foreground"
              >
                <Headphones aria-hidden />
              </Corner>
            )}
            <Dismiss onClick={onClose} />
          </>
        }
      />
    )
  const device = call.by?.kind === "device"
  return (
    <>
      <Head
        face={<Face call={call} />}
        name={nameOf(call)}
        status={
          <span className="flex min-w-0 items-center gap-1.5">
            {hearing && <CallSound />}
            <span role="status" className="min-w-0">
              {hearing ? t("callcard.hearing") : text}
            </span>
            {device && <Timer since={call.answered} clockMs={snapshot.clockMs} />}
          </span>
        }
        detail={hearing ? t("callcard.nobodyHears") : voicemail ? t("callcard.voicemailOn", { line }) : undefined}
        end={
          <>
            {device && take && (
              <CallAction className="flex-none" disabled={busy} onClick={() => void client.take(call.id)}>
                {t("callcard.useHere")}
              </CallAction>
            )}
            <Dismiss
              onClick={() => {
                if (hearing) client.stopListening()
                onClose()
              }}
            />
          </>
        }
      />
      {hearing && <Captions call={call} snapshot={snapshot} />}
      {(hearing || listen || (take && !device) || can("hangup")) && (
        <CallActions>
          {hearing ? (
            <CallAction onClick={() => client.stopListening()}>{t("callcard.stopListening")}</CallAction>
          ) : (
            listen && (
              <CallAction disabled={busy} onClick={() => void client.listen(call.id)}>
                {t("callcard.listen")}
              </CallAction>
            )
          )}
          {take && !device && (
            <CallAction disabled={busy} onClick={() => void client.take(call.id)}>
              {t("callcard.takeOver")}
            </CallAction>
          )}
          {can("hangup") && (
            <CallAction variant="danger-ghost" onClick={() => client.hangup(call.id)}>
              {t("callcard.hangUp")}
            </CallAction>
          )}
        </CallActions>
      )}
    </>
  )
}

function Microphone({
  client,
  act,
  asks,
  call,
  secure,
  known,
}: {
  client: PhoneClient
  act: PhoneAct
  asks: boolean
  call: Call | undefined
  secure: string | undefined
  known: boolean
}) {
  const closed = insecure()
  const dials = act.why === "dial"
  const address = secure?.startsWith("https:") ? secure : undefined
  const rings = call?.state === "ringing"
  const title = closed ? t("callcard.mic.https") : asks ? t("callcard.mic.ask") : t("callcard.mic.blocked")
  const leave = () => client.clearError()
  const again = () => {
    if (act.why === "dial") void client.dial(act.line, act.to)
    else if (act.why === "answer") void client.answer(act.call)
    else void client.take(act.call)
  }
  return (
    <>
      <Head
        face={<CallFace name="" icon={asks ? <Mic /> : <MicOff />} ring={asks ? "working" : "none"} />}
        name={title}
        status={
          rings && call ? <span role="status">{t("callcard.mic.ringing", { name: nameOf(call) })}</span> : undefined
        }
        end={rings || asks ? undefined : <Dismiss onClick={leave} />}
      />
      {(!closed || known) && <Say role={rings ? undefined : "status"}>{micHelp(secure, asks, dials)}</Say>}
      {closed && known && (
        <CallActions>
          {address ? (
            <CallAction variant="neutral" asChild>
              <a href={`${address.replace(/\/+$/, "")}${window.location.pathname}`}>{t("callcard.mic.open")}</a>
            </CallAction>
          ) : (
            <CallAction onClick={() => navigate(settingsPath("address"))}>{t("callcard.mic.setUp")}</CallAction>
          )}
        </CallActions>
      )}
      {((rings && call?.may.includes("decline")) || (!closed && !asks)) && (
        <CallActions>
          {rings && call?.may.includes("decline") && (
            <CallAction
              onClick={() => {
                leave()
                client.decline(call.id)
              }}
            >
              {t("callcard.decline")}
            </CallAction>
          )}
          {!closed && !asks && (
            <CallAction variant="neutral" onClick={again}>
              {t("callcard.tryAgain")}
            </CallAction>
          )}
        </CallActions>
      )}
    </>
  )
}

function Cost({ client, snapshot, lineOf }: { client: PhoneClient; snapshot: PhoneSnapshot; lineOf: LineOf }) {
  const c = snapshot.confirm
  if (!c) return null
  return (
    <>
      <Head
        face={<Face call={{ number: c.to }} />}
        name={t(`callcard.cost.${c.reason}`)}
        status={
          <span dir="ltr" className="tabular-nums [overflow-wrap:anywhere]">
            {c.to}
          </span>
        }
        detail={t("callcard.cost.from", { line: lineOf(c.line) })}
      />
      <Say role="status">{t(`callcard.cost.about.${c.reason}`)}</Say>
      <CallActions>
        <CallAction onClick={() => void client.confirmDial(false)}>{t("callcard.cost.leave")}</CallAction>
        <CallAction variant="neutral" onClick={() => void client.confirmDial(true)}>
          {t("callcard.cost.go")}
        </CallAction>
      </CallActions>
    </>
  )
}

function Problem({
  client,
  snapshot,
  code,
}: {
  client: PhoneClient
  snapshot: PhoneSnapshot
  code: Extract<Main, { kind: "error" }>["code"]
}) {
  const about = snapshot.about
  const dial = about?.why === "dial" ? about : undefined
  const call = about && about.why !== "dial" ? snapshot.calls.find((c) => c.id === about.call) : undefined
  const name = dial?.to ?? (call ? nameOf(call) : t("callcard.error.call"))
  return (
    <>
      <Head
        face={
          code === "emergency" || (!dial && !call) ? (
            <CallFace name="" icon={<PhoneOff />} />
          ) : (
            <Face call={call ?? { number: name }} className="opacity-60" />
          )
        }
        name={name}
        status={<span role="alert">{t(problemText(code))}</span>}
        end={<Dismiss onClick={() => client.clearError()} />}
      />
      {dial && (problemAgain(code) || problemLine(code)) && (
        <CallActions>
          {problemLine(code) ? (
            <CallAction
              onClick={() => {
                client.clearError()
                navigate(linePath(dial.line))
              }}
            >
              {t("callcard.openLine")}
            </CallAction>
          ) : (
            <CallAction onClick={() => void client.dial(dial.line, dial.to)}>{t("callcard.again")}</CallAction>
          )}
        </CallActions>
      )}
    </>
  )
}

function Ended({ client, ended, onClose }: { client: PhoneClient; ended: EndedCall; onClose: () => void }) {
  const { call, recorded } = ended
  const refusable = call.reason === "failed" && call.direction === "out" && !call.answered
  const q = useQuery(`calls:ended:${refusable ? call.id : ""}`, () =>
    refusable ? callsList({ limit: 20 }) : Promise.resolve(undefined),
  )
  const refusal = dialRefusal(q.data?.items.find((c) => c.id === call.id))
  useLater(leavesAlone(ended), LEAVE_MS, onClose)
  const actions: ReactNode[] = []
  if (recorded)
    actions.push(
      <CallAction key="recording" onClick={() => navigate(talkPath(call.id, call.id))}>
        {t("callcard.recording")}
      </CallAction>,
    )
  if (needsLine(refusal) && call.line)
    actions.push(
      <CallAction key="line" onClick={() => navigate(linePath(call.line ?? ""))}>
        {t("callcard.openLine")}
      </CallAction>,
    )
  if (canCallAgain(call, refusal))
    actions.push(
      <CallAction
        key="again"
        onClick={() => {
          onClose()
          void client.dial(call.line ?? "", call.number ?? "")
        }}
      >
        {t("callcard.again")}
      </CallAction>,
    )
  return (
    <>
      <Head
        face={<Face call={call} className="opacity-60" />}
        name={nameOf(call)}
        status={<span role="status">{t(endedText(call, refusal))}</span>}
        detail={lasted(call)}
        end={<Dismiss onClick={onClose} />}
      />
      {actions.length > 0 && <CallActions>{actions}</CallActions>}
    </>
  )
}

function Tab({ client, why }: { client: PhoneClient; why: Extract<Main, { kind: "tab" }>["why"] }) {
  return (
    <>
      <Head
        face={<CallFace name="" icon={<Phone />} />}
        name={t(`callcard.tab.${why}`)}
        status={why === "version" ? <span role="status">{t("callcard.tab.versionAbout")}</span> : undefined}
      />
      <CallActions>
        <CallAction onClick={() => (why === "replaced" ? client.comeBack() : window.location.reload())}>
          {t(why === "replaced" ? "callcard.useHere" : "callcard.reload")}
        </CallAction>
      </CallActions>
    </>
  )
}

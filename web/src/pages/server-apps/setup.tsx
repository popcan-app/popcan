import { Field, StatusDot, Textarea, type ButtonProps, type Status } from "@popcan/ui"
import { useEffect, useId, useRef, useState, type ReactNode } from "react"
import { serverAppsSetup, serverAppsSetupGet, type ServerApp, type ServerAppSetup } from "../../api/api.gen"
import { codeOf } from "../../api/problem"
import { t, type MessageKey } from "../../i18n"
import { followLink, navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { writes } from "../../lib/written-here"
import { agentPath, chatPath } from "../addresses"
import { afterNotice } from "../packs/notice"
import { settingsPath } from "../settings/map"
import { Act, Dlg, DlgActions, Group, OpenRow, Row } from "../settings/quiet"
import { tried } from "./bits"
import { serverAppPath } from "./paths"
import {
  cannotText,
  factText,
  isGoing,
  LISTS,
  offerTask,
  offerText,
  pressText,
  provedTexts,
  refusedText,
  setupWords,
  stateText,
  whyText,
} from "./setup-model"

const FAST = 4_000
const SLOW = 30_000
const MAX_WISH = 1000

const none = () => Promise.resolve(undefined)

/** Reads again when mark changes, and keeps what is shown until the answer comes. */
export function useAgain(mark: string, reload: () => void) {
  const seen = useRef(mark)
  useEffect(() => {
    if (seen.current === mark) return
    seen.current = mark
    reload()
  }, [mark, reload])
}

/** How far the setup of an app is. It is read again when mark changes, and often while an agent works. */
export function useSetup(app: string | undefined, mark = "") {
  const [going, setGoing] = useState(false)
  const q = useQuery<ServerAppSetup | undefined>(
    `server-app-setup:${app ?? ""}`,
    () => (app ? serverAppsSetupGet({ app }) : none()),
    app ? (going ? FAST : SLOW) : 0,
  )
  const { reload } = q
  const now = q.data !== undefined && isGoing(q.data)
  if (now !== going) setGoing(now)
  useAgain(mark, reload)
  return q
}

/** Begins a setup or goes on with it, and opens its chat. */
export function useBegin(app: string, before: string | undefined, reload: () => void, choice = "") {
  const [busy, setBusy] = useState(false)
  const running = useRef(false)
  const begin = (wish = "") => {
    if (running.current) return
    running.current = true
    setBusy(true)
    const said = [wish.trim().slice(0, MAX_WISH - choice.length - 1), choice].filter(Boolean).join("\n")
    void tried(async () => {
      try {
        let chat: string | undefined
        await afterNotice(async () => {
          chat = (await serverAppsSetup({ app }, said ? { wish: said } : {})).chat
        })
        if (!chat) return
        if (said || chat !== before) writes(chat, said)
        navigate(chatPath(chat))
      } catch (e) {
        const why = refusedText(codeOf(e))
        throw why === undefined ? e : new Error(why, { cause: e })
      }
    }).then(() => {
      running.current = false
      setBusy(false)
      reload()
    })
  }
  return { busy, begin }
}

export const Goes = ({ to, children, ...look }: { to: string; children: ReactNode } & ButtonProps) => (
  <Act {...look} asChild>
    <a href={to} onClick={followLink}>
      {children}
    </a>
  </Act>
)

const planPath = (app: string) => serverAppPath(app, "change")

const DOTS: Readonly<Record<ServerAppSetup["state"], Status>> = {
  none: "off",
  working: "busy",
  waits: "warn",
  stopped: "off",
  done: "ok",
}

export const SetupDot = ({ s }: { s: ServerAppSetup }) => <StatusDot status={DOTS[s.state]} label={null} />

/** The words why no agent can begin, and where that is changed. */
export function Cannot({ s, id, text = cannotText(s) }: { s: ServerAppSetup; id?: string; text?: string }) {
  return (
    <div className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-2">
      <p id={id} className="max-w-[62ch] text-base text-pretty text-muted-foreground">
        {text}
      </p>
      {s.cannot === "agent" && <Goes to={settingsPath("agents/models")}>{setupWords.toAgents()}</Goes>}
      {s.cannot === "rights" && <Goes to={settingsPath("agents")}>{setupWords.toRights()}</Goes>}
    </div>
  )
}

function Wish({ value, onValue }: { value: string; onValue: (wish: string) => void }) {
  return (
    <Field label={setupWords.wish()} description={setupWords.wishHint()}>
      <Textarea rows={2} maxLength={MAX_WISH} value={value} onChange={(e) => onValue(e.target.value)} />
    </Field>
  )
}

/** The way of the agent on the page of an app that is not installed: its button, and what stands below the head. */
export function useAgentWay(app: string, s: ServerAppSetup | undefined, reload: () => void, choice = "") {
  const about = useId()
  const [wish, setWish] = useState("")
  const { busy, begin } = useBegin(app, s?.chat, reload, s?.noWish ? "" : choice)
  const big = { size: "lg", variant: "neutral" } as const
  if (!s)
    return {
      press: (
        <Act {...big} loading>
          {t("serverapps.setup.start")}
        </Act>
      ),
      below: null,
    }
  const going = isGoing(s)
  const press =
    going && s.state === "waits" && s.plan ? (
      <Goes {...big} to={planPath(app)}>
        {setupWords.lookAtPlan()}
      </Goes>
    ) : going && s.chat ? (
      <Goes {...big} to={chatPath(s.chat)}>
        {setupWords.openChat()}
      </Goes>
    ) : (
      <Act {...big} loading={busy} disabled={!s.can} aria-describedby={about} onClick={() => begin(wish)}>
        {pressText(s)}
      </Act>
    )
  const below = (
    <div className="grid max-w-[62ch] min-w-0 gap-5">
      {s.state !== "none" && <SetupNow app={app} s={s} />}
      {!going &&
        (s.can ? (
          <p id={about} className="text-base text-pretty text-muted-foreground">
            {setupWords.does(s)}
          </p>
        ) : (
          <Cannot id={about} s={s} />
        ))}
      {s.can && !s.noWish && !going && s.state !== "stopped" && <Wish value={wish} onValue={setWish} />}
    </div>
  )
  return { press, below }
}

/** Where the setup is now, with the way to its chat. */
export function SetupNow({ app, s, reload }: { app: string; s: ServerAppSetup; reload?: () => void }) {
  const { busy, begin } = useBegin(app, s.chat, reload ?? (() => undefined))
  const waits = s.state === "waits" && s.plan !== undefined
  const why = whyText(s)
  return (
    <section
      role="group"
      aria-label={t("serverapps.setup.title")}
      className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-3"
    >
      <div className="grid min-w-0 flex-1 basis-60 gap-0.5">
        <p role="status" className="flex items-center gap-2 font-medium">
          <SetupDot s={s} />
          {stateText(s)}
        </p>
        {why && <p className="text-sm text-pretty text-muted-foreground">{why}</p>}
      </div>
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        {reload && waits && (
          <Goes variant="neutral" to={planPath(app)}>
            {setupWords.lookAtPlan()}
          </Goes>
        )}
        {reload && s.state === "stopped" && s.can && (
          <Act variant="neutral" loading={busy} onClick={() => begin()}>
            {pressText(s)}
          </Act>
        )}
        {s.chat && (reload || waits || !isGoing(s)) && <Goes to={chatPath(s.chat)}>{setupWords.openChat()}</Goes>}
      </div>
    </section>
  )
}

interface ReportList {
  name: string
  title: MessageKey
  texts: readonly string[]
}

function Lists({
  id,
  title,
  lists,
  children,
}: {
  id: string
  title: string
  lists: readonly ReportList[]
  children?: ReactNode
}) {
  const full = lists.filter((l) => l.texts.length > 0)
  if (full.length === 0) return null
  return (
    <Group title={title}>
      <div className="grid min-w-0 gap-4 py-3">
        {full.map((l) => (
          <div key={l.name} className="grid min-w-0 gap-1.5">
            <p id={`${id}${l.name}`} className="text-sm font-medium">
              {t(l.title)}
            </p>
            <ul aria-labelledby={`${id}${l.name}`} className="grid list-disc gap-1 ps-4 text-sm text-muted-foreground">
              {l.texts.map((text) => (
                <li key={text} className="[overflow-wrap:anywhere]">
                  <bdi>{text}</bdi>
                </li>
              ))}
            </ul>
          </div>
        ))}
        {children}
      </div>
    </Group>
  )
}

/** What Popcan checked itself, and apart from it what the agent says, as plain text. */
export function SetupFound({ app, s }: { app: Pick<ServerApp, "title">; s: ServerAppSetup }) {
  const id = useId()
  const { facts, report, guide } = s
  const said = report ? LISTS.map(([name, title]) => ({ name, title, texts: report[name] })) : []
  const proved = LISTS.map(([name, title]) => ({ name, title, texts: provedTexts(report?.proved, name) }))
  return (
    <>
      <Lists id={`${id}own-`} title={setupWords.proved()} lists={proved} />
      {facts.length > 0 && (
        <Group title={setupWords.facts()}>
          {facts.map((f) => {
            const { what, is } = factText(f)
            return <Row key={f.code} label={what} value={is} />
          })}
        </Group>
      )}
      <Lists id={id} title={setupWords.report(report?.by || t("agentp.builtIn"))} lists={said}>
        {guide && (
          <details className="min-w-0 text-sm">
            <summary className="min-h-8 cursor-pointer py-1 font-medium max-md:min-h-11">{setupWords.guide()}</summary>
            <p className="whitespace-pre-wrap text-muted-foreground [overflow-wrap:anywhere]">
              <bdi>{guide}</bdi>
            </p>
          </details>
        )}
      </Lists>
      {report && report.offers.length > 0 && (
        <Group title={setupWords.offers()}>
          {report.offers.map((o) => (
            <OpenRow
              key={o.kind + o.text}
              label={offerText(o.kind)}
              hint={<bdi>{o.text}</bdi>}
              onOpen={() => navigate(agentPath(offerTask(o.kind, app)))}
            />
          ))}
        </Group>
      )}
    </>
  )
}

/** The button of an app that is installed. It asks for a wish first, since the page has other things to show. */
export function SetupFurther({ app, s, reload }: { app: string; s: ServerAppSetup; reload: () => void }) {
  const form = useId()
  const [open, setOpen] = useState(false)
  const [wish, setWish] = useState("")
  const { busy, begin } = useBegin(app, s.chat, reload)
  if (isGoing(s) || s.state === "stopped" || s.cannot === "kept") return null
  const name = pressText(s)
  return (
    <Group title={t("serverapps.setup.title")}>
      {s.can ? (
        <OpenRow label={name} hint={setupWords.does(s)} onOpen={() => setOpen(true)} />
      ) : (
        <div className="py-3">
          <Cannot s={s} text={s.cannot === "agent" ? t("serverapps.setup.cannot.agentFurther") : undefined} />
        </div>
      )}
      {open && (
        <Dlg
          onClose={() => setOpen(false)}
          title={name}
          description={setupWords.does(s)}
          footer={
            <DlgActions onCancel={() => setOpen(false)} form={form} busy={busy} label={t("serverapps.setup.short")} />
          }
        >
          <form
            id={form}
            onSubmit={(e) => {
              e.preventDefault()
              begin(wish)
            }}
          >
            {!s.noWish && <Wish value={wish} onValue={setWish} />}
          </form>
        </Dlg>
      )}
    </Group>
  )
}

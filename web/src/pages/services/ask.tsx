import { Button, ChatComposer } from "@popcan/ui"
import { useRef, useState } from "react"
import { agentChatCreate, agentConnections, agentStatus, type McpService } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { ErrorLine, errorText } from "../../lib/act"
import { dayTime } from "../../lib/day-time"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { writes } from "../../lib/written-here"
import { chatPath, MAX_PROMPT } from "../addresses"
import { StartProblem } from "../home-composer"
import { OpenRow, Page, rows, Section, State } from "./bits"
import { buildPath, servicePath } from "./model"

export interface Sent {
  chat: string
  wish: string
  since: number
}

const FIRST = [
  ["services.started.write", "services.started.writeAbout"],
  ["services.started.look", "services.started.lookAbout"],
  ["services.started.key", "services.started.keyAbout"],
] as const

const LATER = [
  ["services.started.test", "services.started.testAbout"],
  ["services.started.allow", "services.started.allowAbout"],
  ["services.started.stay", "services.started.stayAbout"],
] as const

/** An agent is at work on a service: what it was asked, where it talks, and what comes next. */
export function Started({
  title,
  wish,
  chat,
  since,
  change = false,
  parent,
  now,
}: {
  title: string
  wish?: string
  chat?: string
  since: number
  change?: boolean
  parent?: { label: string; path: string }
  now: number
}) {
  return (
    <Page title={title} parent={parent}>
      <div className="grid min-w-0 gap-3">
        {wish && (
          <blockquote
            className="border-s-2 border-border ps-4 text-sm [overflow-wrap:anywhere] text-muted-foreground"
            dir="auto"
          >
            {wish}
          </blockquote>
        )}
        <div className="text-sm">
          <State status="busy">{t("services.started.since", { time: dayTime(since, now) })}</State>
        </div>
        {chat && (
          <div className="pt-2">
            <Button variant="neutral" size="lg" onClick={() => navigate(chatPath(chat))}>
              {t("services.started.open")}
            </Button>
          </div>
        )}
      </div>
      <Section title={t("services.started.next")}>
        <ol className={rows}>
          {(change ? LATER : FIRST).map(([label, line], index) => (
            <li key={label} className="flex min-h-13 gap-4 py-2.5">
              <span aria-hidden className="w-4 shrink-0 text-sm text-muted-foreground tabular-nums">
                {index + 1}
              </span>
              <span className="grid min-w-0 gap-px">
                <span className="text-sm font-medium">{t(label)}</span>
                <span className="text-xs text-muted-foreground">{t(line)}</span>
              </span>
            </li>
          ))}
        </ol>
      </Section>
    </Page>
  )
}

function useAsk(prompt: (wish: string) => string, start = "") {
  const [text, setText] = useState(start)
  const [sent, setSent] = useState<Sent>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const status = useQuery("agent-status", () => agentStatus(), 10_000)
  const connections = useQuery("agent-connections", () => agentConnections(), 30_000)
  const send = (wish: string) => {
    if (busy || !wish.trim()) return
    setBusy(true)
    setError(undefined)
    const asked = prompt(wish.trim())
    agentChatCreate({ text: asked })
      .then((chat) => {
        writes(chat.id, asked)
        setSent({ chat: chat.id, wish: wish.trim(), since: chat.createdAt })
      })
      .catch((e: unknown) => setError(errorText(e)))
      .finally(() => setBusy(false))
  }
  const problem =
    status.data?.ready === false ? <StartProblem status={status.data} connections={connections.data} /> : undefined
  return { text, setText, sent, busy, error, send, problem }
}

const MAX_WISH = MAX_PROMPT - 200

const IDEAS = [
  ["services.create.idea.bins", "services.create.idea.binsText"],
  ["services.create.idea.list", "services.create.idea.listText"],
  ["services.create.idea.points", "services.create.idea.pointsText"],
] as const

export function NewService({ now }: { now: number }) {
  const ask = useAsk((wish) => t("services.create.prompt", { wish }))
  const box = useRef<HTMLTextAreaElement>(null)
  if (ask.sent) return <Started title={t("services.started.title")} {...ask.sent} now={now} />
  return (
    <Page title={t("services.create.title")} short={t("services.new")} lead={t("services.create.about")}>
      <div className="grid min-w-0 gap-5">
        <div className="grid min-w-0 gap-2">
          <ChatComposer
            {...kitProps.chatComposer}
            variant="borderless"
            label={t("services.create.label")}
            placeholder={t("services.create.placeholder")}
            sendLabel={t("services.create.send")}
            maxLength={MAX_WISH}
            inputRef={box}
            value={ask.text}
            onValueChange={ask.setText}
            clearOnSend={false}
            disabled={ask.busy}
            busyReason={ask.problem}
            onSend={ask.send}
          />
          <ErrorLine text={ask.error} />
        </div>
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          <span className="text-sm text-muted-foreground">{t("services.create.example")}</span>
          {IDEAS.map(([label, wish]) => (
            <Button
              key={label}
              variant="ghost"
              className="rounded-full inset-ring inset-ring-border"
              onClick={() => {
                ask.setText(t(wish))
                box.current?.focus()
              }}
            >
              {t(label)}
            </Button>
          ))}
        </div>
      </div>
      <ul className={rows}>
        <OpenRow
          label={t("services.create.tools")}
          line={t("services.create.toolsAbout")}
          onClick={() => navigate(buildPath)}
        />
      </ul>
    </Page>
  )
}

export function AskChange({ service, start = "", now }: { service: McpService; start?: string; now: number }) {
  const ask = useAsk((wish) => t("services.change.prompt", { name: service.name, wish }), start)
  const { title } = service
  const parent = { label: title, path: servicePath(service.name) }
  if (ask.sent)
    return <Started change title={t("services.started.change", { title })} {...ask.sent} parent={parent} now={now} />
  return (
    <Page
      title={t("services.change.title", { title })}
      short={t("services.change.short")}
      lead={t("services.change.about")}
      parent={parent}
    >
      <div className="grid min-w-0 gap-2">
        <ChatComposer
          {...kitProps.chatComposer}
          variant="borderless"
          label={t("services.change.label")}
          placeholder={t("services.change.placeholder")}
          sendLabel={t("services.create.send")}
          maxLength={MAX_WISH}
          value={ask.text}
          onValueChange={ask.setText}
          clearOnSend={false}
          disabled={ask.busy}
          busyReason={ask.problem}
          onSend={ask.send}
        />
        <ErrorLine text={ask.error} />
      </div>
    </Page>
  )
}

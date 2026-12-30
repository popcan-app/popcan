import { createContext, use, useEffect, useRef, type ReactNode } from "react"
import { inboxGet, signinGet } from "../../api/api.gen"
import { inboxItemOf, type AskCardData } from "../../cards/ask-model"
import { AskOutcome } from "../../cards/ask-form"
import { t } from "../../i18n"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { Ended } from "./bits"
import { settledOf, signInSettled } from "./request"

const LIVE_MS = 5_000

/** What of a chat waits for the owner. When it changes, its history reads again how a question ended. */
export const Waits = createContext("")

function Card({ children }: { children: ReactNode }) {
  return (
    <div className="p-3">
      <div className="min-w-0 border-s-2 border-border py-0.5 ps-3">{children}</div>
    </div>
  )
}

/** Questions the owner answered while the agent's call still waited, at the place of that call. */
export function AskAnswers({ rows }: { rows: readonly (readonly [string, string])[] }) {
  return (
    <Card>
      <div className="grid min-w-0 gap-3">
        {rows.map(([question, said]) => (
          <Ended key={question} title={question} settled={{ outcome: "answered", text: said, said }} />
        ))}
      </div>
    </Card>
  )
}

/** A question in the history of a chat: what was asked and how it ended. The answer itself is given under the chat. */
export function AskState({ asked }: { asked: AskCardData }) {
  const id = inboxItemOf(asked.link)
  if (id) return <LiveAsk asked={asked} id={id} />
  return (
    <div className="grid min-w-0 gap-1 p-3">
      <p className="text-sm text-muted-foreground">{asked.title}</p>
      {asked.status === "pending" ? (
        <p className="text-sm">{t("cards.ask.below")}</p>
      ) : (
        <AskOutcome status={asked.status} />
      )}
    </div>
  )
}

function LiveAsk({ asked, id }: { asked: AskCardData; id: string }) {
  const now = useNow(LIVE_MS)
  const { data, reload } = useQuery(`ask:${id}`, () => inboxGet({ id }), LIVE_MS)
  const waits = use(Waits)
  const before = useRef(waits)
  useEffect(() => {
    if (before.current !== waits) reload()
    before.current = waits
  }, [waits, reload])
  return (
    <Card>
      <Ended title={asked.title} settled={data && settledOf(data, now)} below={t("cards.ask.below")} />
    </Card>
  )
}

export function SignInState({ id }: { id: string }) {
  const now = useNow(LIVE_MS)
  const { data } = useQuery(`signin:${id}`, () => signinGet({ id }), LIVE_MS)
  const title = data
    ? t("cards.signin.title", { name: data.label || data.package || data.site || "" })
    : t("signin.title")
  return (
    <Card>
      <Ended title={title} settled={data && signInSettled(data, now)} below={t("signin.below")} />
    </Card>
  )
}

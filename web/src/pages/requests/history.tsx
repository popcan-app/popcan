import { inboxGet, signinGet } from "../../api/api.gen"
import { inboxItemOf, type AskCardData } from "../../cards/ask-model"
import { AskOutcome } from "../../cards/ask-form"
import { t } from "../../i18n"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { OutcomeLine } from "./bits"
import { settledOf, signInSettled, type Settled } from "./request"

const LIVE_MS = 5_000

function Ended({ title, settled, below }: { title: string; settled: Settled | undefined; below: string }) {
  return (
    <div className="p-3">
      <div className="grid min-w-0 gap-1 border-s-2 border-border py-0.5 ps-3">
        <p dir="auto" className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]">
          {title}
        </p>
        {settled ? <OutcomeLine settled={settled} /> : <p className="text-sm">{below}</p>}
      </div>
    </div>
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
  const { data } = useQuery(`ask:${id}`, () => inboxGet({ id }), LIVE_MS)
  return <Ended title={asked.title} settled={data && settledOf(data, now)} below={t("cards.ask.below")} />
}

export function SignInState({ id }: { id: string }) {
  const now = useNow(LIVE_MS)
  const { data } = useQuery(`signin:${id}`, () => signinGet({ id }), LIVE_MS)
  const title = data
    ? t("cards.signin.title", { name: data.label || data.package || data.site || "" })
    : t("signin.title")
  return <Ended title={title} settled={data && signInSettled(data, now)} below={t("signin.below")} />
}

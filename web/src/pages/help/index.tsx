import { useEffect, useState } from "react"
import { ticketsChecks, type TicketHelp } from "../../api/api.gen"
import { t } from "../../i18n"
import { Loaded } from "../../lib/loaded"
import { pollWhileShown } from "../../lib/page-visible"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import type { RouteProps } from "../../routes"
import { HELP_PATH, useHelp } from "../../shell/help"
import { PageShell } from "../../shell/page-shell"
import { Main } from "./main"
import {
  draftOf,
  fromDraft,
  isDirect,
  NOTHING,
  partsOf,
  talkPath,
  TOPIC_WORDS,
  topicOf,
  topicPath,
  withTopic,
  writePath,
} from "./model"
import { TicketView } from "./ticket"
import { TopicView } from "./topic"
import { draftSettled, useDraft } from "./use-draft"
import { WriteView } from "./write"

const POLL_MS = 60_000
const CHECK_MS = 15_000

function Help({ help, query, reload }: { help: TicketHelp; query: URLSearchParams; reload: () => void }) {
  const ticket = query.get("ticket")
  const topic = ticket ? undefined : topicOf(query.get("topic"))
  const writing = topic !== undefined && (query.has("write") || isDirect(topic))
  const [tried, setTried] = useState(() => fromDraft(help.draft))
  if (topic && tried.topic !== topic && (writing || !tried.text.trim())) setTried(withTopic(tried, topic))
  const findings = useQuery(`help-checks-${topic ?? ""}`, () =>
    topic ? ticketsChecks({ topic }, { signal: AbortSignal.timeout(CHECK_MS) }) : Promise.resolve({ checks: [] }),
  )
  const parts = partsOf(tried, help.version, findings.data?.checks ?? [])
  const { unsaved, settle, again, forget } = useDraft(
    help.draft,
    topic && tried.topic === topic ? draftOf(tried, parts) : undefined,
  )

  if (ticket)
    return (
      <TicketView
        key={ticket}
        help={help}
        ticket={ticket}
        draft={tried.text}
        onDraft={(of, text) => {
          setTried({ ...withTopic(tried, of), text })
          navigate(writePath(of))
        }}
        onChanged={reload}
      />
    )
  if (!topic)
    return (
      <PageShell section="help">
        <Main help={help} tried={tried} />
      </PageShell>
    )
  const before = writing && !isDirect(topic) && help.articles.some((a) => a.topic === topic)
  return (
    <PageShell
      section="help"
      pageKey={`help/${topic}/${writing ? "write" : ""}`}
      title={writing ? t("help.write.button") : t(TOPIC_WORDS[topic])}
      onBack={() => navigate(before ? topicPath(topic) : HELP_PATH)}
      backLabel={before ? undefined : t("help.ticket.back")}
    >
      {writing ? (
        <WriteView
          key={topic}
          help={help}
          topic={topic}
          tried={tried}
          parts={parts}
          change={setTried}
          findings={findings}
          unsaved={unsaved}
          settle={settle}
          onSent={(sent) => {
            forget()
            setTried(NOTHING)
            reload()
            navigate(talkPath(sent), true)
          }}
          onRefused={() => {
            again()
            reload()
          }}
        />
      ) : (
        <TopicView help={help} topic={topic} tried={tried} change={setTried} findings={findings} />
      )}
    </PageShell>
  )
}

export default function Page({ match }: RouteProps) {
  const q = useHelp()
  const { reload } = q
  const [since, setSince] = useState<number>()
  useEffect(() => {
    let here = true
    void draftSettled().then(() => {
      if (!here) return
      setSince(Date.now())
      reload()
    })
    const stop = pollWhileShown(reload, POLL_MS)
    return () => {
      here = false
      stop()
    }
  }, [reload])
  const fresh = since !== undefined && q.updated !== undefined && q.updated >= since
  if (q.data && fresh) return <Help help={q.data} query={match.query} reload={reload} />
  return (
    <PageShell section="help">
      <div className="px-4 py-4 md:px-6">
        <Loaded q={{ ...q, data: undefined }}>{() => null}</Loaded>
      </div>
    </PageShell>
  )
}

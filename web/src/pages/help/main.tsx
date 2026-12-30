import { Button, Callout, Empty, Tag } from "@popcan/ui"
import {
  Bot,
  CircleHelp,
  CreditCard,
  Globe,
  KeyRound,
  LifeBuoy,
  MessageSquare,
  Server,
  ShieldAlert,
  Smartphone,
  type LucideIcon,
} from "lucide-react"
import { useState } from "react"
import type { TicketHelp, TicketTalk } from "../../api/api.gen"
import { t } from "../../i18n"
import { when } from "../../lib/format"
import { H2, Line, Lines } from "../../lib/page-parts"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { Column, Notices } from "./bits"
import {
  isEnded,
  stateWord,
  talkPath,
  TOPIC_WORDS,
  topicPath,
  topicsToShow,
  writePath,
  type Topic,
  type Tried,
} from "./model"

const ICONS: Readonly<Record<Topic, LucideIcon>> = {
  phone: Smartphone,
  "sign-in": KeyRound,
  address: Globe,
  agents: Bot,
  calls: MessageSquare,
  apps: Server,
  payment: CreditCard,
  security: ShieldAlert,
  other: CircleHelp,
}

const ENDED = 3

function Talk({ talk, now }: { talk: TicketTalk; now: number }) {
  const state = stateWord(talk.state)
  return (
    <Line
      title={t(TOPIC_WORDS[talk.topic])}
      text={`${talk.number} · ${when(talk.changedAt, now)}`}
      end={
        talk.unread > 0 ? (
          <Tag tone="primary">{t("help.ticket.new", { count: talk.unread })}</Tag>
        ) : state ? (
          <span className="text-muted-foreground">{state}</span>
        ) : undefined
      }
      onOpen={() => navigate(talkPath(talk.ticket))}
    />
  )
}

function Talks({ talks }: { talks: readonly TicketTalk[] }) {
  const now = useNow(60_000)
  const [all, setAll] = useState(false)
  const quiet = talks.filter((o) => isEnded(o) && o.unread === 0)
  const hidden = new Set(all ? [] : quiet.slice(ENDED).map((o) => o.ticket))
  return (
    <section aria-labelledby="help-tickets" className="grid min-w-0 gap-2">
      <H2>
        <span id="help-tickets">{t("help.main.tickets")}</span>
      </H2>
      <Lines>
        {talks
          .filter((o) => !hidden.has(o.ticket))
          .map((o) => (
            <Talk key={o.ticket} talk={o} now={now} />
          ))}
      </Lines>
      {hidden.size > 0 && (
        <Button variant="quiet" className="justify-self-start" onClick={() => setAll(true)}>
          {t("help.ticket.showAll")}
        </Button>
      )}
    </section>
  )
}

export function Main({ help, tried }: { help: TicketHelp; tried: Tried }) {
  const off = help.link === "off"
  const topics = off ? [] : topicsToShow(help)
  const draft = tried.text.trim()
  const other = !off && help.topics.some((o) => o.id === "other" && o.mayWrite)
  return (
    <Column>
      <Notices help={help} />
      {!off && help.line && <Callout tone="neutral" title={help.line} />}
      {(help.talks.length > 0 || (draft && !off)) && (
        <>
          {draft && !off && (
            <Lines>
              <Line
                title={t("help.draft.open")}
                text={<span className="line-clamp-1">{draft}</span>}
                end={<span className="text-muted-foreground">{t("help.draft.empty")}</span>}
                onOpen={() => navigate(writePath(tried.topic ?? "other"))}
              />
            </Lines>
          )}
          {help.talks.length > 0 && <Talks talks={help.talks} />}
        </>
      )}
      {topics.length > 0 ? (
        <section aria-labelledby="help-topics" className="grid min-w-0 gap-3">
          <H2>
            <span id="help-topics">{t("help.main.topics")}</span>
          </H2>
          <ul className="grid min-w-0 grid-cols-2 gap-2 md:grid-cols-3">
            {topics.map(({ id }) => {
              const Icon = ICONS[id]
              return (
                <li key={id} className="grid min-w-0">
                  <button
                    type="button"
                    onClick={() => navigate(topicPath(id))}
                    className="grid min-h-22 min-w-0 content-between gap-3 rounded-2xl bg-surface-2 p-3.5 text-start text-sm font-medium outline-hidden hover:bg-hover focus-visible:outline-2 focus-visible:outline-ring"
                  >
                    <Icon aria-hidden className="size-5 text-muted-foreground" />
                    <span className="min-w-0 [overflow-wrap:anywhere]">{t(TOPIC_WORDS[id])}</span>
                  </button>
                </li>
              )
            })}
          </ul>
          {other && (
            <Button variant="quiet" className="justify-self-start" onClick={() => navigate(writePath("other"))}>
              {t("help.main.notHere")}
            </Button>
          )}
        </section>
      ) : (
        help.link === "on" &&
        !help.line && (
          <Empty icon={<LifeBuoy />} title={t("help.main.none.title")} description={t("help.main.none.text")} />
        )
      )}
    </Column>
  )
}

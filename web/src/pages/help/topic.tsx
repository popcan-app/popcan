import { Button, Tag } from "@popcan/ui"
import { ChevronDown } from "lucide-react"
import { useId, useState } from "react"
import type { TicketArticle, TicketFinding, TicketFindings, TicketHelp } from "../../api/api.gen"
import { t } from "../../i18n"
import { H2, Line, Lines } from "../../lib/page-parts"
import { navigate } from "../../lib/router"
import type { Query } from "../../lib/use-query"
import { doctorName } from "../settings/doctor"
import { Column } from "./bits"
import { whyText, withOpened, withVerdict, writePath, type Topic, type Tried } from "./model"

export type Change = (change: (tried: Tried) => Tried) => void

const TONES = { ok: "ok", warn: "warn", fail: "danger" } as const

function Article({ article, tried, change }: { article: TicketArticle; tried: Tried; change: Change }) {
  const [open, setOpen] = useState(false)
  const id = useId()
  const bad = tried.didNotHelp.includes(article.id)
  const toggle = () => {
    if (!open) change((now) => withOpened(now, article.id))
    setOpen(!open)
  }
  return (
    <li className="min-w-0">
      <h3>
        <button
          type="button"
          aria-expanded={open}
          aria-controls={id}
          onClick={toggle}
          className="-mx-2 flex min-h-12 w-[calc(100%+1rem)] min-w-0 items-center gap-3 rounded-lg px-2 py-2.5 text-start text-sm font-medium outline-hidden hover:bg-hover focus-visible:outline-2 focus-visible:outline-ring"
        >
          <span dir="auto" className="min-w-0 flex-1 [overflow-wrap:anywhere]">
            {article.title}
          </span>
          <ChevronDown aria-hidden className={`size-4 shrink-0 text-muted-foreground ${open ? "rotate-180" : ""}`} />
        </button>
      </h3>
      <div id={id} hidden={!open} className="pb-4">
        <p dir="auto" className="text-sm leading-relaxed whitespace-pre-wrap [overflow-wrap:anywhere]">
          {article.body}
        </p>
        <Button
          size="sm"
          variant="flat"
          aria-pressed={bad}
          className="mt-3"
          onClick={() => change((now) => withVerdict(now, article.id, !bad))}
        >
          {t("help.article.didNotHelp")}
        </Button>
      </div>
    </li>
  )
}

export function Articles({ list, tried, change }: { list: readonly TicketArticle[]; tried: Tried; change: Change }) {
  if (list.length === 0) return null
  return (
    <section aria-labelledby="help-articles" className="grid min-w-0 gap-2">
      <H2>
        <span id="help-articles">{t("help.article.title")}</span>
      </H2>
      <Lines>
        {list.map((a) => (
          <Article key={a.id} article={a} tried={tried} change={change} />
        ))}
      </Lines>
    </section>
  )
}

function Finding({ finding }: { finding: TicketFinding }) {
  return (
    <Line
      title={doctorName(finding.id)}
      text={finding.detail || undefined}
      end={<Tag tone={TONES[finding.result]}>{t(`settings.panel.doctor.status.${finding.result}`)}</Tag>}
    />
  )
}

function Findings({ q }: { q: Query<TicketFindings> }) {
  const checks = q.data?.checks
  if (checks?.length === 0) return null
  const bad = checks?.filter((c) => c.result !== "ok") ?? []
  return (
    <section aria-labelledby="help-checks" className="grid min-w-0 gap-2">
      <H2>
        <span id="help-checks">{t("help.check.title")}</span>
      </H2>
      {bad.length > 0 ? (
        <Lines>
          {bad.map((c) => (
            <Finding key={c.id} finding={c} />
          ))}
        </Lines>
      ) : (
        <p role="status" className="text-sm text-muted-foreground">
          {t(checks ? "help.check.fine" : q.error ? "help.check.failed" : "help.check.looking")}
        </p>
      )}
    </section>
  )
}

/** Articles and checks of a topic, and under them the way to a letter. */
export function TopicView({
  help,
  topic,
  tried,
  change,
  findings,
}: {
  help: TicketHelp
  topic: Topic
  tried: Tried
  change: Change
  findings: Query<TicketFindings>
}) {
  const own = help.topics.find((o) => o.id === topic)
  const why = own?.mayWrite ? undefined : whyText(own?.why, help)
  return (
    <Column>
      <Articles list={help.articles.filter((a) => a.topic === topic)} tried={tried} change={change} />
      <Findings q={findings} />
      {own?.mayWrite ? (
        <Button variant="primary" className="justify-self-start" onClick={() => navigate(writePath(topic))}>
          {t("help.write.button")}
        </Button>
      ) : (
        why && <p className="text-sm text-muted-foreground">{why}</p>
      )}
    </Column>
  )
}

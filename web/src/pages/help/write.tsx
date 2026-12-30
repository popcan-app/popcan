import { Button, Checkbox, Field, Textarea } from "@popcan/ui"
import { useRef, useState, type ReactNode } from "react"
import { linkStatus, ticketsOpen, type TicketFindings, type TicketHelp } from "../../api/api.gen"
import { codeOf } from "../../api/problem"
import { t } from "../../i18n"
import { ErrorLine, errorText } from "../../lib/act"
import { H2 } from "../../lib/page-parts"
import { randomId } from "../../lib/phone"
import { useQuery, type Query } from "../../lib/use-query"
import { doctorName } from "../settings/doctor"
import { Column, Notices, Safety } from "./bits"
import { aboutOf, isDirect, titleOf, tooLongBy, TOPIC_WORDS, whyText, type Part, type Topic, type Tried } from "./model"
import { Articles, type Change } from "./topic"

/** What the server said against a letter, in the words of this page. */
export const sendProblem = (e: unknown, help: TicketHelp): string => whyText(codeOf(e), help) ?? errorText(e)

export function LetterField({
  text,
  limit,
  label,
  rows,
  disabled,
  onChange,
}: {
  text: string
  limit: number
  label: string
  rows: number
  disabled: boolean
  onChange: (text: string) => void
}) {
  const over = tooLongBy(text, limit)
  return (
    <Field label={label} error={over > 0 ? t("help.write.tooLong", { count: over }) : undefined}>
      <Textarea rows={rows} value={text} disabled={disabled} onChange={(e) => onChange(e.currentTarget.value)} />
    </Field>
  )
}

/** One word for one letter: whoever sends the same again after a lost answer does not write it twice. */
export function useOnce(): { word: (letter: object) => string; sent: () => void } {
  const last = useRef({ letter: "", word: "" })
  return {
    word: (letter) => {
      const now = JSON.stringify(letter)
      if (last.current.letter !== now) last.current = { letter: now, word: randomId() }
      return last.current.word
    },
    sent: () => {
      last.current = { letter: "", word: "" }
    },
  }
}

export const maySend = (text: string, limit: number) => text.trim() !== "" && tooLongBy(text, limit) === 0

function partText(help: TicketHelp, { what }: Part): string {
  if ("version" in what) return t("help.about.version", { version: what.version })
  if ("article" in what) return t("help.about.article", { title: titleOf(help.articles, what.article) })
  return t("help.about.check", {
    name: doctorName(what.check.id),
    result: t(`settings.panel.doctor.status.${what.check.result}`),
  })
}

function Always({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-wrap gap-x-2 text-sm">
      <dt className="text-muted-foreground">{label}</dt>
      <dd dir="auto" className="min-w-0 [overflow-wrap:anywhere]">
        {children}
      </dd>
    </div>
  )
}

function GoesAlong({
  help,
  topic,
  parts,
  disabled,
  onChoose,
}: {
  help: TicketHelp
  topic: Topic
  parts: readonly Part[]
  disabled: boolean
  onChoose: (id: string, on: boolean) => void
}) {
  const id = useQuery("help-id", () => linkStatus()).data?.id
  return (
    <section aria-labelledby="help-along" className="grid min-w-0 gap-3">
      <H2>
        <span id="help-along">{t("help.about.legend")}</span>
      </H2>
      <dl className="grid min-w-0 gap-1.5">
        <Always label={t("help.about.topic")}>{t(TOPIC_WORDS[topic])}</Always>
        {id && (
          <Always label={t("help.about.id")}>
            <span className="font-mono text-xs">{id}</span>
          </Always>
        )}
      </dl>
      {parts.length > 0 && (
        <div role="group" aria-labelledby="help-along" className="grid min-w-0 gap-1 max-md:gap-0">
          {parts.map((p) => (
            <Field
              key={p.id}
              layout="choice"
              label={partText(help, p)}
              disabled={disabled}
              className="content-center max-md:min-h-11"
            >
              <Checkbox checked={p.on} onCheckedChange={(on) => onChoose(p.id, on === true)} />
            </Field>
          ))}
        </div>
      )}
    </section>
  )
}

/** The letter with everything that goes along. It can be sent only once all of it is shown. */
export function WriteView({
  help,
  topic,
  tried,
  parts,
  change,
  findings,
  unsaved,
  settle,
  onSent,
  onRefused,
}: {
  help: TicketHelp
  topic: Topic
  tried: Tried
  parts: readonly Part[]
  change: Change
  findings: Query<TicketFindings>
  unsaved: boolean
  /** Waits for a draft that is on its way, so that it cannot come after the letter. */
  settle: () => Promise<void>
  onSent: (ticket: string) => void
  onRefused: () => void
}) {
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<string>()
  const running = useRef(false)
  const once = useOnce()
  const own = help.topics.find((o) => o.id === topic)
  const why = own?.mayWrite ? undefined : (whyText(own?.why, help) ?? t("help.why.mode"))
  const limit = help.limits.text
  const send = async () => {
    if (running.current) return
    running.current = true
    setBusy(true)
    setProblem(undefined)
    try {
      await settle()
      const letter = { topic, text: tried.text, about: aboutOf(parts) }
      const { ticket } = await ticketsOpen({ ...letter, once: once.word(letter) })
      once.sent()
      onSent(ticket)
    } catch (e) {
      setProblem(sendProblem(e, help))
      onRefused()
    } finally {
      running.current = false
      setBusy(false)
    }
  }
  const articles = isDirect(topic) ? help.articles.filter((a) => a.topic === topic) : []
  return (
    <Column>
      <Notices help={help} id={false} />
      {why && !tried.text.trim() ? (
        <p className="text-sm">{why}</p>
      ) : (
        <form
          className="grid min-w-0 gap-6"
          onSubmit={(e) => {
            e.preventDefault()
            void send()
          }}
        >
          <LetterField
            text={tried.text}
            limit={limit}
            label={t("help.write.label")}
            rows={7}
            disabled={busy}
            onChange={(text) => change((now) => ({ ...now, text }))}
          />
          <GoesAlong
            help={help}
            topic={topic}
            parts={parts}
            disabled={busy}
            onChoose={(id, on) => change((now) => ({ ...now, chosen: { ...now.chosen, [id]: on } }))}
          />
          <div className="grid min-w-0 gap-3">
            {why ? <p className="text-sm">{why}</p> : <ErrorLine text={problem} />}
            <div className="flex min-w-0 flex-wrap items-center gap-3">
              <Button
                type="submit"
                variant="primary"
                loading={busy}
                disabled={why !== undefined || findings.loading || !maySend(tried.text, limit)}
              >
                {t("help.write.send")}
              </Button>
              <p role="status" className="min-w-0 text-xs text-muted-foreground">
                {unsaved ? t("help.draft.unsaved") : findings.loading ? t("help.check.looking") : ""}
              </p>
            </div>
            <Safety />
          </div>
        </form>
      )}
      <Articles list={articles} tried={tried} change={change} />
    </Column>
  )
}

export { partText }

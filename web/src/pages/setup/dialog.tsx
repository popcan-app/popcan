import { Button, cn, Dialog, DialogContent } from "@popcan/ui"
import { Ban, Eye, KeyRound, ListChecks, Newspaper, Store, TriangleAlert, Unplug, type LucideIcon } from "lucide-react"
import { useId, useRef, useState, type ReactNode } from "react"
import { t, type MessageKey } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { TEXTS, type AgreementText } from "../agreements-model"
import { Example, NeverSent } from "../settings/sent-parts"
import { Answer } from "./parts"

export type Topic = "microg" | "store" | "limits" | "apps" | "answers" | "traffic" | "popcan" | "stash"
export type Reply = "yes" | "no" | "close"

interface Item {
  title: MessageKey
  text: MessageKey
  source?: readonly [label: MessageKey, url: string]
}

interface Doc {
  title: MessageKey
  lead: MessageKey
  say: MessageKey
  icon: LucideIcon
  paint: string
  items: readonly Item[]
}

export const agreementItems = (text: AgreementText): Item[] => [
  { title: "agreements.part.does", text: text.does },
  { title: "agreements.part.sends", text: text.sends },
  { title: "agreements.part.note", text: text.note },
]

const GREEN = "bg-app-emerald text-app-ink"
const TEAL = "bg-app-teal text-app-ink"

const agreement = (title: MessageKey, id: "microgV1" | "storeV1", icon: LucideIcon): Doc => {
  const text = TEXTS[id]!
  return { title, lead: "agreements.dialog.lead", say: text.say, icon, paint: GREEN, items: agreementItems(text) }
}

const plain: Item = { title: "agreements.stashV1.plainTitle", text: "agreements.stashV1.plain" }

export const DOCS: Readonly<Record<Topic, Doc>> = {
  microg: agreement("agreements.service.google", "microgV1", Unplug),
  store: agreement("agreements.service.store", "storeV1", Store),
  limits: {
    title: "setup.limits.title",
    lead: "setup.limits.lead",
    say: "setup.limits.say",
    icon: TriangleAlert,
    paint: "bg-app-yellow text-app-ink-dark",
    items: [
      { title: "setup.limits.emergencyTitle", text: "setup.limits.emergency" },
      {
        title: "setup.limits.banksTitle",
        text: "setup.limits.banks",
        source: ["setup.limits.banksSource", "https://support.google.com/android/answer/7165974"],
      },
      {
        title: "setup.limits.payTitle",
        text: "setup.limits.pay",
        source: ["setup.limits.paySource", "https://support.google.com/wallet/answer/12200245"],
      },
      { title: "setup.limits.otherTitle", text: "setup.limits.other" },
    ],
  },
  apps: {
    title: "agreements.appsV1.title",
    lead: "agreements.appsV1.lead",
    say: "agreements.appsV1.say",
    icon: Ban,
    paint: "bg-app-orange text-app-ink",
    items: [
      {
        title: "agreements.appsV1.shopsTitle",
        text: "agreements.appsV1.shops",
        source: [
          "agreements.appsV1.source",
          "https://www.amazon.com/gp/help/customer/display.html?nodeId=GLSBYFE9MGKKQXXM",
        ],
      },
      { title: "agreements.appsV1.messengersTitle", text: "agreements.appsV1.messengers" },
      { title: "agreements.appsV1.paymentsTitle", text: "agreements.appsV1.payments" },
      { title: "agreements.appsV1.providerTitle", text: "agreements.appsV1.provider" },
    ],
  },
  answers: {
    title: "setup.answers.title",
    lead: "setup.answers.lead",
    say: "setup.answers.title",
    icon: ListChecks,
    paint: TEAL,
    items: [],
  },
  traffic: {
    title: "setup.traffic.title",
    lead: "setup.traffic.lead",
    say: "setup.traffic.say",
    icon: Eye,
    paint: TEAL,
    items: [
      { title: "setup.traffic.inTitle", text: "setup.traffic.in" },
      { title: "setup.traffic.whereTitle", text: "setup.traffic.where" },
      { title: "setup.traffic.closedTitle", text: "setup.traffic.closed" },
      { title: "setup.traffic.noteTitle", text: "setup.traffic.note" },
    ],
  },
  popcan: {
    title: "setup.popcan.title",
    lead: "setup.popcan.lead",
    say: "setup.popcan.say",
    icon: Newspaper,
    paint: TEAL,
    items: [
      { title: "setup.popcan.alwaysTitle", text: "setup.popcan.always" },
      { title: "setup.popcan.idTitle", text: "setup.popcan.id" },
      { title: "setup.popcan.statisticsTitle", text: "setup.popcan.statistics" },
      { title: "setup.popcan.offTitle", text: "setup.popcan.off" },
    ],
  },
  stash: {
    title: "agreements.stashV1.title",
    lead: "agreements.stashV1.lead",
    say: "agreements.stashV1.say",
    icon: KeyRound,
    paint: "bg-app-sky text-app-ink",
    items: [
      { title: "agreements.stashV1.keyTitle", text: "agreements.stashV1.key" },
      { title: "agreements.stashV1.opensTitle", text: "agreements.stashV1.opens" },
      plain,
      { title: "agreements.stashV1.fineTitle", text: "agreements.stashV1.fine" },
      { title: "agreements.stashV1.neverTitle", text: "agreements.stashV1.never" },
    ],
  },
}

export function Items({ items }: { items: readonly Item[] }) {
  return (
    <dl className="grid min-w-0 gap-4">
      {items.map(({ title, text, source }) => (
        <div key={title} className="grid min-w-0 gap-0.5">
          <dt className="text-title font-medium">{t(title)}</dt>
          <dd className="text-base leading-relaxed text-pretty text-muted-foreground">
            {t(text)}
            {source ? (
              <>
                {" "}
                <a
                  href={source[1]}
                  target="_blank"
                  rel="noreferrer noopener"
                  className="rounded-xs text-foreground underline underline-offset-3 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
                >
                  {t(source[0])}
                </a>
              </>
            ) : null}
          </dd>
        </div>
      ))}
    </dl>
  )
}

const ANSWERS: readonly (readonly [question: MessageKey, ask: MessageKey, own: MessageKey, note?: MessageKey])[] = [
  ["setup.answers.read", "setup.answers.codes", "setup.answers.codes"],
  ["setup.answers.phone", "setup.answers.yes", "setup.answers.yes"],
  ["setup.answers.signIn", "setup.answers.ask", "setup.answers.saved", "setup.answers.signInNote"],
  ["setup.answers.send", "setup.answers.ask", "setup.answers.limit"],
  ["setup.answers.spend", "setup.answers.ask", "setup.answers.ask"],
  ["setup.answers.delete", "setup.answers.ask", "setup.answers.yes"],
]

const cell = (on: boolean) => cn("py-2.5 pe-3 align-top", on ? "font-medium" : "font-normal text-muted-foreground")

const column = (label: MessageKey) => (
  <span aria-hidden className="block text-xs text-muted-foreground sm:hidden">
    {t(label)}
  </span>
)

function SixAnswers({ ask }: { ask: boolean | undefined }) {
  return (
    <table className="w-full table-fixed border-collapse text-start text-base leading-snug">
      <thead className="max-sm:sr-only">
        <tr className="border-b border-border">
          <th scope="col" className="w-[42%] py-2 text-start font-normal text-muted-foreground">
            {t("setup.answers.question")}
          </th>
          <th scope="col" className={cn("text-start", cell(ask === true))}>
            {t("setup.allow.ask")}
          </th>
          <th scope="col" className={cn("text-start", cell(ask === false))}>
            {t("setup.allow.own")}
          </th>
        </tr>
      </thead>
      <tbody className="divide-y divide-border">
        {ANSWERS.map(([question, first, own, note]) => (
          <tr key={question} className="max-sm:grid max-sm:grid-cols-2 max-sm:py-2.5">
            <th
              scope="row"
              className="py-2.5 pe-4 text-start align-top font-normal max-sm:col-span-2 max-sm:py-0 max-sm:pb-1"
            >
              {t(question)}
              {note ? <span className="block text-sm text-muted-foreground">{t(note)}</span> : null}
            </th>
            <td className={cn(cell(ask === true), "max-sm:py-0")}>
              {column("setup.allow.ask")}
              {t(first)}
            </td>
            <td className={cn(cell(ask === false), "max-sm:py-0")}>
              {column("setup.allow.own")}
              {t(own)}
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

function Cover({ icon: Icon, paint, children }: { icon: LucideIcon; paint: string; children: ReactNode }) {
  return (
    <p className={cn("relative flex h-28 items-end overflow-hidden rounded-2xl p-5 max-sm:h-24 max-sm:p-4", paint)}>
      <Icon
        aria-hidden
        size={190}
        strokeWidth={1.7}
        className="absolute -end-6 -bottom-12 -rotate-8 opacity-20 transition-transform duration-500 motion-reduce:transition-none starting:rotate-45"
      />
      <span className="relative max-w-[70%] text-2xl leading-[1.15] font-medium tracking-tight text-balance max-sm:max-w-[80%] max-sm:text-xl">
        {children}
      </span>
    </p>
  )
}

export interface TopicDialogProps {
  topic: Topic | undefined
  /** Which of how many texts this is */
  part?: string
  version?: number
  agreed: boolean
  ask?: boolean
  receiver: string
  onReply: (topic: Topic, reply: Reply) => void
  /** Where the focus goes once it is closed */
  onClosed: () => void
}

export function TopicDialog({ topic, onReply, ...rest }: TopicDialogProps) {
  const [last, setLast] = useState<Topic>("limits")
  if (topic && topic !== last) setLast(topic)
  return (
    <Dialog open={topic !== undefined} onOpenChange={(open) => !open && onReply(last, "close")}>
      <Body key={`${last}:${rest.receiver}`} topic={last} onReply={onReply} {...rest} />
    </Dialog>
  )
}

const LABELS: Partial<Record<Topic, readonly [yes: MessageKey, no: MessageKey]>> = {
  microg: ["agreements.changed.accept", "agreements.changed.decline"],
  store: ["agreements.changed.accept", "agreements.changed.decline"],
  apps: ["setup.agent.agree", "setup.agent.noAgent"],
}

function Body({
  topic,
  part,
  version,
  agreed,
  ask,
  receiver,
  onReply,
  onClosed,
}: Omit<TopicDialogProps, "topic"> & { topic: Topic }) {
  const doc = DOCS[topic]
  const labels = LABELS[topic]
  const [own, setOwn] = useState(agreed)
  const [send, setSend] = useState(agreed)
  const [asked, setAsked] = useState(false)
  const title = useRef<HTMLSpanElement>(null)
  const id = useId()
  const bad = asked && !(own && send)
  const yes = () => {
    if (topic === "apps" && !(own && send)) {
      setAsked(true)
      document.getElementById(own ? `${id}-send` : `${id}-own`)?.focus()
      return
    }
    onReply(topic, "yes")
  }
  const button = "min-h-10 rounded-xl px-5 text-base max-lg:min-h-11"
  const items = doc.items.filter((i) => i !== plain || !window.isSecureContext)
  return (
    <DialogContent
      {...kitProps.dialogContent}
      size="lg"
      showClose
      className="max-lg:max-h-[92dvh] max-lg:[&_[data-slot=dialog-header]_button]:size-11"
      title={
        <span ref={title} tabIndex={-1} className="text-2xl leading-tight font-medium tracking-tight outline-hidden">
          {t(doc.title)}
          {part ? <span className="text-base font-normal text-muted-foreground"> {part}</span> : null}
        </span>
      }
      description={<span className="text-base">{t(doc.lead, { version: version ?? 1 })}</span>}
      onOpenAutoFocus={(event) => {
        event.preventDefault()
        title.current?.focus()
      }}
      onCloseAutoFocus={(event) => {
        event.preventDefault()
        onClosed()
      }}
      footer={
        <>
          {labels && !agreed ? (
            <Button variant="ghost" className={button} onClick={() => onReply(topic, "no")}>
              {t(labels[1])}
            </Button>
          ) : null}
          <Button
            variant="neutral"
            className={button}
            onClick={!labels || agreed ? () => onReply(topic, "close") : yes}
          >
            {t(!labels ? "setup.action.gotIt" : agreed ? "setup.action.close" : labels[0])}
          </Button>
        </>
      }
    >
      <div
        role="region"
        aria-label={t(doc.title)}
        tabIndex={0}
        className="grid min-w-0 gap-5 rounded-2xl pt-2 pb-3 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
      >
        {topic === "answers" ? (
          <>
            <SixAnswers ask={ask} />
            <p className="text-base leading-relaxed text-pretty text-muted-foreground">{t("setup.answers.pages")}</p>
          </>
        ) : (
          <>
            <Cover icon={doc.icon} paint={doc.paint}>
              {t(doc.say)}
            </Cover>
            <Items items={items} />
            {topic === "popcan" ? (
              <>
                <section className="grid gap-2">
                  <h3 className="text-title font-medium">{t("stats.never.title")}</h3>
                  <NeverSent />
                </section>
                <Example />
              </>
            ) : null}
          </>
        )}
        {topic === "apps" ? (
          <div className="grid gap-2">
            <Answer
              id={`${id}-own`}
              type="checkbox"
              name="own"
              title={t("agreements.appsV1.own")}
              checked={own}
              onChange={setOwn}
              invalid={bad && !own ? `${id}-bad` : undefined}
            />
            <Answer
              id={`${id}-send`}
              type="checkbox"
              name="send"
              title={t("agreements.appsV1.send", { receiver })}
              checked={send}
              onChange={setSend}
              invalid={bad && !send ? `${id}-bad` : undefined}
            >
              {t("agreements.appsV1.sendText")}
            </Answer>
            <p id={`${id}-bad`} role="alert" className="text-base text-danger empty:hidden">
              {bad ? t("setup.agent.needBoth") : null}
            </p>
          </div>
        ) : null}
        {topic === "apps" || topic === "limits" ? (
          <p className="text-sm text-muted-foreground">{t("setup.limits.summary")}</p>
        ) : null}
      </div>
    </DialogContent>
  )
}

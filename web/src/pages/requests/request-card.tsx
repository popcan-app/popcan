import { cn, Field, Textarea, type PermissionItem } from "@popcan/ui"
import { Plus } from "lucide-react"
import { useState } from "react"
import type { InboxItem } from "../../api/api.gen"
import { answerText } from "../../cards/ask-model"
import { AskFields, useAskForm } from "../../cards/ask-form"
import { SaveChoice } from "../../cards/sign-in-form"
import { t } from "../../i18n"
import { navigate } from "../../lib/router"
import { PatchView } from "../automation"
import { optionLabel } from "../automation-model"
import { limitPath, stoppedText } from "../settings/send-limits-model"
import { Choices, Facts, Fold, Link, Warning, Words } from "./bits"
import {
  amountOf,
  answersOf,
  isQuoted,
  kindOf,
  letterOf,
  limitLines,
  pairOf,
  rightItems,
  warningOf,
  type Letter as LetterOf,
  type RequestPlace,
} from "./request"
import { Head, Shell, type RequestSize, type ShellProps, type Yes } from "./shell"
import { SignInAsk } from "./sign-in-ask"
import { useRequest, type Request } from "./use-request"

export interface RequestProps {
  item: InboxItem
  size: RequestSize
  place: RequestPlace
  onChanged: () => void
  left?: boolean
}

interface KindProps {
  request: Request
  size: RequestSize
}

type Rest = Pick<ShellProps, "lead" | "children" | "effect" | "after" | "always">

function Base({
  request,
  size,
  yes,
  refuse,
  ...rest
}: KindProps & { yes: Omit<Yes, "label">; refuse?: () => void } & Rest) {
  const { item, now } = request
  const names = answersOf(item)
  return (
    <Shell
      size={size}
      head={<Head item={item} title={item.title} who={item.sender} size={size} now={now} />}
      settled={request.settled}
      acted={request.acted}
      busy={request.busy}
      problem={request.problem}
      yes={{ label: names.yes, ...yes }}
      no={{ label: names.no, onClick: refuse ?? (() => request.decide("deny")) }}
      expiresAt={item.expiresAt}
      now={now}
      voice={item.voiceCode}
      extend={item.canExtend && !request.busy ? request.extend : undefined}
      {...rest}
    />
  )
}

function Body({ item, size }: { item: InboxItem; size: RequestSize }) {
  if (!item.body) return null
  const page = size === "page"
  if (isQuoted(item))
    return (
      <Words by={t("requests.writes", { who: item.sender })} big={page}>
        {item.body}
      </Words>
    )
  return (
    <p
      dir="auto"
      className={cn(
        "min-w-0 whitespace-pre-line [overflow-wrap:anywhere]",
        page ? "text-base leading-relaxed" : "text-sm",
      )}
    >
      {item.body}
    </p>
  )
}

function Details({ item }: { item: InboxItem }) {
  if (!item.details) return null
  return (
    <section aria-label={t("requests.details")} className="grid min-w-0 gap-1">
      <h4 className="text-xs text-muted-foreground">{t("requests.details")}</h4>
      <pre
        dir="auto"
        className="min-w-0 rounded-lg bg-surface-2 px-3 py-2.5 font-mono text-xs leading-relaxed whitespace-pre-wrap [overflow-wrap:anywhere]"
      >
        {item.details}
      </pre>
    </section>
  )
}

function About({ request: { item, settled } }: { request: Request }) {
  const warning = warningOf(item)
  return warning && !settled ? <Warning>{warning}</Warning> : null
}

/** Why Popcan stopped a message that would otherwise go out without a question. */
function Limit({ item }: { item: InboxItem }) {
  const { limit } = item
  if (!limit) return null
  return (
    <div className="grid min-w-0 max-w-140 gap-0.5 text-sm">
      <p className="min-w-0 font-medium [overflow-wrap:anywhere]">{stoppedText(limit)}</p>
      <p className="min-w-0 text-muted-foreground">{t("approvals.send.once")}</p>
      <div>
        <Link onClick={() => navigate(limitPath(limit))}>{t("approvals.send.change")}</Link>
      </div>
    </div>
  )
}

function useAlways({ item, busy }: Request) {
  const [always, setAlways] = useState(false)
  const skill = item.asker.kind === "skill" && kindOf(item) === "send"
  return {
    decision: always ? ("allow-always" as const) : ("allow-once" as const),
    choice: item.canAlways ? (
      <SaveChoice
        label={t(skill ? "requests.always.skill" : "requests.always.agent")}
        note=""
        checked={always}
        busy={busy}
        onChange={setAlways}
      />
    ) : undefined,
    said: item.answer === "allow-always" ? t(skill ? "requests.always.skillSaid" : "requests.always.said") : undefined,
  }
}

export function Amount({ item, size }: { item: InboxItem; size: RequestSize }) {
  const amount = amountOf(item)
  return (
    <div className="grid min-w-0 gap-1">
      <p className="flex min-w-0 flex-wrap items-baseline gap-x-3">
        <bdi
          className={cn(
            "min-w-0 leading-none font-medium tracking-tight tabular-nums [overflow-wrap:anywhere]",
            !amount || size === "brief" ? "text-2xl" : size === "page" ? "text-[2.75rem]" : "text-3xl",
          )}
        >
          {amount ?? t("requests.pay.unknown")}
        </bdi>
        {item.payment?.to && (
          <span className="min-w-0 text-base text-muted-foreground [overflow-wrap:anywhere]">
            {t("requests.pay.to", { name: item.payment.to })}
          </span>
        )}
      </p>
      {limitLines(item).map((line) => (
        <p key={line} className="pt-1 text-sm text-muted-foreground">
          {line}
        </p>
      ))}
    </div>
  )
}

function Pay({ request, size }: KindProps) {
  const { item, decide } = request
  const { decision, choice, said } = useAlways(request)
  return (
    <Base
      request={request}
      size={size}
      lead={
        <>
          <About request={request} />
          <Amount item={item} size={size} />
          {!amountOf(item) && !request.settled && <Warning>{t("requests.pay.anyNote")}</Warning>}
          <Body item={item} size={size} />
          <Details item={item} />
        </>
      }
      effect={item.effect}
      after={choice}
      always={said}
      yes={{ onClick: () => decide(decision) }}
    />
  )
}

export function LetterView({ letter, compact = false }: { letter: LetterOf; compact?: boolean }) {
  return (
    <div className="grid min-w-0 gap-3">
      {!compact && (
        <Facts
          rows={[
            [t("requests.letter.to"), letter.to],
            [t("requests.letter.from"), letter.from],
          ]}
        />
      )}
      <div
        dir="auto"
        className={cn(
          "min-w-0 [overflow-wrap:anywhere]",
          letter.channel === "sms"
            ? "max-w-120 justify-self-start rounded-2xl rounded-es-xs bg-surface-2 px-4 py-3"
            : "rounded-xl bg-surface-2 px-5 py-4 max-md:px-4",
        )}
      >
        {letter.subject && <p className="pb-3 text-base font-medium">{letter.subject}</p>}
        <p className={cn("whitespace-pre-line", compact ? "text-sm" : "text-base leading-relaxed")}>{letter.text}</p>
      </div>
    </div>
  )
}

function Send({ request, size, letter }: KindProps & { letter: LetterOf }) {
  const { item, decide } = request
  const { decision, choice, said } = useAlways(request)
  return (
    <Base
      request={request}
      size={size}
      lead={
        <>
          <About request={request} />
          {!request.settled && <Limit item={item} />}
          <LetterView letter={letter} compact={size === "inline"} />
          {letter.channel === "mail" && <Body item={item} size={size} />}
        </>
      }
      effect={item.effect}
      after={choice}
      always={said}
      yes={{ onClick: () => decide(decision) }}
    />
  )
}

function Plain({ request, size }: KindProps) {
  const { item, decide } = request
  const { decision, choice, said } = useAlways(request)
  return (
    <Base
      request={request}
      size={size}
      lead={
        <>
          <About request={request} />
          {!request.settled && <Limit item={item} />}
          {item.to && <Facts rows={[[t("requests.letter.to"), item.to]]} />}
          <Body item={item} size={size} />
          {item.quote && (
            <Words by={t("requests.writes", { who: item.quote.by || item.sender })} big={size === "page"}>
              {item.quote.text}
            </Words>
          )}
          {item.calendar === "free" && !request.settled && (
            <p className="min-w-0 text-sm text-muted-foreground">{t("requests.about.calendar.free")}</p>
          )}
          <Details item={item} />
        </>
      }
      effect={item.effect}
      after={choice}
      always={said}
      yes={{ danger: item.warning === "deletes", onClick: () => decide(decision) }}
    />
  )
}

function Rights({ items, added = false }: { items: readonly PermissionItem[]; added?: boolean }) {
  return (
    <ul className={cn("min-w-0", added && "border-y border-border")}>
      {items.map((right) => (
        <li
          key={right.id}
          className="flex min-w-0 items-start gap-2.5 py-2.5 text-sm not-first:border-t not-first:border-border"
        >
          <span aria-hidden className="mt-px grid size-4 shrink-0 place-items-center text-muted-foreground">
            {added ? <Plus className="size-4 text-foreground" /> : <span className="size-1 rounded-full bg-current" />}
          </span>
          <span dir="auto" className={cn("min-w-0 [overflow-wrap:anywhere]", added && "font-medium")}>
            {right.label}
          </span>
        </li>
      ))}
    </ul>
  )
}

function Change({ request, size }: KindProps) {
  const { item, answer } = request
  const [yes, no] = pairOf(item) ?? ["", ""]
  const added = rightItems(item.added)
  const kept = rightItems(item.kept)
  return (
    <Base
      request={request}
      size={size}
      lead={
        <>
          <About request={request} />
          <Body item={item} size={size} />
          {item.effect && <p className="max-w-140 min-w-0 text-sm text-muted-foreground">{item.effect}</p>}
          <div className="grid min-w-0 gap-2">
            {added.length > 0 ? (
              <>
                <h4 className="text-sm font-medium">{t("requests.change.new")}</h4>
                <Rights items={added} added />
              </>
            ) : (
              kept.length > 0 && <p className="text-sm">{t("requests.change.noNew")}</p>
            )}
            {kept.length > 0 && (
              <Fold label={t("requests.change.kept", { count: kept.length })}>
                <Rights items={kept} />
              </Fold>
            )}
            {item.details && (
              <Fold label={t("requests.change.code")} start>
                <PatchView patch={item.details} />
              </Fold>
            )}
          </div>
        </>
      }
      yes={{ onClick: () => answer(yes) }}
      refuse={() => answer(no)}
    />
  )
}

const OTHER = "other"

function Choose({ request, size }: KindProps) {
  const { item, answer, busy } = request
  const [value, setValue] = useState(item.options.length > 0 ? "" : OTHER)
  const [own, setOwn] = useState("")
  const options = item.options.map((o, i) => ({ value: `o${i}`, label: optionLabel(o), answer: o }))
  const chosen = options.find((o) => o.value === value)
  const given = value === OTHER ? own.trim() : chosen?.answer
  return (
    <Base
      request={request}
      size={size}
      lead={
        <>
          <About request={request} />
          <Body item={item} size={size} />
          {item.details && <PatchView patch={item.details} />}
        </>
      }
      effect={item.effect}
      yes={{ disabled: !given, onClick: () => given && answer(given) }}
    >
      <div className="grid min-w-0 gap-3">
        {options.length > 0 && (
          <Choices
            label={item.title}
            options={item.allowText ? [...options, { value: OTHER, label: t("requests.answer.other") }] : options}
            value={value}
            busy={busy}
            onValue={setValue}
          />
        )}
        {value === OTHER && (
          <Field label={t("requests.answer.own")} disabled={busy}>
            <Textarea dir="auto" rows={2} maxLength={1000} value={own} onChange={(e) => setOwn(e.target.value)} />
          </Field>
        )}
      </div>
    </Base>
  )
}

function Form({ request, size }: KindProps) {
  const { item, answer, busy } = request
  const fields = item.fields ?? []
  const { check, ...form } = useAskForm(fields)
  return (
    <Base
      request={request}
      size={size}
      lead={
        <>
          <About request={request} />
          <Body item={item} size={size} />
        </>
      }
      effect={item.effect}
      yes={{
        onClick: () => {
          const values = check()
          if (values) answer(answerText({ fields }, values))
        },
      }}
    >
      <AskFields label={item.title} fields={fields} busy={busy} {...form} />
    </Base>
  )
}

function Decided({ item, size, place, onChanged, left }: RequestProps) {
  const request = useRequest(item, place, onChanged, left)
  const props = { request, size }
  const letter = letterOf(request.item)
  switch (kindOf(request.item)) {
    case "pay":
      return <Pay {...props} />
    case "send":
      return letter ? <Send {...props} letter={letter} /> : null
    case "change":
      return <Change {...props} />
    case "choose":
      return <Choose {...props} />
    case "form":
      return <Form {...props} />
    default:
      return <Plain {...props} />
  }
}

/** One request in one of its sizes. What it shows and how it is answered is the same in every place. */
export function RequestView(props: RequestProps) {
  const { item } = props
  return item.kind === "signin" && item.signIn ? (
    <SignInAsk key={item.id} id={item.signIn} {...props} />
  ) : (
    <Decided key={item.id} {...props} />
  )
}

export function RequestCard({ className, ...props }: Omit<RequestProps, "size"> & { className?: string }) {
  return (
    <section
      aria-label={props.item.title}
      className={cn("squircle min-w-0 rounded-2xl bg-surface p-5 inset-ring inset-ring-border max-md:p-4", className)}
    >
      <RequestView {...props} size="card" />
    </section>
  )
}

/** Beside the picture of the phone, between two lines. */
export function RequestBeside({ full, ...props }: Omit<RequestProps, "size" | "place"> & { full?: boolean }) {
  return (
    <section aria-label={props.item.title} className="min-w-0 border-y border-border py-4 max-lg:py-3">
      <RequestView {...props} place="app" size={full ? "card" : "brief"} />
    </section>
  )
}

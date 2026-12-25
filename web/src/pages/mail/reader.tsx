import { AlertDialog, AlertDialogContent, Button, cn, LoadError, Progress, Skeleton, StepTrack } from "@popcan/ui"
import { Check, Copy, Paperclip, Smartphone, TriangleAlert } from "lucide-react"
import { useState, type ReactNode } from "react"
import {
  mailMessagesGet,
  mailMessagesOpenLink,
  walletParcel,
  type Code,
  type MailAccount,
  type MailAddress,
  type MailMessage,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { copy, errorText } from "../../lib/act"
import { clock, dateTime, dayOf, shortDate } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { parcelSource } from "../wallet-model"
import { codeFor, codeOf, countdown, remaining, senderName } from "./mail-model"
import { soft, tallButtons, tap } from "./parts"

const column = "mx-auto w-full max-w-170 px-8 max-md:px-4"

function Band({ label, children }: { label: string; children: ReactNode }) {
  return (
    <section aria-label={label} className="grid min-w-0 gap-4 border-y border-border py-5">
      {children}
    </section>
  )
}

function CodeBand({ code, live }: { code: string; live: Code | undefined }) {
  const now = useNow(1000)
  const [copied, setCopied] = useState(false)
  const left = live ? remaining(live, now) : 0
  return (
    <Band label={t("mailp.code.word")}>
      <div className="flex min-w-0 flex-wrap items-center justify-between gap-x-6 gap-y-4">
        <div className="grid min-w-0 gap-1">
          <p
            dir="ltr"
            className={cn(
              "font-mono text-3xl leading-tight tracking-wider tabular-nums [overflow-wrap:anywhere]",
              left === 0 && "text-muted-foreground",
            )}
          >
            {code}
          </p>
          <p className="text-sm text-muted-foreground tabular-nums">
            {left > 0 ? t("mailp.code.left", { time: countdown(left) }) : t("mailp.code.old")}
          </p>
        </div>
        <Button
          variant={left > 0 ? "neutral" : "ghost"}
          size="lg"
          className={cn("min-w-32 max-md:w-full", tap, left === 0 && "bg-hover")}
          onClick={() => copy(code, () => setCopied(true))}
        >
          {copied ? <Check aria-hidden /> : <Copy aria-hidden />}
          <span role="status">{copied ? t("mailp.code.copied") : t("mailp.code.copy")}</span>
        </Button>
      </div>
      {live && left > 0 && (
        <Progress
          value={left}
          max={Math.max(live.totalSeconds, 1)}
          label={t("mailp.code.time")}
          tone="ok"
          className="h-0.5"
        />
      )}
    </Band>
  )
}

type LinkState = "idle" | "opening" | "opened" | "off" | "refused" | "failed"

function LinkBand({ id, site, doubtful }: { id: string; site: string; doubtful: boolean }) {
  const [state, setState] = useState<LinkState>("idle")
  const [error, setError] = useState("")
  const [asking, setAsking] = useState(false)
  const open = () => {
    setState("opening")
    mailMessagesOpenLink({ id })
      .then(() => setState("opened"))
      .catch((e: unknown) => {
        const code = codeOf(e)
        setError(errorText(e))
        setState(code === "phone" ? "off" : code === "link-refused" ? "refused" : "failed")
      })
  }
  const press = () => (doubtful ? setAsking(true) : open())
  const failed = state === "off" || state === "refused" || state === "failed"
  const words = {
    idle: t(doubtful ? "mailp.link.doubtful" : "mailp.link.once"),
    opening: t("mailp.link.opening"),
    opened: t("mailp.link.opened"),
    off: t("mailp.link.off"),
    refused: t("mailp.link.refused"),
    failed: error,
  }[state]
  return (
    <Band label={t("mailp.link.word")}>
      <div className="flex min-w-0 flex-wrap items-center justify-between gap-x-6 gap-y-4">
        <div className="grid min-w-0 flex-1 basis-60 gap-1">
          <p className="text-md font-medium [overflow-wrap:anywhere]">
            <span className="font-normal text-muted-foreground">{t("mailp.link.to")} </span>
            <bdi>{site}</bdi>
          </p>
          <p
            role="status"
            className={cn(
              "flex min-w-0 items-start gap-1.5 text-sm text-muted-foreground",
              failed && "text-danger",
              state === "opened" && "text-ok",
            )}
          >
            {failed && <TriangleAlert aria-hidden className="mt-0.5 size-3.5 shrink-0" />}
            {state === "opened" && <Check aria-hidden className="mt-0.5 size-3.5 shrink-0" />}
            <span className="min-w-0">{words}</span>
          </p>
        </div>
        {state === "opened" && (
          <div className="flex min-w-0 items-center gap-1 max-md:grid max-md:w-full max-md:gap-2">
            <Button variant="ghost" size="lg" className={tap} onClick={press}>
              {t("mailp.link.again")}
            </Button>
            <Button
              variant="neutral"
              size="lg"
              className={cn("max-md:order-first", tap)}
              onClick={() => navigate("/phone")}
            >
              <Smartphone aria-hidden />
              {t("mailp.link.phone")}
            </Button>
          </div>
        )}
        {state !== "refused" && state !== "opened" && (
          <Button
            variant={doubtful ? "ghost" : "neutral"}
            size="lg"
            className={cn("max-md:w-full", tap, doubtful && "bg-hover")}
            loading={state === "opening"}
            onClick={press}
          >
            {state !== "opening" && <Smartphone aria-hidden />}
            <span>{failed ? t("common.action.retry") : t("mailp.link.open")}</span>
          </Button>
        )}
      </div>
      <AlertDialog open={asking} onOpenChange={setAsking}>
        <AlertDialogContent
          {...kitProps.alertDialogContent}
          className={tallButtons}
          title={t("mailp.link.ask.title")}
          description={t("mailp.link.ask.text", { site })}
          cancelLabel={t("mailp.link.ask.cancel")}
          confirmLabel={t("mailp.link.ask.confirm")}
          onConfirm={open}
        />
      </AlertDialog>
    </Band>
  )
}

function ParcelBand({ messageId }: { messageId: string }) {
  const source = parcelSource(messageId)
  const p = useQuery(`wallet-parcel:${source ?? ""}`, () =>
    source ? walletParcel({ source }).catch(() => undefined) : Promise.resolve(undefined),
  ).data
  if (!p) return null
  const name = p.tracking || p.title
  const last = Math.max(p.steps.length - 1, 0)
  const step = Math.min(p.step, last)
  return (
    <Band label={t("mailp.parcel.word")}>
      <div className="flex min-w-0 flex-wrap items-center justify-between gap-x-6 gap-y-3">
        <div className="grid min-w-0 gap-1">
          <p dir="auto" className="text-md font-medium [overflow-wrap:anywhere]">
            {p.status === "problem"
              ? t("mailp.parcel.problem")
              : p.status === "delivered"
                ? t("mailp.parcel.delivered")
                : p.eta
                  ? t("wallet.parcel.eta", { date: shortDate(p.eta) })
                  : p.carrier || p.title}
          </p>
          <p className="text-sm text-muted-foreground [overflow-wrap:anywhere]">
            {t("mailp.parcel.tracked", { name })}
          </p>
        </div>
        <Button
          variant="ghost"
          className={soft}
          onClick={() => navigate(`/wallet?item=${encodeURIComponent(p.itemId)}`)}
        >
          {t("wallet.parcel.open")}
        </Button>
      </div>
      <StepTrack
        {...kitProps.stepTrack}
        steps={p.steps.map((label, i) => ({ id: String(i), label }))}
        current={step}
        complete={p.status === "delivered" && step === last}
        label={t("mailp.parcel.progress")}
      />
    </Band>
  )
}

function People({ list }: { list: readonly MailAddress[] }) {
  const [all, setAll] = useState(false)
  const names = list.map((x) => x.address || x.name || "?")
  if (all || names.length <= 1) return <bdi>{names.join(", ")}</bdi>
  return (
    <>
      <bdi>{names[0]}</bdi> {t("mailp.people.and")}{" "}
      <button
        type="button"
        className="relative rounded-xs text-foreground underline decoration-border underline-offset-4 outline-hidden before:absolute before:-inset-x-2 before:-inset-y-3 hover:decoration-current focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
        onClick={() => setAll(true)}
      >
        {t("mailp.people.more", { count: names.length - 1 })}
      </button>
    </>
  )
}

function atText(at: number, now: number): string {
  const day = dayOf(at, now)
  if (day === "earlier") return dateTime(at)
  return t(day === "today" ? "mailp.at.today" : "mailp.at.yesterday", { time: clock(at) })
}

function Opened({ mail: m, box, codes }: { mail: MailMessage; box: string; codes: readonly Code[] }) {
  const now = useNow(60_000)
  return (
    <article
      className={cn(column, "grid min-w-0 content-start gap-7 pt-12 pb-20 max-md:gap-6 max-md:pt-6 max-md:pb-12")}
    >
      <header className="grid min-w-0 gap-4">
        <h2
          dir="auto"
          className="text-2xl leading-tight font-medium tracking-tight text-balance [overflow-wrap:anywhere]"
        >
          {m.subject || t("mailp.noSubject")}
        </h2>
        <div className="grid min-w-0 gap-1 text-sm">
          <div className="flex min-w-0 items-baseline gap-4">
            <p className="min-w-0 flex-1 [overflow-wrap:anywhere]">
              <bdi className="text-base font-medium">{senderName(m)}</bdi>{" "}
              {m.from.name && <bdi className="text-muted-foreground">{m.from.address}</bdi>}
            </p>
            <time
              dateTime={new Date(m.at * 1000).toISOString()}
              className="shrink-0 text-muted-foreground tabular-nums"
            >
              {atText(m.at, now)}
            </time>
          </div>
          {m.to.length > 0 && (
            <p className="min-w-0 text-muted-foreground [overflow-wrap:anywhere]">
              {t("mailp.people.to")} <People list={m.to} />
            </p>
          )}
          {m.alias && (
            <p className="min-w-0 text-muted-foreground [overflow-wrap:anywhere]">
              {t(m.alias.site ? "mailp.alias.site" : "mailp.alias.plain", {
                address: m.alias.address,
                site: m.alias.site,
              })}
            </p>
          )}
          {m.cc.length > 0 && (
            <p className="min-w-0 text-muted-foreground [overflow-wrap:anywhere]">
              {t("mailp.people.cc")} <People list={m.cc} />
            </p>
          )}
          {box && (
            <p className="text-muted-foreground [overflow-wrap:anywhere]">
              {t(m.junk ? "mailp.in.junk" : "mailp.in.mailbox", { name: box })}
            </p>
          )}
          {m.lure === "words" && <p className="text-pretty text-muted-foreground">{t("mailp.lure.words")}</p>}
        </div>
      </header>
      {m.lure === "strong" && (
        <div role="note" className="flex min-w-0 items-start gap-3">
          <TriangleAlert aria-hidden className="mt-0.5 size-5 shrink-0 text-danger" />
          <div className="grid min-w-0 gap-1">
            <p className="text-md font-medium text-danger">{t("mailp.lure.title")}</p>
            <p className="text-base text-pretty">{t("mailp.lure.detail")}</p>
          </div>
        </div>
      )}
      {m.code && <CodeBand code={m.code} live={codeFor(codes, m.id)} />}
      {m.linkSite && <LinkBand id={m.id} site={m.linkSite} doubtful={m.lure === "strong"} />}
      <ParcelBand messageId={m.id} />
      {m.body ? (
        <p dir="auto" className="text-title leading-relaxed whitespace-pre-wrap [overflow-wrap:anywhere] select-text">
          {m.body}
        </p>
      ) : (
        <p className="text-base text-muted-foreground">{t("mailp.reader.noText")}</p>
      )}
      {m.attachments > 0 && (
        <p className="flex min-w-0 items-start gap-2.5 border-t border-border pt-5 text-sm">
          <Paperclip aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
          <span className="min-w-0">
            <span className="font-medium">{t("mailp.files.count", { count: m.attachments })}</span>{" "}
            <span className="text-muted-foreground">{t("mailp.files.text", { count: m.attachments })}</span>
          </span>
        </p>
      )}
    </article>
  )
}

export function Reader({
  id,
  accounts,
  codes,
}: {
  id: string
  accounts: readonly MailAccount[]
  codes: readonly Code[]
}) {
  const q = useQuery(`mail:${id}`, () => mailMessagesGet({ id }))
  if (q.data)
    return <Opened mail={q.data} box={accounts.find((a) => a.id === q.data?.account)?.name ?? ""} codes={codes} />
  if (q.error)
    return (
      <div className={cn(column, "pt-12 max-md:pt-6")}>
        <LoadError
          {...kitProps.loadError}
          className="max-md:[&_button]:min-h-11"
          title={t("mailp.reader.failed.title")}
          description={t("mailp.reader.failed.text")}
          onRetry={q.reload}
        />
      </div>
    )
  return (
    <div
      role="status"
      aria-label={t("mailp.reader.loading")}
      className={cn(column, "grid gap-7 pt-12 max-md:gap-6 max-md:pt-6")}
    >
      <div className="grid gap-4">
        <Skeleton className="h-7 w-3/5" />
        <div className="grid gap-2.5">
          <Skeleton className="w-2/5" />
          <Skeleton className="h-3 w-1/3" />
        </div>
      </div>
      <div className="grid gap-3.5 pt-1">
        {["w-1/4", "w-full", "w-11/12", "w-4/5", "w-2/5"].map((width) => (
          <Skeleton key={width} className={width} />
        ))}
      </div>
    </div>
  )
}

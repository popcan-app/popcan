import { Button, Field, Switch } from "@popcan/ui"
import { Collapse, Crossfade } from "@popcan/ui/motion"
import { Check, ChevronDown, CircleAlert, Copy, ExternalLink } from "lucide-react"
import { useEffect, useId, useRef, useState, type ReactNode } from "react"
import { sharedPagePublish, type SharedLink, type SharedPage } from "../../api/api.gen"
import { t } from "../../i18n"
import { ErrorLine, errorText } from "../../lib/act"
import { dayTime } from "../../lib/day-time"
import { navigate } from "../../lib/router"
import { Act, Agree, Big, Column, Feet, Main, Rights, tap, useCopyOnce } from "./bits"
import { LinkForm } from "./link-form"
import type { Preview } from "./preview"
import {
  acceptedOf,
  failedAs,
  linkInput,
  namesOf,
  newLink,
  rightsOf,
  shareState,
  shownUrl,
  waitingOf,
  wantedOf,
} from "./shared-model"

export type Step = "look" | "link" | "warning" | "done"

const STEPS: Readonly<Record<Exclude<Step, "done">, number>> = { look: 1, link: 2, warning: 3 }

export const stepWords = (step: Step): string =>
  step === "done" ? t("pages.shared.done.status") : t("pages.shared.flow.step", { step: STEPS[step] })

function LookBox({ page, host, preview }: { page: SharedPage; host: string; preview: Preview }) {
  const blocked = preview.state === "blocked"
  const seen = page.previewed || preview.state === "opened"
  return (
    <div className="grid min-w-0 gap-3">
      <div className="overflow-hidden rounded-3xl bg-surface-2">
        <p
          className="flex min-h-10 min-w-0 items-center justify-center border-b border-border px-4 text-xs text-muted-foreground"
          dir="ltr"
        >
          <span className="min-w-0 truncate">{host}</span>
        </p>
        <div className="grid min-h-56 min-w-0 content-center justify-items-center gap-1.5 px-5 py-9 text-center [overflow-wrap:anywhere]">
          <p className="text-2xl font-medium tracking-tight" dir="auto">
            {page.title}
          </p>
          {page.description && (
            <p className="text-base text-muted-foreground" dir="auto">
              {page.description}
            </p>
          )}
          {seen ? (
            <Act className="mt-5" onClick={preview.look}>
              <ExternalLink aria-hidden />
              {t("pages.shared.look.again")}
            </Act>
          ) : (
            <Main className="mt-5" onClick={preview.look}>
              <ExternalLink aria-hidden />
              {t("pages.shared.look.open")}
            </Main>
          )}
        </div>
      </div>
      <p
        role="status"
        className={`flex min-h-5 items-start gap-1.5 text-sm ${blocked ? "text-danger" : "text-muted-foreground"}`}
      >
        {blocked && <CircleAlert aria-hidden className="mt-0.5 size-3.5 shrink-0" />}
        <span>
          {t(blocked ? "pages.shared.look.blocked" : seen ? "pages.shared.look.seen" : "pages.shared.look.hint")}
        </span>
      </p>
      {page.functions.length > 0 && <p className="text-base text-muted-foreground">{t("pages.shared.look.calls")}</p>}
    </div>
  )
}

function Starts({ page }: { page: SharedPage }) {
  const [open, setOpen] = useState(false)
  const id = useId()
  return (
    <div className="border-y border-border">
      <button
        type="button"
        aria-expanded={open}
        aria-controls={open ? id : undefined}
        className="flex min-h-12 w-full items-center justify-between gap-3 rounded-lg px-1 text-start text-base font-medium outline-hidden hover:bg-hover focus-visible:outline-2 focus-visible:outline-ring"
        onClick={() => setOpen(!open)}
      >
        {t("pages.shared.warning.start")}
        <ChevronDown aria-hidden className={open ? "size-4 rotate-180" : "size-4"} />
      </button>
      <Collapse open={open}>
        <ul id={id} className="grid gap-1.5 px-1 pb-4 text-base [overflow-wrap:anywhere] text-muted-foreground">
          {page.functions.map(({ name, mutates, sends }) => (
            <li key={name}>
              {sends
                ? t("pages.shared.warning.sends", { name })
                : mutates
                  ? t("pages.shared.warning.changes", { name })
                  : name}
            </li>
          ))}
        </ul>
      </Collapse>
    </div>
  )
}

function Aside({ tone, title, children }: { tone: "danger" | "warn"; title: string; children: ReactNode }) {
  return (
    <div
      role="note"
      className={`grid justify-items-start gap-1.5 border-s-2 ps-4 ${tone === "danger" ? "border-danger" : "border-warn"}`}
    >
      <h3 className="text-md font-medium">{title}</h3>
      {children}
    </div>
  )
}

const asideText = "text-base text-pretty text-muted-foreground"

export function SecretFields() {
  return (
    <Aside tone="danger" title={t("pages.shared.warning.secretTitle")}>
      <p className={asideText}>{t("pages.shared.warning.secret")}</p>
    </Aside>
  )
}

export function CannotSend() {
  return (
    <Aside tone="warn" title={t("pages.shared.mail.warnTitle")}>
      <p className={asideText}>{t("pages.shared.mail.warn")}</p>
      <Act className="mt-1.5" onClick={() => navigate("/settings/agents")}>
        {t("pages.shared.toAgents")}
      </Act>
    </Aside>
  )
}

/** The one large warning before a page is published. It is made from the page's own code and not from what its author says. */
export function PublishWarning({ page, ask, hidden }: { page: SharedPage; ask: boolean; hidden: boolean }) {
  const rights = rightsOf(page)
  const risk = rights.length > 0 ? "riskRights" : "riskShows"
  return (
    <>
      <div className="grid min-w-0 gap-6 rounded-3xl bg-danger-soft px-8 pt-8 pb-7 max-md:px-5 max-md:pt-6 max-md:pb-5">
        <h2 className="text-4xl leading-[1.1] font-medium tracking-tight text-balance max-md:text-3xl">
          {t("pages.shared.warning.title")}
        </h2>
        {rights.length > 0 ? (
          <div className="grid min-w-0">
            <h3 className="border-b border-foreground/12 pb-2 text-base text-foreground/80">
              {t("pages.shared.warning.can")}
            </h3>
            <Rights items={rights} big />
          </div>
        ) : (
          <p className="text-md">{t("pages.shared.warning.shows")}</p>
        )}
        <p className="text-md font-medium text-pretty [overflow-wrap:anywhere]">
          {page.shared.length > 0
            ? t("pages.shared.warning.codeValues", { count: page.shared.length, names: page.shared.join(", ") })
            : t("pages.shared.warning.code")}
        </p>
        <p className="text-base text-pretty">{t(`pages.shared.warning.${risk}${ask ? "" : "Later"}`)}</p>
      </div>
      {page.secretFields && <SecretFields />}
      {page.cannotSend && <CannotSend />}
      {(!hidden || page.functions.length > 0) && (
        <div className="grid gap-6">
          {!hidden && (
            <div className="grid gap-1.5">
              <h3 className="text-md font-medium">{t("pages.shared.warning.serverTitle")}</h3>
              <p className={asideText}>{t("pages.shared.warning.server")}</p>
            </div>
          )}
          {page.functions.length > 0 && <Starts page={page} />}
        </div>
      )}
    </>
  )
}

function Done({
  title,
  link,
  ask,
  onNew,
  onClose,
}: {
  title: string
  link: SharedLink
  ask: boolean
  onNew: () => void
  onClose: () => void
}) {
  const url = link.url ?? ""
  const { copied, copy } = useCopyOnce(url)
  const secret = link.kind === "secret"
  return (
    <div className="grid min-w-0 gap-8">
      <Big title={t("pages.shared.done.title", { title })}>
        {t(secret ? "pages.shared.done.secret" : "pages.shared.done.readable")}
      </Big>
      <div className="grid min-w-0 gap-5 rounded-3xl bg-surface-2 p-6 max-md:p-5">
        <p className="font-mono text-base leading-relaxed [overflow-wrap:anywhere] select-all" dir="ltr">
          {url}
        </p>
        <div className="flex flex-wrap items-center gap-x-4 gap-y-3">
          <Main variant={copied ? "ghost" : "neutral"} onClick={copy}>
            {copied ? <Check aria-hidden /> : <Copy aria-hidden />}
            {t(copied ? "pages.shared.done.copied" : "pages.shared.done.copy")}
          </Main>
          <p className="min-w-0 flex-1 basis-52 text-sm text-muted-foreground">
            {t(secret ? "pages.shared.done.once" : "pages.shared.done.later")}
          </p>
        </div>
        <span role="status" className="sr-only">
          {copied ? t("pages.shared.done.said") : ""}
        </span>
      </div>
      <p className="text-base text-pretty text-muted-foreground">
        {t(ask ? "pages.shared.done.asks" : "pages.shared.done.follows")}
      </p>
      <Feet>
        <Main variant={copied ? "neutral" : "ghost"} onClick={onClose}>
          {t("pages.shared.done.close")}
        </Main>
        <Button variant="ghost" size="lg" className={tap} onClick={onNew}>
          {t("pages.shared.newLink")}
        </Button>
      </Feet>
    </div>
  )
}

export interface ShareProps {
  page: SharedPage
  host: string
  taken: readonly string[]
  /** Whether the address hides the server, as a tunnel does. */
  hidden: boolean
  narrow: boolean
  now: number
  preview: Preview
  step: Step
  onStep: (step: Step) => void
  onChanged: () => void
  onClose: () => void
  onNew: () => void
}

/** The path that puts a page online: look at it, choose who may open it, take the risk, copy the link. */
export function ShareFlow({
  page,
  host,
  taken,
  hidden,
  narrow,
  now,
  preview,
  step,
  onStep,
  onChanged,
  onClose,
  onNew,
}: ShareProps) {
  const [draft, setDraft] = useState(() => newLink(page, taken))
  const [ask, setAsk] = useState(page.ask)
  const [version, setVersion] = useState(page.version)
  const [refused, setRefused] = useState<string>()
  const [sure, setSure] = useState<string>()
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const [made, setMade] = useState<SharedLink>()
  const root = useRef<HTMLDivElement>(null)
  const before = useRef(step)
  const input = linkInput(draft)
  const isTaken = draft.kind === "readable" && (taken.includes(draft.path) || refused === draft.path)
  const moved = page.version !== version
  const shown = made ? "done" : (moved && step !== "done") || !page.previewed ? "look" : step

  useEffect(() => {
    if (before.current === shown) return
    before.current = shown
    if (shown !== step) onStep(shown)
    root.current?.focus({ preventScroll: true })
    root.current?.scrollIntoView?.({ block: "start" })
  }, [shown, step, onStep])

  const publish = () => {
    if (!input || busy || sure !== page.version) return
    setBusy(true)
    setError(undefined)
    sharedPagePublish({ name: page.name }, { version: page.version, understood: true, ask, link: input })
      .then(({ link }) => {
        if (!link) return onClose()
        setMade(link)
        onStep("done")
      })
      .catch((e: unknown) => {
        if (failedAs(e, "taken")) {
          setRefused(draft.path)
          onStep("link")
        } else if (failedAs(e, "changed") || failedAs(e, "preview")) {
          setVersion("")
          onStep("look")
        } else setError(errorText(e))
      })
      .finally(() => {
        setBusy(false)
        onChanged()
      })
  }
  return (
    <Column>
      <div ref={root} tabIndex={-1} className="grid min-w-0 gap-8 outline-hidden">
        {narrow && shown !== "done" && (
          <p className="text-sm [overflow-wrap:anywhere] text-muted-foreground">
            {t("pages.shared.flow.stepName", { step: STEPS[shown], title: page.title })}
          </p>
        )}
        <Crossfade swapKey={shown}>
          {shown === "look" && (
            <div className="grid min-w-0 gap-8">
              <Big title={t(moved ? "pages.shared.look.movedTitle" : "pages.shared.look.title")}>
                {t(moved ? "pages.shared.look.movedAbout" : "pages.shared.look.about")}
              </Big>
              <LookBox page={page} host={host} preview={preview} />
              <Feet>
                <Main
                  variant={page.previewed ? "neutral" : "ghost"}
                  disabled={!page.previewed}
                  onClick={() => {
                    setVersion(page.version)
                    onStep("link")
                  }}
                >
                  {t("pages.shared.flow.continue")}
                </Main>
                <Button variant="ghost" size="lg" className={tap} onClick={onClose}>
                  {t("common.action.cancel")}
                </Button>
              </Feet>
            </div>
          )}
          {shown === "link" && (
            <div className="grid min-w-0 gap-8">
              <Big title={t("pages.shared.link.question")} />
              <LinkForm draft={draft} host={host} taken={isTaken} now={now} onChange={setDraft} />
              <Field
                layout="row"
                label={t("pages.shared.ask.label")}
                description={t("pages.shared.ask.hint")}
                className="min-h-14 border-y border-border py-3"
              >
                <Switch checked={ask} onCheckedChange={setAsk} />
              </Field>
              <Feet>
                <Main disabled={!input || isTaken} onClick={() => onStep("warning")}>
                  {t("pages.shared.flow.continue")}
                </Main>
                <Button variant="ghost" size="lg" className={tap} onClick={() => onStep("look")}>
                  {t("pages.shared.flow.back")}
                </Button>
              </Feet>
            </div>
          )}
          {shown === "warning" && (
            <div className="grid min-w-0 gap-8">
              <PublishWarning page={page} ask={ask} hidden={hidden} />
              <div className="grid gap-4">
                <Agree checked={sure === page.version} onChange={(on) => setSure(on ? page.version : undefined)} />
                <Feet>
                  <Button
                    variant="danger"
                    size="lg"
                    className={`px-6 ${tap}`}
                    loading={busy}
                    disabled={sure !== page.version}
                    onClick={publish}
                  >
                    {t("pages.shared.publish")}
                  </Button>
                  <Button variant="ghost" size="lg" className={tap} onClick={() => onStep("link")}>
                    {t("pages.shared.flow.back")}
                  </Button>
                </Feet>
                <ErrorLine text={error} />
                <p className="text-sm [overflow-wrap:anywhere] text-muted-foreground">
                  {draft.kind === "secret"
                    ? t("pages.shared.warning.opensSecret")
                    : t("pages.shared.warning.opensReadable", { link: `${host}/${draft.path}` })}
                </p>
              </div>
            </div>
          )}
          {shown === "done" && made && (
            <Done title={page.title} link={made} ask={ask} onNew={onNew} onClose={onClose} />
          )}
        </Crossfade>
      </div>
    </Column>
  )
}

/** One look at a version that waits, and the word that puts it online. */
export function Review({
  page,
  host,
  now,
  preview,
  onChanged,
  onClose,
}: {
  page: SharedPage
  host: string
  now: number
  preview: Preview
  onChanged: () => void
  onClose: () => void
}) {
  const [sure, setSure] = useState<string>()
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const waits = waitingOf(page)
  if (!waits)
    return (
      <Column width="max-w-140">
        <div className="grid gap-7 pt-[8vh] max-md:pt-4">
          <Big title={t("pages.shared.review.none")}>{t("pages.shared.review.noneAbout")}</Big>
          <div>
            <Main variant="ghost" onClick={onClose}>
              {t("pages.shared.flow.back")}
            </Main>
          </div>
        </div>
      </Column>
    )
  const more = waits === "rights"
  const seen = page.previewed
  const had = acceptedOf(page)
  const ready = seen && (!more || sure === page.version)
  const publish = () => {
    if (!ready || busy) return
    setBusy(true)
    setError(undefined)
    sharedPagePublish({ name: page.name }, { version: page.version, understood: true })
      .then(onClose)
      .catch((e: unknown) =>
        setError(failedAs(e, "changed") || failedAs(e, "preview") ? t("pages.shared.look.movedAbout") : errorText(e)),
      )
      .finally(() => {
        setBusy(false)
        onChanged()
      })
  }
  return (
    <Column>
      <Big title={t(`pages.shared.review.${waits}`)}>
        {t("pages.shared.review.about", {
          built: dayTime(page.built, now),
          published: dayTime(page.published ?? page.built, now),
        })}
      </Big>
      <div className="grid min-w-0 gap-4">
        {!seen && <p className="text-base font-medium">{t("pages.shared.review.first")}</p>}
        <LookBox page={page} host={host} preview={preview} />
      </div>
      {more && (
        <div className="grid min-w-0 gap-5 rounded-3xl bg-danger-soft px-8 pt-7 pb-6 max-md:px-5 max-md:pt-6">
          <div className="grid min-w-0">
            <h3 className="border-b border-foreground/12 pb-2 text-base text-foreground/80">
              {t("pages.shared.review.strangers")}
            </h3>
            <Rights items={wantedOf(page)} big />
          </div>
          {page.shared.length > 0 && (
            <p className="text-base text-pretty [overflow-wrap:anywhere]">
              {t("pages.shared.warning.codeValues", { count: page.shared.length, names: page.shared.join(", ") })}
            </p>
          )}
          <p className="text-base text-pretty">{t("pages.shared.review.risk")}</p>
          {had.length > 0 && (
            <p className="text-sm text-foreground/80">{t("pages.shared.review.had", { rights: namesOf(had) })}</p>
          )}
        </div>
      )}
      {page.cannotSend && <CannotSend />}
      <div className="grid gap-4">
        {more && (
          <Agree
            checked={sure === page.version}
            disabled={!seen}
            onChange={(on) => setSure(on ? page.version : undefined)}
          />
        )}
        <Feet>
          <Main
            variant={more ? "danger" : seen ? "neutral" : "ghost"}
            loading={busy}
            disabled={!ready}
            onClick={publish}
          >
            {t(more ? "pages.shared.review.allow" : "pages.shared.review.publish")}
          </Main>
          <Button variant="ghost" size="lg" className={tap} onClick={onClose}>
            {t("pages.shared.review.later")}
          </Button>
        </Feet>
        <ErrorLine text={error} />
        {!seen && <p className="text-sm text-muted-foreground">{t("pages.shared.review.wait")}</p>}
      </div>
    </Column>
  )
}

export const titleOfFlow = (page: SharedPage, narrow: boolean): string =>
  narrow ? t("pages.shared.flow.short") : t("pages.shared.flow.title", { title: page.title })

/** Sharing starts only for a page that is private. One that is online gets new links on its own page. */
export const canShare = (page: SharedPage): boolean => shareState(page) === "private"

export const hostOf = (address: string | undefined): string => (address ? shownUrl(address) : "")

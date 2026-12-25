import { Button, Dialog, DialogContent, Field, RightsList, Switch } from "@popcan/ui"
import { useRef, useState } from "react"
import {
  sharedPageLinkCreate,
  sharedPageLinkDelete,
  sharedPageUpdatesSet,
  sharedPageWithdraw,
  type PhoneCalendars,
  type SharedLink,
  type SharedPage,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt, ErrorLine, errorText } from "../../lib/act"
import { ConfirmDialog } from "../../lib/confirm-dialog"
import { dayTime } from "../../lib/day-time"
import { navigate } from "../../lib/router"
import { Act, Big, Column, Copy, Main, Note, OnlyHere, Part, StateWords, tap } from "./bits"
import { LinkForm } from "./link-form"
import {
  acceptedOf,
  failedAs,
  linkInput,
  liveLinks,
  namesOf,
  newLink,
  rightsOf,
  sharedPath,
  shareState,
  shownUrl,
  waitingOf,
  wantedOf,
} from "./shared-model"

function lead(page: SharedPage): string {
  const state = shareState(page)
  if (state === "private") return t("pages.shared.lead.private")
  if (state === "noLink") return t("pages.shared.lead.noLink")
  return t(
    liveLinks(page).some((l) => l.kind === "readable") ? "pages.shared.lead.readable" : "pages.shared.lead.secret",
  )
}

const said = (words: string): string => (!words || /[.!?…]$/.test(words) ? words : `${words}.`)

function LinkLine({ link, now, onEnd }: { link: SharedLink; now: number; onEnd: () => void }) {
  const made = dayTime(link.created, now)
  const life = link.ended
    ? t("pages.shared.link.ended", { time: dayTime(link.expires ?? link.created, now) })
    : link.expires
      ? t("pages.shared.link.ends", { time: dayTime(link.expires, now) })
      : t("pages.shared.link.endless")
  const url = link.kind === "readable" ? link.url : undefined
  return (
    <li className="flex min-h-16 min-w-0 items-center gap-2 border-b border-border py-2.5">
      <div className="grid min-w-0 flex-1 gap-0.5">
        <span className="min-w-0 text-base font-medium [overflow-wrap:anywhere]" dir={url ? "ltr" : undefined}>
          {url ? shownUrl(url) : t(`pages.shared.link.${link.kind}`)}
        </span>
        <span className="text-sm text-muted-foreground">
          {link.kind === "readable"
            ? life
            : t(link.ended ? "pages.shared.link.madeEnded" : "pages.shared.link.made", { life, time: made })}
        </span>
      </div>
      {url && !link.ended && <Copy value={url} label={t("pages.shared.link.copyName", { link: shownUrl(url) })} />}
      {!link.ended && (
        <Button
          variant="ghost"
          className={`min-h-8 text-muted-foreground ${tap}`}
          aria-label={
            url
              ? t("pages.shared.link.endName", { link: shownUrl(url) })
              : t("pages.shared.link.endSecret", { time: made })
          }
          onClick={onEnd}
        >
          {t("pages.shared.link.end")}
        </Button>
      )}
    </li>
  )
}

function NewLink({
  page,
  host,
  taken,
  now,
  onClose,
  onChanged,
}: {
  page: SharedPage
  host: string
  taken: readonly string[]
  now: number
  onClose: () => void
  onChanged: () => void
}) {
  const [draft, setDraft] = useState(() => newLink(page, taken))
  const [refused, setRefused] = useState<string>()
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const [made, setMade] = useState<SharedLink>()
  const input = linkInput(draft)
  const isTaken = draft.kind === "readable" && (taken.includes(draft.path) || refused === draft.path)
  if (made)
    return (
      <DialogContent
        {...kitProps.dialogContent}
        title={t("pages.shared.made.title")}
        description={t(`pages.shared.made.${made.kind}`)}
        footer={
          <Button variant="neutral" className={tap} onClick={onClose}>
            {t("pages.shared.made.done")}
          </Button>
        }
      >
        <div className="flex min-w-0 items-center gap-2 rounded-xl bg-hover py-3 ps-4 pe-2">
          <p className="min-w-0 flex-1 font-mono text-sm [overflow-wrap:anywhere] select-all" dir="ltr">
            {made.url}
          </p>
          <Copy value={made.url ?? ""} label={t("pages.shared.link.copy")} />
        </div>
      </DialogContent>
    )
  const make = () => {
    if (!input || busy) return
    setBusy(true)
    setError(undefined)
    sharedPageLinkCreate({ name: page.name }, input)
      .then(({ link }) => (link ? setMade(link) : onClose()))
      .catch((e: unknown) => (failedAs(e, "taken") ? setRefused(draft.path) : setError(errorText(e))))
      .finally(() => {
        setBusy(false)
        onChanged()
      })
  }
  return (
    <DialogContent
      {...kitProps.dialogContent}
      title={t("pages.shared.new.title", { title: page.title })}
      description={t("pages.shared.new.about")}
      footer={
        <>
          <Button variant="ghost" className={tap} onClick={onClose}>
            {t("common.action.cancel")}
          </Button>
          <Button variant="neutral" className={tap} loading={busy} disabled={!input || isTaken} onClick={make}>
            {t("pages.shared.new.make")}
          </Button>
        </>
      }
    >
      <div className="grid gap-4 pt-2">
        <LinkForm draft={draft} host={host} taken={isTaken} now={now} onChange={setDraft} />
        <ErrorLine text={error} />
      </div>
    </DialogContent>
  )
}

export interface DetailProps {
  page: SharedPage
  host: string
  taken: readonly string[]
  noTimes: PhoneCalendars["gap"]
  now: number
  /** The dialog for a new link is open from the start: the path to share ends there. */
  making?: boolean
  onAsked?: () => void
  onChanged: () => void
}

type Asked = { kind: "new" | "stop" | "off" } | { kind: "end"; link: SharedLink }

export function SharedDetail({ page, host, taken, noTimes, now, making = false, onAsked, onChanged }: DetailProps) {
  const [asked, setAsked] = useState<Asked | undefined>(making ? { kind: "new" } : undefined)
  const [busy, setBusy] = useState(false)
  const root = useRef<HTMLDivElement>(null)
  const state = shareState(page)
  const waits = waitingOf(page)
  const shared = state !== "private"
  const close = () => {
    setAsked(undefined)
    onAsked?.()
  }
  const { name, title } = page

  const run = async (change: () => Promise<unknown>) => {
    setBusy(true)
    await attempt(change)
    setBusy(false)
    close()
    onChanged()
  }
  const setAsk = (ask: boolean) => {
    if (!ask && waits === "update") setAsked({ kind: "off" })
    else void run(() => sharedPageUpdatesSet({ name }, { ask }))
  }
  const rights = shared ? acceptedOf(page) : rightsOf(page)
  const functions = shared ? page.accepted : page.functions
  const keepsData = functions.some((f) => f.needs.includes("db") || f.needs.includes("kv"))
  return (
    <Column>
      <div ref={root} tabIndex={-1} className="grid gap-4 outline-hidden">
        <StateWords page={page} className="text-sm text-muted-foreground" />
        <Big title={lead(page)}>
          {[
            said(page.description ?? ""),
            state === "public" && page.published
              ? t("pages.shared.seen", { time: dayTime(page.published, now) })
              : undefined,
          ]
            .filter(Boolean)
            .join(" ")}
        </Big>
        {state !== "public" && (
          <div className="pt-3">
            {shared ? (
              <Main disabled={!host} onClick={() => setAsked({ kind: "new" })}>
                {t("pages.shared.newLink")}
              </Main>
            ) : (
              <Main onClick={() => navigate(sharedPath(name, "share"))}>{t("pages.shared.row.share")}</Main>
            )}
          </div>
        )}
      </div>

      {waits && (
        <Note
          title={t(`pages.shared.waiting.${waits}`)}
          end={
            <Main size="md" className="min-h-8 px-4" onClick={() => navigate(sharedPath(name, "review"))}>
              {t(waits === "rights" ? "pages.shared.row.decide" : "pages.shared.row.see")}
            </Main>
          }
        >
          {waits === "rights"
            ? t("pages.shared.waiting.rightsAbout", { rights: namesOf(wantedOf(page)) })
            : t("pages.shared.waiting.updateAbout", { time: dayTime(page.built, now) })}
        </Note>
      )}
      {noTimes && (
        <Note
          title={t("pages.shared.noTimes.title")}
          end={<Act onClick={() => navigate("/calendar")}>{t("pages.shared.toCalendar")}</Act>}
        >
          {t(noTimes === "full" ? "pages.shared.noTimes.full" : "pages.shared.noTimes.unread")}
        </Note>
      )}
      {page.cannotSend && shared && (
        <Note
          title={t("pages.shared.mail.title")}
          end={<Act onClick={() => navigate("/settings/agents")}>{t("pages.shared.toAgents")}</Act>}
        >
          {t("pages.shared.mail.about")}
        </Note>
      )}

      {shared && <OnlyHere host={host} />}
      {shared && (
        <Part
          title={t("pages.shared.section.links")}
          end={
            state === "public" && (
              <Act className="-my-1" disabled={!host} onClick={() => setAsked({ kind: "new" })}>
                {t("pages.shared.newLink")}
              </Act>
            )
          }
        >
          {page.links.length > 0 ? (
            <ul>
              {page.links.map((link) => (
                <LinkLine key={link.id} link={link} now={now} onEnd={() => setAsked({ kind: "end", link })} />
              ))}
            </ul>
          ) : (
            <p className="py-4 text-base text-muted-foreground">{t("pages.shared.link.none")}</p>
          )}
        </Part>
      )}

      {shared && (
        <Part title={t("pages.shared.section.updates")}>
          <Field
            layout="row"
            label={t("pages.shared.ask.label")}
            description={t(page.ask ? "pages.shared.ask.on" : "pages.shared.ask.off")}
            className="min-h-16 border-b border-border py-3"
          >
            <Switch checked={page.ask} disabled={busy} onCheckedChange={setAsk} />
          </Field>
        </Part>
      )}

      <Part title={t(shared ? "pages.shared.section.allowed" : "pages.shared.section.can")}>
        {rights.length > 0 ? (
          <RightsList rights={rights} />
        ) : (
          <p className="py-4 text-base text-muted-foreground">{t("pages.shared.nothing")}</p>
        )}
      </Part>

      {functions.length > 0 && (
        <Part title={t("pages.shared.section.limits")}>
          <p className="py-4 text-base text-pretty text-muted-foreground">{t("pages.shared.limits")}</p>
        </Part>
      )}

      {shared && (
        <div className="grid min-w-0 justify-items-start gap-2">
          <p className="text-sm text-pretty text-muted-foreground">
            {t(keepsData ? "pages.shared.stop.hintData" : "pages.shared.stop.hint")}
          </p>
          <Button
            variant="danger-ghost"
            className={`-ms-2.5 min-h-8 ${tap}`}
            onClick={() => setAsked({ kind: "stop" })}
          >
            {t("pages.shared.stop.label")}
          </Button>
        </div>
      )}

      <Dialog open={asked?.kind === "new"} onOpenChange={(open) => !open && close()}>
        {asked?.kind === "new" && (
          <NewLink page={page} host={host} taken={taken} now={now} onClose={close} onChanged={onChanged} />
        )}
      </Dialog>
      <Dialog open={asked?.kind === "off"} onOpenChange={(open) => !open && close()}>
        <DialogContent
          {...kitProps.dialogContent}
          title={t("pages.shared.ask.now.title")}
          description={t("pages.shared.ask.now.about", { time: dayTime(page.built, now) })}
          footer={
            <>
              <Button variant="ghost" className={tap} onClick={() => navigate(sharedPath(name, "review"))}>
                {t("pages.shared.ask.now.look")}
              </Button>
              <Button
                variant="neutral"
                className={tap}
                loading={busy}
                onClick={() => void run(() => sharedPageUpdatesSet({ name }, { ask: false, version: page.version }))}
              >
                {t("pages.shared.ask.now.do")}
              </Button>
            </>
          }
        >
          <p className="text-base text-muted-foreground">{t("pages.shared.ask.now.rights")}</p>
        </DialogContent>
      </Dialog>
      <ConfirmDialog
        open={asked?.kind === "stop"}
        title={t("pages.shared.stop.ask", { title })}
        description={t("pages.shared.stop.about")}
        cancelLabel={t("pages.shared.stop.keep")}
        confirmLabel={t("pages.shared.stop.label")}
        busy={busy}
        fallback={root}
        onConfirm={() => void run(() => sharedPageWithdraw({ name }))}
        onClose={close}
      />
      <ConfirmDialog
        open={asked?.kind === "end"}
        title={t("pages.shared.end.ask")}
        description={t(liveLinks(page).length > 1 ? "pages.shared.end.others" : "pages.shared.end.last")}
        confirmLabel={t("pages.shared.end.confirm")}
        busy={busy}
        fallback={root}
        onConfirm={() => {
          if (asked?.kind === "end") void run(() => sharedPageLinkDelete({ name, id: asked.link.id }))
        }}
        onClose={close}
      />
    </Column>
  )
}

import { Button, Checkbox, cn, Field, Input, type MoreMenuItem, type PageAction } from "@popcan/ui"
import { ExternalLink, LoaderCircle, PanelLeftClose, PanelLeftOpen, RotateCw, X } from "lucide-react"
import { use, useEffect, useEffectEvent, useId, useRef, useState, type ReactNode } from "react"
import {
  doorOpen,
  serverAppsCardSeen,
  serverAppsSignin,
  serverAppsSigninPut,
  type DoorOpening,
  type ServerAppCard,
  type ServerAppDetail,
  type ServerAppSignIn,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { FRAME_SANDBOX, frameMay, isWeb, sendOpening } from "../../lib/open-app"
import { navigate } from "../../lib/router"
import { useNarrow } from "../../lib/use-narrow"
import { useQuery } from "../../lib/use-query"
import { PageShell } from "../../shell/page-shell"
import { PageSlotsContext } from "../../shell/slots"
import { openPath } from "../member/paths"
import { Act } from "../settings/quiet"
import { Icon, Notice, tried } from "./bits"
import { FirstSignIn, Says } from "./card"
import { canOpen } from "./model"
import { openTab } from "./open"
import { MINE_PATH, serverAppPath } from "./paths"

const FRAME = "popcan-app"

type Named = Pick<ServerAppDetail, "id"> & { title: string; iconPath?: string }
type How = "signed" | "self"
/** `shown`: the app is there, and whether it took the sign-in is not known yet. */
type End = "shown" | "in" | "refused" | "silent" | "failed" | "tab"

/** A question or a word in the place where the app would be. */
function Middle({ app, title, end, children }: { app: Named; title: string; end: ReactNode; children?: ReactNode }) {
  const id = useId()
  return (
    <section
      aria-labelledby={id}
      className="grid h-full min-w-0 content-center overflow-y-auto px-8 py-10 max-md:content-start max-md:px-5"
    >
      <div className="mx-auto grid w-full max-w-112 min-w-0 gap-7">
        <Icon app={app} size="2xl" className="size-18" />
        <div className="grid min-w-0 gap-3 text-md text-pretty text-muted-foreground">
          <h2
            id={id}
            className="text-3xl leading-[1.12] font-medium tracking-tight text-balance text-foreground [overflow-wrap:anywhere] max-md:text-2xl"
          >
            {title}
          </h2>
          {children}
        </div>
        <div className="flex flex-wrap gap-2 max-md:grid">{end}</div>
      </div>
    </section>
  )
}

function Question({ app, signin, onAnswer }: { app: Named; signin: ServerAppSignIn; onAnswer: (how: How) => void }) {
  const tick = useId()
  const [always, setAlways] = useState(true)
  const [busy, setBusy] = useState(false)
  const { title } = app
  const yes = () => {
    if (!always) {
      onAnswer("signed")
      return
    }
    setBusy(true)
    void tried(() => serverAppsSigninPut({ app: app.id }, { always: true })).then((done) => {
      setBusy(false)
      if (done) onAnswer("signed")
    })
  }
  return (
    <Middle
      app={app}
      title={t("serverapps.open.ask", { title })}
      end={
        <>
          <Act size="lg" variant="neutral" loading={busy} onClick={yes}>
            {t("serverapps.open.yes")}
          </Act>
          <Act size="lg" disabled={busy} onClick={() => onAnswer("self")}>
            {t("serverapps.open.self")}
          </Act>
        </>
      }
    >
      <p>{t(signin.makes ? "serverapps.open.makesText" : "serverapps.open.askText", { title, login: signin.login })}</p>
      <p>{t("serverapps.open.never", { title })}</p>
      <div className="mt-2 flex min-h-11 items-center gap-3 text-foreground">
        <Checkbox id={tick} checked={always} onCheckedChange={(on) => setAlways(on === true)} className="size-5" />
        <label htmlFor={tick} className="min-w-0 flex-1 py-2.5 text-base">
          {t("serverapps.open.always")}
        </label>
      </div>
    </Middle>
  )
}

/** How somebody gets in for the first time where Popcan cannot sign them in. */
function FirstTime({
  app,
  card,
  checked,
  onOpen,
}: {
  app: Named
  card: ServerAppCard
  checked: boolean
  onOpen: () => void
}) {
  return (
    <Middle
      app={app}
      title={t("serverapps.card.title", { title: app.title })}
      end={
        <Act size="lg" variant="neutral" onClick={onOpen}>
          {t("serverapps.action.open")}
        </Act>
      }
    >
      <div className="grid min-w-0 gap-4 text-foreground">
        {card.kind === "signup" && <p>{t("serverapps.card.signup")}</p>}
        {card.kind === "file" &&
          (checked ? (
            <p className="whitespace-pre-wrap [overflow-wrap:anywhere]">{card.says}</p>
          ) : (
            <Says text={card.says ?? ""} app={app.id} />
          ))}
        {card.kind === "password" && (
          <>
            {card.refused ? (
              <Notice title={t("serverapps.card.refused")}>{t("serverapps.card.refusedText")}</Notice>
            ) : (
              <p className="text-muted-foreground">{t("serverapps.card.passwordText")}</p>
            )}
            <div className="grid min-w-0 divide-y divide-border border-y border-border">
              <FirstSignIn app={app.id} card={card} shown />
            </div>
          </>
        )}
      </div>
    </Middle>
  )
}

function OtherPassword({ app, login, onSaved }: { app: Named; login: string; onSaved: () => void }) {
  const [name, setName] = useState(login)
  const [password, setPassword] = useState("")
  const [busy, setBusy] = useState(false)
  const save = () => {
    setBusy(true)
    void tried(() => serverAppsSigninPut({ app: app.id }, { login: name.trim(), password })).then((done) => {
      setBusy(false)
      if (done) onSaved()
    })
  }
  return (
    <form
      className="grid min-w-0 gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        if (!busy && name.trim() && password) save()
      }}
    >
      <p className="text-sm text-pretty text-muted-foreground">
        {t("serverapps.open.otherText", { title: app.title })}
      </p>
      <Field label={t("serverapps.card.name")}>
        <Input autoComplete="off" value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      <Field label={t("serverapps.card.password")}>
        <Input
          type="password"
          autoComplete="new-password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
        />
      </Field>
      <Act type="submit" variant="neutral" loading={busy} disabled={!name.trim() || !password}>
        {t("common.action.save")}
      </Act>
    </form>
  )
}

/** The name and password beside the app: after a sign-in that failed, or when the owner asks for them. */
function Login({
  app,
  card,
  refused,
  known,
  onAgain,
  onClose,
}: {
  app: Named
  card: ServerAppCard
  refused: boolean
  /** Popcan can sign in here, so another password is of use to it */
  known: boolean
  onAgain: () => void
  onClose: () => void
}) {
  const id = useId()
  const [other, setOther] = useState(false)
  return (
    <aside
      aria-labelledby={id}
      className="grid w-80 min-w-0 shrink-0 content-start gap-5 overflow-y-auto border-s border-border bg-surface p-5 max-md:max-h-[60%] max-md:w-full max-md:gap-4 max-md:border-s-0 max-md:border-b max-md:px-4 max-md:py-3.5"
    >
      <div role={refused ? "alert" : undefined} className="grid gap-1.5">
        <div className="flex items-start justify-between gap-2">
          <h2 id={id} className="text-title font-medium text-balance">
            {t(refused ? "serverapps.open.refused" : "serverapps.open.loginTitle")}
          </h2>
          <Button
            variant="quiet"
            aria-label={t("serverapps.open.close")}
            className="-me-1.5 -mt-1 size-8 p-0 max-md:size-11"
            onClick={onClose}
          >
            <X aria-hidden />
          </Button>
        </div>
        {refused && (
          <p className="text-sm text-pretty text-muted-foreground">
            {t("serverapps.open.refusedText", { title: app.title })}
          </p>
        )}
      </div>
      <div className="grid min-w-0 divide-y divide-border border-y border-border">
        <FirstSignIn app={app.id} card={card} />
      </div>
      {other ? (
        <OtherPassword app={app} login={card.login ?? ""} onSaved={onAgain} />
      ) : (
        (refused || known) && (
          <div className="flex flex-wrap gap-2 md:grid">
            {refused && <Act onClick={onAgain}>{t("serverapps.job.again")}</Act>}
            {known && (
              <Act variant="quiet" onClick={() => setOther(true)}>
                {t("serverapps.open.other")}
              </Act>
            )}
          </div>
        )
      )}
    </aside>
  )
}

/** The frame with the page of an app. It says once how the opening ended. */
function Frame({
  app,
  self,
  before,
  hidden,
  send,
  onEnd,
}: {
  app: Named
  self: boolean
  /** When Popcan signed in the last time, for an app whose sign-in is watched */
  before: number | undefined
  hidden: boolean
  send: typeof sendOpening
  onEnd: (end: End, at?: number) => void
}) {
  const [opening, setOpening] = useState<DoorOpening>()
  const hide = useRef<() => void>(undefined)
  const over = useRef(false)
  const { id } = app
  const [since] = useState(before)
  const finish = (how: End, at?: number) => {
    if (over.current) return
    over.current = how !== "shown"
    onEnd(how, at)
  }
  const end = useEffectEvent(finish)
  useEffect(() => {
    const stop = new AbortController()
    let gone = false
    over.current = false
    doorOpen({ app: id, ...(self && { self }) }, { signal: stop.signal }).then(
      (o) => {
        if (gone) return
        if (!isWeb(o.action)) end("failed")
        else if (o.frame) setOpening(o)
        else end("tab")
      },
      () => !gone && end("failed"),
    )
    return () => {
      gone = true
      over.current = true
      stop.abort()
    }
  }, [id, self])
  useEffect(() => {
    if (!opening) return undefined
    hide.current = send(opening, FRAME)
    return () => {
      hide.current?.()
      hide.current = undefined
    }
  }, [opening, send])
  const loaded = () => {
    if (!hide.current) return
    hide.current()
    if (over.current) return
    if (since === undefined) {
      finish("in")
      return
    }
    serverAppsSignin({ app: id }).then(
      ({ last, at }) => {
        if (at === since || last === "") finish("shown")
        else finish(last === "done" ? "in" : last, at)
      },
      () => finish("shown"),
    )
  }
  if (!opening) return null
  return (
    <iframe
      name={FRAME}
      onLoad={loaded}
      title={app.title}
      sandbox={FRAME_SANDBOX}
      allow={frameMay(new URL(opening.action).origin)}
      className={cn("size-full border-0", hidden && "invisible")}
    />
  )
}

const TabLink = ({ app, self }: { app: Named; self: boolean }) => (
  <Act asChild size="lg" variant="neutral">
    <a href={openPath(app.id, self)} target="_blank" rel="noopener">
      {t("serverapps.shop.open", { title: app.title })}
      <ExternalLink aria-hidden />
      <span className="sr-only">, {t("serverapps.about.newTab")}</span>
    </a>
  </Act>
)

/** Hides the sidebar of the panel while the app is open, where there is one. */
function useFold() {
  const setFolded = use(PageSlotsContext)?.setFolded
  const [folded, setOwn] = useState(false)
  useEffect(() => {
    setFolded?.(folded)
    return () => setFolded?.(false)
  }, [setFolded, folded])
  return { folded, fold: setFolded && (() => setOwn((f) => !f)) }
}

/** An app inside the panel. What says whose page it is stays outside the frame, where the app cannot draw it. */
export function Opened({ detail, send = sendOpening }: { detail: ServerAppDetail; send?: typeof sendOpening }) {
  const narrow = useNarrow()
  const { folded, fold } = useFold()
  const q = useQuery(`server-app-signin:${detail.id}`, () => serverAppsSignin({ app: detail.id }))
  const [ready, setReady] = useState(canOpen(detail))
  if (!ready && canOpen(detail)) setReady(true)
  const [how, setHow] = useState<How>()
  const [round, setRound] = useState(0)
  const [end, setEnd] = useState<End>()
  const [at, setAt] = useState<number>()
  const [login, setLogin] = useState(false)

  const app: Named = { id: detail.id, title: detail.title || detail.id, iconPath: detail.iconPath }
  const { title } = app
  const signin = q.data
  const known = signin?.known === true
  const asks = known && !signin.always && !how
  const tells = !known && detail.first === true && detail.card !== undefined && !how
  const self = how === "self"
  const signs = known && !self
  const card: ServerAppCard | undefined = signin?.secret
    ? { kind: "password", login: signin.login, secret: signin.secret, seen: 1 }
    : detail.card?.secret
      ? detail.card
      : undefined

  const answer = (next: How) => {
    setHow(next)
    if (detail.first) void tried(() => serverAppsCardSeen({ app: app.id }))
  }
  const again = () => {
    setEnd(undefined)
    setLogin(false)
    setRound((n) => n + 1)
    q.reload()
  }
  const ended = (next: End, when?: number) => {
    setEnd(next)
    if (when !== undefined) setAt(when)
    if (next === "refused") setLogin(true)
  }
  const about = () => navigate(serverAppPath(app.id))

  const running = ready && !asks && !tells && (signin !== undefined || q.error !== undefined)
  const framed = running && end !== "tab" && end !== "silent" && end !== "failed"
  const loading = ready && end === undefined && !asks && !tells
  const who = !running
    ? undefined
    : end === "tab"
      ? t("serverapps.open.tab")
      : end === "refused"
        ? t("serverapps.open.not")
        : end === "in" && signs && signin.login
          ? t("serverapps.open.as", { login: signin.login })
          : undefined

  const reload = { id: "reload", label: t("serverapps.open.reload", { title }), onSelect: again }
  const tab = { id: "tab", label: t("serverapps.menu.tab"), onSelect: () => openTab(app.id) }
  const actions: PageAction[] = narrow
    ? []
    : [
        ...(framed && !loading ? [{ ...reload, icon: <RotateCw aria-hidden />, iconOnly: true }] : []),
        ...(fold
          ? [
              {
                id: "fold",
                label: t(folded ? "serverapps.open.show" : "serverapps.open.hide"),
                icon: folded ? (
                  <PanelLeftOpen aria-hidden className="rtl:-scale-x-100" />
                ) : (
                  <PanelLeftClose aria-hidden className="rtl:-scale-x-100" />
                ),
                iconOnly: true,
                onSelect: fold,
              },
            ]
          : []),
        ...(framed ? [{ ...tab, icon: <ExternalLink aria-hidden />, variant: "quiet" as const }] : []),
      ]
  const menu: MoreMenuItem[] = [
    ...(narrow && framed ? [tab] : []),
    ...(narrow && framed && !loading ? [reload] : []),
    ...(framed && card ? [{ id: "login", label: t("serverapps.open.login"), onSelect: () => setLogin(true) }] : []),
    { id: "about", label: t("serverapps.open.about", { title }), onSelect: about },
  ]

  const body = () => {
    const toAbout = (
      <Act size="lg" onClick={about}>
        {t("serverapps.open.about", { title })}
      </Act>
    )
    if (!ready) return <Middle app={app} title={t("serverapps.open.offTitle", { title })} end={toAbout} />
    if (asks) return <Question app={app} signin={signin} onAnswer={answer} />
    if (tells && detail.card && (signin || q.error))
      return (
        <FirstTime
          app={app}
          card={detail.card}
          checked={detail.checked !== undefined}
          onOpen={() => answer("signed")}
        />
      )
    if (end === "tab")
      return (
        <Middle
          app={app}
          title={t("serverapps.open.tabTitle", { title })}
          end={
            <>
              <TabLink app={app} self={self} />
              <Act size="lg" onClick={() => navigate(MINE_PATH)}>
                {t("serverapps.open.back")}
              </Act>
            </>
          }
        >
          <p>{t(signs ? "serverapps.open.tabSigned" : "serverapps.open.tabText")}</p>
        </Middle>
      )
    if (end === "silent" || end === "failed")
      return (
        <Middle
          app={app}
          title={t(`serverapps.open.${end}`, { title })}
          end={
            <>
              <Act size="lg" variant="neutral" onClick={again}>
                {t("serverapps.job.again")}
              </Act>
              {toAbout}
            </>
          }
        >
          <p role="alert">{t(`serverapps.open.${end}Text`)}</p>
        </Middle>
      )
    return (
      <div className="flex h-full min-h-0 min-w-0 max-md:flex-col">
        <div className="relative min-h-0 min-w-0 flex-1 max-md:order-2">
          {running && (
            <Frame
              key={round}
              app={app}
              self={self}
              before={signs ? (at ?? signin.at) : undefined}
              hidden={loading}
              send={send}
              onEnd={ended}
            />
          )}
          {loading && (
            <p
              role="status"
              className="absolute inset-0 flex items-center justify-center gap-2.5 text-base text-muted-foreground"
            >
              <LoaderCircle aria-hidden className="size-4 shrink-0 motion-safe:animate-spin" />
              {t(signs ? "serverapps.open.signing" : "serverapps.open.opening", { title })}
            </p>
          )}
        </div>
        {login && card && (
          <Login
            app={app}
            card={card}
            refused={end === "refused"}
            known={known}
            onAgain={() => {
              setHow("signed")
              again()
            }}
            onClose={() => setLogin(false)}
          />
        )}
      </div>
    )
  }
  return (
    <PageShell
      section="apps"
      pageKey={`server:${app.id}:open`}
      title={title}
      status={narrow && end !== "refused" ? undefined : who}
      actions={actions}
      menu={menu}
      onBack={() => navigate(MINE_PATH)}
      backLabel={t("serverapps.open.back")}
    >
      {body()}
    </PageShell>
  )
}

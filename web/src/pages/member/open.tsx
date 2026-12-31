import { useCallback, useEffect, useState, type ReactNode } from "react"
import { doorEnter, doorOpen, sessionState } from "../../api/api.gen"
import { codeOf } from "../../api/problem"
import { ApiError } from "../../api/request"
import { Actions, Big, Entry, Side } from "../../auth/frame"
import { SignIn } from "../../auth/sign-in"
import { t } from "../../i18n"
import { isWeb, sendOpening } from "../../lib/open-app"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { serverAppPath } from "../server-apps/paths"
import { MemberSignIn, NoAnswer, NotHere, Waiting } from "./bits"
import { MY_APPS, type Said } from "./paths"

type At = "opening" | "who" | "member" | "owner" | "closed" | "gone" | "address" | "off" | "failed"

function refusal(e: unknown): At {
  const code = codeOf(e)
  if (code === "closed" || code === "address" || code === "off") return code
  if (e instanceof ApiError && e.status === 401) return "who"
  return e instanceof ApiError && e.status === 404 ? "gone" : "failed"
}

const replacePage = (url: string) => window.location.replace(url)

/** A link from elsewhere leads here too, but only a page of the panel can have sent the visitor on by itself. */
const cameFromPanel = () =>
  URL.canParse(document.referrer) && new URL(document.referrer).origin === window.location.origin

function OwnerSignIn({ onDone }: { onDone: () => void }) {
  const s = useQuery("open-session", () => sessionState())
  if (s.data) return <SignIn passkeys={s.data.passkeys} onDone={onDone} />
  return s.error ? <NoAnswer onRetry={s.reload} /> : <Entry step="wait" art="can" title={t("app.loading")} />
}

/**
 * Lets this browser into an app: hands the hash the app sent along to the server and goes where the server says, nowhere
 * else. The hash leaves the address at once and the page its place in the history.
 */
export function Open({
  app,
  nonce: sent,
  said: answer,
  page,
  leave = replacePage,
  send = sendOpening,
}: {
  app: string
  nonce: string
  said?: Said
  /** One of its pages, by the name of its program */
  page?: string
  leave?: (url: string) => void
  send?: typeof sendOpening
}) {
  const [nonce] = useState(sent)
  // Only a page of the panel can have asked the owner.
  const [said] = useState(() => (answer === "once" && !cameFromPanel() ? undefined : answer))
  const [at, setAt] = useState<At>("opening")
  const [wanted, setWanted] = useState(() => sent === "" && cameFromPanel())
  const enter = useCallback(() => setAt("opening"), [])
  useEffect(() => {
    if (!window.location.search) return
    const kept = page ? `?page=${encodeURIComponent(page)}` : ""
    window.history.replaceState(null, "", `${window.location.pathname}${kept}`)
  }, [page])
  const opening = at === "opening" && nonce !== ""
  useEffect(() => {
    if (!opening) return undefined
    let gone = false
    const which = { app, ...(page && { page }) }
    doorEnter(which, { nonce }).then(
      ({ url }) => {
        if (gone) return
        if (isWeb(url)) leave(url)
        else setAt("failed")
      },
      (e: unknown) => !gone && setAt(refusal(e)),
    )
    return () => {
      gone = true
    }
  }, [app, page, nonce, opening, leave])

  const signing = at === "opening" && nonce === "" && wanted
  useEffect(() => {
    if (!signing) return undefined
    const stop = new AbortController()
    let gone = false
    const which = { app, ...(page && { page }), ...(said && { [said]: true }) }
    doorOpen(which, { signal: stop.signal }).then(
      (o) => {
        if (gone) return
        if (isWeb(o.action)) send(o)
        else setAt("failed")
      },
      async (e: unknown) => {
        const next = refusal(e)
        const owner = next === "gone" && page && (await sessionState().catch(() => undefined))?.signedIn
        if (gone) return
        if (owner) navigate(serverAppPath(app), true)
        else setAt(next)
      },
    )
    return () => {
      gone = true
      stop.abort()
    }
  }, [app, page, said, signing, send])

  const end = (title: string, text: string, more?: ReactNode) => (
    <Entry step={at} art="apart" off title={title} text={text}>
      {more}
    </Entry>
  )
  const apps = <Side onClick={() => navigate(MY_APPS, true)}>{t("member.open.apps")}</Side>
  if (!nonce && !wanted)
    return end(
      t("member.open.staleTitle"),
      t("member.open.stale"),
      <Actions>
        <Big onClick={() => setWanted(true)}>{t("common.action.open")}</Big>
        {apps}
      </Actions>,
    )
  switch (at) {
    case "opening":
      return (
        <Entry step={at} art="can" title={t("member.open.opening")}>
          <Waiting>{t("app.loading")}</Waiting>
        </Entry>
      )
    case "who":
      return (
        <Entry step={at} art="can" title={t("member.open.whoTitle")} text={t("member.open.who")}>
          <Actions>
            <Big onClick={() => setAt("member")}>{t("member.open.member")}</Big>
            <Side onClick={() => setAt("owner")}>{t("member.open.owner")}</Side>
          </Actions>
        </Entry>
      )
    case "member":
      return <MemberSignIn step={at} title={t("member.open.whoTitle")} text={t("member.sign.text")} onDone={enter} />
    case "owner":
      return <OwnerSignIn onDone={enter} />
    case "closed":
      return end(t("member.open.closedTitle"), t("member.open.closed"), apps)
    case "gone":
      return end(t("member.open.goneTitle"), t("member.open.gone"), apps)
    case "address":
      return end(t("member.open.addressTitle"), t("member.open.address"))
    case "off":
      return <NotHere />
    default:
      return <NoAnswer onRetry={enter} />
  }
}

import { useCallback, useEffect, useState } from "react"
import { meApps, meGet, meSignOut } from "../../api/api.gen"
import { codeOf } from "../../api/problem"
import { ApiError, onRefused } from "../../api/request"
import { Big, Entry } from "../../auth/frame"
import { t } from "../../i18n"
import { ErrorLine, useAct } from "../../lib/act"
import { useDocumentTitle } from "../../lib/document-title"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { MemberAccount } from "./account"
import { MemberSignIn, NoAnswer, NotHere } from "./bits"
import { MemberFrame } from "./frame"
import { MemberHome } from "./home"
import { Invitation } from "./invite"
import { MemberMessages, unreadOf, useMine } from "./messages"
import { Open } from "./open"
import type { MemberPlace } from "./paths"

const LOOK_MS = 30_000

const nothing = () => undefined

type Place = "home" | "messages" | "account"

function Inside({
  at,
  onIn,
  onOut,
  onSwitched,
  onGone,
}: {
  at: Place
  onIn: () => void
  onOut: () => void
  onSwitched: () => void
  onGone: () => void
}) {
  const q = useQuery(
    "me",
    async () => {
      const me = await meGet()
      return { me, apps: await meApps() }
    },
    LOOK_MS,
  )
  const posts = useMine()
  const { error, act } = useAct(nothing)
  const { data, reload } = q
  useEffect(() => {
    if (data) onIn()
  }, [data, onIn])
  useEffect(() => onRefused(reload), [reload])
  const gone = q.error instanceof ApiError && q.error.status === 401
  useEffect(() => {
    if (gone) onGone()
  }, [gone, onGone])
  if (codeOf(q.error) === "off") return <NotHere />
  if (codeOf(q.error) === "owner")
    return (
      <Entry step="other" art="can" title={t("member.other.title")} text={t("member.other.text")}>
        <Big onClick={() => navigate("/")}>{t("auth.action.home")}</Big>
      </Entry>
    )
  if (!data)
    return q.error && !gone ? <NoAnswer onRetry={q.reload} /> : <Entry step="wait" art="can" title={t("app.loading")} />
  const { me, apps } = data
  const out = () => act("out", () => meSignOut().then(onOut))
  return (
    <MemberFrame key={me.person} me={me} apps={apps} at={at} unread={unreadOf(posts)} onOut={out}>
      <ErrorLine text={error} />
      {at === "home" ? (
        <MemberHome me={me} apps={apps} />
      ) : at === "messages" ? (
        <MemberMessages me={me} posts={posts} />
      ) : (
        <MemberAccount me={me} onOut={out} onSwitched={onSwitched} />
      )}
    </MemberFrame>
  )
}

type Gate = "first" | "again" | "out"

const GATES = {
  first: ["member.sign.title", "member.sign.text"],
  again: ["member.sign.againTitle", "member.sign.again"],
  out: ["member.sign.outTitle", "member.sign.out"],
} as const

function Mine({ at }: { at: Place }) {
  const [gate, setGate] = useState<Gate>()
  const [wasIn, setWasIn] = useState(false)
  const [turn, setTurn] = useState(0)
  const onIn = useCallback(() => setWasIn(true), [])
  const onGone = useCallback(() => setGate(wasIn ? "again" : "first"), [wasIn])
  const start = useCallback(() => {
    setGate(undefined)
    setTurn((n) => n + 1)
  }, [])
  if (!gate)
    return <Inside key={turn} at={at} onIn={onIn} onOut={() => setGate("out")} onSwitched={start} onGone={onGone} />
  const [title, text] = GATES[gate]
  return <MemberSignIn step={gate} title={t(title)} text={t(text)} onDone={start} />
}

const TITLES = {
  home: "member.home.title",
  account: "member.account.title",
  messages: "appposts.mine.title",
  invite: "member.link.checking",
  open: "member.open.opening",
} as const

/** Everything an invited person sees. It asks the server only about them, and nothing about the panel of the owner. */
export default function MemberPage({ place }: { place: MemberPlace }) {
  useDocumentTitle(t(TITLES[place.at]))
  switch (place.at) {
    case "invite":
      return <Invitation />
    case "open":
      return <Open app={place.app} nonce={place.nonce} said={place.said} page={place.page} />
    default:
      return <Mine at={place.at} />
  }
}

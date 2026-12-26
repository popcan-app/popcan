import { Fingerprint } from "lucide-react"
import { useCallback, useEffect, useState } from "react"
import { meInviteBegin, meInviteCheck, meInviteFinish, type Invited } from "../../api/api.gen"
import { codeOf } from "../../api/problem"
import { ApiError } from "../../api/request"
import { Actions, Big, Entry, Problem, Side } from "../../auth/frame"
import { useLinkToken } from "../../auth/link-token"
import { t } from "../../i18n"
import { navigate } from "../../lib/router"
import { createPasskey, dismissed, passkeysAvailable } from "../../lib/webauthn"
import { listed } from "../people/model"
import { MemberSignIn, NoAnswer, NotHere, Waiting, type Say } from "./bits"
import { MY_APPS } from "./paths"

type State =
  | { at: "checking" | "failed" | "off" | "gone" | "late" | "used" }
  | { at: "ask" | "make" | "cannot" | "ready"; who: Invited }

function deadEnd(e: unknown): State {
  const code = codeOf(e)
  if (code === "off") return { at: "off" }
  if (code === "link-used") return { at: "used" }
  if (code === "link-expired") return { at: "late" }
  return e instanceof ApiError && e.status < 500 && e.status !== 429 ? { at: "gone" } : { at: "failed" }
}

const home = () => navigate(MY_APPS, true)

/** Accepts an invitation: its link, a passkey, and in. */
export function Invitation() {
  const [state, setState] = useState<State>({ at: "checking" })
  const [busy, setBusy] = useState(false)
  const [broken, setBroken] = useState<Say>()
  const again = useCallback(() => {
    setBroken(undefined)
    setState({ at: "checking" })
  }, [])
  const token = useLinkToken(again)
  const checking = state.at === "checking"
  useEffect(() => {
    if (!checking) return undefined
    let gone = false
    meInviteCheck({ token }).then(
      (who) => !gone && setState({ at: "ask", who }),
      (e: unknown) => !gone && setState(deadEnd(e)),
    )
    return () => {
      gone = true
    }
  }, [token, checking])

  const make = (who: Invited) => {
    if (busy) return
    setBusy(true)
    setBroken(undefined)
    const run = async () => {
      const b = await meInviteBegin({ token })
      const response = await createPasskey(b.options)
      await meInviteFinish({ ceremony: b.ceremony, response })
      window.history.replaceState(null, "", window.location.pathname)
      setState({ at: "ready", who })
    }
    run()
      .catch((e: unknown) => {
        if (dismissed(e)) return setBroken({ say: t("member.in.stopped"), calm: true })
        setBroken({ say: t("member.error.generic") })
        setState({ at: "checking" })
      })
      .finally(() => setBusy(false))
  }

  switch (state.at) {
    case "checking":
      return <Entry step="checking" art="key" title={t("member.link.checking")} />
    case "failed":
      return <NoAnswer onRetry={again} />
    case "off":
      return <NotHere />
    case "gone":
      return <Entry step="gone" art="apart" off title={t("member.link.goneTitle")} text={t("member.link.gone")} />
    case "late":
      return <Entry step="late" art="apart" off title={t("member.link.lateTitle")} text={t("member.link.late")} />
    case "used":
      return (
        <MemberSignIn
          step="used"
          art="apart"
          off
          title={t("member.link.usedTitle")}
          text={t("member.link.used")}
          onDone={home}
        />
      )
    case "ready":
      return (
        <Entry
          step="ready"
          art="can"
          title={t("member.in.readyTitle", { name: state.who.name })}
          text={t("member.in.ready")}
        >
          <Big onClick={home}>{t("member.in.readyGo")}</Big>
        </Entry>
      )
    case "cannot":
      return (
        <Entry step="cannot" art="tab" title={t("member.in.cannotTitle")} text={t("member.in.cannot")}>
          <Side onClick={() => setState({ at: "ask", who: state.who })}>{t("common.action.back")}</Side>
        </Entry>
      )
    default: {
      const { who } = state
      if (busy)
        return (
          <Entry step="making" art="touch" title={t("member.in.waitingTitle")} text={t("member.in.waiting")}>
            <Waiting>{t("auth.waiting.status")}</Waiting>
          </Entry>
        )
      return (
        <Entry
          step="ask"
          art={who.again ? "key" : "can"}
          title={t(who.again ? "member.in.againTitle" : "member.in.title", { name: who.name, host: who.host })}
          text={
            who.again
              ? t("member.in.again")
              : who.apps.length > 0
                ? t("member.in.apps", { apps: listed(who.apps), host: who.host })
                : t("member.in.noApps", { host: who.host })
          }
        >
          <Problem calm={broken?.calm}>{broken?.say}</Problem>
          <Actions>
            <Big onClick={() => (passkeysAvailable() ? make(who) : setState({ at: "cannot", who }))}>
              <Fingerprint aria-hidden />
              {t("member.in.make")}
            </Big>
          </Actions>
          <p className="text-sm text-pretty text-muted-foreground">{t("member.in.stranger", { host: who.host })}</p>
        </Entry>
      )
    }
  }
}

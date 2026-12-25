import { Button, Dialog, DialogContent, Field, Input, TextButton } from "@popcan/ui"
import { useState } from "react"
import { tunnelDisconnect, type TunnelOverview } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt, ErrorLine } from "../../lib/act"
import { needsReauth } from "../../shell/reauth"
import { isHere, type Place } from "./address-model"
import { footer44, NoOtherWay } from "./bits"
import type { Moving } from "./moving"
import { noAnswer, tunnelError, type TunnelError } from "./tunnel-model"

function textOf(st: TunnelOverview, again: boolean) {
  if (again) return t("settings.address.cf.again.text")
  if (st.state === "unfinished") return t("settings.address.cf.clean.text")
  return t("settings.address.cf.off.text", { panel: st.panel ?? "" })
}

function backTo(place: Place, earlier: string | undefined, using: boolean): string | undefined {
  if (earlier) return t("settings.address.cf.off.back", { address: earlier })
  if (using || place.kind === "self") return undefined
  if (!place.url) return t("settings.address.off.openPort", { port: String(place.port) })
  return t(place.kind === "home" ? "settings.address.off.homeAt" : "settings.address.off.openAt", {
    address: place.url,
  })
}

const USING = { self: "usingSelf", home: "usingHome", open: "usingOpen" } as const

export function Disconnect({
  st,
  place,
  onClose,
  onGone,
}: {
  st: TunnelOverview
  place: Place
  onClose: () => void
  onGone: (moving?: Moving) => void
}) {
  const [busy, setBusy] = useState(false)
  const [again, setAgain] = useState(false)
  const [token, setToken] = useState("")
  const [problem, setProblem] = useState<TunnelError>()
  const unfinished = st.state === "unfinished"
  const using = isHere(st.panel && `https://${st.panel}`, window.location.origin)
  const earlier = st.earlierPanel
  const to = earlier ? (earlier.includes("://") ? earlier : `https://${earlier}`) : ""

  const run = (leave: boolean) => {
    setBusy(true)
    setProblem(undefined)
    void attempt(async () => {
      try {
        await tunnelDisconnect(leave ? { leave } : token.trim() ? { token: token.trim() } : {})
        onGone(using ? { to, earlier: true } : undefined)
      } catch (e) {
        if (needsReauth(e)) throw e
        const known = tunnelError(e)
        if (!known && using && noAnswer(e)) onGone({ to, earlier: true })
        else if (!known) throw e
        else if (known.code === "token" || known.code === "rights") {
          setAgain(true)
          if (again) setProblem(known.code)
        } else setProblem(known.code)
      }
    }).then(() => setBusy(false))
  }

  const title = again
    ? "settings.address.cf.again.title"
    : unfinished
      ? "settings.address.cf.clean.title"
      : "settings.address.cf.off.title"
  const back = backTo(place, earlier, using)
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        className={footer44}
        title={t(title)}
        description={textOf(st, again)}
        footer={
          <>
            <Button onClick={onClose}>{t("common.action.cancel")}</Button>
            <Button
              variant={unfinished ? "neutral" : "danger"}
              loading={busy}
              disabled={again && !token.trim()}
              onClick={() => run(false)}
            >
              {t(unfinished ? "settings.address.cf.clean.open" : "settings.address.cf.off.open")}
            </Button>
          </>
        }
      >
        <div className="grid min-w-0 gap-4 pt-1">
          {again ? (
            <>
              <Field label={t("settings.address.cf.again.label")} description={t("settings.address.cf.again.hint")}>
                <Input
                  type="password"
                  autoComplete="off"
                  dir="ltr"
                  maxLength={512}
                  className="min-h-10 max-md:min-h-11"
                  value={token}
                  onChange={(e) => setToken(e.currentTarget.value)}
                />
              </Field>
              <p className="border-t border-border pt-3.5 text-muted-foreground">
                {t("settings.address.cf.leave.ask")}{" "}
                <TextButton className="inline max-md:py-3" disabled={busy} onClick={() => run(true)}>
                  {t("settings.address.cf.leave.do")}
                </TextButton>
                <br />
                {t("settings.address.cf.leave.text")}
              </p>
            </>
          ) : unfinished ? null : (
            <>
              {back ? <p className="[overflow-wrap:anywhere]">{back}</p> : null}
              <p className="text-muted-foreground">{t("settings.address.cf.off.after")}</p>
              {using ? (
                <p className="border-t border-border pt-3.5">
                  <span className="font-medium">{t("settings.address.cf.off.using")}</span>{" "}
                  {t(earlier ? "settings.address.cf.off.usingBack" : `settings.address.cf.off.${USING[place.kind]}`)}
                </p>
              ) : null}
              {!earlier && place.kind === "self" ? <NoOtherWay place={place} /> : null}
            </>
          )}
          <ErrorLine
            text={problem && t("settings.address.notGone", { why: t(`settings.address.cf.error.${problem}`) })}
          />
        </div>
      </DialogContent>
    </Dialog>
  )
}

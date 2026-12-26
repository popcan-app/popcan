import { cn } from "@popcan/ui"
import { useEffect, useEffectEvent, useState } from "react"
import { serverAppsSecretShow, type ServerAppCard } from "../../api/api.gen"
import { t } from "../../i18n"
import { copy } from "../../lib/act"
import { navigate } from "../../lib/router"
import { Act, Row } from "../settings/quiet"
import { tried } from "./bits"
import { serverAppPath } from "./paths"

const FOLD = 3
const SHORT = 160

/** What a file says to whoever installs it: the words of a stranger, shown as they are and never as links. */
export function Says({
  text,
  folded,
  app,
  ours,
}: {
  text: string
  folded?: boolean
  app?: string
  /** The heading over words of Popcan itself, those of a checked file */
  ours?: string
}) {
  const title = ours ?? t("serverapps.card.says")
  const long = text.length > SHORT || text.split("\n").length > FOLD
  const [whole, setWhole] = useState(!folded || !long)
  return (
    <section aria-label={title} className="grid min-w-0 justify-items-start gap-2">
      <h2 className="text-title font-medium">{title}</h2>
      {!ours && <p className="text-sm text-muted-foreground">{t("serverapps.card.saysHint")}</p>}
      <p
        dir="auto"
        translate="no"
        className={cn(
          "max-w-[68ch] min-w-0 border-s-2 border-border ps-4 text-sm whitespace-pre-wrap [overflow-wrap:anywhere]",
          !whole && "line-clamp-3",
        )}
      >
        {text}
      </p>
      {(!whole || app) && (
        <div className="flex flex-wrap gap-2">
          {!whole && <Act onClick={() => setWhole(true)}>{t("serverapps.card.whole")}</Act>}
          {app && <Act onClick={() => navigate(serverAppPath(app, "log"))}>{t("serverapps.card.log")}</Act>}
        </div>
      )}
    </section>
  )
}

export function Password({
  app,
  name,
  given = true,
  label,
  shown,
}: {
  app: string
  name: string
  given?: boolean
  label: string
  /** It is there at once, without a press */
  shown?: boolean
}) {
  const [value, setValue] = useState<string>()
  const show = () => void tried(() => serverAppsSecretShow({ app, name }).then((r) => setValue(r.value)))
  const begin = useEffectEvent(() => {
    if (shown && given) show()
  })
  useEffect(() => begin(), [])
  return (
    <Row
      label={label}
      value={
        !given ? (
          t("serverapps.app.passwordMissing")
        ) : value === undefined ? undefined : (
          <code dir="ltr" translate="no" className="select-all">
            {value}
          </code>
        )
      }
    >
      {given &&
        (value === undefined ? (
          <Act onClick={show}>{t("serverapps.app.show")}</Act>
        ) : (
          <Act aria-label={`${t("common.action.copy")}: ${label}`} onClick={() => copy(value)}>
            {t("common.action.copy")}
          </Act>
        ))}
    </Row>
  )
}

/** The name and the password Popcan made for the first sign-in. */
export function FirstSignIn({ app, card, shown }: { app: string; card: ServerAppCard; shown?: boolean }) {
  const { login, secret } = card
  const name = t("serverapps.card.name")
  return (
    <>
      {login && (
        <Row label={name} value={<bdi translate="no">{login}</bdi>}>
          <Act aria-label={`${t("common.action.copy")}: ${name}`} onClick={() => copy(login)}>
            {t("common.action.copy")}
          </Act>
        </Row>
      )}
      {secret && <Password app={app} name={secret} label={t("serverapps.card.password")} shown={shown} />}
    </>
  )
}

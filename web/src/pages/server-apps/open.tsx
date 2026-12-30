import { Button, type ButtonProps } from "@popcan/ui"
import { useState } from "react"
import {
  serverAppsCardSeen,
  serverAppsGet,
  serverAppsList,
  type ServerApp,
  type ServerAppDetail,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { Loaded } from "../../lib/loaded"
import { useQuery } from "../../lib/use-query"
import { Act, Dlg } from "../settings/quiet"
import { Notice, tried } from "./bits"
import { FirstSignIn, Says } from "./card"
import { SharedOffer } from "./shared"
import { openPath } from "../member/paths"
import { advises, canOpen } from "./model"

function CardText({ detail }: { detail: ServerAppDetail }) {
  const { id: app, card, checked } = detail
  if (!card) return null
  if (card.kind === "file")
    return checked ? (
      <p className="text-sm whitespace-pre-wrap [overflow-wrap:anywhere]">{card.says}</p>
    ) : (
      <Says text={card.says ?? ""} app={app} />
    )
  if (card.kind === "signup") return <p>{t("serverapps.card.signup")}</p>
  return (
    <>
      {card.refused ? (
        <Notice title={t("serverapps.card.refused")}>{t("serverapps.card.refusedText")}</Notice>
      ) : (
        <p className="text-sm text-muted-foreground">{t("serverapps.card.passwordText")}</p>
      )}
      <div className="grid min-w-0 divide-y divide-border border-y border-border">
        <FirstSignIn app={app} card={card} shown />
      </div>
    </>
  )
}

function FirstOpen({ app, onClose }: { app: ServerApp; onClose: () => void }) {
  const q = useQuery(`server-app-card:${app.id}`, () => serverAppsGet({ app: app.id }))
  const all = useQuery("server-apps", () => serverAppsList()).data
  const go = () => {
    if (q.data) void tried(() => serverAppsCardSeen({ app: app.id }))
    onClose()
  }
  return (
    <Dlg
      onClose={onClose}
      title={t("serverapps.card.title", { title: app.title || app.id })}
      footer={
        <>
          <Button onClick={onClose}>{t("common.action.cancel")}</Button>
          <Button asChild variant="neutral">
            <a href={openPath(app.id)} target="_blank" rel="noopener" onClick={go}>
              {t("serverapps.action.open")}
            </a>
          </Button>
        </>
      }
    >
      <Loaded q={q}>
        {(detail) => (
          <>
            <CardText detail={detail} />
            <SharedOffer detail={detail} />
          </>
        )}
      </Loaded>
      {all && advises(app, all) && (
        <section aria-label={t("serverapps.card.addressTitle")} className="grid min-w-0 gap-1 text-sm">
          <h3 className="font-medium">{t("serverapps.card.addressTitle")}</h3>
          <p>{t("serverapps.card.addressWhy")}</p>
          <p>{t("serverapps.card.address")}</p>
        </section>
      )}
    </Dlg>
  )
}

/** Opens the page of an app in a tab of its own. The first time it says before how to sign in there. */
export function OpenApp({ app, label, variant }: { app: ServerApp; label?: string; variant?: ButtonProps["variant"] }) {
  const [asking, setAsking] = useState(false)
  if (!canOpen(app)) return null
  if (app.first)
    return (
      <>
        <Act variant={variant} aria-label={label} onClick={() => setAsking(true)}>
          {t("serverapps.action.open")}
        </Act>
        {asking && <FirstOpen app={app} onClose={() => setAsking(false)} />}
      </>
    )
  return (
    <Act variant={variant} asChild>
      <a href={openPath(app.id)} target="_blank" rel="noopener" aria-label={label}>
        {t("serverapps.action.open")}
      </a>
    </Act>
  )
}

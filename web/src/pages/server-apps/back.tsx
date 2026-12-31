import { useState } from "react"
import { serverAppsBack, type ServerAppBack, type ServerAppDetail } from "../../api/api.gen"
import { t } from "../../i18n"
import { shortDate } from "../../lib/format"
import { useNow } from "../../lib/use-now"
import { Act, Ask, Group, Row } from "../settings/quiet"
import { saidWhen } from "../settings/said"
import { tried } from "./bits"
import { switchTexts } from "./include-model"

const MINUTE = 60_000

function words(back: ServerAppBack, name: string, title: string, when: string) {
  const date = shortDate(back.until)
  if (back.kind === "update")
    return {
      label: t("serverapps.back.update"),
      hint: t("serverapps.back.updateHint", { date, when }),
      ask: t("serverapps.back.askUpdate"),
      text: t("serverapps.back.askUpdateText", { when }),
    }
  const label = t("serverapps.back.move", { name })
  return back.loses
    ? {
        label,
        hint: t("serverapps.back.lostHint", { date, when }),
        ask: t("serverapps.back.askLost", { title, when }),
        text: t("serverapps.back.askLostText"),
      }
    : {
        label,
        hint: t("serverapps.back.moveHint", { date }),
        ask: t("serverapps.back.askMove", { title }),
        text: t("serverapps.back.askMoveText"),
      }
}

/** The way back of the last move or update, while it is open. */
export function WayBack({
  detail,
  back,
  name,
  reload,
}: {
  detail: ServerAppDetail
  back: ServerAppBack
  name: string
  reload: () => void
}) {
  const [asked, setAsked] = useState(false)
  const now = useNow(MINUTE)
  const said = words(back, name, detail.title || detail.id, saidWhen(back.since, now))
  return (
    <Group title={t("serverapps.back.title")}>
      <Row label={said.label} hint={said.hint}>
        <Act aria-label={said.label} onClick={() => setAsked(true)}>
          {t("serverapps.back.do")}
        </Act>
      </Row>
      <Ask
        open={asked}
        onClose={() => setAsked(false)}
        title={said.ask}
        description={[said.text, ...switchTexts(back.switches)].join(" ")}
        confirm={t("serverapps.back.do")}
        tone={back.loses ? "danger" : "primary"}
        onConfirm={() => void tried(() => serverAppsBack({ app: detail.id }).finally(reload))}
      />
    </Group>
  )
}

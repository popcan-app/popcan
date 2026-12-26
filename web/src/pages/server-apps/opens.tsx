import { addressApps } from "../../api/api.gen"
import { t } from "../../i18n"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { settingsPath } from "../settings/map"
import { Act, Row } from "../settings/quiet"
import { opensText } from "./model"

export const SecureAct = () => (
  <Act onClick={() => navigate(settingsPath("address"))}>{t("serverapps.action.secure")}</Act>
)

/** Where the page of a new app will open, before it is installed. */
export function Opens({ secure }: { secure: boolean }) {
  const at = useQuery("address-apps", () => addressApps()).data
  const lacks = secure && at !== undefined && !at.secure
  return (
    <Row label={t("serverapps.offer.opens")} hint={at && (lacks ? t("serverapps.why.secure") : opensText(at))}>
      {at && (lacks || at.way === "none") && <SecureAct />}
    </Row>
  )
}

import { addressApps } from "../../api/api.gen"
import { t, type MessageKey } from "../../i18n"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { settingsPath } from "../settings/map"
import { Act, Row } from "../settings/quiet"
import { opensText } from "./model"

/** The shortest way to a secure address: names in the tunnel that is there, or else a tunnel. */
async function toSecure() {
  const zone = await addressApps().then(
    (at) => at.zone,
    () => undefined,
  )
  navigate(settingsPath(zone ? "address/apps" : "address/cloudflare"))
}

export const SecureAct = ({ label = "serverapps.action.secure" }: { label?: MessageKey }) => (
  <Act onClick={() => void toSecure()}>{t(label)}</Act>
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

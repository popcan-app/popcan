import { useState } from "react"
import { t } from "../../i18n"
import type { Settings } from "../../lib/settings"
import { Act, Group, OpenRow, PageRow, Row } from "../settings/quiet"
import { AddressDialog } from "./address-dialog"
import { SHARED_PATH } from "./paths"
import { APPS_ORIGIN } from "./review"
import { ServerAppsFlip } from "./switch"

/** What holds for all apps on the server. */
export function Area({ s }: { s: Settings }) {
  const [editing, setEditing] = useState(false)
  const address = s.get(APPS_ORIGIN)
  return (
    <>
      <Group title={t("serverapps.area.address")}>
        <Row
          label={address ? <bdi dir="ltr">{address}</bdi> : t("serverapps.area.addressNone")}
          hint={t(address ? "serverapps.area.addressHint" : "serverapps.area.addressLocal")}
        >
          <Act disabled={!s.ready} onClick={() => setEditing(true)}>
            {t("serverapps.area.change")}
          </Act>
        </Row>
        {s.get("serverapps.enabled") === "true" && <PageRow page="address/apps" />}
      </Group>
      {s.get("serverapps.enabled") === "true" && (
        <Group>
          <OpenRow label={t("serverapps.shared.title")} hint={t("serverapps.shared.turnOn")} href={SHARED_PATH} />
        </Group>
      )}
      <Group title={t("serverapps.area.always")}>
        <Row label={<span className="font-normal">{t("serverapps.area.alwaysData")}</span>} />
        <Row label={<span className="font-normal">{t("serverapps.area.alwaysPhone")}</span>} />
        <Row label={<span className="font-normal">{t("serverapps.area.alwaysAgents")}</span>} />
      </Group>
      <ServerAppsFlip s={s} />
      {editing && <AddressDialog s={s} onClose={() => setEditing(false)} />}
    </>
  )
}

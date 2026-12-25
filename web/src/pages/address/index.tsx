import { SettingsGroup, SettingsRow } from "@popcan/ui"
import { t } from "../../i18n"
import { panelAddressOk } from "../address/address-model"
import { TextSetting } from "../settings/parts"
import { OtherAddresses } from "../address/address"
import { Tunnel } from "../address/tunnel"
import type { BodyProps } from "../settings/body"
import { PartLinks } from "../settings/links"

export function Address({ s }: BodyProps) {
  return (
    <>
      <SettingsGroup title={t("settings.network.address.title")}>
        <SettingsRow
          label={t("settings.network.publicAddress.label")}
          description={t("settings.network.publicAddress.description")}
        >
          <TextSetting
            s={s}
            k="server.origin"
            label={t("settings.network.publicAddress.label")}
            placeholder="https://popcan.example.com"
            problem={(v) =>
              panelAddressOk(v, s.get("server.pagesOrigin")) ? undefined : t("settings.network.publicAddress.invalid")
            }
          />
        </SettingsRow>
        <OtherAddresses s={s} />
      </SettingsGroup>
      <Tunnel s={s} />
      <PartLinks parts={["address/claude"]} />
    </>
  )
}

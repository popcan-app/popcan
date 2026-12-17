import { SettingsGroup, SettingsRow, SettingsSelect } from "@popcan/ui"
import { tokensChatRights, tokensMode, type AdminToken } from "../api/api.gen"
import { t } from "../i18n"
import { chatsWithAgent, servesMcp } from "./settings-model"

export const tokenModes = () => [
  { value: "lite", label: t("settings.access.mode.lite") },
  { value: "dev", label: t("settings.access.mode.dev") },
]

export const modeHint = (mode: AdminToken["mode"]) =>
  mode === "lite" ? t("settings.access.mode.liteHint") : t("settings.access.mode.devHint")

export const modeOf = (value: string): AdminToken["mode"] => (value === "dev" ? "dev" : "lite")

export function TokenModes({ tokens, reload }: { tokens: readonly AdminToken[]; reload: () => void }) {
  const chatting = tokens.filter(chatsWithAgent)
  return (
    <>
      {tokens.length > 0 && (
        <SettingsGroup title={t("settings.access.mode.title")}>
          {tokens.map((x) => (
            <SettingsRow
              key={x.id}
              label={<bdi>{x.name}</bdi>}
              description={
                x.mode === "lite" && !servesMcp(x) ? t("settings.access.mode.liteApiHint") : modeHint(x.mode)
              }
            >
              <SettingsSelect
                label={t("settings.access.mode.selectLabel", { name: x.name })}
                value={x.mode}
                options={tokenModes()}
                onValueChange={(v) => void tokensMode({ id: x.id }, { mode: modeOf(v) }).then(reload, reload)}
              />
            </SettingsRow>
          ))}
        </SettingsGroup>
      )}
      {chatting.length > 0 && (
        <SettingsGroup title={t("settings.access.chatRights.title")}>
          {chatting.map((x) => (
            <SettingsRow
              key={x.id}
              label={<bdi>{x.name}</bdi>}
              description={t("settings.access.chatRights.description")}
            >
              <SettingsSelect
                label={t("settings.access.chatRights.selectLabel", { name: x.name })}
                value={x.chatRights}
                options={[
                  { value: "token", label: t("settings.access.chatRights.token") },
                  { value: "agent", label: t("settings.access.chatRights.agent") },
                ]}
                onValueChange={(v) =>
                  void tokensChatRights({ id: x.id }, { rights: v === "agent" ? "agent" : "token" }).then(
                    reload,
                    reload,
                  )
                }
              />
            </SettingsRow>
          ))}
        </SettingsGroup>
      )}
    </>
  )
}

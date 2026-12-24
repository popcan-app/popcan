import {
  Field,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SettingsGroup,
  SettingsRow,
  SettingsSelect,
} from "@popcan/ui"
import { tokensChatRights, tokensMode, type AdminToken } from "../api/api.gen"
import { t } from "../i18n"
import { attempt } from "../lib/act"
import { chatsWithAgent, servesMcp, type TokenMode } from "./settings-model"

export const tokenModes = () => [
  { value: "lite", label: t("settings.access.mode.lite") },
  { value: "dev", label: t("settings.access.mode.dev") },
]

export function modeHint(mode: TokenMode, mcp = true): string {
  if (mode === "dev") return t("settings.access.mode.devHint")
  return mcp ? t("settings.access.mode.liteHint") : t("settings.access.mode.liteApiHint")
}

/** The mode of a token that is being made. */
export function NewTokenMode({
  mode,
  mcp,
  disabled,
  onChange,
}: {
  mode: TokenMode
  mcp: boolean
  disabled?: boolean
  onChange: (mode: TokenMode) => void
}) {
  return (
    <Field label={t("settings.access.mode.title")} description={modeHint(mode, mcp)}>
      <Select value={mode} disabled={disabled} onValueChange={(v) => onChange(modeOf(v))}>
        <SelectTrigger />
        <SelectContent>
          {tokenModes().map((m) => (
            <SelectItem key={m.value} value={m.value}>
              {m.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </Field>
  )
}

export const modeOf = (value: string): TokenMode => (value === "dev" ? "dev" : "lite")

export function TokenModes({ tokens, reload }: { tokens: readonly AdminToken[]; reload: () => void }) {
  const chatting = tokens.filter(chatsWithAgent)
  return (
    <>
      {tokens.length > 0 && (
        <SettingsGroup title={t("settings.access.mode.title")}>
          {tokens.map((x) => (
            <SettingsRow key={x.id} label={<bdi>{x.name}</bdi>} description={modeHint(x.mode, servesMcp(x))}>
              <SettingsSelect
                label={t("settings.access.mode.selectLabel", { name: x.name })}
                value={x.mode}
                options={tokenModes()}
                onValueChange={(v) => void attempt(() => tokensMode({ id: x.id }, { mode: modeOf(v) }).then(reload))}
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
                  void attempt(() =>
                    tokensChatRights({ id: x.id }, { rights: v === "agent" ? "agent" : "token" }).then(reload),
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

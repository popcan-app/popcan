import { Button, CopyButton, SettingsAction, SettingsGroup, SettingsNote, SettingsRow } from "@popcan/ui"
import { ExternalLink, KeyRound, Shield } from "lucide-react"
import { useState } from "react"
import { linkDdnsStatus, tokensCreate } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { attempt, copy } from "../lib/act"
import { dateTime } from "../lib/format"
import { navigate } from "../lib/router"
import type { Settings } from "../lib/settings"
import { useQuery } from "../lib/use-query"
import { panelAddress } from "./ddns-model"
import { claudeAddress } from "./settings-address-model"
import { MCP_SCOPE } from "./settings-model"
import { Mono } from "./settings-parts"

const CONNECTORS = "https://claude.ai/customize/connectors"
const DAY = 86_400_000

function Value({ value }: { value: string }) {
  const [copied, setCopied] = useState(false)
  return (
    <span className="flex min-w-0 items-center gap-1.5 select-text" dir="ltr">
      <Mono>{value}</Mono>
      <CopyButton
        {...kitProps.copyButton}
        copied={copied}
        copyLabel={t("common.action.copy")}
        onClick={() => copy(value, () => setCopied(true))}
      />
    </span>
  )
}

export function ConnectClaude({ s }: { s: Settings }) {
  const ddns = useQuery("link-ddns-claude", () => linkDdnsStatus())
  const [key, setKey] = useState<{ token: string; ends: number }>()
  const [busy, setBusy] = useState(false)
  const at = claudeAddress(s.get("server.origin"), panelAddress(ddns.data))
  const days = Number(s.get("access.tokenMaxDays")) || 30
  const create = () => {
    setBusy(true)
    void attempt(async () => {
      const r = await tokensCreate({
        name: "claude.ai",
        mode: "lite",
        scopes: [MCP_SCOPE, "skills.run", "agent.chat"],
        days,
      })
      setKey({ token: r.token, ends: (Date.now() + days * DAY) / 1000 })
    }).then(() => setBusy(false))
  }
  return (
    <>
      <SettingsGroup title={t("settings.claude.address.title")}>
        {"url" in at ? (
          <SettingsRow
            label={t("settings.claude.address.label")}
            description={t("settings.claude.address.description")}
          >
            <Value value={at.url} />
          </SettingsRow>
        ) : (
          <SettingsRow
            label={t("settings.claude.address.label")}
            description={t(`settings.claude.address.${at.problem}`)}
          >
            <Button size="sm" onClick={() => navigate("/settings/network")}>
              {t("settings.claude.address.open")}
            </Button>
          </SettingsRow>
        )}
      </SettingsGroup>
      <SettingsGroup title={t("settings.claude.key.title")}>
        <SettingsRow label={t("settings.claude.key.label")} description={t("settings.claude.key.description")}>
          {key ? (
            <Value value={key.token} />
          ) : (
            <Button size="sm" variant="primary" disabled={busy || !s.ready || !("url" in at)} onClick={create}>
              <KeyRound aria-hidden />
              {t("settings.claude.key.create")}
            </Button>
          )}
        </SettingsRow>
        {key ? (
          <>
            <SettingsRow label={t("settings.claude.key.header")} description={t("settings.claude.key.once")}>
              <Value value={`Bearer ${key.token}`} />
            </SettingsRow>
            <SettingsAction hint={t("settings.claude.key.ends", { date: dateTime(key.ends) })} />
          </>
        ) : null}
      </SettingsGroup>
      <SettingsGroup title={t("settings.claude.steps.title")}>
        <ol className="grid list-decimal gap-2 py-2 ps-8 pe-3 text-sm">
          <li>{t("settings.claude.steps.add")}</li>
          <li>{t("settings.claude.steps.key")}</li>
          <li>{t("settings.claude.steps.header")}</li>
          <li>{t("settings.claude.steps.use")}</li>
        </ol>
        <SettingsAction>
          <Button size="sm" onClick={() => window.open(CONNECTORS, "_blank", "noopener,noreferrer")}>
            <ExternalLink aria-hidden />
            {t("settings.claude.steps.open")}
          </Button>
        </SettingsAction>
      </SettingsGroup>
      <SettingsNote icon={<Shield />}>{t("settings.claude.note")}</SettingsNote>
    </>
  )
}

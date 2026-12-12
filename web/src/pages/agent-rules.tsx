import {
  Button,
  Field,
  IconTile,
  SegmentedControl,
  SegmentedControlItem,
  SettingsGroup,
  SettingsRow,
  Textarea,
} from "@popcan/ui"
import { Lock, SlidersHorizontal } from "lucide-react"
import { useState } from "react"
import { settingsPut, settingsReset, type AgentStatus, type Setting } from "../api/api.gen"
import { t } from "../i18n"
import { askOf, ruleCount } from "./agent-model"

const errText = (err: unknown) => (err instanceof Error && err.message ? err.message : t("app.error"))

export function PromptRules({
  setting,
  status,
  onSaved,
}: {
  setting: Setting | undefined
  status: AgentStatus | undefined
  onSaved: () => void
}) {
  const saved = setting?.value ?? ""
  const [draft, setDraft] = useState<string | null>(null)
  const [error, setError] = useState<string>()
  const rules = draft ?? saved
  const run = (p: Promise<unknown>) => {
    setError(undefined)
    p.then(onSaved).catch((err: unknown) => setError(errText(err)))
  }
  return (
    <section aria-labelledby="prompt-rules" className="grid min-w-0 gap-2.5">
      <h2 id="prompt-rules" className="mx-1 text-2xs font-semibold text-muted-foreground">
        {t("agent.rules.title")}
      </h2>
      <div className="squircle grid min-w-0 gap-2.5 rounded-2xl bg-muted/40 px-3.5 py-3 shadow-raise">
        <div className="flex min-w-0 items-center gap-2.5">
          <IconTile icon={<Lock />} />
          <div className="grid min-w-0 flex-1">
            <span className="truncate text-sm font-semibold">{t("agent.rules.popcan.title")}</span>
            <span className="truncate text-2xs text-muted-foreground">{t("agent.rules.popcan.subtitle")}</span>
          </div>
        </div>
        <pre
          dir="auto"
          className="min-w-0 rounded-lg bg-hover px-3 py-2.5 font-sans text-xs leading-relaxed whitespace-pre-wrap text-foreground/80 [overflow-wrap:anywhere] select-text"
        >
          {status?.popcanRules}
        </pre>
      </div>
      <div className="squircle grid min-w-0 gap-2.5 rounded-2xl bg-surface px-3.5 py-3 shadow-raise">
        <div className="flex min-w-0 items-center gap-2.5">
          <IconTile icon={<SlidersHorizontal />} tone="agent" />
          <div className="grid min-w-0 flex-1">
            <span className="truncate text-sm font-semibold">{t("agent.rules.yours.title")}</span>
            <span className="truncate text-2xs text-muted-foreground">{t("agent.rules.yours.subtitle")}</span>
          </div>
          <Button
            size="sm"
            variant="ghost"
            disabled={!setting || (!rules && !saved)}
            onClick={() => {
              setDraft(null)
              run(settingsReset({ key: "agent.rules" }))
            }}
          >
            {t("agent.data.actions.reset")}
          </Button>
          <Button
            size="sm"
            disabled={!setting || draft === null || draft === saved}
            onClick={() => run(settingsPut({ key: "agent.rules" }, { value: rules }).then(() => setDraft(null)))}
          >
            {t("common.action.save")}
          </Button>
        </div>
        <Field
          label={t("agent.rules.yours.title")}
          hideLabel
          error={error}
          description={
            <span className="flex min-w-0 flex-wrap items-center gap-1.5 text-2xs">
              <span className="tabular-nums">{t("agent.rules.yours.count", { count: ruleCount(rules) })}</span>
            </span>
          }
        >
          <Textarea
            rows={6}
            dir="auto"
            spellCheck
            maxLength={4000}
            disabled={!setting}
            value={rules}
            onChange={(e) => setDraft(e.target.value)}
            className="min-h-30 text-xs leading-relaxed"
          />
        </Field>
      </div>
    </section>
  )
}

export function RiskySteps({
  setting,
  status,
  onSaved,
}: {
  setting: Setting | undefined
  status: AgentStatus | undefined
  onSaved: () => void
}) {
  const [error, setError] = useState<string>()
  return (
    <SettingsGroup title={t("agent.risky.title")}>
      <SettingsRow label={t("agent.risky.ask")} description={error ?? t("agentp.risky.hint")}>
        <SegmentedControl
          aria-label={t("agent.risky.ask")}
          value={askOf(setting?.value)}
          onValueChange={(value) => {
            if (!value) return
            setError(undefined)
            settingsPut({ key: "agent.askRisky" }, { value })
              .then(onSaved)
              .catch((err: unknown) => setError(errText(err)))
          }}
        >
          <SegmentedControlItem value="never" disabled={!setting}>
            {t("agent.risky.never")}
          </SegmentedControlItem>
          <SegmentedControlItem value="inbox" disabled={!setting}>
            {t("agent.risky.inbox")}
          </SegmentedControlItem>
          <SegmentedControlItem value="push" disabled={!setting}>
            {t("agent.risky.push")}
          </SegmentedControlItem>
          <SegmentedControlItem value="block" disabled={!setting}>
            {t("agent.risky.block")}
          </SegmentedControlItem>
        </SegmentedControl>
      </SettingsRow>
      <SettingsRow label={t("agent.risky.expire")}>
        <span className="text-sm tabular-nums">
          {t("agent.risky.expireValue", { minutes: status?.approvalMinutes ?? 0 })}
        </span>
      </SettingsRow>
    </SettingsGroup>
  )
}

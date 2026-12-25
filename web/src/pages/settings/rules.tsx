import { Button, Dialog, DialogContent, Field, SettingsGroup, SettingsRow, Textarea } from "@popcan/ui"
import { useState } from "react"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import type { Settings } from "../../lib/settings"
import { Choice, Muted, Toggle } from "./parts"
import { parseHosts } from "./model"
import type { BodyProps } from "./body"
import { ParallelJobs } from "./parallel"
import { AgentGroup, PromptPart } from "./agents"

const TRACE_DAYS = [1, 3, 7, 14, 30, 90] as const

const TRACE_MIB = [128, 256, 512, 1024, 4096] as const

function EgressDialog({ s, open, onOpenChange }: { s: Settings; open: boolean; onOpenChange: (o: boolean) => void }) {
  const [allow, setAllow] = useState(() => parseHosts(s.get("agent.httpAllow")).hosts.join("\n"))
  const [deny, setDeny] = useState(() => parseHosts(s.get("agent.httpDeny")).hosts.join("\n"))
  const a = parseHosts(allow)
  const d = parseHosts(deny)
  const invalid = [...a.invalid, ...d.invalid]
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent {...kitProps.dialogContent} title={t("settings.network.egress.allow.label")}>
        <p className="text-sm text-muted-foreground">{t("settings.panel.egress.help")}</p>
        <Field label={t("settings.panel.egress.allow")}>
          <Textarea
            dir="ltr"
            rows={5}
            value={allow}
            onChange={(e) => setAllow(e.currentTarget.value)}
            spellCheck={false}
          />
        </Field>
        <Field label={t("settings.panel.egress.deny")}>
          <Textarea
            dir="ltr"
            rows={3}
            value={deny}
            onChange={(e) => setDeny(e.currentTarget.value)}
            spellCheck={false}
          />
        </Field>
        {invalid.length > 0 ? (
          <p role="alert" className="text-sm text-danger [overflow-wrap:anywhere]">
            {t("settings.panel.egress.invalid", { hosts: invalid.slice(0, 5).join(", ") })}
          </p>
        ) : null}
        <div className="flex justify-end gap-2">
          <Button onClick={() => onOpenChange(false)}>{t("common.action.cancel")}</Button>
          <Button
            variant="primary"
            disabled={invalid.length > 0}
            onClick={() =>
              void attempt(async () => {
                await s.put("agent.httpAllow", a.hosts.join(","))
                await s.put("agent.httpDeny", d.hosts.join(","))
                onOpenChange(false)
              })
            }
          >
            {t("common.action.save")}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}

/** What is the same for all agents and rarely changed. */
export function Rules({ s }: BodyProps) {
  const [editing, setEditing] = useState(false)
  const hosts = parseHosts(s.get("agent.httpAllow")).hosts
  return (
    <>
      <PromptPart />
      <ParallelJobs s={s} />
      <AgentGroup title={t("agent.budget.title")} keys={["agent.dailyTokenBudget"]} />
      <SettingsGroup title={t("settings.network.egress.title")}>
        <SettingsRow
          label={t("settings.network.egress.reach.label")}
          description={
            hosts.includes("*")
              ? t("settings.network.egress.reach.anyDescription")
              : t("settings.network.egress.reach.description")
          }
        >
          <Muted>
            {hosts.includes("*")
              ? t("settings.panel.egress.any")
              : t("settings.panel.egress.hosts", { count: hosts.length })}
          </Muted>
        </SettingsRow>
        <SettingsRow label={t("settings.network.egress.allow.label")}>
          <Button size="sm" disabled={!s.ready} onClick={() => setEditing(true)}>
            {t("settings.network.egress.allow.edit")}
          </Button>
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.privacy.content.title")}>
        <SettingsRow label={t("settings.privacy.screenText.label")}>
          <Choice
            s={s}
            k="privacy.screenText"
            label={t("settings.privacy.screenText.aria")}
            options={[
              ["all", t("settings.privacy.screenText.all")],
              ["none", t("settings.privacy.screenText.none")],
            ]}
          />
        </SettingsRow>
        <SettingsRow
          label={t("settings.privacy.agentData.label")}
          description={t("settings.privacy.agentData.description")}
        >
          <Toggle s={s} k="privacy.agentData" label={t("settings.privacy.agentData.label")} />
        </SettingsRow>
        <SettingsRow
          label={t("settings.privacy.traces.keep.label")}
          description={t("settings.privacy.traces.keep.description")}
        >
          <Choice
            s={s}
            k="traces.keepDays"
            label={t("settings.privacy.traces.keep.label")}
            options={TRACE_DAYS.map((n) => [String(n), t("settings.privacy.traces.keep.days", { count: n })] as const)}
          />
        </SettingsRow>
        <SettingsRow label={t("settings.privacy.traces.size.label")}>
          <Choice
            s={s}
            k="traces.maxMiB"
            label={t("settings.privacy.traces.size.label")}
            options={TRACE_MIB.map((n) => [String(n), t("settings.privacy.traces.size.value", { mib: n })] as const)}
          />
        </SettingsRow>
      </SettingsGroup>
      <AgentGroup title={t("agentp.group.may")} keys={["agent.httpFetch", "mcp.enabled", "npm.registry"]} />
      {editing ? <EgressDialog s={s} open={editing} onOpenChange={setEditing} /> : null}
    </>
  )
}

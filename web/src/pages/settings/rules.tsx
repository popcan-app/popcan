import { Field, Input, Textarea } from "@popcan/ui"
import { useId, useMemo, useState } from "react"
import { agentStatus, systemParallel } from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { bytes } from "../../lib/format"
import type { Settings } from "../../lib/settings"
import { useQuery } from "../../lib/use-query"
import { parseBudget } from "../agent-model"
import { RulesDialog } from "./agent-rules"
import type { BodyProps } from "./body"
import { useHead } from "./head"
import { parseHosts } from "./model"
import { PARALLEL_KEY, parallelOptions } from "./parallel-model"
import { dayOptions, Dlg, DlgActions, Group, OpenRow, Row, SettingFlip, SettingPick } from "./quiet"

const TRACE_DAYS = [1, 3, 7, 14, 30, 90] as const
const TRACE_MIB = [128, 256, 512, 1024, 4096] as const

const wrongHosts = (hosts: readonly string[]) =>
  hosts.length > 0 ? t("settings.panel.egress.invalid", { hosts: hosts.slice(0, 5).join(", ") }) : undefined

function SitesDialog({ s, onClose }: { s: Settings; onClose: () => void }) {
  const form = useId()
  const [allow, setAllow] = useState(() => parseHosts(s.get("agent.httpAllow")).hosts.join("\n"))
  const [deny, setDeny] = useState(() => parseHosts(s.get("agent.httpDeny")).hosts.join("\n"))
  const a = parseHosts(allow)
  const d = parseHosts(deny)
  const bad = a.invalid.length + d.invalid.length > 0
  return (
    <Dlg
      onClose={onClose}
      title={t("settings.network.egress.reach.label")}
      description={t("settings.panel.egress.help")}
      footer={<DlgActions onCancel={onClose} form={form} label={t("common.action.save")} disabled={bad} />}
    >
      <form
        id={form}
        className="grid min-w-0 gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (bad) return
          void attempt(async () => {
            await s.put("agent.httpAllow", a.hosts.join(","))
            await s.put("agent.httpDeny", d.hosts.join(","))
            onClose()
          })
        }}
      >
        <Field label={t("settings.panel.egress.allow")} error={wrongHosts(a.invalid)}>
          <Textarea dir="ltr" rows={4} value={allow} onChange={(e) => setAllow(e.target.value)} spellCheck={false} />
        </Field>
        <Field label={t("settings.panel.egress.deny")} error={wrongHosts(d.invalid)}>
          <Textarea dir="ltr" rows={2} value={deny} onChange={(e) => setDeny(e.target.value)} spellCheck={false} />
        </Field>
      </form>
    </Dlg>
  )
}

/** A value typed into a row, kept when the field loses the focus. */
function TypedRow({
  s,
  k,
  label,
  hint,
  bad,
  parse,
  numeric,
}: {
  s: Settings
  k: string
  label: string
  hint: string
  bad: string
  parse: (text: string) => string | undefined
  numeric?: boolean
}) {
  const saved = s.get(k)
  const [wrong, setWrong] = useState(false)
  return (
    <Row
      label={label}
      hint={
        wrong ? (
          <span role="alert" className="text-danger">
            {bad}
          </span>
        ) : (
          hint
        )
      }
    >
      <Input
        key={saved}
        aria-label={label}
        aria-invalid={wrong || undefined}
        dir="ltr"
        inputMode={numeric ? "numeric" : undefined}
        autoComplete="off"
        spellCheck={false}
        disabled={!s.ready}
        defaultValue={saved}
        maxLength={2000}
        onBlur={(e) => {
          const input = e.currentTarget
          const next = parse(input.value)
          setWrong(next === undefined)
          if (next !== undefined && next !== saved)
            void attempt(() => s.put(k, next)).then((ok) => {
              if (!ok) input.value = saved
            })
        }}
        className={
          numeric ? "w-32 tabular-nums max-md:min-h-11 max-md:w-28" : "w-60 max-w-full max-md:min-h-11 max-md:w-full"
        }
      />
    </Row>
  )
}

const budgetOf = (text: string) => parseBudget(text)?.toString()

function sourceOf(text: string): string | undefined {
  const url = URL.parse(text.trim())
  return url?.protocol === "https:" && !url.username && !url.search && !url.hash ? text.trim() : undefined
}

/** What is the same for all agents and rarely changed. */
export function Rules({ s }: BodyProps) {
  useHead(useMemo(() => ({ description: t("settings.rules.intro") }), []))
  const [open, setOpen] = useState<"rules" | "sites">()
  const close = () => setOpen(undefined)
  const status = useQuery("agent-status", () => agentStatus())
  const jobs = useQuery("settings-parallel", () => systemParallel(), 15_000)
  const hosts = parseHosts(s.get("agent.httpAllow")).hosts
  const rules = s.get("agent.rules").trim()
  return (
    <>
      <Group title={t("settings.rules.work")}>
        <OpenRow
          label={t("agent.rules.title")}
          hint={<span className="line-clamp-2">{rules || t("settings.rules.none")}</span>}
          onOpen={() => setOpen("rules")}
        />
        <SettingPick
          s={s}
          k={PARALLEL_KEY}
          label={t("settings.general.parallel.label")}
          hint={
            <>
              {t("settings.general.parallel.description")}
              {jobs.data && (
                <span className="block">
                  {t("settings.general.parallel.now", { count: jobs.data.limit })}
                  {jobs.data.backoff && ` ${t("settings.general.parallel.backoff")}`}
                </span>
              )}
            </>
          }
          saved={jobs.reload}
          options={parallelOptions(jobs.data?.auto, {
            auto: (count) => t("settings.general.parallel.auto", { count }),
            pending: t("settings.general.parallel.autoPending"),
          })}
        />
        <TypedRow
          s={s}
          k="agent.dailyTokenBudget"
          label={t("agentp.setting.agent.dailyTokenBudget")}
          hint={t("agentp.settingHint.agent.dailyTokenBudget")}
          bad={t("settings.rules.budgetBad")}
          parse={budgetOf}
          numeric
        />
        <SettingFlip
          s={s}
          k="agent.hints"
          label={t("agentp.setting.agent.hints")}
          hint={t("agentp.settingHint.agent.hints")}
        />
        <OpenRow
          label={t("settings.network.egress.reach.label")}
          hint={t("settings.network.egress.reach.description")}
          value={
            s.ready &&
            (hosts.includes("*")
              ? t("settings.panel.egress.any")
              : t("settings.panel.egress.hosts", { count: hosts.length }))
          }
          onOpen={() => s.ready && setOpen("sites")}
        />
      </Group>
      <Group title={t("settings.privacy.content.title")}>
        <SettingPick
          s={s}
          k="privacy.screenText"
          label={t("settings.privacy.screenText.label")}
          options={[
            ["all", t("settings.privacy.screenText.all")],
            ["none", t("settings.privacy.screenText.none")],
          ]}
        />
        <SettingFlip
          s={s}
          k="privacy.agentData"
          label={t("settings.privacy.agentData.label")}
          hint={t("settings.privacy.agentData.description")}
        />
      </Group>
      <Group title={t("settings.privacy.traces.title")} description={t("settings.privacy.traces.keep.description")}>
        <SettingPick
          s={s}
          k="traces.keepDays"
          label={t("settings.privacy.traces.keep.label")}
          options={dayOptions(TRACE_DAYS)}
        />
        <SettingPick
          s={s}
          k="traces.maxMiB"
          label={t("settings.privacy.traces.size.label")}
          options={TRACE_MIB.map((n) => [String(n), bytes(n * 1024 * 1024)] as const)}
        />
      </Group>
      <Group title={t("settings.rules.rare")}>
        <SettingFlip
          s={s}
          k="agent.httpFetch"
          label={t("agentp.setting.agent.httpFetch")}
          hint={t("agentp.settingHint.agent.httpFetch")}
        />
        <SettingFlip
          s={s}
          k="mcp.enabled"
          label={t("agentp.setting.mcp.enabled")}
          hint={t("agentp.settingHint.mcp.enabled")}
        />
        <TypedRow
          s={s}
          k="npm.registry"
          label={t("agentp.setting.npm.registry")}
          hint={t("agentp.settingHint.npm.registry")}
          bad={t("settings.rules.sourceBad")}
          parse={sourceOf}
        />
      </Group>
      {open === "rules" && (
        <RulesDialog setting={s.def("agent.rules")} status={status.data} onClose={close} onSaved={s.reload} />
      )}
      {open === "sites" && <SitesDialog s={s} onClose={close} />}
    </>
  )
}

import {
  Button,
  Input,
  LoadError,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SettingsGroup,
  SettingsRow,
  Switch,
} from "@popcan/ui"
import { useState, type ReactNode } from "react"
import {
  agentConnections,
  agentStatus,
  settingsList,
  settingsPut,
  type AgentStatus,
  type ModelConnection,
  type Setting,
} from "../../api/api.gen"
import { t, tIf, tOr } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { errorText } from "../../lib/act"
import { navigate } from "../../lib/router"
import { useQuery, type Query } from "../../lib/use-query"
import { problemText } from "./agent-problem"
import { parseBudget, problemOf, problemPage, settingMap } from "../agent-model"
import { Grants } from "./grants"
import { AgentPolicy } from "./agent-policy"
import { PromptRules } from "./agent-rules"
import { settingsPath } from "./map"
import { PartLinks } from "./links"

export function ProblemNote({
  status,
  connections,
  className = "",
}: {
  status: AgentStatus | undefined
  connections: readonly ModelConnection[]
  className?: string
}) {
  const p = status
    ? problemOf(
        status,
        connections.find((c) => c.default),
      )
    : undefined
  if (!p) return null
  return (
    <div className={`flex min-w-0 flex-wrap items-center gap-2 rounded-lg bg-warn-soft px-3 py-2 text-sm ${className}`}>
      <span className="min-w-0 flex-1">{problemText(p, status)}</span>
      <Button size="sm" onClick={() => navigate(settingsPath(problemPage(p)))}>
        {t("agentp.problem.fix")}
      </Button>
    </div>
  )
}

function SettingControl({ s, onSaved }: { s: Setting; onSaved: () => void }) {
  const [draft, setDraft] = useState(s.secret ? "" : s.value)
  const [error, setError] = useState<string>()
  const put = (value: string) => {
    setError(undefined)
    settingsPut({ key: s.key }, { value })
      .then(onSaved)
      .catch((err: unknown) => setError(errorText(err)))
  }
  const label = tOr(`agentp.setting.${s.key}`, s.key)
  let control
  if (s.kind === "bool") {
    control = <Switch aria-label={label} checked={s.value === "true"} onCheckedChange={(v) => put(String(v))} />
  } else if (s.kind === "enum") {
    control = (
      <Select value={s.value} onValueChange={put}>
        <SelectTrigger aria-label={label} className="w-48" />
        <SelectContent>
          {(s.options ?? []).map((o) => (
            <SelectItem key={o} value={o}>
              {tOr(`agentp.option.${o}`, o)}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    )
  } else {
    const valid = s.kind !== "int" || parseBudget(draft) !== undefined
    control = (
      <form
        className="flex min-w-0 items-center gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          if (valid) put(draft.trim())
        }}
      >
        <Input
          aria-label={label}
          type={s.secret ? "password" : "text"}
          inputMode={s.kind === "int" ? "numeric" : undefined}
          autoComplete="off"
          placeholder={s.secret && s.isSet ? t("agentp.secretSet") : undefined}
          value={draft}
          maxLength={2000}
          onChange={(e) => setDraft(e.target.value)}
          className="w-56"
        />
        <Button type="submit" size="sm" disabled={!valid || (!s.secret && draft === s.value) || (s.secret && !draft)}>
          {t("common.action.save")}
        </Button>
      </form>
    )
  }
  return (
    <SettingsRow label={label} description={error ?? tIf(`agentp.settingHint.${s.key}`)}>
      {control}
    </SettingsRow>
  )
}

/** Settings of agents, each with its own control. */
export function AgentGroup({ title, keys }: { title?: string; keys: readonly string[] }) {
  const q = useQuery("agent-settings", () => settingsList())
  const status = useQuery("agent-status", () => agentStatus())
  const onSaved = () => {
    q.reload()
    status.reload()
  }
  const map = settingMap(q.data)
  return (
    <SettingsGroup title={title}>
      {keys.map((k) => {
        const s = map.get(k)
        return s ? <SettingControl key={`${k}:${s.value}`} s={s} onSaved={onSaved} /> : null
      })}
    </SettingsGroup>
  )
}

export function Loaded({ q, children }: { q: Query<unknown>; children: ReactNode }) {
  return q.error && !q.data ? <LoadError {...kitProps.loadError} onRetry={q.reload} /> : children
}

function useAgent() {
  const status = useQuery("agent-status", () => agentStatus(), 10_000)
  const q = useQuery("agent-settings", () => settingsList())
  const saved = () => {
    q.reload()
    status.reload()
  }
  return { status, q, saved }
}

export function PromptPart() {
  const { status, q, saved } = useAgent()
  return (
    <Loaded q={q}>
      <PromptRules setting={settingMap(q.data).get("agent.rules")} status={status.data} onSaved={saved} />
    </Loaded>
  )
}

export function Agents() {
  const { status, q, saved } = useAgent()
  const list = useQuery("agent-connections", () => agentConnections(), 30_000)
  return (
    <>
      <ProblemNote status={status.data} connections={list.data ?? []} />
      <Loaded q={q}>
        <AgentPolicy settings={settingMap(q.data)} status={status.data} onSaved={saved} />
      </Loaded>
      <Grants />
      <PartLinks parts={["agents/services", "account/keys", "agents/models", "agents/rules"]} />
    </>
  )
}

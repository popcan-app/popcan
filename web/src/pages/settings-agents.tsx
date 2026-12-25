import {
  Button,
  CopyButton,
  Input,
  LinkRow,
  LinkRowList,
  LoadError,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SettingsGroup,
  SettingsRow,
  SettingsSelect,
  Switch,
  Tag,
  TokenList,
} from "@popcan/ui"
import { Blocks, Cpu, KeyRound, Link, MonitorSmartphone, Plug, Shield, SlidersHorizontal } from "lucide-react"
import { useState, type ReactNode } from "react"
import {
  agentConnections,
  agentStatus,
  settingsList,
  settingsPut,
  tokensCreate,
  tokensList,
  tokensRevoke,
  type AgentStatus,
  type ModelConnection,
  type Setting,
} from "../api/api.gen"
import { type MessageKey, t, tIf, tOr } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { attempt, copy, errorText } from "../lib/act"
import { followLink, navigate } from "../lib/router"
import { useNow } from "../lib/use-now"
import { useQuery, type Query } from "../lib/use-query"
import { Connections } from "./agent-connections"
import { McpServers } from "./agent-mcp-servers"
import { MCP_SCOPE, mcpScopes, mcpTokenScopes, parseBudget, problemOf, problemPart, settingMap } from "./agent-model"
import { AgentPolicy } from "./agent-policy"
import { ModelRoles } from "./agent-roles"
import { PromptRules } from "./agent-rules"
import { agentPartPath, NEW_TOKEN_MODE, type AgentPart } from "./settings-model"
import { modeHint, modeOf, tokenModes } from "./settings-tokens"

const PARTS: Readonly<Record<AgentPart, { icon: ReactNode; label: MessageKey; about: MessageKey }>> = {
  connections: { icon: <Plug />, label: "agent.connections.label", about: "agentp.part.connections.about" },
  models: { icon: <Cpu />, label: "agentp.role.title", about: "agentp.part.models.about" },
  policy: { icon: <Shield />, label: "approvals.link.label", about: "approvals.link.description" },
  rules: { icon: <SlidersHorizontal />, label: "agent.rules.title", about: "agentp.part.rules.about" },
  servers: { icon: <Blocks />, label: "agentp.mcpServers.title", about: "agentp.part.servers.about" },
  clients: { icon: <MonitorSmartphone />, label: "agent.data.access.mcp", about: "agentp.part.clients.about" },
}

export const agentPartLabel = (part: AgentPart): string => t(PARTS[part].label)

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
      <span className="min-w-0 flex-1">
        {p === "external"
          ? t("agentp.problem.external", { name: status?.connectionName ?? "" })
          : t(`agentp.problem.${p}`)}
      </span>
      <Button size="sm" onClick={() => navigate(agentPartPath(problemPart(p)))}>
        {t("agentp.problem.fix")}
      </Button>
    </div>
  )
}

function Copy({ value }: { value: string }) {
  const [copied, setCopied] = useState(false)
  return (
    <CopyButton
      {...kitProps.copyButton}
      copied={copied}
      copyLabel={t("common.action.copy")}
      onClick={() => {
        copy(value, () => setCopied(true))
      }}
    />
  )
}

function McpClients() {
  const [name, setName] = useState("")
  const [scopes, setScopes] = useState<string[]>(["skills.read", "skills.run", "agent.chat", "devices.read"])
  const [mode, setMode] = useState(NEW_TOKEN_MODE)
  const offered = mcpScopes(mode)
  const [token, setToken] = useState<string>()
  const endpoint = `${location.origin}/mcp`
  const now = useNow(60_000)
  const tokens = useQuery("mcp-tokens", () => tokensList())
  const caps = mcpScopes("lite").map((id) => ({ id, label: id, group: id.split(".")[0] ?? id }))
  return (
    <SettingsGroup title={t("agent.data.access.mcp")}>
      <TokenList
        {...kitProps.tokenList}
        tokens={(tokens.data ?? [])
          .filter((x) => !x.revoked && x.scopes.includes(MCP_SCOPE))
          .map((x) => ({
            id: x.id,
            name: x.name,
            capabilities: x.scopes.filter((c) => c !== MCP_SCOPE),
            lastUsedAt: x.lastUsed ? x.lastUsed * 1000 : null,
            expiresAt: null,
          }))}
        capabilities={caps}
        now={now}
        loading={tokens.loading && !tokens.data}
        error={tokens.error ? t("app.error") : undefined}
        onRetry={tokens.reload}
        onRevoke={(id) => void attempt(() => tokensRevoke({ id }).then(tokens.reload))}
        className="rounded-none border-0"
      />
      <SettingsRow label={t("agentp.mcp.endpoint")} description={t("agentp.mcp.endpointHint")}>
        <span className="flex min-w-0 items-center gap-1.5">
          <span className="truncate font-mono text-sm">{endpoint}</span>
          <Copy value={endpoint} />
        </span>
      </SettingsRow>
      <SettingsRow label={t("settings.access.mode.title")} description={modeHint(mode)}>
        <SettingsSelect
          label={t("settings.access.mode.title")}
          value={mode}
          options={tokenModes()}
          onValueChange={(v) => setMode(modeOf(v))}
        />
      </SettingsRow>
      <SettingsRow
        label={t("agentp.mcp.scopes")}
        description={mode === "lite" ? t("agentp.mcp.scopesHintLite") : t("agentp.mcp.scopesHint")}
      >
        <span className="flex min-w-0 flex-wrap justify-end gap-1.5">
          {offered.map((s) => {
            const on = scopes.includes(s)
            return (
              <button
                key={s}
                type="button"
                aria-pressed={on}
                onClick={() => setScopes(on ? scopes.filter((x) => x !== s) : [...scopes, s])}
                className="rounded-full"
              >
                <Tag tone={on ? "primary" : undefined}>
                  <span className="font-mono">{s}</span>
                </Tag>
              </button>
            )
          })}
        </span>
      </SettingsRow>
      <SettingsRow label={t("agentp.mcp.newToken")}>
        <form
          className="flex min-w-0 items-center gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            void attempt(async () => {
              const r = await tokensCreate({ name: name.trim(), mode, scopes: mcpTokenScopes(scopes, mode) })
              setToken(r.token)
              setName("")
              tokens.reload()
            })
          }}
        >
          <Input
            aria-label={t("agentp.mcp.tokenName")}
            placeholder={t("agentp.mcp.tokenName")}
            value={name}
            maxLength={80}
            required
            onChange={(e) => setName(e.target.value)}
          />
          <Button type="submit" variant="primary" disabled={!name.trim() || mcpTokenScopes(scopes, mode).length < 2}>
            <KeyRound aria-hidden />
            {t("agentp.mcp.create")}
          </Button>
        </form>
      </SettingsRow>
      {token && (
        <SettingsRow label={t("agentp.mcp.tokenOnce")}>
          <span className="flex min-w-0 items-center gap-1.5">
            <span className="min-w-0 font-mono text-sm [overflow-wrap:anywhere] select-text">{token}</span>
            <Copy value={token} />
          </span>
        </SettingsRow>
      )}
    </SettingsGroup>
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

type Settings = Query<Setting[]>

function Group({
  title,
  keys,
  q,
  onSaved,
}: {
  title?: string
  keys: readonly string[]
  q: Settings
  onSaved: () => void
}) {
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

/** Everything about agents that has a page of its own. */
export function AgentLinks() {
  return (
    <nav aria-label={t("agentp.part.list")} onClick={followLink}>
      <LinkRowList>
        {(Object.keys(PARTS) as AgentPart[]).map((part) => (
          <LinkRow
            key={part}
            icon={PARTS[part].icon}
            label={agentPartLabel(part)}
            description={t(PARTS[part].about)}
            href={agentPartPath(part)}
          />
        ))}
        <LinkRow icon={<KeyRound />} label={t("settings.nav.access.label")} href="/settings/access" />
        <LinkRow icon={<Link />} label={t("settings.nav.claude.label")} href="/settings/claude" />
      </LinkRowList>
    </nav>
  )
}

function Loaded({ q, children }: { q: Query<unknown>; children: ReactNode }) {
  return q.error && !q.data ? <LoadError {...kitProps.loadError} onRetry={q.reload} /> : children
}

/** Settings › Agents, or one part of it. */
export function AgentSettings({ part }: { part?: AgentPart }) {
  const status = useQuery("agent-status", () => agentStatus(), 10_000)
  const list = useQuery("agent-connections", () => agentConnections(), part === "connections" ? 5000 : 30_000)
  const q = useQuery("agent-settings", () => settingsList())
  const saved = () => {
    q.reload()
    status.reload()
  }
  const changed = () => {
    status.reload()
    list.reload()
  }
  switch (part) {
    case "connections":
      return (
        <>
          <p className="max-w-[64ch] text-sm leading-normal text-muted-foreground">{t("agentp.connections.intro")}</p>
          <Loaded q={list}>
            <Connections list={list} status={status.data} onChanged={changed} />
          </Loaded>
        </>
      )
    case "models":
      return <Loaded q={list}>{list.data ? <ModelRoles connections={list.data} onChanged={changed} /> : null}</Loaded>
    case "policy":
      return (
        <Loaded q={q}>
          <AgentPolicy settings={settingMap(q.data)} status={status.data} onSaved={saved} />
          <Group
            title={t("agentp.group.may")}
            keys={["agent.httpFetch", "agent.httpAllow", "agent.httpDeny"]}
            q={q}
            onSaved={saved}
          />
          <Group title={t("agentp.group.packages")} keys={["npm.registry"]} q={q} onSaved={saved} />
        </Loaded>
      )
    case "rules":
      return (
        <Loaded q={q}>
          <PromptRules setting={settingMap(q.data).get("agent.rules")} status={status.data} onSaved={saved} />
        </Loaded>
      )
    case "servers":
      return <McpServers />
    case "clients":
      return (
        <>
          <Loaded q={q}>
            <Group keys={["mcp.enabled"]} q={q} onSaved={saved} />
          </Loaded>
          <McpClients />
        </>
      )
    default:
      return (
        <>
          <ProblemNote status={status.data} connections={list.data ?? []} />
          <Loaded q={q}>
            <Group title={t("agentp.group.model")} keys={["agent.enabled", "agent.consent"]} q={q} onSaved={saved} />
            <Group title={t("agent.budget.title")} keys={["agent.dailyTokenBudget"]} q={q} onSaved={saved} />
          </Loaded>
          <p className="text-xs text-muted-foreground">{t("agentp.consentNote")}</p>
          <AgentLinks />
        </>
      )
  }
}

import {
  Button,
  ChatComposer,
  ChatThread,
  Chip,
  CopyButton,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
  Empty,
  IconButton,
  Input,
  InspectorGroup,
  KeyValueList,
  KeyValueRow,
  LoadError,
  ScrollArea,
  SegmentedControl,
  SegmentedControlItem,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SettingsGroup,
  SettingsRow,
  SettingsSelect,
  SourceList,
  SourceListItem,
  StatusDot,
  Switch,
  Tag,
  TokenList,
} from "@popcan/ui"
import { Bot, ChevronDown, KeyRound, MessageSquare, Plus, Square } from "lucide-react"
import { useEffect, useRef, useState, type ReactNode } from "react"
import {
  agentChatCancel,
  agentChatCreate,
  agentChatDelete,
  agentChatGet,
  agentChatSend,
  agentChatUpdate,
  agentChats,
  agentConnections,
  agentStatus,
  deviceGet,
  settingsList,
  settingsPut,
  tokensCreate,
  tokensList,
  tokensRevoke,
  type AgentStatus,
  type Chat,
  type Device,
  type ModelConnection,
  type Setting,
} from "../api/api.gen"
import { chatCard } from "../cards/chat-cards"
import { type MessageKey, t, tIf, tOr } from "../i18n"
import { attempt, copy, errorText } from "../lib/act"
import { ConfirmDelete } from "../lib/confirm-delete"
import { announce } from "../lib/announcer"
import { useDeviceStream } from "../lib/device-stream"
import { streamFps } from "../lib/devices-model"
import { clock, when } from "../lib/format"
import { navigate } from "../lib/router"
import { useNow } from "../lib/use-now"
import { useQuery, type Query } from "../lib/use-query"
import { chatEventsPath, useServerEvents } from "../lib/widget-events"
import type { RouteProps } from "../routes"
import { PageShell } from "../shell/page-shell"
import { ChatRequests } from "./agent-approval"
import { Connections } from "./agent-connections"
import { McpServers } from "./agent-mcp-servers"
import {
  addToDraft,
  type ChatDrafts,
  chatPath,
  chatPick,
  chatPollMs,
  chatSaid,
  type ChatSaid,
  chatRoute,
  firstChat,
  MCP_SCOPE,
  mcpScopes,
  mcpTokenScopes,
  parseBudget,
  problemOf,
  settingMap,
  startedDraft,
  toMessages,
  unsent,
  withDraft,
} from "./agent-model"
import { Approvals } from "./agent-approvals"
import { ModelRoles } from "./agent-roles"
import { PromptRules } from "./agent-rules"
import { promptOf } from "./home-model"
import { ScreenFrame } from "./screen-frame"
import { NEW_TOKEN_MODE } from "./settings-model"
import { ChatVoice, useSpeakReplies } from "./voice-bar"
import { modeHint, modeOf, tokenModes } from "./settings-tokens"
import { kitProps } from "../i18n/kit.gen"
import { useCopied } from "../lib/clipboard"

type AgentTab = "chats" | "conn" | "set"

function ProblemNote({
  status,
  connections,
  onFix,
}: {
  status: AgentStatus | undefined
  connections: readonly ModelConnection[]
  onFix: () => void
}) {
  const p = status
    ? problemOf(
        status,
        connections.find((c) => c.default),
      )
    : undefined
  if (!p) return null
  return (
    <div className="mx-4.5 mt-3 flex min-w-0 flex-wrap items-center gap-2 rounded-lg bg-warn-soft px-3 py-2 text-sm">
      <span className="min-w-0 flex-1">
        {p === "external"
          ? t("agentp.problem.external", { name: status?.connectionName ?? "" })
          : t(`agentp.problem.${p}`)}
      </span>
      <Button size="sm" onClick={onFix}>
        {t("agentp.problem.fix")}
      </Button>
    </div>
  )
}

function ChatScreen({ device, display }: { device: Device; display: number }) {
  const live = device.state === "running" && device.connected
  const stream = useDeviceStream(display, live, device.features.includes("screen"), streamFps("eco"), "agent")
  const state = !live
    ? device.state === "running"
      ? t("devices.status.connecting")
      : t(`devices.status.${device.state}`)
    : stream.status === "unsupported"
      ? t("devices.stage.unsupported")
      : t("devices.status.connecting")
  return (
    <InspectorGroup title={t("agentp.screen.title")}>
      <button
        type="button"
        aria-label={t("agentp.screen.open", { name: device.name })}
        title={t("agentp.screen.hint")}
        onClick={() => navigate(`/apps?display=${display}`)}
        style={stream.size ? { aspectRatio: `${stream.size.width} / ${stream.size.height}` } : undefined}
        className="relative flex aspect-[9/16] max-h-[60vh] w-full min-w-0 cursor-pointer items-center justify-center overflow-hidden rounded-lg bg-stage outline-hidden focus-visible:ring-2 focus-visible:ring-ring"
      >
        {live && stream.status === "live" ? (
          <ScreenFrame stream={stream} />
        ) : (
          <span className="px-3 text-center text-xs text-muted-foreground">{state}</span>
        )}
      </button>
      <p className="text-xs text-muted-foreground">{t("agentp.screen.hint")}</p>
    </InspectorGroup>
  )
}

function ChatInspector({
  chat,
  toolCalls,
  agent,
  screen,
  display,
  onStop,
}: {
  chat: Chat
  toolCalls: number
  agent: string
  screen: Device | undefined
  display: number
  onStop: () => void
}) {
  return (
    <>
      {screen && <ChatScreen key={display} device={screen} display={display} />}
      <InspectorGroup title={t("agent.inspector.chat.title")}>
        <KeyValueList>
          <KeyValueRow label={t("agent.inspector.chat.agent")} value={agent} />
          <KeyValueRow label={t("agentp.chat.toolCalls")} value={toolCalls.toLocaleString()} />
          <KeyValueRow
            label={t("agentp.chat.tokens")}
            value={t("agentp.chat.tokensValue", { input: chat.inputTokens, output: chat.outputTokens })}
          />
          {chat.client && <KeyValueRow label={t("agentp.chat.source")} value={<bdi>{chat.client}</bdi>} />}
          {chat.source === "task" && <KeyValueRow label={t("agentp.chat.source")} value={t("agentp.chat.fromTask")} />}
        </KeyValueList>
      </InspectorGroup>
      {chat.error && (
        <InspectorGroup>
          <p role="status" className="text-sm text-danger">
            {chat.error}
          </p>
        </InspectorGroup>
      )}
      {chat.status === "running" && (
        <InspectorGroup>
          <Button variant="danger-ghost" onClick={onStop}>
            <Square aria-hidden />
            {t("common.action.stop")}
          </Button>
        </InspectorGroup>
      )}
    </>
  )
}

const setSelected = (next: string) => navigate(chatPath(next))

function useChats(
  route: string | undefined,
  prompt: string | undefined,
  shown: boolean,
  status: AgentStatus | undefined,
  onError: (e: string | undefined) => void,
) {
  const list = useQuery("agent-chats", () => agentChats({ limit: 100 }), 5000)
  const selected = chatRoute(route)
  const id = selected || undefined
  const first = list.data && firstChat(list.data)
  useEffect(() => {
    if (shown && selected === undefined && first !== undefined) navigate(chatPath(first), true)
  }, [shown, selected, first])
  const [drafts, setDrafts] = useState<ChatDrafts>({})
  const [asked, setAsked] = useState<string>()
  if (prompt !== asked) {
    setAsked(prompt)
    if (prompt) setDrafts((d) => withDraft(d, "", prompt))
  }
  useEffect(() => {
    if (prompt) navigate(chatPath(""), true)
  }, [prompt])
  const running = list.data?.find((c) => c.id === id)?.status === "running"
  const [waiting, setWaiting] = useState(false)
  const [live, setLive] = useState(false)
  const view = useQuery(
    `agent-chat:${id ?? ""}`,
    () => (id ? agentChatGet({ id }) : Promise.resolve(undefined)),
    chatPollMs(running, waiting, live),
  )
  const streaming = useServerEvents(id ? chatEventsPath(id) : undefined, () => {
    view.reload()
    list.reload()
  })
  if (streaming !== live) setLive(streaming)
  const pending = (view.data?.pending.length ?? 0) > 0
  if (pending !== waiting) setWaiting(pending)
  const reload = () => {
    list.reload()
    view.reload()
  }
  const [fresh, setFresh] = useState({ connection: "" })
  const open = view.data && id ? view.data.chat : undefined
  const pick = open ? { connection: open.connection ?? "" } : fresh
  const send = (text: string) => {
    onError(undefined)
    const at = location.pathname
    const p = id ? agentChatSend({ id }, { text }) : agentChatCreate({ text, ...fresh })
    p.then((c) => {
      if (location.pathname === at) {
        if (!id) setDrafts((d) => startedDraft(d, c.id))
        setSelected(c.id)
      }
      reload()
    }).catch((err: unknown) => {
      setDrafts((d) => unsent(d, id ?? "", text))
      onError(errorText(err))
    })
  }
  const act = (p: Promise<unknown>) => {
    onError(undefined)
    p.then(reload).catch((err: unknown) => onError(errorText(err)))
  }
  const remove = (chat: string) => {
    const at = location.pathname
    act(
      agentChatDelete({ id: chat }).then(() => {
        setDrafts((d) => withDraft(d, chat, ""))
        if (location.pathname === at) navigate(chatPath(firstChat(list.data ?? [], chat)), true)
      }),
    )
  }
  const setPick = (next: Partial<typeof fresh>) => {
    if (open) act(agentChatUpdate({ id: open.id }, { ...pick, ...next }))
    else if (!id) setFresh({ ...fresh, ...next })
  }
  return {
    list,
    view,
    id,
    setSelected,
    send,
    act,
    remove,
    pick,
    setPick,
    draft: drafts[id ?? ""] ?? "",
    setDraft: (text: string) => setDrafts((d) => withDraft(d, id ?? "", text)),
    dictate: (text: string) => setDrafts((d) => addToDraft(d, id ?? "", text)),
    ready: status?.ready ?? false,
    placed: selected !== undefined,
  }
}

function PickChip({
  label,
  icon,
  text,
  value,
  options,
  disabled,
  onPick,
}: {
  label: string
  icon: ReactNode
  text: string
  value: string
  options: readonly (readonly [string, string])[]
  disabled: boolean
  onPick: (value: string) => void
}) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild disabled={disabled}>
        <Chip aria-label={`${label}: ${text}`}>
          {icon}
          <bdi className="min-w-0 truncate">{text}</bdi>
          <ChevronDown aria-hidden />
        </Chip>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start">
        <DropdownMenuRadioGroup value={value} onValueChange={onPick}>
          {options.map(([id, name]) => (
            <DropdownMenuRadioItem key={id} value={id}>
              <bdi className="min-w-0 truncate">{name}</bdi>
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

function useChatSaid(id: string | undefined, said: ChatSaid | undefined, agent: string) {
  const last = useRef<{ id?: string; said?: ChatSaid }>({})
  useEffect(() => {
    const before = last.current
    last.current = { id, said }
    if (!id || !said || before.id !== id || !before.said || before.said === said) return
    announce(t(`a11y.chat.${said}`, { agent }), said === "waits" ? "assertive" : "polite")
  }, [id, said, agent])
}

const outputNotes = () => ({
  cut: t("agentp.tool.cut"),
  images: (count: number) => t("agentp.tool.images", { count }),
})

function Chats({
  chats,
  error,
  connections,
}: {
  chats: ReturnType<typeof useChats>
  error: string | undefined
  connections: readonly ModelConnection[]
}) {
  const now = useNow(60_000)
  const { list, view, id } = chats
  const chat = view.data?.chat
  const live = chat?.status === "running"
  const byClient = chat?.source === "client"
  const { pick, setPick } = chats
  const conn = chatPick(connections, pick.connection)
  useChatSaid(
    id,
    view.data && chat ? chatSaid(chat.status, view.data.pending.length) : undefined,
    conn?.name ?? t("agentp.builtIn"),
  )
  useSpeakReplies(id, view.data?.items)
  const code = useCopied()
  const canSend = chats.ready && chats.placed && !byClient
  return (
    <div className="grid h-full min-h-0 grid-cols-[minmax(0,16.25rem)_minmax(0,1fr)]">
      <div className="flex min-h-0 min-w-0 flex-col border-e border-border bg-background">
        <div className="flex min-h-9.5 min-w-0 items-center gap-2 border-b border-border px-3 py-1.5">
          <h2 className="min-w-0 flex-1 truncate text-xs font-semibold">{t("agent.chats.title")}</h2>
          <IconButton label={t("agent.chats.new")} size="sm" onClick={() => chats.setSelected("")}>
            <Plus aria-hidden />
          </IconButton>
        </div>
        <ScrollArea label={t("agent.chats.title")} className="min-h-0 flex-1">
          <div className="p-1.5">
            {list.error && !list.data ? (
              <LoadError {...kitProps.loadError} onRetry={list.reload} />
            ) : (
              <SourceList label={t("agent.chats.title")}>
                {(list.data ?? []).map((c) => (
                  <SourceListItem
                    key={c.id}
                    size="lg"
                    iconTone="agent"
                    icon={<MessageSquare />}
                    label={c.title || t("agent.chats.new")}
                    description={c.client ? `${c.client} · ${when(c.updatedAt, now)}` : when(c.updatedAt, now)}
                    selected={c.id === id}
                    badge={
                      c.status === "running" ? <StatusDot status="busy" label={t("agent.chats.running")} /> : undefined
                    }
                    onClick={() => chats.setSelected(c.id)}
                  />
                ))}
              </SourceList>
            )}
          </div>
        </ScrollArea>
      </div>
      <div className="flex min-h-0 min-w-0 flex-col">
        {id && view.error && !view.data ? (
          <LoadError {...kitProps.loadError} onRetry={view.reload} />
        ) : (
          <ChatThread
            {...kitProps.chatThread}
            className="min-h-0 flex-1"
            messages={
              view.data && id
                ? toMessages(view.data.items, clock, outputNotes(), (item, card) => chatCard(id, item, card))
                : []
            }
            {...(chat?.client ? { youLabel: chat.client } : {})}
            typing={live}
            {...(code.onCopy ? { onCopyCode: code.onCopy } : {})}
            copiedCode={code.copied}
            agentLabel={conn?.name ?? t("agentp.builtIn")}
            empty={<Empty icon={<Bot />} title={t("agentp.chat.empty")} description={t("agentp.chat.emptyHint")} />}
          />
        )}
        <div className="grid gap-1.5 px-4.5 pb-3.5">
          {view.data && id ? <ChatRequests items={view.data.pending} onDone={view.reload} /> : null}
          {error && (
            <p role="alert" className="text-sm text-danger">
              {error}
            </p>
          )}
          {canSend ? (
            <ChatVoice
              onDraft={chats.dictate}
              onSend={(text) => {
                if (!live) chats.send(text)
              }}
              onStop={chat && live ? () => chats.act(agentChatCancel({ id: chat.id })) : undefined}
            />
          ) : null}
          <ChatComposer
            {...kitProps.chatComposer}
            value={chats.draft}
            onValueChange={chats.setDraft}
            placeholder={t("agent.chats.placeholder")}
            context={
              <PickChip
                label={t("agent.inspector.chat.agent")}
                icon={<Bot aria-hidden />}
                text={conn?.name ?? t("agentp.chat.noModel")}
                value={conn?.id ?? ""}
                options={connections.map((c) => [c.id, c.name] as const)}
                disabled={live || connections.length === 0}
                onPick={(connection) => setPick({ connection })}
              />
            }
            onSend={chats.send}
            running={live}
            onStop={chat ? () => chats.act(agentChatCancel({ id: chat.id })) : undefined}
            disabled={!canSend}
            busyReason={
              byClient
                ? t("agentp.chat.clientOnly", { name: chat.client ?? "" })
                : chats.ready
                  ? undefined
                  : t("agentp.chat.notReady")
            }
          />
        </div>
      </div>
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
  const [error, setError] = useState<string>()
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
            setError(undefined)
            tokensCreate({ name: name.trim(), mode, scopes: mcpTokenScopes(scopes, mode) })
              .then((r) => {
                setToken(r.token)
                setName("")
                tokens.reload()
              })
              .catch((err: unknown) => setError(errorText(err)))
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
      {error && (
        <p role="alert" className="px-3 pb-2 text-sm text-danger">
          {error}
        </p>
      )}
    </SettingsGroup>
  )
}

function ConnectionsView({
  list,
  status,
  onChanged,
}: {
  list: Query<ModelConnection[]>
  status: AgentStatus | undefined
  onChanged: () => void
}) {
  return (
    <ScrollArea label={t("agent.connections.label")} className="h-full min-h-0">
      <div className="grid min-w-0 gap-3.5 px-4.5 py-4">
        <p className="max-w-[64ch] text-sm leading-normal text-muted-foreground">{t("agentp.connections.intro")}</p>
        {list.error && !list.data ? (
          <LoadError {...kitProps.loadError} onRetry={list.reload} />
        ) : (
          <Connections list={list} status={status} onChanged={onChanged} />
        )}
        {list.data ? <ModelRoles connections={list.data} onChanged={onChanged} /> : null}
        <McpClients />
        <McpServers />
      </div>
    </ScrollArea>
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

const GROUPS: readonly { title: MessageKey; keys: readonly string[] }[] = [
  {
    title: "agentp.group.model",
    keys: ["agent.enabled", "agent.consent"],
  },
  {
    title: "agentp.group.may",
    keys: [
      "agent.deviceControl",
      "agent.httpFetch",
      "agent.httpAllow",
      "agent.httpDeny",
      "sandbox.enabled",
      "mcp.enabled",
    ],
  },
  { title: "agentp.group.packages", keys: ["npm.registry"] },
  { title: "agent.budget.title", keys: ["agent.dailyTokenBudget"] },
]

function SettingsView({ status, onSaved }: { status: AgentStatus | undefined; onSaved: () => void }) {
  const q = useQuery("agent-settings", () => settingsList())
  const map = settingMap(q.data)
  const saved = () => {
    q.reload()
    onSaved()
  }
  if (q.error && !q.data) return <LoadError {...kitProps.loadError} onRetry={q.reload} />
  return (
    <ScrollArea label={t("agentp.settings")} className="h-full min-h-0">
      <div className="grid max-w-180 min-w-0 gap-5 px-4.5 py-4">
        <PromptRules setting={map.get("agent.rules")} status={status} onSaved={saved} />
        <Approvals settings={map} status={status} onSaved={saved} />
        {GROUPS.map((g) => (
          <SettingsGroup key={g.title} title={t(g.title)}>
            {g.keys.map((k) => {
              const s = map.get(k)
              return s ? <SettingControl key={`${k}:${s.value}`} s={s} onSaved={saved} /> : null
            })}
          </SettingsGroup>
        ))}
        <p className="text-xs text-muted-foreground">{t("agentp.consentNote")}</p>
      </div>
    </ScrollArea>
  )
}

function askedTab(asked: string | null): AgentTab | undefined {
  return asked === "settings" ? "set" : asked === "connections" ? "conn" : undefined
}

export default function AgentPage({ match }: RouteProps) {
  const asked = match.query.get("tab")
  const [seen, setSeen] = useState(asked)
  const [tab, setTab] = useState<AgentTab>(askedTab(asked) ?? "chats")
  if (asked !== seen) {
    setSeen(asked)
    const next = askedTab(asked)
    if (next) setTab(next)
  }
  const [error, setError] = useState<string>()
  const status = useQuery("agent-status", () => agentStatus(), 10_000)
  const connections = useQuery("agent-connections", () => agentConnections(), tab === "conn" ? 5000 : 30_000)
  const device = useQuery("agent-device", () => deviceGet(), 10_000)
  const chats = useChats(match.params.id, promptOf(match.query), tab === "chats", status.data, setError)
  const chat = chats.view.data?.chat
  const toolCalls = chats.view.data?.items.filter((i) => i.role === "tool").length ?? 0
  const s = status.data
  const problem =
    s &&
    problemOf(
      s,
      connections.data?.find((c) => c.default),
    )
  const toConnections = problem === "key" || problem === "external" || problem === "other"
  const reload = () => {
    status.reload()
    connections.reload()
  }
  return (
    <PageShell
      section="agent"
      title={t("agentp.title")}
      subtitle={t("agentp.subtitle")}
      tabs={
        <SegmentedControl aria-label={t("agentp.view")} value={tab} onValueChange={(v) => setTab(v as AgentTab)}>
          <SegmentedControlItem value="chats">{t("agent.chats.title")}</SegmentedControlItem>
          <SegmentedControlItem value="conn">{t("agent.connections.label")}</SegmentedControlItem>
          <SegmentedControlItem value="set">{t("agentp.settings")}</SegmentedControlItem>
        </SegmentedControl>
      }
      inspector={
        tab === "chats" && chat ? (
          <ChatInspector
            chat={chat}
            toolCalls={toolCalls}
            agent={chatPick(connections.data, chat.connection)?.name ?? t("agentp.chat.noModel")}
            screen={device.data}
            display={chats.view.data?.display ?? 0}
            onStop={() => chats.act(agentChatCancel({ id: chat.id }))}
          />
        ) : undefined
      }
      inspectorLabel={tab === "chats" ? t("agent.inspector.chat.title") : undefined}
      status={
        s
          ? t("agentp.status", {
              ready: s.ready ? "yes" : "no",
              model: s.connectionName || t("agentp.chat.noModel"),
              running: s.running,
            })
          : undefined
      }
      actions={
        tab === "chats" && chat ? (
          <ConfirmDelete
            key={chat.id}
            icon
            question={t("agent.chats.deleteQuestion")}
            onConfirm={() => chats.remove(chat.id)}
          />
        ) : undefined
      }
    >
      {tab === "chats" ? (
        <div className="flex h-full min-h-0 flex-col">
          <ProblemNote
            status={s}
            connections={connections.data ?? []}
            onFix={() => setTab(toConnections ? "conn" : "set")}
          />
          <div className="min-h-0 flex-1">
            <Chats chats={chats} error={error} connections={connections.data ?? []} />
          </div>
        </div>
      ) : tab === "conn" ? (
        <ConnectionsView list={connections} status={s} onChanged={reload} />
      ) : (
        <SettingsView status={s} onSaved={status.reload} />
      )}
    </PageShell>
  )
}

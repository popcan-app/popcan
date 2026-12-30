import {
  Button,
  ChatComposer,
  Chip,
  Dialog,
  DialogContent,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
  InspectorGroup,
  KeyValueList,
  KeyValueRow,
  LoadError,
  type MoreMenuItem,
} from "@popcan/ui"
import { Bot, ChevronDown, Eye, Info, Plus, Square, Trash2 } from "lucide-react"
import { useEffect, useRef, useState, type ReactNode } from "react"
import {
  agentChatCancel,
  agentChatDelete,
  agentChatGet,
  agentChatScreen,
  agentChatSend,
  agentChatUpdate,
  agentConnections,
  agentStatus,
  deviceGet,
  type Chat,
  type Device,
  type ModelConnection,
  type ScreenWait,
} from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { errorText } from "../lib/act"
import { useAttachments } from "../lib/attachments"
import { announce } from "../lib/announcer"
import { useDeviceStream } from "../lib/device-stream"
import { WATCH_FPS } from "../lib/devices-model"
import { keptTexts, noteText } from "../lib/kept-text"
import { DeleteQuestion } from "../lib/page-parts"
import { navigate } from "../lib/router"
import { useNarrow } from "../lib/use-narrow"
import { useQuery } from "../lib/use-query"
import { chatEventsPath, useServerEvents } from "../lib/widget-events"
import type { RouteProps } from "../routes"
import { PageShell } from "../shell/page-shell"
import { ChatRequests } from "./requests/chat-requests"
import {
  addToDraft,
  type ChatDrafts,
  chatPick,
  chatPollMs,
  chatReader,
  chatSaid,
  type ChatSaid,
  unsent,
  withDraft,
} from "./agent-model"
import { FileChips, useFilePicker } from "./chat-files"
import { ChatLog } from "./chat-log"
import { ScreenFrame } from "./screen-frame"
import { ProblemNote } from "./settings/agents"
import { taskPath } from "./tasks-model"
import { agentPath } from "./addresses"
import { ChatVoice, useSpeakReplies } from "./voice-bar"

function ChatScreen({ device, display }: { device: Device; display: number }) {
  const live = device.state === "running" && device.connected
  const stream = useDeviceStream(display, live, device.features.includes("screen"), WATCH_FPS, "agent")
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
        onClick={() => navigate(`/phone?display=${display}`)}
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

// Without the stream of its events nothing else tells that a client wrote in a chat.
const IDLE_MS = 15_000

let kept: ChatDrafts = keptTexts("chat:")

/** The drafts of all chats, which outlive the page, since another chat is opened from the list of tasks. */
function useDrafts() {
  const [drafts, setDrafts] = useState(kept)
  const change = (next: (drafts: ChatDrafts) => ChatDrafts) => {
    const before = kept
    kept = next(kept)
    for (const id of Object.keys({ ...before, ...kept }))
      if (before[id] !== kept[id]) noteText(`chat:${id}`, kept[id] ?? "")
    setDrafts(kept)
  }
  return [drafts, change] as const
}

function useChat(id: string, onError: (e: string | undefined) => void) {
  const [drafts, changeDrafts] = useDrafts()
  const attachments = useAttachments(id, onError)
  const [waiting, setWaiting] = useState(false)
  const [running, setRunning] = useState(false)
  const [live, setLive] = useState(false)
  const [read] = useState(() => chatReader(agentChatGet))
  const view = useQuery(`agent-chat:${id}`, () => read(id), chatPollMs(running, waiting, live) || (live ? 0 : IDLE_MS))
  const streaming = useServerEvents(chatEventsPath(id), view.reload)
  if (streaming !== live) setLive(streaming)
  const runs = view.data?.chat.status === "running"
  if (runs !== running) setRunning(runs)
  const pending = (view.data?.pending.length ?? 0) > 0
  if (pending !== waiting) setWaiting(pending)
  const chat = view.data?.chat
  const act = (p: Promise<unknown>) => {
    onError(undefined)
    p.then(view.reload).catch((err: unknown) => onError(errorText(err)))
  }
  const send = (text: string) => {
    onError(undefined)
    const files = attachments.take()
    agentChatSend({ id }, { text, files: files.map((f) => f.id) })
      .then(view.reload)
      .catch((err: unknown) => {
        changeDrafts((d) => unsent(d, id, text))
        attachments.put(files)
        onError(errorText(err))
      })
  }
  const remove = () => {
    const at = location.pathname
    act(
      agentChatDelete({ id }).then(() => {
        changeDrafts((d) => withDraft(d, id, ""))
        attachments.clear()
        if (location.pathname === at) navigate(taskPath(undefined), true)
      }),
    )
  }
  return {
    view,
    chat,
    send,
    attachments,
    remove,
    stop: () => act(agentChatCancel({ id })),
    handOver: () => act(agentChatScreen({ id })),
    pick: (connection: string) => act(agentChatUpdate({ id }, { connection })),
    draft: drafts[id] ?? "",
    setDraft: (text: string) => changeDrafts((d) => withDraft(d, id, text)),
    dictate: (text: string) => changeDrafts((d) => addToDraft(d, id, text)),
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

function PhoneWait({ wait, onGive }: { wait: ScreenWait | undefined; onGive: () => void }) {
  return (
    <div role="status">
      {wait && (
        <div className="flex min-w-0 flex-wrap items-center gap-2 rounded-lg bg-warn-soft px-3 py-2 text-sm">
          <span className="min-w-0 flex-1">{t(wait.kept ? "agentp.chat.phone.kept" : "agentp.chat.phone.used")}</span>
          <Button size="sm" className="max-md:min-h-11" onClick={onGive}>
            {t("agentp.chat.phone.give")}
          </Button>
        </div>
      )}
    </div>
  )
}

function ChatPane({
  id,
  state,
  ready,
  error,
  connections,
}: {
  id: string
  state: ReturnType<typeof useChat>
  ready: boolean
  error: string | undefined
  connections: readonly ModelConnection[]
}) {
  const { view, chat } = state
  const live = chat?.status === "running"
  const byClient = chat?.source === "client"
  const conn = chatPick(connections, chat?.connection)
  const agent = conn?.name ?? t("agentp.builtIn")
  useChatSaid(id, view.data && chat ? chatSaid(chat.status, view.data.pending.length) : undefined, agent)
  useSpeakReplies(id, view.data?.items)
  const picker = useFilePicker(state.attachments)
  const canSend = ready && chat !== undefined && !byClient
  const asked = (view.data?.pending.length ?? 0) > 0
  const written = state.draft.trim() !== "" || state.attachments.files.length > 0
  const line = asked && !written
  return (
    <div className="flex min-h-0 min-w-0 flex-1 flex-col">
      {view.error && !view.data ? (
        <LoadError {...kitProps.loadError} onRetry={view.reload} />
      ) : (
        <ChatLog
          chat={id}
          items={view.data?.items}
          writing={view.data?.writing}
          running={live}
          youLabel={chat?.client}
          agentLabel={agent}
        />
      )}
      <div className="mx-auto grid w-full max-w-180 min-w-0 shrink-0 gap-1.5 px-3 pb-3 md:px-4.5 md:pb-3.5">
        {view.data ? <ChatRequests items={view.data.pending} quiet={asked && written} onChanged={view.reload} /> : null}
        <PhoneWait wait={view.data?.screen} onGive={state.handOver} />
        {error && (
          <p role="alert" className="text-sm text-danger">
            {error}
          </p>
        )}
        {canSend ? (
          <ChatVoice
            onDraft={state.dictate}
            onSend={(text) => {
              if (live) return
              if (state.attachments.uploading === undefined) state.send(text)
              else state.dictate(text)
            }}
            onStop={live ? state.stop : undefined}
          />
        ) : null}
        <ChatComposer
          {...kitProps.chatComposer}
          variant={line ? "line" : "framed"}
          value={state.draft}
          onValueChange={state.setDraft}
          placeholder={t(asked ? "requests.chat.else" : "agent.chats.placeholder")}
          context={
            line ? undefined : (
              <>
                <PickChip
                  label={t("agent.inspector.chat.agent")}
                  icon={<Bot aria-hidden />}
                  text={conn?.name ?? t("agentp.chat.noModel")}
                  value={conn?.id ?? ""}
                  options={connections.map((c) => [c.id, c.name] as const)}
                  disabled={live || !chat || connections.length === 0}
                  onPick={state.pick}
                />
                <FileChips files={state.attachments.files} disabled={!canSend} onRemove={state.attachments.remove} />
              </>
            )
          }
          onSend={state.send}
          {...(canSend ? { onAttach: picker.pick } : {})}
          running={live}
          onStop={chat ? state.stop : undefined}
          disabled={!canSend}
          busyReason={
            byClient
              ? t("agentp.chat.clientOnly", { name: chat.client ?? "" })
              : ready
                ? picker.busy
                : t("agentp.chat.notReady")
          }
        />
        {picker.field}
      </div>
    </div>
  )
}

export default function AgentPage({ match }: RouteProps) {
  const id = match.params.id ?? ""
  return <ChatPage key={id} id={id} />
}

function ChatPage({ id }: { id: string }) {
  const [error, setError] = useState<string>()
  const status = useQuery("agent-status", () => agentStatus(), 10_000)
  const connections = useQuery("agent-connections", () => agentConnections(), 30_000)
  const device = useQuery("agent-device", () => deviceGet(), 10_000)
  const state = useChat(id, setError)
  const chat = state.chat
  const view = state.view.data
  const s = status.data
  const narrow = useNarrow()
  const [asking, setAsking] = useState(false)
  const [details, setDetails] = useState(false)
  const line = s
    ? t("agentp.status", {
        ready: s.ready ? "yes" : "no",
        model: s.connectionName || t("agentp.chat.noModel"),
        running: s.running,
      })
    : undefined
  const about = chat ? (
    <ChatInspector
      chat={chat}
      toolCalls={view?.items.filter((i) => i.role === "tool").length ?? 0}
      agent={chatPick(connections.data, chat.connection)?.name ?? t("agentp.chat.noModel")}
      screen={device.data}
      display={view?.display ?? 0}
      onStop={state.stop}
    />
  ) : undefined
  const menu: MoreMenuItem[] = []
  if (chat && device.data)
    menu.push({
      id: "watch",
      label: t("agentp.screen.watch"),
      icon: <Eye aria-hidden />,
      onSelect: () => navigate(`/phone?display=${view?.display ?? 0}`),
    })
  if (chat?.status === "running")
    menu.push({ id: "stop", label: t("common.action.stop"), icon: <Square aria-hidden />, onSelect: state.stop })
  if (narrow && chat)
    menu.push({
      id: "about",
      label: t("agent.inspector.chat.title"),
      icon: <Info aria-hidden />,
      onSelect: () => setDetails(true),
    })
  menu.push({
    id: "new",
    label: t("agent.chats.new"),
    icon: <Plus aria-hidden />,
    onSelect: () => navigate(agentPath("")),
  })
  if (chat)
    menu.push({
      id: "delete",
      label: t("common.action.delete"),
      icon: <Trash2 aria-hidden />,
      tone: "danger",
      separated: true,
      onSelect: () => setAsking(true),
    })
  return (
    <PageShell
      section="tasks"
      pageKey={`chat:${id}`}
      unnamed={!chat}
      title={chat ? chat.title || t("agent.chats.new") : t("agentp.title")}
      onBack={() => navigate(taskPath(undefined))}
      backLabel={t("tasks.page.back")}
      inspector={narrow ? undefined : about}
      inspectorLabel={t("agent.inspector.chat.title")}
      status={narrow ? undefined : line}
      menu={menu}
    >
      <div className="flex h-full min-h-0 flex-col">
        <ProblemNote status={s} connections={connections.data ?? []} className="mx-4.5 mt-3" />
        <ChatPane id={id} state={state} ready={s?.ready ?? false} error={error} connections={connections.data ?? []} />
      </div>
      {narrow && details && about && (
        <Dialog open onOpenChange={setDetails}>
          <DialogContent {...kitProps.dialogContent} title={t("agent.inspector.chat.title")} showClose>
            {line && <p className="text-sm text-muted-foreground">{line}</p>}
            {about}
          </DialogContent>
        </Dialog>
      )}
      {chat && asking && (
        <DeleteQuestion
          title={t("agent.chats.deleteQuestion")}
          text={chat.title || t("agent.chats.new")}
          onClose={() => setAsking(false)}
          onConfirm={() => state.remove()}
        />
      )}
    </PageShell>
  )
}

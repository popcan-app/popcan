import {
  Button,
  ChatComposer,
  ComposerPicker,
  DropdownMenuItem,
  DropdownMenuLabel,
  LoadError,
  TextButton,
} from "@popcan/ui"
import { Bot } from "lucide-react"
import { useEffect, useRef, useState } from "react"
import { agentChatCreate, agentConnections, agentStatus, type AgentStatus, type ModelConnection } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { ErrorLine, errorText } from "../lib/act"
import { useAttachments } from "../lib/attachments"
import { keptText, noteText } from "../lib/kept-text"
import { navigate } from "../lib/router"
import { useQuery } from "../lib/use-query"
import { writes } from "../lib/written-here"
import { addToDraft, chatPick, problemOf, problemPage } from "./agent-model"
import { problemText } from "./settings/agent-problem"
import { FileChips, useFilePicker } from "./chat-files"
import { settingsPath } from "./settings/map"
import { chatPath } from "./addresses"
import { ChatVoice, useVoiceReady } from "./voice-bar"

const botIcon = <Bot aria-hidden />
const sendLabel = t("home.task.start")

const said = (draft: string, text: string) => addToDraft({ "": draft }, "", text)[""] ?? ""

/** The task with another part under what is typed already, which is never lost. */
export function withPart(draft: string, part: string): string {
  if (`\n${draft.trimEnd()}`.endsWith(`\n${part}`)) return draft
  return draft.trim() ? `${draft.trimEnd()}\n${part}` : part
}

export function AgentPicker({
  connections,
  failed,
  value,
  onPick,
  onRetry,
}: {
  connections: readonly ModelConnection[] | undefined
  failed: boolean
  value: string
  onPick: (id: string) => void
  onRetry: () => void
}) {
  const label = connections?.length === 0 ? t("agentp.chat.noModel") : undefined
  return (
    <ComposerPicker
      {...kitProps.composerPicker}
      {...(label ? { label } : {})}
      icon={botIcon}
      options={(connections ?? []).map((c) => ({ value: c.id, label: c.name }))}
      value={chatPick(connections, value)?.id ?? ""}
      onValueChange={onPick}
    >
      {failed && !connections && (
        <>
          <DropdownMenuLabel>{t("app.error")}</DropdownMenuLabel>
          <DropdownMenuItem onSelect={onRetry}>{t("common.action.retry")}</DropdownMenuItem>
        </>
      )}
      <DropdownMenuItem onSelect={() => navigate(settingsPath("agents"))}>{t("home.task.settings")}</DropdownMenuItem>
    </ComposerPicker>
  )
}

/** Why a task cannot be started now, with the way out of it. */
export function StartProblem({
  status,
  connections,
}: {
  status: AgentStatus
  connections: readonly ModelConnection[] | undefined
}) {
  const problem = problemOf(
    status,
    connections?.find((c) => c.default),
  )
  return (
    problem && (
      <>
        {problemText(problem, status)}{" "}
        <TextButton onClick={() => navigate(settingsPath(problemPage(problem)))}>{t("agentp.problem.fix")}</TextButton>
      </>
    )
  )
}

let typed = keptText("home")

export function TaskComposer({ prompt }: { prompt: string | undefined }) {
  const status = useQuery("agent-status", () => agentStatus(), 10_000)
  const connections = useQuery("agent-connections", () => agentConnections(), 30_000)
  const voice = useVoiceReady()
  const input = useRef<HTMLTextAreaElement>(null)
  const [draft, setDraft] = useState(typed)
  const [asked, setAsked] = useState<string>()
  const [connection, setConnection] = useState("")
  const [sending, setSending] = useState(false)
  const [error, setError] = useState<string>()
  const attachments = useAttachments("", setError)
  const picker = useFilePicker(attachments)
  if (prompt !== asked) {
    setAsked(prompt)
    if (prompt) setDraft((d) => withPart(d, prompt))
  }
  useEffect(() => {
    typed = draft
    noteText("home", draft)
  }, [draft])
  useEffect(() => {
    if (prompt === undefined) return
    navigate("/", true)
    const field = input.current
    field?.focus()
    field?.setSelectionRange(field.value.length, field.value.length)
  }, [prompt])

  const start = (text: string, spoken = false) => {
    if (sending || attachments.uploading !== undefined) {
      if (spoken) setDraft((d) => said(d, text))
      return
    }
    const at = location.pathname
    setError(undefined)
    setSending(true)
    const files = attachments.take()
    agentChatCreate({ text, connection, files: files.map((f) => f.id) })
      .then((c) => {
        writes(c.id, text)
        if (!spoken) {
          typed = ""
          noteText("home", "")
          setDraft("")
        }
        if (location.pathname === at) navigate(chatPath(c.id))
      })
      .catch((e: unknown) => {
        attachments.put(files)
        if (spoken) setDraft((d) => said(d, text))
        setError(errorText(e))
        requestAnimationFrame(() => input.current?.focus())
      })
      .finally(() => setSending(false))
  }
  return (
    <div className="min-w-0">
      <ChatComposer
        {...kitProps.chatComposer}
        variant="borderless"
        inputRef={input}
        label={t("home.task.label")}
        placeholder={t("home.task.placeholder")}
        sendLabel={sendLabel}
        value={draft}
        onValueChange={setDraft}
        clearOnSend={false}
        onSend={(text) => start(text)}
        disabled={sending}
        onAttach={() => picker.pick()}
        busyReason={
          picker.busy ??
          (status.data?.ready === false ? (
            <StartProblem status={status.data} connections={connections.data} />
          ) : undefined)
        }
        context={
          <>
            <AgentPicker
              connections={connections.data}
              failed={connections.error !== undefined}
              value={connection}
              onPick={setConnection}
              onRetry={connections.reload}
            />
            <FileChips files={attachments.files} disabled={sending} onRemove={attachments.remove} />
          </>
        }
      />
      <div className="mt-1 flex min-w-0 flex-wrap gap-x-1">
        {([t("home.idea.parcels"), t("home.idea.code"), t("home.idea.spent")] as const).map((idea) => (
          <Button
            key={idea}
            variant="quiet"
            className="max-md:px-2.5"
            disabled={sending}
            onClick={() => {
              setDraft((d) => withPart(d, idea))
              input.current?.focus()
            }}
          >
            {idea}
          </Button>
        ))}
      </div>
      {picker.field}
      <ErrorLine text={error} />
      {status.error && !status.data ? <LoadError {...kitProps.loadError} onRetry={status.reload} /> : null}
      {voice.ready && status.data?.ready ? (
        <div className="mt-2">
          <ChatVoice
            onDraft={(text) => setDraft((d) => said(d, text))}
            onSend={(text) => start(text, true)}
            disabled={sending}
          />
        </div>
      ) : null}
    </div>
  )
}

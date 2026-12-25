import { ChatComposer, ComposerPicker, DropdownMenuItem, DropdownMenuLabel, LoadError, TextButton } from "@popcan/ui"
import { Bot } from "lucide-react"
import { useEffect, useRef, useState } from "react"
import { agentChatCreate, agentConnections, agentStatus, type AgentStatus, type ModelConnection } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { ErrorLine, errorText } from "../lib/act"
import { putOnPhone, uploadProblem } from "../lib/phone-upload"
import { navigate } from "../lib/router"
import { useQuery } from "../lib/use-query"
import { addToDraft, chatPath, chatPick, problemOf, problemPart } from "./agent-model"
import { problemText } from "./agent-problem"
import { agentPartPath } from "./settings-model"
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
      <DropdownMenuItem onSelect={() => navigate(agentPartPath())}>{t("home.task.settings")}</DropdownMenuItem>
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
        <TextButton onClick={() => navigate(agentPartPath(problemPart(problem)))}>{t("agentp.problem.fix")}</TextButton>
      </>
    )
  )
}

let typed = ""

export function TaskComposer({ prompt, phoneOn }: { prompt: string | undefined; phoneOn: boolean }) {
  const status = useQuery("agent-status", () => agentStatus(), 10_000)
  const connections = useQuery("agent-connections", () => agentConnections(), 30_000)
  const voice = useVoiceReady()
  const input = useRef<HTMLTextAreaElement>(null)
  const picker = useRef<HTMLInputElement>(null)
  const upload = useRef<AbortController>(null)
  const [draft, setDraft] = useState(typed)
  const [asked, setAsked] = useState<string>()
  const [connection, setConnection] = useState("")
  const [sending, setSending] = useState(false)
  const [uploading, setUploading] = useState<string>()
  const [error, setError] = useState<string>()
  if (prompt !== asked) {
    setAsked(prompt)
    if (prompt) setDraft((d) => withPart(d, prompt))
  }
  useEffect(() => {
    typed = draft
  }, [draft])
  useEffect(() => {
    if (prompt === undefined) return
    navigate("/", true)
    const field = input.current
    field?.focus()
    field?.setSelectionRange(field.value.length, field.value.length)
  }, [prompt])
  useEffect(() => () => upload.current?.abort(), [])

  const start = (text: string, spoken = false) => {
    if (sending || uploading !== undefined) {
      if (spoken) setDraft((d) => said(d, text))
      return
    }
    const at = location.pathname
    setError(undefined)
    setSending(true)
    agentChatCreate({ text, connection })
      .then((c) => {
        if (!spoken) {
          typed = ""
          setDraft("")
        }
        if (location.pathname === at) navigate(chatPath(c.id))
      })
      .catch((e: unknown) => {
        if (spoken) setDraft((d) => said(d, text))
        setError(errorText(e))
        requestAnimationFrame(() => input.current?.focus())
      })
      .finally(() => setSending(false))
  }
  const attach = async (files: readonly File[]) => {
    const stop = new AbortController()
    upload.current = stop
    setError(undefined)
    for (const file of files) {
      if (!phoneOn) {
        setError(t("home.task.uploadNoPhone", { name: file.name }))
        break
      }
      setUploading(file.name)
      try {
        const path = await putOnPhone(file, stop.signal)
        setDraft((d) => withPart(d, t("home.task.file", { path: path.slice(1) })))
      } catch (e) {
        if (!stop.signal.aborted) setError(t("home.task.uploadFailed", { name: file.name, reason: uploadProblem(e) }))
        break
      }
    }
    setUploading(undefined)
    input.current?.focus()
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
        attachLabel={t("home.task.attach")}
        value={draft}
        onValueChange={setDraft}
        clearOnSend={false}
        onSend={(text) => start(text)}
        disabled={sending}
        onAttach={() => picker.current?.click()}
        busyReason={
          uploading !== undefined ? (
            <>
              {t("home.task.uploading", { name: uploading })}{" "}
              <TextButton onClick={() => upload.current?.abort()}>{t("common.action.cancel")}</TextButton>
            </>
          ) : status.data?.ready === false ? (
            <StartProblem status={status.data} connections={connections.data} />
          ) : undefined
        }
        context={
          <AgentPicker
            connections={connections.data}
            failed={connections.error !== undefined}
            value={connection}
            onPick={setConnection}
            onRetry={connections.reload}
          />
        }
      />
      <input
        ref={picker}
        type="file"
        multiple
        hidden
        onChange={(e) => {
          const files = [...(e.target.files ?? [])]
          e.target.value = ""
          if (files.length > 0 && uploading === undefined) void attach(files)
        }}
      />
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

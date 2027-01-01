import { TextButton, VoiceControl } from "@popcan/ui"
import { useEffect, useRef, useState } from "react"
import { voiceStatus, type ChatItem } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { announce } from "../lib/announcer"
import { speaksReplies } from "../lib/prefs"
import { navigate } from "../lib/router"
import { useQuery } from "../lib/use-query"
import { problemText, useVoice, type Voice } from "../lib/use-voice"
import { grammarOf, match, personal, type Grammar, type Phrase, type Prefix } from "../lib/voice-grammar"
import { speak } from "../lib/voice-speak"
import { repliesHere } from "../lib/written-here"
import { useShellStatus } from "../shell/status"
import { lastReply } from "./agent-model"
import { answerByVoice, fillCode, usePersonalPhrases } from "./voice-actions"

const PHRASE_KEYS = {
  stop: "a11y.voice.command.stop",
  sleep: "a11y.voice.command.sleep",
  wake: "a11y.voice.command.wake",
  back: "a11y.voice.command.back",
  home: "a11y.voice.command.home",
  recents: "a11y.voice.command.recents",
  notifications: "a11y.voice.command.notifications",
  scrollUp: "a11y.voice.command.scrollUp",
  scrollDown: "a11y.voice.command.scrollDown",
  showNumbers: "a11y.voice.command.showNumbers",
  hideNumbers: "a11y.voice.command.hideNumbers",
  showGrid: "a11y.voice.command.showGrid",
  hideGrid: "a11y.voice.command.hideGrid",
  moreSquares: "a11y.voice.command.moreSquares",
  fewerSquares: "a11y.voice.command.fewerSquares",
  deleteWord: "a11y.voice.command.deleteWord",
  newLine: "a11y.voice.command.newLine",
  send: "a11y.voice.command.send",
  fillCode: "a11y.voice.command.fillCode",
  recognize: "a11y.voice.command.recognize",
  reader: "a11y.voice.command.reader",
} as const satisfies Record<Phrase, string>

const PREFIX_KEYS = {
  tap: "a11y.voice.prefix.tap",
  longPress: "a11y.voice.prefix.longPress",
  type: "a11y.voice.prefix.type",
  confirm: "a11y.voice.prefix.confirm",
  deny: "a11y.voice.prefix.deny",
  assist: "a11y.voice.prefix.assist",
} as const satisfies Record<Prefix, string>

let grammar: Grammar | undefined

/** The voice commands in the panel's language. */
export function voiceGrammar(): Grammar {
  grammar ??= grammarOf({
    phrase: (p) => t(PHRASE_KEYS[p]),
    prefix: (p) => t(PREFIX_KEYS[p]),
    numbers: t("a11y.voice.numbers"),
    tens: t("a11y.voice.tens"),
  })
  return grammar
}

/** Whether the server has a speech model the panel may send the microphone to. */
export function useVoiceReady(): { ready: boolean; known: boolean } {
  const q = useQuery("voice-status", () => voiceStatus(), 60_000)
  return { ready: q.data?.listen.ready ?? false, known: q.data !== undefined || q.error !== undefined }
}

export function VoiceBar({ voice, disabled }: { voice: Voice; disabled?: boolean }) {
  return (
    <div className="grid min-w-0 gap-1">
      <VoiceControl
        {...kitProps.voiceControl}
        mode={voice.mode}
        state={voice.state}
        transcript={voice.transcript}
        error={voice.error}
        level={voice.level}
        shortcut={voice.shortcut || undefined}
        disabled={disabled || !voice.available}
        onStart={voice.start}
        onEnd={voice.end}
        onStop={voice.stop}
        onModeChange={voice.setMode}
      />
      {voice.again ? (
        <TextButton className="justify-self-start text-xs" onClick={voice.again}>
          {t("common.action.retry")}
        </TextButton>
      ) : null}
      {voice.blocked ? <p className="text-xs text-muted-foreground">{problemText(voice.blocked)}</p> : null}
    </div>
  )
}

/** Where the owner sets voice up, for a page that would show a microphone. */
export function VoiceSetUp() {
  return (
    <p className="text-xs text-muted-foreground">
      {t("a11y.voice.notSet")}{" "}
      <TextButton onClick={() => navigate("/settings/accessibility/voice")}>{t("a11y.voice.setUp")}</TextButton>
    </p>
  )
}

/**
 * The microphone of a chat with an agent. Stop and sleep are commands, always, before anything is sent: stop ends
 * the agent's run and what is read aloud, sleep only stops listening. Push to talk puts the words into the message
 * to read over and send; conversation sends them. Without onSend the message starts a chat of its own, and a pause is
 * not its end: conversation gathers the words too, until the owner sends them or says so.
 */
export function ChatVoice({
  onDraft,
  onSend,
  onSaidSend,
  onStop,
  disabled,
}: {
  onDraft: (text: string) => void
  onSend?: (text: string) => void
  onSaidSend?: () => void
  onStop?: () => void
  disabled?: boolean
}) {
  const { ready, known } = useVoiceReady()
  const phrases = usePersonalPhrases()
  const voice = useVoice({
    keys: ready,
    onPhrase: (said) => {
      const text = personal(said, phrases)
      const c = match(text, voiceGrammar(), { targets: [], grid: false })
      if (c.kind === "stop") {
        voice.stop()
        onStop?.()
        announce(t("a11y.voice.stopped"))
        return
      }
      if (c.kind === "sleep") {
        voice.stop()
        return
      }
      if (c.kind === "confirm") void answerByVoice(c.code, c.allow)
      else if (c.kind === "fillCode") void fillCode()
      else if (c.kind === "send" && onSaidSend) onSaidSend()
      else if (voice.mode === "conversation" && onSend) onSend(text)
      else onDraft(text)
    },
  })
  if (!known) return null
  if (!ready) return <VoiceSetUp />
  const stop = onSend || voice.state !== "listening" ? voice.stop : voice.end
  return <VoiceBar voice={{ ...voice, stop }} disabled={disabled} />
}

/**
 * Reads each new reply of the agent aloud while voice.speakReplies is on, in the tab its message was written in alone. The first
 * one on the page is not new.
 */
export function useSpeakReplies(chat: string | undefined, items: readonly ChatItem[] | undefined) {
  const on = speaksReplies(useShellStatus().data?.prefs)
  const reply = items ? lastReply(items) : undefined
  const seen = useRef<{ chat?: string; id?: string }>({})
  const [failed, setFailed] = useState(false)
  useEffect(() => {
    const before = seen.current
    seen.current = { chat, id: reply?.id }
    const here = chat !== undefined && items !== undefined && repliesHere(chat, items, reply?.id)
    if (!on || !here || !reply || before.chat !== chat || before.id === reply.id) return
    speak(reply.text).catch(() => {
      if (!failed) announce(t("a11y.voice.error.speak"))
      setFailed(true)
    })
  }, [on, chat, items, reply, failed])
}

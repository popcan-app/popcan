import { Button, Field, Input } from "@popcan/ui"
import { useId, useState } from "react"
import { agentChatUpdate, type Chat, type QueuedMessage } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { attempt } from "../lib/act"
import { Dlg, DlgActions } from "./settings/quiet"

const MAX_TITLE = 120

/** What the owner may want to say next. A tap puts it into the box and sends nothing. */
export function Replies({ replies, onPick }: { replies: readonly string[]; onPick: (text: string) => void }) {
  const hint = useId()
  if (replies.length === 0) return null
  return (
    <div
      role="group"
      aria-label={t("agentp.chat.replies")}
      aria-describedby={hint}
      className="flex min-w-0 flex-wrap gap-2 pb-0.5 transition-opacity duration-150 motion-reduce:transition-none starting:opacity-0"
    >
      <span id={hint} className="sr-only">
        {t("agentp.chat.repliesHint")}
      </span>
      {replies.map((reply) => (
        <Button
          key={reply}
          variant="ghost"
          title={t("agentp.chat.repliesHint")}
          className="min-h-8 rounded-full bg-selected px-3 text-start text-sm font-normal whitespace-normal not-disabled:not-aria-disabled:hover:bg-selected max-md:min-h-11"
          onClick={() => onPick(reply)}
        >
          <bdi className="min-w-0 [overflow-wrap:anywhere]">{reply}</bdi>
        </Button>
      ))}
    </div>
  )
}

const act = "max-md:min-h-11"

/** The message the agent reads after its next step, or that a stop or an error kept back. */
export function Waiting({
  message,
  working,
  busy,
  onEdit,
  onSend,
}: {
  message: QueuedMessage
  working: boolean
  busy: boolean
  onEdit: () => void
  onSend: () => void
}) {
  const note = useId()
  const files = message.files.map((f) => f.name).join(", ")
  return (
    <div
      role="group"
      aria-labelledby={note}
      className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 rounded-lg bg-hover px-3 py-2"
    >
      <div className="grid min-w-0 flex-1 basis-60">
        <p dir="auto" title={message.text} className="min-w-0 truncate text-sm">
          {message.text}
        </p>
        <p id={note} className="min-w-0 truncate text-xs text-muted-foreground">
          {t(working ? "agentp.chat.next.waits" : "agentp.chat.next.held")}
          {files && (
            <>
              {" · "}
              <bdi>{files}</bdi>
            </>
          )}
        </p>
      </div>
      <div className="-me-2 flex min-w-0 flex-wrap items-center max-md:-ms-3 max-md:w-full">
        <Button variant="quiet" className={act} disabled={busy} onClick={onEdit}>
          {t("agentp.chat.next.edit")}
        </Button>
        <Button variant="quiet" className={act} disabled={busy} onClick={onSend}>
          {working ? t("agentp.chat.next.now") : kitProps.chatComposer.sendLabel}
        </Button>
      </div>
    </div>
  )
}

/** Says that a restart cut the agent off, and lets it go on when it does not by itself. */
export function CutOff({ cut, onContinue }: { cut: NonNullable<Chat["cut"]>; onContinue: (() => void) | undefined }) {
  return (
    <div role="status" className="flex min-w-0 flex-wrap items-center gap-2 rounded-lg bg-warn-soft px-3 py-2 text-sm">
      <span className="min-w-0 flex-1">
        {t(cut === "goes-on" ? "agentp.chat.cut.goesOn" : "agentp.chat.cut.rests")}
      </span>
      {cut === "rests" && onContinue && (
        <Button size="sm" className={act} onClick={onContinue}>
          {t("agentp.chat.cut.button")}
        </Button>
      )}
    </div>
  )
}

export function RenameDialog({ chat, onClose, onSaved }: { chat: Chat; onClose: () => void; onSaved: () => void }) {
  const form = useId()
  const [title, setTitle] = useState(chat.title)
  const [busy, setBusy] = useState(false)
  const name = title.trim()
  return (
    <Dlg
      onClose={onClose}
      title={t("agentp.chat.rename")}
      footer={
        <DlgActions onCancel={onClose} form={form} label={t("common.action.save")} busy={busy} disabled={!name} />
      }
    >
      <form
        id={form}
        onSubmit={(e) => {
          e.preventDefault()
          if (!name || busy) return
          setBusy(true)
          void attempt(() => agentChatUpdate({ id: chat.id }, { title: name }))
            .then((ok) => {
              if (!ok) return
              onSaved()
              onClose()
            })
            .finally(() => setBusy(false))
        }}
      >
        <Field label={t("agentp.chat.renameLabel")}>
          <Input
            autoFocus
            dir="auto"
            autoComplete="off"
            maxLength={MAX_TITLE}
            value={title}
            onFocus={(e) => e.target.select()}
            onChange={(e) => setTitle(e.target.value)}
          />
        </Field>
      </form>
    </Dlg>
  )
}

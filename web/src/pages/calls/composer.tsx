import { Button, cn, IconButton, Textarea } from "@popcan/ui"
import { ArrowUp, Bot } from "lucide-react"
import { useState, type ReactNode } from "react"
import { numbersDraft, type NumbersLine } from "../../api/api.gen"
import { t } from "../../i18n"
import { ErrorLine, errorText } from "../../lib/act"
import { useKeptText } from "../../lib/kept-text"
import { MAX_PARTS, smsParts } from "../numbers/box-model"
import { shortLabel } from "../numbers/numbers-model"
import { touch, touchIcon } from "./bits"

export function Composer({
  name,
  peer,
  line,
  thread,
  focus = false,
  onSend,
}: {
  name: string
  /** The number the text is kept for when the sign-in ends */
  peer: string
  line: NumbersLine
  /** The SMS conversation an agent can read for a draft. */
  thread?: string
  focus?: boolean
  /** Answers why it did not go out, when the text is to be kept. */
  onSend: (text: string) => Promise<string | undefined>
}) {
  const [text, setText] = useKeptText(`talk:${peer}`)
  const [state, setState] = useState<"drafting" | "drafted" | "sending">()
  const [error, setError] = useState<string>()
  const busy = state === "drafting" || state === "sending"
  const parts = line.provider === "fritzbox" ? smsParts(text.trim()) : 1
  const long = parts > MAX_PARTS
  const draft = () => {
    if (!thread) return
    setState("drafting")
    setError(undefined)
    numbersDraft({ id: thread }).then(
      (d) => {
        setText(d.text)
        setState("drafted")
      },
      (e: unknown) => {
        setError(errorText(e))
        setState(undefined)
      },
    )
  }
  const send = () => {
    const body = text.trim()
    if (!body || busy || long) return
    setState("sending")
    setError(undefined)
    setText("")
    void onSend(body).then((problem) => {
      setState(undefined)
      if (!problem) return
      setError(problem)
      setText((now) => now || body)
    })
  }
  return (
    <div className="grid min-w-0 gap-2">
      <ErrorLine text={error} />
      <form
        onSubmit={(e) => {
          e.preventDefault()
          send()
        }}
        className="grid min-w-0 gap-1 rounded-3xl border border-control bg-background p-2 focus-within:border-ring"
      >
        <Textarea
          aria-label={t("callsp.foot.message", { name })}
          placeholder={state === "drafting" ? t("callsp.foot.drafting") : t("callsp.foot.placeholder")}
          rows={1}
          maxLength={1600}
          autoFocus={focus}
          disabled={state === "drafting"}
          value={text}
          onChange={(e) => {
            setText(e.target.value)
            if (!e.target.value && state === "drafted") setState(undefined)
          }}
          onKeyDown={(e) => {
            if (e.key !== "Enter" || e.shiftKey || e.nativeEvent.isComposing) return
            e.preventDefault()
            send()
          }}
          className="max-h-40 min-h-9 resize-none border-0 bg-transparent! px-2 text-base focus:ring-0! focus:inset-ring-transparent! max-md:text-md"
        />
        <div className="flex min-w-0 items-center gap-2 ps-2">
          <p role="status" className="min-w-0 flex-1 text-xs text-muted-foreground">
            {state === "drafting" ? (
              t("callsp.foot.drafting")
            ) : long ? (
              <span className="text-danger">{t("numbers.box.parts.long")}</span>
            ) : parts > 1 ? (
              t("numbers.box.parts.count", { count: parts })
            ) : state === "drafted" ? (
              t("callsp.foot.drafted")
            ) : (
              <>
                {t("callsp.foot.from", { line: shortLabel(line) })}
                {line.label.trim() && (
                  <span dir="ltr" className="max-md:hidden">
                    {" "}
                    {line.number}
                  </span>
                )}
              </>
            )}
          </p>
          {thread && (
            <Button variant="quiet" className={touch} disabled={busy} onClick={draft}>
              <Bot aria-hidden />
              {state === "drafted" ? t("callsp.foot.draftAgain") : t("callsp.foot.draft")}
            </Button>
          )}
          <IconButton
            type="submit"
            label={t("callsp.foot.send")}
            variant="neutral"
            disabled={!text.trim() || busy || long}
            className={cn("corner-round size-8 rounded-full", touchIcon)}
          >
            <ArrowUp aria-hidden />
          </IconButton>
        </div>
      </form>
    </div>
  )
}

/** Stands in the place of the message field and says why there is none. */
export function CannotReply({ title, children, action }: { title: string; children: ReactNode; action?: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-2 border-t border-border px-1 pt-3.5 pb-1">
      <div className="grid min-w-0 flex-1 basis-56 gap-0.5">
        <p className="text-sm font-medium">{title}</p>
        <p className="text-xs text-muted-foreground">{children}</p>
      </div>
      {action}
    </div>
  )
}

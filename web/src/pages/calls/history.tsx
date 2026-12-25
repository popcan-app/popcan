import {
  Button,
  Dialog,
  DialogContent,
  SegmentedControl,
  SegmentedControlItem,
  SettingsGroup,
  SettingsRow,
} from "@popcan/ui"
import { useState, type ReactNode } from "react"
import { contactsCreate, contactsList, type CallRecord, type NumbersLine } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { dateTime } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useSettings } from "../../lib/settings"
import { usePhone } from "../../shell/phone"
import { contactForPeer } from "../contacts-model"
import { DialNumber } from "./call-dial"
import { CallHistory, lineTagOf, noteText, peerName } from "./call-history"
import { WaitForCall } from "./call-waits"
import { callable, callNote, dialLine, textSwitch, type CallFilter } from "./calls-model"
import { contactPath } from "./paths"

function CallDialog({
  call,
  lines,
  voice,
  outgoing,
  onClose,
}: {
  call: CallRecord
  lines: readonly NumbersLine[]
  voice: readonly string[]
  outgoing: string
  onClose: () => void
}) {
  const { dial } = usePhone()
  const [error, setError] = useState<string>()
  const name = peerName(call)
  const line = dialLine(voice, call.line, outgoing)
  const canCall = line !== undefined && callable(call.peer)
  const note = noteText(callNote(call))
  const add = () => {
    setError(undefined)
    contactsCreate({ name: call.peer, phones: [{ value: call.peer }] })
      .then((c) => navigate(contactPath(c.id)))
      .catch(() => setError(t("callsp.error")))
  }
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent {...kitProps.dialogContent} title={name}>
        <div className="grid min-w-0 gap-3">
          <SettingsGroup>
            <SettingsRow label={t("callsp.call.number")}>
              <span dir="ltr" className="min-w-0 truncate font-mono text-sm tabular-nums">
                {call.peer === "anonymous" ? t("callsp.anonymous") : call.peer}
              </span>
            </SettingsRow>
            <SettingsRow label={t("callsp.call.when")}>
              <span className="text-sm tabular-nums">{dateTime(call.at)}</span>
            </SettingsRow>
            <SettingsRow label={t("callsp.call.line")}>{lineTagOf(lines, call.line)}</SettingsRow>
            {note ? (
              <SettingsRow label={t("callsp.call.note")}>
                <span className="min-w-0 text-sm">{note}</span>
              </SettingsRow>
            ) : null}
          </SettingsGroup>
          {error ? <p className="text-sm text-danger">{error}</p> : null}
          <div className="flex flex-wrap justify-end gap-2">
            {call.peer !== "anonymous" ? <Button onClick={add}>{t("inbox.calls.thread.addContact")}</Button> : null}
            <Button
              variant="primary"
              disabled={!canCall}
              title={line ? undefined : t("callsp.noVoice")}
              onClick={() => {
                if (line) void dial(line, call.peer)
                onClose()
              }}
            >
              {t("ui.contactCard.call")}
            </Button>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  )
}

/** Every call of every number. */
export function History({
  lines,
  voice,
  missed,
  tools,
  onChanged,
}: {
  lines: readonly NumbersLine[]
  voice: readonly string[]
  missed: number
  /** What stands above the calls. */
  tools?: ReactNode
  onChanged: () => void
}) {
  const settings = useSettings()
  const outgoing = settings.get("calls.outgoingLine")
  const [filter, setFilter] = useState<CallFilter>("all")
  const [shown, setShown] = useState<CallRecord>()
  const speaking = lines.filter((l) => voice.includes(l.id))
  const select = (c: CallRecord) => {
    if (!c.name) {
      setShown(c)
      return
    }
    contactsList({ q: c.name, limit: 20 })
      .then((r) => {
        const id = contactForPeer(r.items, c.peer)
        if (id) navigate(contactPath(id))
        else setShown(c)
      })
      .catch(() => setShown(c))
  }
  return (
    <div className="grid max-w-220 min-w-0 content-start gap-5 px-5.5 pt-4 pb-8 max-md:px-4">
      {tools}
      {speaking.length > 0 && (
        <>
          <div>
            <DialNumber lines={speaking} outgoing={outgoing} />
          </div>
          <WaitForCall lines={speaking} />
        </>
      )}
      <div className="-mb-2.5 flex min-w-0 flex-wrap items-center gap-2.5">
        <SegmentedControl
          aria-label={t("inbox.contacts.calls.filter.label")}
          value={filter}
          onValueChange={(v) => setFilter(v as CallFilter)}
        >
          <SegmentedControlItem value="all">{t("inbox.calls.agents.answer.all")}</SegmentedControlItem>
          <SegmentedControlItem value="missed">{t("inbox.contacts.calls.filter.missed")}</SegmentedControlItem>
          <SegmentedControlItem value="agent">{t("inbox.contacts.calls.filter.agent")}</SegmentedControlItem>
          <SegmentedControlItem value="blocked">{t("inbox.contacts.calls.filter.blocked")}</SegmentedControlItem>
        </SegmentedControl>
        <span className="ms-auto text-xs text-muted-foreground tabular-nums">
          {t("inbox.contacts.calls.missedToday", { count: missed })}
        </span>
      </div>
      <div className="grid min-w-0 gap-1.5">
        <div className="overflow-hidden rounded-lg border border-border bg-surface">
          <CallHistory
            key={filter}
            label={t("inbox.calls.history.label")}
            filter={filter}
            lines={lines}
            voice={voice}
            outgoing={outgoing}
            callBack
            searchable
            toText={textSwitch(settings.get("calls.transcribe"), undefined).on}
            onSelect={select}
            showAvatars={false}
            noteVariant="line"
            emptyTitle={t("numbersp.calls.empty.title")}
            emptyDescription={t("numbersp.calls.empty.description")}
            onChanged={onChanged}
          />
        </div>
        <p className="ps-1 text-xs text-muted-foreground">
          {voice.length > 0 ? t("numbersp.calls.history.description") : t("callsp.noVoice")}
        </p>
      </div>
      {shown ? (
        <CallDialog call={shown} lines={lines} voice={voice} outgoing={outgoing} onClose={() => setShown(undefined)} />
      ) : null}
    </div>
  )
}

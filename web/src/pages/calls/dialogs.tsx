import {
  AlertDialog,
  AlertDialogContent,
  Button,
  cn,
  ContactAvatar,
  Dialog,
  DialogContent,
  Dialpad,
  Field,
  IconButton,
  Input,
  RadioGroup,
  RadioGroupItem,
  SettingsSelect,
} from "@popcan/ui"
import { Grid3x3, Phone, X } from "lucide-react"
import { useState, type FormEvent } from "react"
import { callsNumberCheck, contactsList, type CallRecord, type NumberCheck, type NumbersLine } from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { ErrorLine, errorText } from "../../lib/act"
import { clock } from "../../lib/format"
import { useLater } from "./use-later"
import { useQuery } from "../../lib/use-query"
import { canSms, normalizePeer } from "../numbers/numbers-model"
import { alertTouch, dialogTouch, Quiet, touch, touchIcon } from "./bits"
import { callable } from "./calls-model"
import { digitsOf } from "./contact-of"
import { kindOf } from "./recent-model"

export const lineOptions = (lines: readonly NumbersLine[]) =>
  lines.map((l) => ({ value: l.id, label: l.label.trim() ? `${l.label.trim()}, ${l.number}` : l.number }))

export function DeleteTalkDialog({
  name,
  hidden,
  messages,
  calls,
  onClose,
  onDelete,
}: {
  name: string
  hidden: boolean
  messages: number
  calls: number
  onClose: () => void
  onDelete: (what: "messages" | "all") => Promise<void>
}) {
  const [what, setWhat] = useState<"messages" | "all">("messages")
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const both = messages > 0 && calls > 0
  const go = () => {
    setBusy(true)
    setError(undefined)
    onDelete(both ? what : messages > 0 ? "messages" : "all").catch((e: unknown) => {
      setBusy(false)
      setError(e instanceof ApiError && e.status === 409 ? t("callsp.delete.busy") : errorText(e))
    })
  }
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        className={dialogTouch}
        size="sm"
        title={hidden ? t("callsp.delete.hidden") : t("callsp.delete.talk", { name })}
        description={
          both
            ? undefined
            : messages > 0
              ? t("callsp.delete.onlyMessages", { count: messages })
              : t("callsp.delete.onlyCalls", { count: calls })
        }
        footer={
          <>
            <Button onClick={onClose}>{t("common.action.cancel")}</Button>
            <Button variant="danger" loading={busy} onClick={go}>
              {t("common.action.delete")}
            </Button>
          </>
        }
      >
        {(both || error) && (
          <div className="grid gap-4 pt-1">
            {both && (
              <>
                <RadioGroup
                  aria-label={t("callsp.delete.what")}
                  value={what}
                  onValueChange={(v) => setWhat(v === "all" ? "all" : "messages")}
                  className="gap-3.5"
                >
                  <RadioGroupItem
                    value="messages"
                    label={t("callsp.delete.messages")}
                    description={t("callsp.delete.messagesText", { count: messages })}
                  />
                  <RadioGroupItem
                    value="all"
                    label={t("callsp.delete.all")}
                    description={t("callsp.delete.allText", { count: calls })}
                  />
                </RadioGroup>
                <Quiet>{t("callsp.delete.forGood")}</Quiet>
              </>
            )}
            <ErrorLine text={error} />
          </div>
        )}
      </DialogContent>
    </Dialog>
  )
}

export function DeleteCallDialog({
  call,
  onClose,
  onDelete,
}: {
  call: CallRecord
  onClose: () => void
  onDelete: () => void
}) {
  const kind = kindOf(call)
  const words = { kind: t(`callsp.kind.${kind}`), time: clock(call.at) }
  return (
    <AlertDialog open onOpenChange={(open) => !open && onClose()}>
      <AlertDialogContent
        {...kitProps.alertDialogContent}
        className={alertTouch}
        title={kind === "voicemail" ? t("callsp.delete.voicemail") : t("callsp.delete.call")}
        description={call.media ? t("callsp.delete.recordedText", words) : t("callsp.delete.callText", words)}
        confirmLabel={t("common.action.delete")}
        onConfirm={onDelete}
      />
    </AlertDialog>
  )
}

export function TextAgainDialog({ onClose, onAgain }: { onClose: () => void; onAgain: () => void }) {
  return (
    <AlertDialog open onOpenChange={(open) => !open && onClose()}>
      <AlertDialogContent
        {...kitProps.alertDialogContent}
        className={alertTouch}
        title={t("callsp.transcript.againTitle")}
        description={t("callsp.transcript.againText")}
        confirmLabel={t("callsp.talk.menu.text")}
        tone="primary"
        onConfirm={onAgain}
      />
    </AlertDialog>
  )
}

export function AddContactDialog({
  number,
  onClose,
  onSave,
}: {
  number: string
  onClose: () => void
  onSave: (name: string) => Promise<void>
}) {
  const [name, setName] = useState("")
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const save = (e: FormEvent) => {
    e.preventDefault()
    if (!name.trim()) return
    setBusy(true)
    onSave(name.trim()).catch((err: unknown) => {
      setBusy(false)
      setError(errorText(err))
    })
  }
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        className={dialogTouch}
        size="sm"
        title={t("callsp.talk.addContact")}
        footer={
          <>
            <Button onClick={onClose}>{t("common.action.cancel")}</Button>
            <Button type="submit" form="add-contact" variant="neutral" loading={busy} disabled={!name.trim()}>
              {t("common.action.save")}
            </Button>
          </>
        }
      >
        <form id="add-contact" autoComplete="off" onSubmit={save} className="grid gap-3 pt-1">
          <Field label={t("callsp.talk.contactName")}>
            <Input
              autoFocus
              maxLength={1000}
              value={name}
              onChange={(e) => setName(e.target.value)}
              className={touch}
            />
          </Field>
          <p dir="ltr" className="text-start text-sm text-muted-foreground tabular-nums">
            {number}
          </p>
          <ErrorLine text={error} />
        </form>
      </DialogContent>
    </Dialog>
  )
}

interface Somebody {
  id: string
  name: string
  number: string
}

const FOUND = 6
const typedNumber = /^\+?[\d\s().*#-]+$/

export function NewDialog({
  lines,
  voice,
  outgoing,
  to: start = "",
  line: startLine,
  onClose,
  onCall,
  onMessage,
}: {
  lines: readonly NumbersLine[]
  voice: readonly string[]
  outgoing?: string
  to?: string
  line?: string
  onClose: () => void
  onCall: (line: string, to: string) => void
  onMessage: (line: string, to: string) => void
}) {
  const [to, setTo] = useState(start)
  const [picked, setPicked] = useState<Somebody>()
  const [line, setLine] = useState(
    () => [startLine, outgoing].find((id) => lines.some((l) => l.id === id)) ?? lines[0]?.id ?? "",
  )
  const [pad, setPad] = useState(false)
  const typed = to.trim()
  const asked = useLater(typed, 200)
  const people = useQuery(`calls:new:${asked}`, () =>
    contactsList({ q: (typedNumber.test(asked) ? digitsOf(asked) : asked) || undefined, limit: 20 }),
  )
  const found: Somebody[] = (people.data?.items ?? [])
    .flatMap((c) => c.phones.map((p) => ({ id: c.id, name: c.name, number: p.value })))
    .slice(0, FOUND)
  const isNumber = typedNumber.test(typed)
  const number = picked?.number ?? (isNumber ? typed : "")
  const askedNumber = useLater(number, 200)
  const from = lines.find((l) => l.id === line)
  const calls = voice.includes(line)
  const sms = from !== undefined && canSms(from)
  const check = useQuery<NumberCheck>(`calls:check:${calls || sms ? line : ""}:${askedNumber}`, () =>
    (calls || sms) && callable(askedNumber) ? callsNumberCheck({ line, to: askedNumber }) : Promise.resolve({}),
  )
  const said = askedNumber === number ? check.data : undefined
  const problem = said?.problem
  const cost = said?.cost
  const ready = callable(number)
  const nobody = typed !== "" && !isNumber && asked === typed && people.data !== undefined && found.length === 0
  const refused =
    problem === "emergency"
      ? t("callsp.new.emergency")
      : problem === "invalid" && normalizePeer(number).length > 5
        ? t("callsp.new.invalid")
        : undefined
  const why = !calls && !sms ? t("callsp.new.neither") : !sms ? t("callsp.new.noSms") : t("callsp.new.noCalls")
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        className={dialogTouch}
        size="sm"
        title={t("callsp.new.title")}
        footer={
          <>
            <Button
              variant="ghost"
              disabled={!ready || !sms || problem === "emergency"}
              onClick={() => onMessage(line, normalizePeer(number))}
            >
              {t("callsp.new.message")}
            </Button>
            <Button variant="neutral" disabled={!ready || !calls || !!problem} onClick={() => onCall(line, number)}>
              <Phone aria-hidden />
              {t("callsp.talk.call")}
            </Button>
          </>
        }
      >
        <div className="grid min-w-0 gap-4 pt-1">
          {picked ? (
            <div className="grid min-w-0 gap-1.5">
              <div className="flex min-h-12 min-w-0 items-center gap-3 rounded-2xl bg-hover px-3">
                <ContactAvatar name={picked.name} seed={picked.id} />
                <div className="grid min-w-0 flex-1">
                  <p dir="auto" className="truncate font-medium">
                    {picked.name}
                  </p>
                  <p dir="ltr" className="truncate text-start text-xs text-muted-foreground tabular-nums">
                    {picked.number}
                  </p>
                </div>
                <IconButton label={t("callsp.new.other")} className={touchIcon} onClick={() => setPicked(undefined)}>
                  <X aria-hidden />
                </IconButton>
              </div>
              <ErrorLine text={refused} />
            </div>
          ) : (
            <Field label={t("callsp.new.to")} error={refused ?? (nobody ? t("callsp.new.nobody") : undefined)}>
              <Input
                autoFocus
                autoComplete="off"
                maxLength={64}
                value={to}
                onChange={(e) => setTo(e.target.value)}
                className={cn("min-h-10", touch, pad && "[&_input]:text-md [&_input]:tabular-nums")}
                end={
                  <IconButton
                    label={pad ? t("callsp.new.keypad.hide") : t("callsp.new.keypad.show")}
                    aria-pressed={pad}
                    onClick={() => setPad(!pad)}
                    className="max-md:size-11"
                  >
                    <Grid3x3 aria-hidden />
                  </IconButton>
                }
              />
            </Field>
          )}
          {!picked && pad && <Dialpad {...kitProps.dialpad} onDigit={(d) => setTo((s) => (s + d).slice(0, 64))} />}
          {!picked && !pad && found.length > 0 && (
            <ul aria-label={t("callsp.new.contacts")} className="-mx-2 grid min-w-0">
              {found.map((p) => (
                <li key={`${p.id} ${p.number}`} className="min-w-0">
                  <button
                    type="button"
                    onClick={() => setPicked(p)}
                    className="flex min-h-12 w-full min-w-0 items-center gap-3 rounded-xl px-2 text-start hover:bg-hover focus-visible:-outline-offset-2"
                  >
                    <ContactAvatar name={p.name} seed={p.id} />
                    <span dir="auto" className="min-w-0 flex-1 truncate font-medium">
                      {p.name}
                    </span>
                    <span dir="ltr" className="max-w-1/2 shrink-0 truncate text-xs text-muted-foreground tabular-nums">
                      {p.number}
                    </span>
                  </button>
                </li>
              ))}
            </ul>
          )}
          <Field label={t("callsp.new.from")} description={calls && sms ? undefined : why}>
            <SettingsSelect
              label={t("callsp.new.from")}
              value={line}
              onValueChange={setLine}
              options={lineOptions(lines)}
              className={cn("w-full max-w-none", touch)}
            />
          </Field>
          <div role="status" className="empty:hidden">
            {cost && <Quiet>{t(`callsp.new.cost.${cost}`)}</Quiet>}
          </div>
        </div>
      </DialogContent>
    </Dialog>
  )
}

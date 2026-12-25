import { AlertDialog, AlertDialogContent, Button, cn, ContactAvatar, MoreMenu, SettingsSelect } from "@popcan/ui"
import { ChevronRight, Mail, MessageSquare, Pencil, Phone, Smartphone, Trash } from "lucide-react"
import { useId, useState, type ReactNode } from "react"
import { conversationsList, type ContactItem, type NumbersLine } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { usePhone } from "../../shell/phone"
import { phoneLabelKey, type CardDevice } from "../contacts-model"
import { canSms, normalizePeer, shortLabel } from "../numbers/numbers-model"
import { alertTouch, Copy, Quiet, Soft, touch, touchIcon } from "./bits"
import { callable } from "./calls-model"
import { digitsOf } from "./contact-of"
import { messagePath, talkPath } from "./paths"
import { rowText, rowTime, samePeer } from "./recent-model"

const TALKS_MS = 30_000

const labelText = (label: string | undefined) => {
  const key = phoneLabelKey(label ?? "")
  return key ? t(key) : (label ?? "")
}

function Talks({ contact, lines }: { contact: ContactItem; lines: readonly NumbersLine[] }) {
  const now = useNow(60_000)
  const title = useId()
  const phones = contact.phones.map((p) => p.value).filter((p) => normalizePeer(p))
  const q = useQuery(
    `person:talks:${phones.join()}`,
    async () => {
      const pages = await Promise.all(phones.map((p) => conversationsList({ q: digitsOf(p), limit: 50 })))
      const rows = pages.flatMap((page) => page.items).filter((row) => phones.some((p) => samePeer(p, row.peer)))
      return [...new Map(rows.map((row) => [row.id, row])).values()].toSorted((a, b) => b.event.at - a.event.at)
    },
    TALKS_MS,
  )
  const rows = q.data ?? []
  return (
    <section aria-labelledby={title} className="min-w-0">
      <h3 id={title} className="pb-2 text-sm font-medium">
        {t("contacts.person.talks")}
      </h3>
      {rows.length > 0 ? (
        <ul className="divide-y divide-border border-y border-border">
          {rows.map((row) => {
            const line = lines.find((l) => l.id === row.line)
            return (
              <li key={row.id}>
                <button
                  type="button"
                  onClick={() => navigate(talkPath(row.id))}
                  className="group flex min-h-14 w-full min-w-0 items-center gap-3 py-2 text-start"
                >
                  <span className="grid min-w-0 flex-1 gap-0.5">
                    <span className="truncate text-sm font-medium group-hover:underline">
                      {t("contacts.person.onLine", { line: line ? shortLabel(line) : row.line })}
                    </span>
                    <span dir="auto" className="truncate text-xs text-muted-foreground">
                      {rowText(row, true).text}
                    </span>
                  </span>
                  <span className="shrink-0 text-2xs text-muted-foreground tabular-nums">
                    {rowTime(row.event.at, now)}
                  </span>
                  <ChevronRight aria-hidden className="size-4 shrink-0 text-muted-foreground rtl:-scale-x-100" />
                </button>
              </li>
            )
          })}
        </ul>
      ) : q.data ? (
        <Quiet className="border-t border-border pt-3 text-sm">
          {t("contacts.person.talksNone", { name: contact.name })}
        </Quiet>
      ) : q.error ? (
        <Quiet>{t("callsp.recent.error.title")}</Quiet>
      ) : (
        <Quiet>{t("app.loading")}</Quiet>
      )}
    </section>
  )
}

function Row({ name, children }: { name: string; children: ReactNode }) {
  return (
    <div className="grid grid-cols-[5.5rem_minmax(0,1fr)] items-start gap-3">
      <dt className="text-muted-foreground">{name}</dt>
      <dd className="min-w-0">{children}</dd>
    </div>
  )
}

/** A contact: call it, write to it, and what was said and written before. */
export function Person({
  contact,
  twin,
  devices,
  lines,
  voice,
  outgoing,
  note,
  onMerge,
  onEdit,
  onPush,
  onDelete,
}: {
  contact: ContactItem
  /** Another contact that looks like the same person. */
  twin?: ContactItem
  devices: readonly CardDevice[]
  lines: readonly NumbersLine[]
  voice: readonly string[]
  outgoing: string
  /** What came of the last thing done here. */
  note?: string
  onMerge: () => void
  onEdit: () => void
  onPush: () => void
  onDelete: () => void
}) {
  const { dial } = usePhone()
  const reach = useId()
  const [chosen, setChosen] = useState<string>()
  const [asking, setAsking] = useState(false)
  const usable = lines.filter((l) => voice.includes(l.id) || canSms(l))
  const from = usable.find((l) => l.id === (chosen ?? outgoing)) ?? usable[0]
  const calls = from !== undefined && voice.includes(from.id)
  const sms = from !== undefined && canSms(from)
  const work = [contact.title, contact.org].filter(Boolean).join(" · ")
  const synced = devices.filter((d) => d.synced)
  const missing = devices.some((d) => !d.synced)
  const kit = kitProps.contactCard.labels
  return (
    <article className="mx-auto grid w-full max-w-150 min-w-0 gap-8 px-5 pt-8 pb-12 md:px-8 md:pt-14">
      <header className="flex min-w-0 items-center gap-5">
        <ContactAvatar name={contact.name} seed={contact.id} size="xl" />
        <div className="grid min-w-0 flex-1 gap-0.5">
          <h2 dir="auto" className="text-2xl font-medium tracking-tight [overflow-wrap:anywhere]">
            {contact.name}
          </h2>
          {work && (
            <p dir="auto" className="text-sm text-muted-foreground [overflow-wrap:anywhere]">
              {work}
            </p>
          )}
        </div>
        <MoreMenu
          size="md"
          label={t("contacts.person.more", { name: contact.name })}
          className={cn("self-start", touchIcon)}
          items={[
            { id: "edit", label: t("contacts.person.edit"), icon: <Pencil aria-hidden />, onSelect: onEdit },
            ...(missing
              ? [
                  {
                    id: "push",
                    label: t("contacts.person.push"),
                    icon: <Smartphone aria-hidden />,
                    onSelect: onPush,
                  },
                ]
              : []),
            {
              id: "delete",
              label: t("contacts.person.delete"),
              icon: <Trash aria-hidden />,
              tone: "danger",
              separated: true,
              onSelect: () => setAsking(true),
            },
          ]}
        />
      </header>
      {note && (
        <p role="status" className="text-sm text-muted-foreground">
          {note}
        </p>
      )}
      {twin && (
        <div className="flex min-w-0 flex-wrap items-center gap-3 border-y border-border py-3">
          <p className="min-w-0 flex-1 basis-48 text-sm [overflow-wrap:anywhere]">
            {t("contacts.person.same", { name: twin.name })}
          </p>
          <Soft onClick={onMerge}>{t("inbox.contacts.people.merge")}</Soft>
        </div>
      )}
      <section aria-labelledby={reach} className="min-w-0">
        <div className="flex min-w-0 flex-wrap items-center justify-between gap-2 pb-1.5">
          <h3 id={reach} className="text-sm font-medium">
            {t("contacts.person.reach")}
          </h3>
          {usable.length > 1 && from && contact.phones.length > 0 && (
            <SettingsSelect
              label={t("contacts.person.from")}
              value={from.id}
              onValueChange={setChosen}
              options={usable.map((l) => ({
                value: l.id,
                label: t("contacts.person.fromLine", { line: shortLabel(l) }),
              }))}
              className={touch}
            />
          )}
        </div>
        {contact.phones.length > 0 ? (
          <ul className="divide-y divide-border border-y border-border">
            {contact.phones.map((phone) => (
              <li
                key={`${phone.label ?? ""} ${phone.value}`}
                className="flex min-h-15 min-w-0 flex-wrap items-center gap-x-3 gap-y-1 py-2"
              >
                <div className="grid min-w-0 flex-1 basis-40">
                  <span dir="ltr" className="text-start text-base tabular-nums [overflow-wrap:anywhere]">
                    {phone.value}
                  </span>
                  {phone.label && <Quiet>{labelText(phone.label)}</Quiet>}
                </div>
                <div className="flex items-center gap-1">
                  {calls && callable(phone.value) && (
                    <Soft
                      aria-label={t("contacts.person.callValue", { number: phone.value })}
                      onClick={() => void dial(from.id, phone.value)}
                    >
                      <Phone aria-hidden />
                      {t("contacts.person.call")}
                    </Soft>
                  )}
                  {sms && normalizePeer(phone.value) && (
                    <Soft
                      aria-label={t("contacts.person.messageValue", { number: phone.value })}
                      onClick={() => navigate(messagePath(normalizePeer(phone.value), from.id))}
                    >
                      <MessageSquare aria-hidden />
                      {t("contacts.person.message")}
                    </Soft>
                  )}
                  <Copy value={phone.value} label={t("contacts.person.copy", { value: phone.value })} />
                </div>
              </li>
            ))}
          </ul>
        ) : (
          <Quiet className="border-t border-border pt-3 text-sm">{t("contacts.person.noNumber")}</Quiet>
        )}
        {contact.phones.length > 0 && voice.length === 0 ? (
          <Quiet className="pt-2">{t("callsp.noVoice")}</Quiet>
        ) : from && !sms ? (
          <Quiet className="pt-2">{t("callsp.new.noSms")}</Quiet>
        ) : from && !calls ? (
          <Quiet className="pt-2">{t("callsp.new.noCalls")}</Quiet>
        ) : null}
      </section>
      {contact.phones.length > 0 && <Talks contact={contact} lines={lines} />}
      <dl className="grid min-w-0 gap-3 text-sm empty:hidden">
        {contact.emails.length > 0 && (
          <Row name={t("contacts.person.email")}>
            <ul className="-my-1 grid min-w-0">
              {contact.emails.map((e) => (
                <li key={e.value} className="flex min-w-0 items-center gap-1.5">
                  <span dir="ltr" className="min-w-0 truncate" title={e.value}>
                    {e.value}
                  </span>
                  <Button
                    variant="quiet"
                    aria-label={t("contacts.person.write", { address: e.value })}
                    className={cn("px-2", touchIcon)}
                    onClick={() => window.open(`mailto:${encodeURIComponent(e.value)}`)}
                  >
                    <Mail aria-hidden />
                  </Button>
                  <Copy value={e.value} label={t("contacts.person.copy", { value: e.value })} />
                </li>
              ))}
            </ul>
          </Row>
        )}
        {contact.note && (
          <Row name={t("contacts.person.note")}>
            <p dir="auto" className="whitespace-pre-wrap [overflow-wrap:anywhere]">
              {contact.note}
            </p>
          </Row>
        )}
        {contact.labels.length > 0 && (
          <Row name={t("contacts.person.labels")}>
            <p dir="auto" className="[overflow-wrap:anywhere]">
              {contact.labels.join(", ")}
            </p>
          </Row>
        )}
        {synced.length > 0 && (
          <Row name={kit.devices}>
            {synced.map((d) => d.name).join(", ")}
            <Quiet>{kit.devicesNote}</Quiet>
          </Row>
        )}
      </dl>
      <AlertDialog open={asking} onOpenChange={setAsking}>
        <AlertDialogContent
          {...kitProps.alertDialogContent}
          className={alertTouch}
          title={t("contacts.deleteQuestion", { name: contact.name })}
          description={t("contacts.person.deleteText")}
          confirmLabel={t("common.action.delete")}
          onConfirm={onDelete}
        />
      </AlertDialog>
    </article>
  )
}

import { Bot, Copy, Mail, MessageSquare, Pencil, Phone, Plus, Smartphone, Tablet } from "lucide-react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button, IconButton } from "../button"
import { Tag } from "../tag"
import { ActionTile } from "./action-tile"
import { ContactAvatar } from "./contact-avatar"
import { previewText } from "./comms-format"

export interface ContactPhone {
  label: string
  value: string
}

export interface ContactEmail {
  label?: string
  value: string
}

export interface ContactDevice {
  id: string
  name: string
  kind?: "phone" | "tablet"
  synced: boolean
}

export interface ContactCardLabels {
  call: string
  message: string
  email: string
  edit: string
  noPhone: string
  noEmail: string
  details: string
  devices: string
  devicesNote: string
  note: string
  copy: (value: string) => string
  addToDevice: (device: string) => string
}

export const contactCardLabels: ContactCardLabels = {
  call: "Call",
  message: "Message",
  email: "Email",
  edit: "Edit",
  noPhone: "No phone number",
  noEmail: "No email address",
  details: "Details",
  devices: "On devices",
  devicesNote: "Kept in sync",
  note: "Note",
  copy: (value) => `Copy ${value}`,
  addToDevice: (device) => `Add to ${device}`,
}

export interface ContactCardProps extends Omit<ComponentProps<"article">, "children"> {
  name: string
  seed?: string
  organization?: string
  phones?: readonly ContactPhone[]
  emails?: readonly ContactEmail[]
  devices?: readonly ContactDevice[]
  note?: string
  agentNote?: string
  notice?: ReactNode
  onCall?: (phone: string) => void
  onMessage?: (phone: string) => void
  onEmail?: (email: string) => void
  onEdit?: () => void
  onCopyValue?: (value: string) => void
  onAddToDevice?: (deviceId: string) => void
  maxRows?: number
  labels?: Partial<ContactCardLabels>
}

const noPhones: readonly ContactPhone[] = []
const noEmails: readonly ContactEmail[] = []
const noDevices: readonly ContactDevice[] = []

const icons = {
  phone: <Phone aria-hidden />,
  message: <MessageSquare aria-hidden />,
  mail: <Mail aria-hidden />,
  edit: <Pencil aria-hidden />,
}

function DetailRow({
  label: rawLabel,
  value,
  mono,
  copyLabel,
  onCopyValue,
}: {
  label: string
  value: string
  mono?: boolean
  copyLabel: (value: string) => string
  onCopyValue?: (value: string) => void
}) {
  const label = previewText(rawLabel, 100)
  const shown = previewText(value, 254)
  return (
    <div
      data-slot="contact-card-row"
      className="grid min-h-10.5 min-w-0 grid-cols-[4.5rem_minmax(0,1fr)_auto] items-center gap-2.5 py-1 ps-3 pe-2"
    >
      <dt className="min-w-0 truncate text-xs text-muted-foreground" title={label}>
        {label}
      </dt>
      <dd className="col-span-2 flex min-w-0 items-center gap-2.5">
        <span
          dir={mono ? "ltr" : "auto"}
          title={shown}
          className={cn("min-w-0 flex-1 truncate text-sm", mono && "font-mono text-xs tabular-nums")}
        >
          {shown}
        </span>
        {onCopyValue && (
          <IconButton size="sm" label={copyLabel(shown)} onClick={() => onCopyValue(value)}>
            <Copy aria-hidden />
          </IconButton>
        )}
      </dd>
    </div>
  )
}

function ContactCard({
  name,
  seed,
  organization,
  phones = noPhones,
  emails = noEmails,
  devices = noDevices,
  note,
  agentNote,
  notice,
  onCall,
  onMessage,
  onEmail,
  onEdit,
  onCopyValue,
  onAddToDevice,
  maxRows = 20,
  labels: labelOverrides,
  className,
  ...props
}: ContactCardProps) {
  const labels = { ...contactCardLabels, ...labelOverrides }
  const headingId = useId()
  const devicesId = useId()
  const shownName = previewText(name, 200)
  const rowCap = Math.max(1, Math.floor(maxRows))
  const shownPhones = phones.slice(0, rowCap)
  const shownEmails = emails.slice(0, rowCap)
  const firstPhone = shownPhones[0]?.value
  const firstEmail = shownEmails[0]?.value
  const synced = devices.filter((device) => device.synced).slice(0, 50)
  const unsynced = devices.filter((device) => !device.synced).slice(0, 50)
  const shownNote = note ? previewText(note, 1000) : ""
  const addable = onAddToDevice ? unsynced : []
  return (
    <article
      data-slot="contact-card"
      aria-labelledby={headingId}
      className={cn("mx-auto grid w-full max-w-140 min-w-0 content-start gap-4 px-5.5 pt-4.5 pb-8", className)}
      {...props}
    >
      {notice}
      <header className="grid min-w-0 justify-items-center gap-1 text-center">
        <ContactAvatar name={shownName} seed={seed} size="xl" />
        <h2
          id={headingId}
          dir="auto"
          title={shownName}
          className="mt-1.5 max-w-full min-w-0 truncate text-xl leading-tight font-semibold tracking-tight"
        >
          {shownName}
        </h2>
        {organization && (
          <p dir="auto" className="max-w-full min-w-0 truncate text-sm text-muted-foreground">
            {previewText(organization, 200)}
          </p>
        )}
      </header>
      <div className="flex min-w-0 flex-wrap justify-center gap-2.5">
        <ActionTile
          data-slot="contact-card-action"
          icon={icons.phone}
          label={labels.call}
          disabledReason={firstPhone ? undefined : labels.noPhone}
          disabled={!onCall || !firstPhone}
          onClick={onCall && firstPhone ? () => onCall(firstPhone) : undefined}
        />
        <ActionTile
          data-slot="contact-card-action"
          icon={icons.message}
          label={labels.message}
          disabledReason={firstPhone ? undefined : labels.noPhone}
          disabled={!onMessage || !firstPhone}
          onClick={onMessage && firstPhone ? () => onMessage(firstPhone) : undefined}
        />
        <ActionTile
          data-slot="contact-card-action"
          icon={icons.mail}
          label={labels.email}
          disabledReason={firstEmail ? undefined : labels.noEmail}
          disabled={!onEmail || !firstEmail}
          onClick={onEmail && firstEmail ? () => onEmail(firstEmail) : undefined}
        />
        <ActionTile
          data-slot="contact-card-action"
          icon={icons.edit}
          label={labels.edit}
          disabled={!onEdit}
          onClick={onEdit}
        />
      </div>
      {(shownPhones.length > 0 || shownEmails.length > 0 || shownNote) && (
        <dl
          data-slot="contact-card-details"
          aria-label={labels.details}
          className="grid min-w-0 divide-y divide-border rounded-lg-plus border border-border bg-surface"
        >
          {shownPhones.map((phone) => (
            <DetailRow
              key={`phone-${phone.label}-${phone.value}`}
              label={phone.label}
              value={phone.value}
              mono
              copyLabel={labels.copy}
              onCopyValue={onCopyValue}
            />
          ))}
          {shownEmails.map((email) => (
            <DetailRow
              key={`email-${email.value}`}
              label={email.label ?? labels.email}
              value={email.value}
              copyLabel={labels.copy}
              onCopyValue={onCopyValue}
            />
          ))}
          {shownNote && (
            <div
              data-slot="contact-card-row"
              className="grid min-h-10.5 min-w-0 grid-cols-[4.5rem_minmax(0,1fr)] items-start gap-2.5 py-2.5 ps-3 pe-2"
            >
              <dt className="min-w-0 truncate text-xs text-muted-foreground">{labels.note}</dt>
              <dd dir="auto" className="min-w-0 text-sm whitespace-pre-wrap [overflow-wrap:anywhere]">
                {shownNote}
              </dd>
            </div>
          )}
        </dl>
      )}
      {(synced.length > 0 || addable.length > 0) && (
        <section aria-labelledby={devicesId} className="grid min-w-0 gap-1.5">
          <div className="flex min-w-0 items-baseline gap-2 px-1">
            <h3 id={devicesId} className="min-w-0 truncate text-2xs font-semibold text-muted-foreground">
              {labels.devices}
            </h3>
            {labels.devicesNote && (
              <span className="ms-auto min-w-0 truncate text-2xs text-muted-foreground">{labels.devicesNote}</span>
            )}
          </div>
          <ul className="flex min-w-0 flex-wrap gap-1.5">
            {synced.map((device) => (
              <li key={device.id} data-slot="contact-card-device" data-synced="" className="min-w-0 max-w-full">
                <Tag className="min-h-6 px-2">
                  {device.kind === "tablet" ? <Tablet aria-hidden /> : <Smartphone aria-hidden />}
                  <span dir="auto" className="min-w-0 truncate" title={previewText(device.name, 100)}>
                    {previewText(device.name, 100)}
                  </span>
                </Tag>
              </li>
            ))}
            {onAddToDevice &&
              addable.map((device) => (
                <li key={device.id} data-slot="contact-card-device" className="min-w-0 max-w-full">
                  <Button
                    size="sm"
                    variant="quiet"
                    aria-label={labels.addToDevice(previewText(device.name, 100))}
                    onClick={() => onAddToDevice(device.id)}
                    className="min-h-6 gap-1 rounded-sm text-2xs inset-ring inset-ring-border [&_svg]:size-3"
                  >
                    <Plus aria-hidden />
                    <span dir="auto" className="min-w-0 truncate">
                      {previewText(device.name, 100)}
                    </span>
                  </Button>
                </li>
              ))}
          </ul>
        </section>
      )}
      {agentNote && (
        <p
          data-slot="contact-card-agent"
          dir="auto"
          className="flex min-w-0 items-start gap-2 rounded-lg bg-ok-soft px-3 py-2.5 text-xs leading-normal text-ok [overflow-wrap:anywhere] [&_svg]:mt-px [&_svg]:size-3.5 [&_svg]:shrink-0"
        >
          <Bot aria-hidden />
          <span className="min-w-0">{previewText(agentNote, 500)}</span>
        </p>
      )}
    </article>
  )
}

export { ContactCard }

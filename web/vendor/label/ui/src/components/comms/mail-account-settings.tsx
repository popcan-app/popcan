import { Plus, Trash2 } from "lucide-react"
import { useId, useRef, useState, type FormEvent, type ReactNode } from "react"
import { Button, IconButton } from "../button"
import { Input } from "../input"
import { SettingsGroup, SettingsRow, type SettingsGroupProps } from "../settings/settings-layout"
import { Textarea } from "../textarea"
import { checkAliasDraft, type AliasDraftError } from "./cards-format"
import { isAddress } from "./comms-format"

export interface MailAccountSettingsValue {
  displayName: string
  signature: string
  aliases: readonly string[]
}

export interface MailAccountSettingsLabels {
  address: string
  displayName: string
  displayNameDescription: string
  signature: string
  signatureDescription: string
  signatureCount: (used: number, max: number) => string
  aliases: string
  aliasesDescription: string
  newAlias: string
  addAlias: string
  removeAlias: (alias: string) => string
  noAliases: string
  moreAliases: (count: number) => string
  errors: Record<AliasDraftError, string>
}

export const defaultMailAccountSettingsLabels: MailAccountSettingsLabels = {
  address: "Address",
  displayName: "Name on sent mail",
  displayNameDescription: "What people see next to your address",
  signature: "Signature",
  signatureDescription: "Plain text, added under every message you write",
  signatureCount: (used, max) => `${used} of ${max}`,
  aliases: "Send as",
  aliasesDescription: "Other addresses this mailbox may send from",
  newAlias: "New address",
  addAlias: "Add",
  removeAlias: (alias) => `Remove ${alias}`,
  noAliases: "Only the main address",
  moreAliases: (count) => (count === 1 ? "1 more address not shown" : `${count} more addresses not shown`),
  errors: {
    empty: "Enter an address",
    invalid: "This is not an email address",
    duplicate: "This address is already listed",
    limit: "No more addresses fit",
  },
}

export interface MailAccountSettingsProps extends Omit<SettingsGroupProps, "children" | "onChange"> {
  address: string
  value: MailAccountSettingsValue
  onChange: (value: MailAccountSettingsValue) => void
  signatureMaxLength?: number
  aliasLimit?: number
  disabled?: boolean
  children?: ReactNode
  labels?: Partial<MailAccountSettingsLabels>
}

function MailAccountSettings({
  address,
  value,
  onChange,
  signatureMaxLength = 1000,
  aliasLimit = 20,
  disabled = false,
  children,
  labels: labelOverrides,
  ...props
}: MailAccountSettingsProps) {
  const labels = { ...defaultMailAccountSettingsLabels, ...labelOverrides }
  const [draft, setDraft] = useState("")
  const [problem, setProblem] = useState<AliasDraftError | null>(null)
  const errorId = useId()
  const countId = useId()
  const draftRef = useRef<HTMLInputElement>(null)
  const shownAliases = value.aliases.slice(0, Math.max(0, aliasLimit))
  const hiddenAliases = value.aliases.length - shownAliases.length

  const removeAlias = (alias: string, button: HTMLButtonElement) => {
    const item = button.closest("li")
    const neighbour = item?.nextElementSibling ?? item?.previousElementSibling
    const next = neighbour?.querySelector<HTMLButtonElement>("button:not(:disabled)")
    if (next) next.focus()
    else draftRef.current?.focus()
    onChange({ ...value, aliases: value.aliases.filter((a) => a !== alias) })
  }

  const addAlias = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const check = checkAliasDraft(draft, [address, ...value.aliases], aliasLimit + 1, isAddress)
    if (!check.ok) {
      setProblem(check.code)
      return
    }
    onChange({ ...value, aliases: [...value.aliases, check.value] })
    setDraft("")
    setProblem(null)
  }

  return (
    <SettingsGroup data-slot="mail-account-settings" {...props}>
      <SettingsRow label={labels.address}>
        <span dir="ltr" className="min-w-0 truncate font-mono text-sm" title={address}>
          {address}
        </span>
      </SettingsRow>
      <SettingsRow label={labels.displayName} description={labels.displayNameDescription}>
        <Input
          aria-label={labels.displayName}
          value={value.displayName}
          maxLength={120}
          disabled={disabled}
          dir="auto"
          onChange={(event) => onChange({ ...value, displayName: event.currentTarget.value })}
          className="w-56 max-w-full"
        />
      </SettingsRow>
      <div data-slot="mail-account-signature" className="grid min-w-0 gap-1.5 px-3 py-2.5">
        <div className="grid min-w-0 gap-px leading-snug">
          <span className="text-sm font-medium">{labels.signature}</span>
          <span className="text-xs text-muted-foreground">{labels.signatureDescription}</span>
        </div>
        <Textarea
          aria-label={labels.signature}
          aria-describedby={countId}
          value={value.signature}
          maxLength={signatureMaxLength}
          disabled={disabled}
          dir="auto"
          rows={4}
          onChange={(event) => onChange({ ...value, signature: event.currentTarget.value })}
        />
        <span id={countId} className="justify-self-end text-2xs text-muted-foreground tabular-nums">
          {labels.signatureCount(value.signature.length, signatureMaxLength)}
        </span>
      </div>
      <div data-slot="mail-account-aliases" className="grid min-w-0 gap-1.5 px-3 py-2.5">
        <div className="grid min-w-0 gap-px leading-snug">
          <span className="text-sm font-medium">{labels.aliases}</span>
          <span className="text-xs text-muted-foreground">{labels.aliasesDescription}</span>
        </div>
        {value.aliases.length === 0 ? (
          <p className="text-xs text-muted-foreground">{labels.noAliases}</p>
        ) : (
          <ul aria-label={labels.aliases} className="grid min-w-0 gap-0.5">
            {shownAliases.map((alias) => (
              <li key={alias} className="flex min-h-8 min-w-0 items-center gap-2">
                <span className="min-w-0 flex-1 truncate font-mono text-xs" dir="ltr" title={alias}>
                  {alias}
                </span>
                <IconButton
                  size="sm"
                  variant="danger-ghost"
                  label={labels.removeAlias(alias)}
                  disabled={disabled}
                  onClick={(event) => removeAlias(alias, event.currentTarget)}
                >
                  <Trash2 aria-hidden />
                </IconButton>
              </li>
            ))}
          </ul>
        )}
        {hiddenAliases > 0 && (
          <p data-slot="mail-account-aliases-more" className="text-xs text-muted-foreground tabular-nums">
            {labels.moreAliases(hiddenAliases)}
          </p>
        )}
        <form noValidate onSubmit={addAlias} className="flex min-w-0 flex-wrap items-start gap-2">
          <Input
            ref={draftRef}
            aria-label={labels.newAlias}
            aria-invalid={problem ? true : undefined}
            aria-describedby={problem ? errorId : undefined}
            placeholder={labels.newAlias}
            value={draft}
            maxLength={254}
            disabled={disabled}
            autoComplete="off"
            spellCheck={false}
            dir="ltr"
            onChange={(event) => {
              setDraft(event.currentTarget.value)
              if (problem) setProblem(null)
            }}
            className="min-w-0 flex-1 basis-48 font-mono"
          />
          <Button type="submit" size="md" disabled={disabled}>
            <Plus aria-hidden />
            {labels.addAlias}
          </Button>
          {problem && (
            <p id={errorId} role="alert" className="min-w-0 basis-full text-xs text-danger">
              {labels.errors[problem]}
            </p>
          )}
        </form>
      </div>
      {children}
    </SettingsGroup>
  )
}

export { MailAccountSettings }

import { Globe, Plus, X } from "lucide-react"
import { useId, useState, type ComponentProps, type FormEvent } from "react"
import { cn } from "../../lib/utils"
import { Button, IconButton } from "../button"
import { Input } from "../input"
import { checkNewHost, MAX_HOST_LENGTH, type HostErrorCode } from "./host"

export interface HostListLabels {
  input: string
  placeholder: string
  add: string
  remove: (host: string) => string
  empty: string
  count: (count: number, max: number) => string
  errorText: Record<HostErrorCode, string>
}

export const hostListLabels: HostListLabels = {
  input: "Host",
  placeholder: "example.com",
  add: "Add",
  remove: (host) => `Remove ${host}`,
  empty: "No hosts allowed yet.",
  count: (count, max) => `${count} of ${max}`,
  errorText: {
    empty: "Enter a host name.",
    tooLong: `Use at most ${MAX_HOST_LENGTH} characters.`,
    scheme: "Leave out the scheme: enter example.com, not https://example.com.",
    path: "Enter only the host name, without a path, query or fragment.",
    port: "Leave out the port.",
    userinfo: "Leave out the user name.",
    characters: "Use only letters, digits, hyphens and dots. Write international names in their xn-- form.",
    label: "Each part between dots needs 1 to 63 characters and cannot start or end with a hyphen.",
    ip: "Enter a host name, not an IP address.",
    duplicate: "This host is already on the list.",
    limit: "The list is full. Remove a host first.",
  },
}

export interface HostListProps extends Omit<ComponentProps<"div">, "children"> {
  label: string
  hosts: readonly string[]
  onAdd?: (host: string) => void
  onRemove?: (host: string) => void
  maxHosts?: number
  disabled?: boolean
  labels?: Partial<HostListLabels>
  errorText?: Partial<Record<HostErrorCode, string>>
}

const hostIcon = <Globe aria-hidden />

function HostList({
  label,
  hosts,
  onAdd,
  onRemove,
  maxHosts = 50,
  disabled = false,
  labels,
  errorText,
  className,
  ...props
}: HostListProps) {
  const text = { ...hostListLabels, ...labels }
  const messages = { ...hostListLabels.errorText, ...labels?.errorText, ...errorText }
  const [draft, setDraft] = useState("")
  const [error, setError] = useState<HostErrorCode | null>(null)
  const base = useId()
  const labelId = `${base}-label`
  const inputId = `${base}-input`
  const errorId = `${base}-error`
  const countId = `${base}-count`
  const cap = Number.isFinite(maxHosts) && maxHosts >= 1 ? Math.floor(maxHosts) : 50
  const shown = hosts.slice(0, cap)
  const full = hosts.length >= cap

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const result = checkNewHost(draft, hosts, cap)
    if (!result.ok) {
      setError(result.code)
      return
    }
    setError(null)
    setDraft("")
    onAdd?.(result.host)
  }

  return (
    <div
      data-slot="host-list"
      role="group"
      aria-labelledby={labelId}
      className={cn("grid min-w-0 gap-2", className)}
      {...props}
    >
      <div className="flex min-w-0 items-baseline justify-between gap-2">
        <span id={labelId} className="min-w-0 text-sm font-medium [overflow-wrap:anywhere]">
          {label}
        </span>
        <span id={countId} className="shrink-0 text-xs text-muted-foreground tabular-nums">
          {text.count(hosts.length, cap)}
        </span>
      </div>
      {onAdd && (
        <form data-slot="host-list-form" noValidate onSubmit={submit} className="grid min-w-0 gap-1">
          <div className="flex min-w-0 items-center gap-1.5">
            <label htmlFor={inputId} className="sr-only">
              {text.input}
            </label>
            <Input
              id={inputId}
              value={draft}
              placeholder={text.placeholder}
              disabled={disabled || full}
              spellCheck={false}
              autoComplete="off"
              autoCapitalize="off"
              inputMode="url"
              dir="ltr"
              maxLength={300}
              start={hostIcon}
              aria-invalid={error !== null || undefined}
              aria-describedby={error !== null ? errorId : countId}
              onChange={(event) => {
                setDraft(event.target.value)
                if (error !== null) setError(null)
              }}
              className="flex-1 font-mono"
            />
            <Button type="submit" disabled={disabled || full}>
              <Plus aria-hidden />
              <span className="truncate">{text.add}</span>
            </Button>
          </div>
          <div aria-live="polite">
            {(error !== null || full) && (
              <p
                id={errorId}
                data-slot="host-list-error"
                className="min-w-0 text-xs text-danger [overflow-wrap:anywhere]"
              >
                {messages[error ?? "limit"]}
              </p>
            )}
          </div>
        </form>
      )}
      {shown.length === 0 ? (
        <p data-slot="host-list-empty" className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]">
          {text.empty}
        </p>
      ) : (
        <ul
          data-slot="host-list-items"
          className="grid min-w-0 divide-y divide-border rounded-lg border border-border bg-surface"
        >
          {shown.map((host) => (
            <li key={host} data-slot="host-list-item" className="flex min-h-8 min-w-0 items-center gap-2 ps-3 pe-1">
              <span className="min-w-0 flex-1 truncate font-mono text-xs" title={host} dir="ltr">
                {host}
              </span>
              {onRemove && (
                <IconButton size="sm" label={text.remove(host)} disabled={disabled} onClick={() => onRemove(host)}>
                  <X aria-hidden />
                </IconButton>
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

export { HostList }

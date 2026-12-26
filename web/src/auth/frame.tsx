import { PopcanLogo } from "@popcan/brand"
import { Button, cn, CopyField, Field, IconButton, Input, SplitFrame, type ButtonProps } from "@popcan/ui"
import { CircleAlert, Eye, EyeOff } from "lucide-react"
import { Children, useEffect, useRef, useState, type ReactNode, type SubmitEvent } from "react"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { useCopied } from "../lib/clipboard"
import { ArtStage, type Art } from "./art"

export const RECOVER_COMMAND = "podman exec popcan popcan recover-link"
export const SETUP_COMMAND = "podman exec popcan popcan setup-link"
export const LOG_COMMAND = "podman logs --tail 50 popcan"
const MAC_COMMAND = "limactl shell popcan sudo -i"

export interface EntryProps {
  step: string
  art: Art
  count?: number
  off?: boolean
  title: string
  text?: ReactNode
  /** Said under the text, that what was open is still there. */
  kept?: boolean
  /** The line at the bottom; the address of this Popcan when not given. */
  foot?: string
  children?: ReactNode
}

/** One question of the sign-in with its picture. A field marked data-first gets the focus, else the title does. */
export function Entry({ step, art, count, off, title, text, kept, foot, children }: EntryProps) {
  const root = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (step) root.current?.querySelector<HTMLElement>("[data-first] input")?.focus({ preventScroll: true })
  }, [step])
  return (
    <div ref={root}>
      <SplitFrame
        {...kitProps.splitFrame}
        step={step}
        width="sm"
        brand={<PopcanLogo size={24} decorative />}
        title={title}
        description={
          text || kept ? (
            <div className="grid gap-2">
              {text ? <p>{text}</p> : null}
              {kept ? <p className="text-foreground">{t("auth.ended.kept")}</p> : null}
            </div>
          ) : undefined
        }
        stage={<ArtStage art={art} count={count} off={off} />}
        footer={
          <p className="w-full truncate text-sm text-muted-foreground">
            <bdi>{foot ?? (typeof window === "undefined" ? "" : window.location.host)}</bdi>
          </p>
        }
      >
        {children}
      </SplitFrame>
    </div>
  )
}

export function Big({ className, variant = "primary", ...props }: ButtonProps) {
  return (
    <Button
      variant={variant}
      className={cn("min-h-12 w-full rounded-xl px-5 text-base [&_svg]:size-4.5", className)}
      {...props}
    />
  )
}

export function Side({ className, variant = "ghost", ...props }: ButtonProps) {
  return <Big variant={variant} className={cn("min-h-11", className)} {...props} />
}

export const Actions = ({ children }: { children: ReactNode }) => <div className="grid min-w-0 gap-1.5">{children}</div>

export const bigField =
  "gap-y-2 [&_[data-slot=field-label]]:text-sm [&_[data-slot=field-label]]:font-medium [&_[data-slot=field-label]]:text-foreground [&_[data-slot=field-description]]:text-sm [&_[data-slot=field-error]]:text-sm"
export const bigInput = "min-h-12 rounded-xl text-base [&_input]:px-3.5"

export function Secret({
  label,
  value,
  onChange,
  error,
  hint,
  autoComplete,
  first,
}: {
  label: string
  value: string
  onChange: (value: string) => void
  error?: string
  hint?: string
  autoComplete: "current-password" | "new-password"
  first?: boolean
}) {
  const [shown, setShown] = useState(false)
  return (
    <Field label={label} description={hint} error={error} className={bigField} data-first={first || undefined}>
      <Input
        name="password"
        type={shown ? "text" : "password"}
        autoComplete={autoComplete}
        maxLength={1024}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        className={bigInput}
        end={
          <IconButton
            label={t(shown ? "auth.field.hide" : "auth.field.show")}
            onClick={() => setShown(!shown)}
            className="size-11 rounded-lg"
          >
            {shown ? <EyeOff aria-hidden /> : <Eye aria-hidden />}
          </IconButton>
        }
      />
    </Field>
  )
}

export function Problem({ children, calm = false }: { children?: string; calm?: boolean }) {
  return (
    <div role={calm ? "status" : "alert"} className="min-w-0 empty:hidden">
      {children ? (
        <p className={cn("flex items-start gap-2 text-pretty", calm ? "text-base" : "text-sm text-danger")}>
          {calm ? null : <CircleAlert aria-hidden className="mt-0.5 size-4 shrink-0" />}
          <span className="min-w-0 [overflow-wrap:anywhere]">{children}</span>
        </p>
      ) : null}
    </div>
  )
}

export function Command({ children }: { children: string }) {
  const { copied, onCopy } = useCopied()
  return (
    <CopyField
      {...kitProps.copyField}
      wrap
      value={children}
      label={children}
      copyLabel={t("auth.action.copyCommand")}
      copied={copied === children}
      onCopy={onCopy}
    />
  )
}

const onThisMac = () =>
  typeof window !== "undefined" &&
  ["localhost", "127.0.0.1"].includes(window.location.hostname) &&
  navigator.userAgent.includes("Macintosh")

/** A command for the machine Popcan runs on, with the way into that machine when it may be one on this Mac. */
export function ServerCommand({ children }: { children: string }) {
  if (!onThisMac()) return <Command>{children}</Command>
  return (
    <div className="grid min-w-0 gap-2.5">
      <p className="text-base text-pretty text-muted-foreground">{t("auth.console.mac")}</p>
      <Command>{MAC_COMMAND}</Command>
      <Command>{children}</Command>
    </div>
  )
}

/** The last step of a new link, whose address the server may know only as localhost. */
export const openLink = (say: string): ReactNode => (
  <>
    <span>{say}</span>
    <span className="text-sm text-muted-foreground">{t("auth.console.local")}</span>
  </>
)

export function Steps({ items }: { items: readonly ReactNode[] }) {
  return (
    <ol className="grid min-w-0 gap-5">
      {Children.map(items, (item, i) => (
        <li className="flex min-w-0 gap-4">
          <span aria-hidden className="w-3 shrink-0 text-base text-muted-foreground tabular-nums">
            {i + 1}
          </span>
          <div className="grid min-w-0 flex-1 gap-2.5 text-base text-pretty [overflow-wrap:anywhere]">{item}</div>
        </li>
      ))}
    </ol>
  )
}

export function Form({ onSubmit, children }: { onSubmit: () => void; children: ReactNode }) {
  return (
    <form
      noValidate
      className="grid min-w-0 gap-5"
      onSubmit={(e: SubmitEvent<HTMLFormElement>) => {
        e.preventDefault()
        onSubmit()
      }}
    >
      {children}
    </form>
  )
}

import {
  AlertDialog,
  AlertDialogContent,
  Button,
  cn,
  Dialog,
  DialogContent,
  SettingsGroup,
  SettingsRow,
  SettingsSelect,
  Switch,
  type ButtonProps,
  type SettingsGroupProps,
  type SettingsSelectProps,
} from "@popcan/ui"
import { ChevronRight } from "lucide-react"
import type { MouseEvent, ReactNode } from "react"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { followLink } from "../../lib/router"
import type { Settings } from "../../lib/settings"
import { useNarrow } from "../../lib/use-narrow"
import { placeOf, settingsPath, type SettingsPageId } from "./map"

/** A titled part of a page of Settings: lines between its rows and no box. */
export function Group(props: SettingsGroupProps) {
  return <SettingsGroup look="plain" {...props} />
}

/** One row. On a narrow screen its value stands under the name, so that the control keeps its place. */
export function Row({
  label,
  hint,
  value,
  children,
}: {
  label: ReactNode
  hint?: ReactNode
  value?: ReactNode
  children?: ReactNode
}) {
  const shown = value !== undefined && value !== ""
  const under = useNarrow() && shown && Boolean(children)
  return (
    <SettingsRow
      label={label}
      description={
        under ? (
          <>
            <span className="block text-foreground">{value}</span>
            {hint}
          </>
        ) : (
          hint
        )
      }
      className="min-h-13 gap-x-6 px-0 py-2.5 max-md:gap-x-4 max-md:[&>div:first-child]:basis-32"
    >
      {(shown && !under) || children ? (
        <>
          {shown && !under && (
            <span className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]">{value}</span>
          )}
          {children}
        </>
      ) : null}
    </SettingsRow>
  )
}

/** What a list says when there is nothing in it. */
export function NoRows({ children }: { children: ReactNode }) {
  return <Row label={<span className="font-normal text-muted-foreground">{children}</span>} />
}

export function Act({ className, variant = "ghost", ...props }: ButtonProps) {
  const calm = variant === "danger-ghost"
  return (
    <Button
      variant={calm ? "quiet" : variant}
      className={cn(
        "max-md:min-h-11",
        variant === "ghost" && "bg-hover",
        calm
          ? "px-0 not-disabled:not-aria-disabled:hover:bg-transparent not-disabled:not-aria-disabled:hover:text-danger max-md:min-w-11"
          : "max-md:px-4",
        className,
      )}
      {...props}
    />
  )
}

export function Choose({ className, ...props }: SettingsSelectProps) {
  return (
    <SettingsSelect
      className={cn(
        "-me-2 border-transparent bg-transparent text-muted-foreground shadow-none inset-ring-0 hover:bg-hover hover:text-foreground max-md:min-h-11",
        className,
      )}
      {...props}
    />
  )
}

/** A choice as a field of a form. */
export function ChooseField(props: SettingsSelectProps) {
  return <Choose {...props} className="ms-0 me-0 w-full max-w-none bg-hover text-foreground" />
}

export function Pick({
  label,
  hint,
  ...props
}: { label: string; hint?: ReactNode } & Omit<SettingsSelectProps, "label" | "className">) {
  return (
    <Row label={label} hint={hint}>
      <Choose label={label} {...props} />
    </Row>
  )
}

export function Flip({
  label,
  hint,
  name,
  checked,
  disabled,
  onChange,
}: {
  label: ReactNode
  hint?: ReactNode
  /** What a screen reader says, when the label is not plain text. */
  name?: string
  checked: boolean
  disabled?: boolean
  onChange: (on: boolean) => void
}) {
  return (
    <Row label={label} hint={hint}>
      <Switch
        aria-label={name ?? (typeof label === "string" ? label : undefined)}
        checked={checked}
        disabled={disabled}
        onCheckedChange={onChange}
        className="max-md:before:-inset-3.5"
      />
    </Row>
  )
}

interface Bound {
  s: Settings
  k: string
  label: string
  hint?: ReactNode
  /** After the server has taken the new value. */
  saved?: () => void
}

const save = ({ s, k, saved }: Bound, value: string) => void attempt(() => s.put(k, value).then(saved))

const YES_NO = ["true", "false"] as const

export function SettingFlip({
  values: [on, off] = YES_NO,
  ...props
}: Bound & { values?: readonly [on: string, off: string] }) {
  const { s, k, label, hint } = props
  return (
    <Flip
      label={label}
      hint={hint}
      checked={s.get(k) === on}
      disabled={!s.ready}
      onChange={(next) => save(props, next ? on : off)}
    />
  )
}

export function SettingPick({ options, ...props }: Bound & { options: readonly (readonly [string, string])[] }) {
  const { s, k, label, hint } = props
  const value = s.get(k)
  const all = !value || options.some(([v]) => v === value) ? options : [[value, value] as const, ...options]
  return (
    <Pick
      label={label}
      hint={hint}
      value={value}
      disabled={!s.ready}
      onValueChange={(v) => save(props, v)}
      options={all.map(([v, text]) => ({ value: v, label: text }))}
    />
  )
}

/** A row that opens something: a page with `href`, else what `onOpen` does. */
export function OpenRow({
  label,
  hint,
  value,
  href,
  onOpen,
}: {
  label: ReactNode
  hint?: ReactNode
  value?: ReactNode
  href?: string
  onOpen?: () => void
}) {
  const props = {
    "data-slot": "link-row",
    className:
      "group flex min-h-13 w-full min-w-0 items-center gap-3 py-2.5 text-start focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring",
    children: (
      <>
        <span className="grid min-w-0 flex-1 gap-px leading-snug">
          <span dir="auto" className="text-sm font-medium [overflow-wrap:anywhere]">
            {label}
          </span>
          {hint && <span className="text-xs text-muted-foreground [overflow-wrap:anywhere]">{hint}</span>}
        </span>
        {value && (
          <span className="max-w-[45%] min-w-0 shrink-0 text-end text-sm text-muted-foreground [overflow-wrap:anywhere]">
            {value}
          </span>
        )}
        <ChevronRight
          aria-hidden
          className="size-4 shrink-0 text-muted-foreground transition-transform group-hover:translate-x-0.5 motion-reduce:transition-none rtl:-scale-x-100"
        />
      </>
    ),
  }
  if (href === undefined) return <button type="button" onClick={onOpen} {...props} />
  return <a href={href} onClick={(e: MouseEvent<HTMLAnchorElement>) => followLink(e)} {...props} />
}

/** The row that opens a page of Settings, with its own name. */
export function PageRow({
  page,
  label,
  hint,
  value,
}: {
  page: SettingsPageId
  label?: string
  hint?: ReactNode
  value?: ReactNode
}) {
  const place = placeOf(page)
  return (
    <OpenRow label={label ?? t(place.label)} hint={hint ?? t(place.about)} value={value} href={settingsPath(page)} />
  )
}

export const Quiet = ({ children }: { children: ReactNode }) => (
  <p className="max-w-[68ch] text-sm text-pretty text-muted-foreground">{children}</p>
)

export function Dlg({
  open = true,
  onClose,
  title,
  description,
  footer,
  sticky,
  children,
}: {
  open?: boolean
  onClose: () => void
  title: string
  description?: ReactNode
  /** Without it there is a cross to close with. */
  footer?: ReactNode
  /** A press beside the dialog does not close it, as when it shows something only once. */
  sticky?: boolean
  children?: ReactNode
}) {
  return (
    <Dialog open={open} onOpenChange={(next) => !next && onClose()}>
      {open && (
        <DialogContent
          {...kitProps.dialogContent}
          title={title}
          description={description}
          showClose={!footer}
          footer={footer}
          onInteractOutside={sticky ? (e) => e.preventDefault() : undefined}
          className="max-md:[&_[data-slot=dialog-footer]>button]:min-h-11 max-md:[&_[data-slot=input]]:min-h-11"
        >
          {children && <div className="grid min-w-0 gap-4 py-2">{children}</div>}
        </DialogContent>
      )}
    </Dialog>
  )
}

/** Cancel and the one thing a dialog does. With `form` the button sends that form. */
export function DlgActions({
  onCancel,
  start,
  label,
  form,
  busy,
  disabled,
  danger,
  onDo,
}: {
  onCancel: () => void
  start?: ReactNode
  label: string
  form?: string
  busy?: boolean
  disabled?: boolean
  danger?: boolean
  onDo?: () => void
}) {
  return (
    <>
      {start}
      <Button onClick={onCancel}>{t("common.action.cancel")}</Button>
      <Button
        variant={danger ? "danger" : "neutral"}
        type={form ? "submit" : "button"}
        form={form}
        loading={busy}
        disabled={disabled}
        onClick={onDo}
      >
        {label}
      </Button>
    </>
  )
}

/** The question before something that cannot be taken back. */
export function Ask({
  open,
  onClose,
  title,
  description,
  confirm,
  cancel,
  tone,
  onConfirm,
}: {
  open: boolean
  onClose: () => void
  title: string
  description: ReactNode
  confirm: string
  cancel?: string
  tone?: "danger" | "primary"
  onConfirm: () => void
}) {
  return (
    <AlertDialog open={open} onOpenChange={(next) => !next && onClose()}>
      {open && (
        <AlertDialogContent
          {...kitProps.alertDialogContent}
          className="max-md:[&_button]:min-h-11"
          tone={tone}
          title={title}
          description={description}
          confirmLabel={confirm}
          {...(cancel && { cancelLabel: cancel })}
          onConfirm={onConfirm}
        />
      )}
    </AlertDialog>
  )
}

export const dayOptions = (list: readonly (number | string)[]) =>
  list.map(
    (d) =>
      [
        String(d),
        Number(d) === 365 ? t("settings.option.year", { count: 1 }) : t("settings.option.days", { count: Number(d) }),
      ] as const,
  )

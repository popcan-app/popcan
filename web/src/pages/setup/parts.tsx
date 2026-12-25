import { cn, Switch, TextButton } from "@popcan/ui"
import { Check } from "lucide-react"
import { useId, type ReactNode } from "react"

export const wide = "min-h-12 rounded-2xl px-6 text-md"
export const field =
  "gap-y-2 [&_[data-slot=field-label]]:text-base [&_[data-slot=field-label]]:font-medium [&_[data-slot=field-label]]:text-foreground [&_[data-slot=field-description]]:text-base [&_[data-slot=field-error]]:text-base"
export const input = "min-h-12 rounded-xl [&_input]:min-h-12 [&_input]:px-3.5 [&_input]:text-md"

export function Group({
  label,
  hide,
  columns,
  children,
}: {
  label: string
  hide?: boolean
  columns?: boolean
  children: ReactNode
}) {
  return (
    <fieldset className="min-w-0">
      <legend className={hide ? "sr-only" : "mb-2.5 text-base font-medium"}>{label}</legend>
      <div className={cn("grid gap-2", columns && "sm:grid-cols-2")}>{children}</div>
    </fieldset>
  )
}

/** A big answer that is a real radio button or checkbox, with what it means under its name. */
export function Answer({
  id,
  type,
  name,
  title,
  children,
  checked,
  onChange,
  invalid,
}: {
  id?: string
  type: "radio" | "checkbox"
  name: string
  title: string
  children?: ReactNode
  checked: boolean
  onChange: (on: boolean) => void
  /** The id of the line that says what is wrong */
  invalid?: string
}) {
  const text = useId()
  return (
    <label
      className={cn(
        "relative flex min-h-14 min-w-0 cursor-pointer items-center gap-4 rounded-2xl px-4 py-2.5 inset-ring transition-[background-color,box-shadow] duration-150",
        "hover:bg-hover has-focus-visible:outline-2 has-focus-visible:outline-offset-2 has-focus-visible:outline-ring",
        checked
          ? "bg-primary-soft inset-ring-2 inset-ring-primary hover:bg-primary-soft"
          : invalid
            ? "inset-ring-danger"
            : "inset-ring-border",
      )}
    >
      <span className="grid min-w-0 flex-1 gap-0.5">
        <span className="text-title leading-snug font-medium [overflow-wrap:anywhere]">{title}</span>
        {children ? (
          <span id={text} className="text-base leading-snug text-pretty text-muted-foreground">
            {children}
          </span>
        ) : null}
      </span>
      <input
        id={id}
        type={type}
        name={name}
        checked={checked}
        aria-label={title}
        aria-invalid={invalid ? true : undefined}
        aria-describedby={[children ? text : "", invalid].filter(Boolean).join(" ") || undefined}
        onChange={(event) => onChange(event.target.checked)}
        className="peer sr-only"
      />
      <span
        aria-hidden
        className={cn(
          "group/mark grid size-6 shrink-0 place-items-center border border-control text-primary-foreground transition-colors peer-checked:border-primary peer-checked:bg-primary",
          type === "radio" ? "rounded-full" : "rounded-md",
        )}
      >
        <Check
          className={cn("size-4 transition-transform motion-reduce:transition-none", checked ? "scale-100" : "scale-0")}
          strokeWidth={3}
        />
      </span>
    </label>
  )
}

export const Rows = ({ children }: { children: ReactNode }) => (
  <div className="grid divide-y divide-border border-y border-border">{children}</div>
)

export function SwitchLine({
  title,
  text,
  checked,
  onChange,
  action,
}: {
  title: string
  text: string
  checked: boolean
  onChange: (on: boolean) => void
  action?: ReactNode
}) {
  const id = useId()
  return (
    <div className="flex min-h-16 min-w-0 items-center gap-4 py-3">
      <div className="min-w-0 flex-1">
        <label htmlFor={id} className="block cursor-pointer text-title font-medium">
          {title}
        </label>
        <p id={`${id}-text`} className="text-base leading-snug text-pretty text-muted-foreground">
          {text}
        </p>
        {action}
      </div>
      <span className="grid size-11 shrink-0 place-items-center">
        <Switch
          id={id}
          checked={checked}
          onCheckedChange={onChange}
          aria-describedby={`${id}-text`}
          className="scale-130 before:-inset-2.5"
        />
      </span>
    </div>
  )
}

export function Read({ children, label, onClick }: { children: string; label?: string; onClick: () => void }) {
  return (
    <TextButton
      onClick={onClick}
      aria-label={label}
      className="min-h-8 justify-self-start text-base font-medium max-lg:min-h-11"
    >
      {children}
    </TextButton>
  )
}

export const Note = ({ children }: { children: ReactNode }) => (
  <p className="text-base leading-relaxed text-pretty text-muted-foreground">{children}</p>
)

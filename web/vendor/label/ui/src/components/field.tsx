import { CircleAlert } from "lucide-react"
import { createContext, use, useId, useMemo, type ComponentProps, type ReactNode } from "react"
import { cn } from "../lib/utils"

interface FieldContextValue {
  controlId: string
  labelId: string
  describedBy: string | undefined
  invalid: boolean
  disabled: boolean
  required: boolean
}

const FieldContext = createContext<FieldContextValue | null>(null)

interface FieldControlInput {
  id?: string
  disabled?: boolean
  required?: boolean
  "aria-describedby"?: string
  "aria-invalid"?: boolean | "true" | "false" | "grammar" | "spelling"
}

function joinIds(...ids: (string | undefined)[]): string | undefined {
  const joined = ids.filter(Boolean).join(" ")
  return joined || undefined
}

function useFieldControl<P extends FieldControlInput>(props: P) {
  const field = use(FieldContext)
  return {
    id: props.id ?? field?.controlId,
    disabled: props.disabled ?? field?.disabled,
    required: props.required ?? field?.required,
    "aria-describedby": joinIds(field?.describedBy, props["aria-describedby"]),
    "aria-invalid": props["aria-invalid"] ?? (field?.invalid || undefined),
    labelId: field?.labelId,
  }
}

const layouts = {
  stack: "grid-cols-1",
  row: "grid-cols-[minmax(0,1fr)_auto] items-center gap-x-4",
  choice: "grid-cols-[auto_minmax(0,1fr)] items-start gap-x-2.5",
} as const

export interface FieldProps extends Omit<ComponentProps<"div">, "children"> {
  label: ReactNode
  description?: ReactNode
  error?: ReactNode
  required?: boolean
  disabled?: boolean
  hideLabel?: boolean
  layout?: keyof typeof layouts
  children: ReactNode
}

function Field({
  label,
  description,
  error,
  required = false,
  disabled = false,
  hideLabel = false,
  layout = "stack",
  className,
  children,
  ...props
}: FieldProps) {
  const base = useId()
  const ids = {
    control: `${base}-control`,
    label: `${base}-label`,
    description: `${base}-description`,
    error: `${base}-error`,
  }
  const hasError = error !== undefined && error !== null && error !== false && error !== ""
  const describedBy = joinIds(description ? ids.description : undefined, hasError ? ids.error : undefined)
  const context = useMemo<FieldContextValue>(
    () => ({
      controlId: `${base}-control`,
      labelId: `${base}-label`,
      describedBy,
      invalid: hasError,
      disabled,
      required,
    }),
    [base, describedBy, hasError, disabled, required],
  )

  const text = (
    <div
      data-slot="field-text"
      className={cn("grid min-w-0", layout === "stack" ? "gap-0.5" : "gap-px", layout === "choice" && "pt-px")}
    >
      <label
        id={ids.label}
        htmlFor={ids.control}
        data-slot="field-label"
        className={cn(
          "min-w-0 [overflow-wrap:anywhere]",
          layout === "stack" ? "text-xs text-muted-foreground" : "text-sm font-medium",
          disabled && "opacity-45",
          hideLabel && "sr-only",
        )}
      >
        {label}
        {required && (
          <span aria-hidden className="ms-0.5 text-danger">
            *
          </span>
        )}
      </label>
      {description && (
        <p
          id={ids.description}
          data-slot="field-description"
          className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]"
        >
          {description}
        </p>
      )}
    </div>
  )

  return (
    <FieldContext value={context}>
      <div
        data-slot="field"
        data-invalid={hasError || undefined}
        data-disabled={disabled || undefined}
        className={cn("grid min-w-0", layout === "stack" ? "gap-y-1" : "gap-y-1.5", layouts[layout], className)}
        {...props}
      >
        {layout === "choice" ? (
          <>
            <div className="flex min-h-5 items-center">{children}</div>
            {text}
          </>
        ) : (
          <>
            {text}
            <div className="min-w-0">{children}</div>
          </>
        )}
        <div
          aria-live="polite"
          className={cn("col-span-full not-empty:mt-0", layout === "stack" ? "-mt-1" : "-mt-1.5")}
        >
          {hasError && (
            <p
              id={ids.error}
              data-slot="field-error"
              className="flex min-w-0 items-start gap-1 text-xs text-danger [overflow-wrap:anywhere] [&_svg]:mt-px [&_svg]:size-3.5 [&_svg]:shrink-0"
            >
              <CircleAlert aria-hidden />
              <span className="min-w-0">{error}</span>
            </p>
          )}
        </div>
      </div>
    </FieldContext>
  )
}

export { Field, useFieldControl }

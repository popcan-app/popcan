import { useId, type ComponentProps, type ReactNode } from "react"
import { useControllable } from "../lib/use-controllable"
import { cn } from "../lib/utils"
import { Button, type ButtonProps } from "./button"
import { Checkbox } from "./checkbox"

export interface ConsentCheckProps extends Omit<ComponentProps<"div">, "onChange"> {
  checked: boolean
  onCheckedChange: (checked: boolean) => void
  disabled?: boolean
  /** The sentence the owner agrees to. A press on it ticks the box. */
  children: ReactNode
}

function ConsentCheck({ checked, onCheckedChange, disabled, className, children, ...props }: ConsentCheckProps) {
  const id = useId()
  return (
    <div data-slot="consent-check" className={cn("flex min-h-11 min-w-0 items-start gap-3", className)} {...props}>
      <Checkbox
        id={id}
        checked={checked}
        disabled={disabled}
        onCheckedChange={(on) => onCheckedChange(on === true)}
        className="mt-3 size-5"
      />
      <label
        htmlFor={id}
        dir="auto"
        className={cn("min-w-0 flex-1 py-2.5 text-base font-medium [overflow-wrap:anywhere]", disabled && "opacity-45")}
      >
        {children}
      </label>
    </div>
  )
}

export interface ConsentBlockProps extends Omit<ComponentProps<"section">, "title"> {
  title: ReactNode
  headingAs?: "h1" | "h2" | "h3"
  /** What the owner agrees to, in one sentence beside the box. */
  statement: ReactNode
  checked?: boolean
  defaultChecked?: boolean
  onCheckedChange?: (checked: boolean) => void
  action: string
  actionVariant?: ButtonProps["variant"]
  onAgree: () => void
  loading?: boolean
  error?: ReactNode
  /** Beside the action, such as a button that explains more. */
  more?: ReactNode
}

function ConsentBlock({
  title,
  headingAs: Heading = "h2",
  statement,
  checked,
  defaultChecked = false,
  onCheckedChange,
  action,
  actionVariant = "neutral",
  onAgree,
  loading = false,
  error,
  more,
  className,
  children,
  ...props
}: ConsentBlockProps) {
  const titleId = useId()
  const [ticked, setTicked] = useControllable(checked, defaultChecked, onCheckedChange)
  return (
    <section
      data-slot="consent-block"
      aria-labelledby={titleId}
      className={cn("grid w-full max-w-140 min-w-0 content-start gap-6", className)}
      {...props}
    >
      <Heading
        id={titleId}
        dir="auto"
        className="text-3xl leading-tight font-medium tracking-tight text-balance [overflow-wrap:anywhere]"
      >
        {title}
      </Heading>
      {children && (
        <div dir="auto" className="grid min-w-0 gap-3 text-md leading-relaxed text-pretty [overflow-wrap:anywhere]">
          {children}
        </div>
      )}
      <ConsentCheck checked={ticked} disabled={loading} onCheckedChange={setTicked}>
        {statement}
      </ConsentCheck>
      <div className="grid min-w-0 gap-2">
        <div className="flex min-w-0 flex-wrap gap-2">
          <Button
            variant={actionVariant}
            size="lg"
            disabled={!ticked}
            loading={loading}
            onClick={onAgree}
            className="max-md:w-full"
          >
            {action}
          </Button>
          {more}
        </div>
        <div role="alert" className="min-w-0 text-sm text-danger empty:hidden">
          {error}
        </div>
      </div>
    </section>
  )
}

export { ConsentBlock, ConsentCheck }

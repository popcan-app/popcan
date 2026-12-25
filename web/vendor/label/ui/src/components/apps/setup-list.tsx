import { useEffect, useId, useRef, useState, type ComponentProps, type MouseEventHandler, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { LinkRow, LinkRowList } from "./link-row"

export type SetupItem = {
  id: string
  label: string
  icon?: ReactNode
  description?: string
  value?: string
  warning?: string
} & (
  | { href: string; onClick?: MouseEventHandler<HTMLAnchorElement> }
  | { href?: undefined; onClick: MouseEventHandler<HTMLButtonElement> }
)

export interface SetupListLabels {
  more: (count: number) => string
  less: string
}

export const setupListLabels: SetupListLabels = {
  more: (count) => `${count} more`,
  less: "Show less",
}

export interface SetupListProps extends Omit<ComponentProps<"section">, "title" | "children"> {
  title: string
  headingAs?: "h2" | "h3"
  items: readonly SetupItem[]
  visible?: number
  defaultOpen?: boolean
  labels?: Partial<SetupListLabels>
}

export function firstSetupItems(items: readonly SetupItem[], visible: number): SetupItem[] {
  const shown = items.filter((item, index) => index < visible || item.warning !== undefined)
  return items.length - shown.length < 2 ? [...items] : shown
}

function SetupList({
  title,
  headingAs: Heading = "h2",
  items,
  visible = 4,
  defaultOpen = false,
  labels: labelOverrides,
  className,
  ...props
}: SetupListProps) {
  const labels = { ...setupListLabels, ...labelOverrides }
  const base = useId()
  const [open, setOpen] = useState(defaultOpen)
  const listRef = useRef<HTMLUListElement>(null)
  const goTo = useRef<number | null>(null)
  const first = firstSetupItems(items, visible)
  const hidden = items.length - first.length
  const shown = open ? [...first, ...items.filter((item) => !first.includes(item))] : first

  useEffect(() => {
    if (!open || goTo.current === null) return
    listRef.current?.querySelectorAll<HTMLElement>('[data-slot="link-row"]')[goTo.current]?.focus()
    goTo.current = null
  }, [open])

  return (
    <section
      data-slot="setup-list"
      aria-labelledby={`${base}-title`}
      className={cn("grid min-w-0 justify-items-start gap-1", className)}
      {...props}
    >
      <Heading id={`${base}-title`} className="max-w-full min-w-0 text-title font-medium [overflow-wrap:anywhere]">
        {title}
      </Heading>
      <LinkRowList ref={listRef} id={`${base}-list`} variant="plain" className="w-full">
        {shown.map(({ id, ...item }) => (
          <LinkRow key={id} {...item} />
        ))}
      </LinkRowList>
      {hidden > 0 && (
        <Button
          variant="quiet"
          aria-expanded={open}
          aria-controls={`${base}-list`}
          onClick={() => {
            goTo.current = open ? null : first.length
            setOpen(!open)
          }}
          className="mt-1"
        >
          {open ? labels.less : labels.more(hidden)}
        </Button>
      )}
    </section>
  )
}

export { SetupList }

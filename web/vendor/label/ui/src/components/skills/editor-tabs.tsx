import { File, X } from "lucide-react"
import { useEffect, useRef, type ComponentProps, type KeyboardEvent, type ReactNode } from "react"
import { cn } from "../../lib/utils"

export interface EditorTab {
  id: string
  label: string
  title?: string
  dirty?: boolean
}

export interface EditorTabsProps extends Omit<ComponentProps<"nav">, "children"> {
  label: string
  tabs: readonly EditorTab[]
  value?: string
  onValueChange?: (id: string) => void
  onClose?: (id: string) => void
  closeLabel?: (name: string) => string
  unsavedLabel?: string
  actions?: ReactNode
}

export interface EditorTabsLabels {
  closeLabel: (name: string) => string
  unsavedLabel: string
}

export const editorTabsLabels: EditorTabsLabels = {
  closeLabel: (name) => `Close ${name}`,
  unsavedLabel: "unsaved",
}

const tabSelector = '[data-slot="editor-tab-button"]'

function moveTabFocus(event: KeyboardEvent<HTMLUListElement>) {
  const keys = ["ArrowLeft", "ArrowRight", "Home", "End"]
  if (!keys.includes(event.key)) return
  const buttons = [...event.currentTarget.querySelectorAll<HTMLElement>(tabSelector)]
  const index = buttons.indexOf(event.target as HTMLElement)
  if (index === -1) return
  event.preventDefault()
  const rtl = getComputedStyle(event.currentTarget).direction === "rtl"
  const forward = (event.key === "ArrowRight") !== rtl
  const last = buttons.length - 1
  const next =
    event.key === "Home" ? 0 : event.key === "End" ? last : forward ? Math.min(last, index + 1) : Math.max(0, index - 1)
  buttons[next]?.focus()
}

function EditorTabs({
  label,
  tabs,
  value,
  onValueChange,
  onClose,
  closeLabel = editorTabsLabels.closeLabel,
  unsavedLabel = editorTabsLabels.unsavedLabel,
  actions,
  className,
  ...props
}: EditorTabsProps) {
  const listRef = useRef<HTMLUListElement>(null)

  useEffect(() => {
    if (value === undefined) return
    const buttons = listRef.current?.querySelectorAll<HTMLElement>(tabSelector) ?? []
    for (const button of buttons) {
      if (button.dataset.id === value) button.scrollIntoView?.({ block: "nearest", inline: "nearest" })
    }
  }, [value])

  return (
    <nav
      data-slot="editor-tabs"
      aria-label={label}
      className={cn("flex min-w-0 items-end gap-2 border-b border-border bg-background ps-2 pe-2 pt-1.5", className)}
      {...props}
    >
      <ul
        ref={listRef}
        className="flex min-w-0 flex-1 items-end gap-0.5 overflow-x-auto [scrollbar-width:none]"
        onKeyDown={moveTabFocus}
      >
        {tabs.map((tab) => {
          const current = tab.id === value
          return (
            <li
              key={tab.id}
              data-slot="editor-tab"
              data-state={current ? "active" : "inactive"}
              className={cn(
                "flex max-w-56 min-w-0 shrink-0 items-center rounded-t-md text-muted-foreground",
                current && "bg-surface text-foreground inset-ring inset-ring-border",
              )}
            >
              <button
                type="button"
                data-slot="editor-tab-button"
                data-id={tab.id}
                aria-current={current ? "page" : undefined}
                title={tab.title ?? tab.label}
                className="flex min-h-7.5 max-w-50 min-w-0 flex-1 items-center gap-1.5 rounded-t-md ps-2.5 pe-1 outline-hidden not-disabled:hover:text-foreground focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring [&_svg]:size-3.5 [&_svg]:shrink-0"
                onClick={() => onValueChange?.(tab.id)}
                onKeyDown={(event) => {
                  if (onClose && event.key === "Delete") {
                    event.preventDefault()
                    onClose(tab.id)
                  }
                }}
              >
                <File aria-hidden />
                <span dir="auto" className="min-w-0 truncate font-mono text-xs">
                  {tab.label}
                </span>
                {tab.dirty && (
                  <span data-slot="editor-tab-dirty" className="flex shrink-0 items-center">
                    <span aria-hidden className="size-1.5 rounded-full bg-foreground" />
                    <span className="sr-only">, {unsavedLabel}</span>
                  </span>
                )}
              </button>
              {onClose && (
                <button
                  type="button"
                  data-slot="editor-tab-close"
                  aria-label={closeLabel(tab.label)}
                  title={closeLabel(tab.label)}
                  className="me-1 grid size-6 shrink-0 place-items-center rounded-sm text-muted-foreground outline-hidden not-disabled:hover:bg-hover not-disabled:hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring [&_svg]:size-3.5"
                  onClick={() => onClose(tab.id)}
                >
                  <X aria-hidden />
                </button>
              )}
            </li>
          )
        })}
      </ul>
      {actions && <div className="mb-1.5 flex shrink-0 items-center gap-1">{actions}</div>}
    </nav>
  )
}

export { EditorTabs }

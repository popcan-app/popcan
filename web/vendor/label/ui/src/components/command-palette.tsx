import { Dialog as DialogPrimitive } from "radix-ui"
import { useId, useState, type KeyboardEvent, type ReactNode } from "react"
import { filterCommands, maxQueryLength, type Command, type CommandGroup } from "../lib/match"
import { dialogBox, menuLabel, scrim } from "../lib/overlay"
import { useReturnFocus } from "../lib/return-focus"
import { cn } from "../lib/utils"
import { Kbd } from "./kbd"

const paletteItem =
  "group/palette-item flex min-h-8 min-w-0 items-center gap-2.5 rounded-md px-2.5 text-sm outline-hidden select-none data-highlighted:bg-primary data-highlighted:text-primary-foreground data-disabled:opacity-45 [&>svg]:size-4 [&>svg]:shrink-0 [&>svg]:text-muted-foreground data-highlighted:[&>svg]:text-current"

export interface PaletteCommand extends Command {
  description?: string
  icon?: ReactNode
  shortcut?: string
}

interface PaletteBodyProps {
  groups: readonly CommandGroup<PaletteCommand>[]
  onSelect: (id: string) => void
  placeholder: string
  emptyText: string
  limit: number
  label: string
}

function PaletteBody({ groups, onSelect, placeholder, emptyText, limit, label }: PaletteBodyProps) {
  const base = useId()
  const [query, setQuery] = useState("")
  const [active, setActive] = useState(0)
  const visible = filterCommands(groups, query, limit)
  const flat = visible.flatMap((group) => group.items).filter((item) => !item.disabled)
  const activeIndex = flat.length === 0 ? -1 : Math.min(active, flat.length - 1)
  const activeItem = activeIndex === -1 ? undefined : flat[activeIndex]
  const positions = new Map(visible.flatMap((group) => group.items).map((item, index) => [item.id, index]))
  const optionId = (id: string) => `${base}-option-${positions.get(id) ?? -1}`
  const listId = `${base}-list`

  const move = (next: number) => {
    if (flat.length === 0) return
    const index = (next + flat.length) % flat.length
    setActive(index)
    const item = flat[index]
    if (item) document.getElementById(optionId(item.id))?.scrollIntoView({ block: "nearest" })
  }

  const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === "ArrowDown") move(activeIndex + 1)
    else if (event.key === "ArrowUp") move(activeIndex - 1)
    else if (event.key === "Home" && event.ctrlKey) move(0)
    else if (event.key === "End" && event.ctrlKey) move(flat.length - 1)
    else if (event.key === "Enter" && activeItem) onSelect(activeItem.id)
    else return
    event.preventDefault()
  }

  return (
    <div data-slot="command-palette-body" className="flex min-h-0 flex-col">
      <div className="flex min-h-11.5 items-center border-b border-border">
        <input
          role="combobox"
          aria-label={label}
          aria-expanded={visible.length > 0}
          aria-controls={visible.length > 0 ? listId : undefined}
          aria-autocomplete="list"
          aria-activedescendant={activeItem ? optionId(activeItem.id) : undefined}
          autoComplete="off"
          spellCheck={false}
          dir="auto"
          maxLength={maxQueryLength}
          value={query}
          placeholder={placeholder}
          onChange={(event) => {
            setQuery(event.target.value)
            setActive(0)
          }}
          onKeyDown={onKeyDown}
          className="min-h-11.5 min-w-0 flex-1 bg-transparent px-4 text-[length:calc(var(--text-base)*1.07)] outline-hidden placeholder:text-muted-foreground"
        />
      </div>
      {visible.length === 0 && (
        <p role="status" className="px-3 py-6 text-center text-sm text-muted-foreground [overflow-wrap:anywhere]">
          {emptyText}
        </p>
      )}
      <div
        id={listId}
        role="listbox"
        aria-label={label}
        hidden={visible.length === 0}
        className="max-h-[min(60dvh,21.25rem)] min-h-0 overflow-y-auto p-1.5 [scrollbar-width:thin]"
      >
        {visible.map((group) => (
          <div key={group.id} role="group" aria-labelledby={`${base}-group-${group.id}`}>
            <div id={`${base}-group-${group.id}`} className={menuLabel}>
              {group.label}
            </div>
            {group.items.map((item) => {
              const isActive = item.id === activeItem?.id
              return (
                <div
                  key={item.id}
                  id={optionId(item.id)}
                  role="option"
                  aria-selected={isActive}
                  aria-disabled={item.disabled || undefined}
                  data-slot="command-palette-item"
                  data-highlighted={isActive ? "" : undefined}
                  data-disabled={item.disabled ? "" : undefined}
                  className={paletteItem}
                  onPointerMove={() => {
                    if (item.disabled) return
                    const index = flat.findIndex((entry) => entry.id === item.id)
                    if (index !== activeIndex) setActive(index)
                  }}
                  onClick={() => {
                    if (!item.disabled) onSelect(item.id)
                  }}
                >
                  {item.icon}
                  <span className="grid min-w-0 flex-1">
                    <span className="truncate" dir="auto">
                      {item.label}
                    </span>
                    {item.description && (
                      <span
                        className="truncate text-label text-muted-foreground group-data-highlighted/palette-item:text-current group-data-highlighted/palette-item:opacity-80"
                        dir="auto"
                      >
                        {item.description}
                      </span>
                    )}
                  </span>
                  {item.shortcut && (
                    <Kbd className="group-data-highlighted/palette-item:bg-primary-foreground/18 group-data-highlighted/palette-item:text-current">
                      {item.shortcut}
                    </Kbd>
                  )}
                </div>
              )
            })}
          </div>
        ))}
      </div>
    </div>
  )
}

export interface CommandPaletteProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  groups: readonly CommandGroup<PaletteCommand>[]
  onSelect: (id: string) => void
  label?: string
  placeholder?: string
  emptyText?: string
  limit?: number
  className?: string
}

export interface CommandPaletteLabels {
  label: string
  placeholder: string
  emptyText: string
}

export const commandPaletteLabels: CommandPaletteLabels = {
  label: "Commands",
  placeholder: "Type a command or search",
  emptyText: "Nothing found",
}

function CommandPalette({
  open,
  onOpenChange,
  groups,
  onSelect,
  label = commandPaletteLabels.label,
  placeholder = commandPaletteLabels.placeholder,
  emptyText = commandPaletteLabels.emptyText,
  limit = 50,
  className,
}: CommandPaletteProps) {
  const returnFocus = useReturnFocus()
  return (
    <DialogPrimitive.Root open={open} onOpenChange={onOpenChange}>
      <DialogPrimitive.Portal>
        <DialogPrimitive.Overlay data-slot="command-palette-overlay" className={scrim} />
        <DialogPrimitive.Content
          data-slot="command-palette"
          aria-describedby={undefined}
          {...returnFocus}
          className={cn(
            dialogBox,
            "mt-[14dvh] mb-auto max-w-140 rounded-2xl bg-popover/90 inset-ring-border/80 backdrop-blur-glass backdrop-saturate-150",
            className,
          )}
        >
          <DialogPrimitive.Title className="sr-only">{label}</DialogPrimitive.Title>
          <PaletteBody
            groups={groups}
            onSelect={(id) => {
              onSelect(id)
              onOpenChange(false)
            }}
            placeholder={placeholder}
            emptyText={emptyText}
            limit={limit}
            label={label}
          />
        </DialogPrimitive.Content>
      </DialogPrimitive.Portal>
    </DialogPrimitive.Root>
  )
}

export { CommandPalette, PaletteBody }

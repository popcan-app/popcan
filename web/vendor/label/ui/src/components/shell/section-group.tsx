import { Ellipsis, Pin } from "lucide-react"
import { use, useMemo, useState, type KeyboardEvent, type MouseEvent, type ReactNode } from "react"
import { moveListFocus } from "../../lib/list-keys"
import { pressTarget } from "../../lib/press-target"
import { cn } from "../../lib/utils"
import { IconButton } from "../button"
import { Popover, PopoverContent, PopoverTrigger } from "../popover"
import { SourceListGroup, SourceListItem, type SourceListGroupProps } from "../source-list"
import { StatusDot, type Status } from "../status-dot"
import { keepMovedFocus, SidebarPlaceContext } from "./shell-context"

export interface ShellSection {
  id: string
  label: string
  icon: ReactNode
  href?: string
  count?: number
  countLabel?: string
  status?: { status: Status; label: string }
}

export type OpenSection = (id: string, event: MouseEvent<HTMLElement>) => void

export interface SectionRowProps {
  section: ShellSection
  selected?: boolean
  onOpen?: OpenSection
  className?: string
}

function SectionRow({ section, selected, onOpen, className }: SectionRowProps) {
  const { id, label, icon, href, count, countLabel, status } = section
  const dot = useMemo(
    () => status && <StatusDot status={status.status} label={status.label} className="me-0.75" />,
    [status],
  )
  return (
    <SourceListItem
      size="nav"
      icon={icon}
      label={label}
      count={count ? count : undefined}
      countLabel={countLabel}
      badge={dot}
      selected={selected}
      className={className}
      onClick={(event: MouseEvent<HTMLElement>) => onOpen?.(id, event)}
      {...(href === undefined ? {} : { href })}
    />
  )
}

export interface SectionGroupLabels {
  moreLabel: string
  pinHint: string
  pinLabel: (section: string) => string
}

export const sectionGroupLabels: SectionGroupLabels = {
  moreLabel: "More",
  pinHint: "Pinned sections stay in the sidebar",
  pinLabel: (section) => `Pin ${section} to the sidebar`,
}

export interface SectionGroupProps
  extends Omit<SourceListGroupProps, "action" | "children">, Partial<SectionGroupLabels> {
  sections: readonly ShellSection[]
  pinned: readonly string[]
  onPinnedChange: (pinned: string[]) => void
  current?: string
  onOpen?: OpenSection
  defaultMoreOpen?: boolean
}

const ellipsis = <Ellipsis />

function moveInMenu(event: KeyboardEvent<HTMLElement>) {
  const pin = (event.target as HTMLElement).closest('[data-slot="section-pin"]')
  moveListFocus(event, pin ? '[data-slot="section-pin"]' : '[data-slot="section-open"]')
}

function SectionsMenu({
  sections,
  pinned,
  onPinnedChange,
  current,
  onOpen,
  defaultMoreOpen = false,
  moreLabel,
  pinHint,
  pinLabel,
}: Omit<SectionGroupProps, keyof SectionGroupLabels> & SectionGroupLabels) {
  const [open, setOpen] = useState(defaultMoreOpen)
  const { drawer } = use(SidebarPlaceContext)
  const toggle = (id: string) =>
    onPinnedChange(
      sections.map((section) => section.id).filter((x) => (x === id ? !pinned.includes(id) : pinned.includes(x))),
    )
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <SourceListItem
          size="nav"
          icon={ellipsis}
          label={moreLabel}
          className="text-muted-foreground not-disabled:hover:text-foreground data-[state=open]:bg-selected"
        />
      </PopoverTrigger>
      <PopoverContent
        data-slot="sections-menu"
        aria-label={moreLabel}
        side={drawer ? "top" : "right"}
        align="end"
        onCloseAutoFocus={keepMovedFocus}
        className="flex max-h-(--radix-popover-content-available-height) w-68 flex-col p-1.5"
      >
        <p className="px-2 pt-1 pb-1.5 text-xs text-muted-foreground">{pinHint}</p>
        <ul onKeyDown={moveInMenu} className="min-h-0 overflow-y-auto [scrollbar-width:thin]">
          {sections.map(({ id, label, icon, href }) => (
            <li key={id} className="flex min-w-0 items-center rounded-md-plus hover:bg-hover">
              {pressTarget({
                href,
                "data-slot": "section-open",
                "aria-current": current === id ? "page" : undefined,
                onClick: (event: MouseEvent<HTMLElement>) => {
                  setOpen(false)
                  onOpen?.(id, event)
                },
                className:
                  "flex min-h-8 min-w-0 flex-1 items-center gap-2.5 rounded-md-plus px-2 text-start text-sm aria-[current=page]:font-semibold large:min-h-9 [&_svg]:size-4 [&_svg]:shrink-0",
                children: (
                  <>
                    <span aria-hidden className="grid shrink-0 place-items-center text-muted-foreground">
                      {icon}
                    </span>
                    <span className="min-w-0 truncate" dir="auto" title={label}>
                      {label}
                    </span>
                  </>
                ),
              })}
              <IconButton
                size="sm"
                data-slot="section-pin"
                aria-pressed={pinned.includes(id)}
                label={pinLabel(label)}
                onClick={() => toggle(id)}
                className="group/pin me-1 aria-pressed:text-foreground large:size-9 large:px-0 large:[&_[data-slot=icon-button-label]]:hidden"
              >
                <Pin aria-hidden className="group-aria-pressed/pin:fill-current" />
              </IconButton>
            </li>
          ))}
        </ul>
      </PopoverContent>
    </Popover>
  )
}

function SectionGroup({
  sections,
  pinned,
  onPinnedChange,
  current,
  onOpen,
  defaultMoreOpen,
  moreLabel = sectionGroupLabels.moreLabel,
  pinHint = sectionGroupLabels.pinHint,
  pinLabel = sectionGroupLabels.pinLabel,
  className,
  ...props
}: SectionGroupProps) {
  return (
    <SourceListGroup data-slot="section-group" className={cn(className)} {...props}>
      {sections
        .filter(({ id }) => pinned.includes(id) || id === current)
        .map((section) => (
          <SectionRow key={section.id} section={section} selected={section.id === current} onOpen={onOpen} />
        ))}
      <SectionsMenu
        sections={sections}
        pinned={pinned}
        onPinnedChange={onPinnedChange}
        current={current}
        onOpen={onOpen}
        defaultMoreOpen={defaultMoreOpen}
        moreLabel={moreLabel}
        pinHint={pinHint}
        pinLabel={pinLabel}
      />
    </SourceListGroup>
  )
}

export { SectionGroup, SectionRow }

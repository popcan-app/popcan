import { ChevronRight } from "lucide-react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { SourceList, SourceListGroup, SourceListItem } from "../source-list"

export type SettingsTone = "neutral" | "primary" | "ok" | "warn" | "danger" | "agent"

const toneClass: Record<SettingsTone, string> = {
  neutral: "bg-surface-2 text-muted-foreground",
  primary: "bg-primary-soft text-primary",
  ok: "bg-ok-soft text-ok",
  warn: "bg-warn-soft text-warn",
  danger: "bg-danger-soft text-danger",
  agent: "bg-agent-soft text-agent",
}

export interface SettingsIconProps extends ComponentProps<"span"> {
  tone?: SettingsTone
  size?: "sm" | "md" | "lg"
}

const iconSize = {
  sm: "size-6 rounded-md [&_svg]:size-3.5",
  md: "size-7.5 rounded-lg [&_svg]:size-3.5",
  lg: "size-11 rounded-xl [&_svg]:size-5",
}

function SettingsIcon({ tone = "neutral", size = "md", className, ...props }: SettingsIconProps) {
  return (
    <span
      aria-hidden
      data-slot="settings-icon"
      data-tone={tone}
      className={cn("grid shrink-0 place-items-center", iconSize[size], toneClass[tone], className)}
      {...props}
    />
  )
}

export interface SettingsSectionItem {
  id: string
  label: string
  icon?: ReactNode
  iconTone?: SettingsTone
  description?: string
  badge?: ReactNode
  group?: string
  disabled?: boolean
}

interface SectionGroup {
  label: string
  items: SettingsSectionItem[]
}

export function groupSections(sections: readonly SettingsSectionItem[]): SectionGroup[] {
  const groups = new Map<string, SectionGroup>()
  for (const section of sections) {
    const key = section.group ?? ""
    const group = groups.get(key) ?? { label: key, items: [] }
    group.items.push(section)
    groups.set(key, group)
  }
  return [...groups.values()]
}

const linkChevron = <ChevronRight aria-hidden className="size-3.5 text-muted-foreground rtl:-scale-x-100" />

const navItemClass = "min-h-9 gap-2.5 rounded-lg px-2 py-1.5"

function navIcon(section: SettingsSectionItem) {
  return section.icon ? (
    <SettingsIcon size="sm" tone={section.iconTone}>
      {section.icon}
    </SettingsIcon>
  ) : undefined
}

export interface SettingsLayoutProps extends Omit<ComponentProps<"div">, "title"> {
  sections: readonly SettingsSectionItem[]
  value: string
  onValueChange: (id: string) => void
  navLabel?: string
  title?: ReactNode
  description?: ReactNode
  search?: ReactNode
  links?: readonly SettingsSectionItem[]
  linksLabel?: string
  onLinkClick?: (id: string) => void
  footer?: ReactNode
  emptyNav?: ReactNode
}

export interface SettingsLayoutLabels {
  navLabel: string
  linksLabel: string
}

export const settingsLayoutLabels: SettingsLayoutLabels = {
  navLabel: "Settings sections",
  linksLabel: "Elsewhere",
}

function SettingsLayout({
  sections,
  value,
  onValueChange,
  navLabel = settingsLayoutLabels.navLabel,
  title,
  description,
  search,
  links,
  linksLabel = settingsLayoutLabels.linksLabel,
  onLinkClick,
  footer,
  emptyNav,
  className,
  children,
  ...props
}: SettingsLayoutProps) {
  const headingId = useId()
  const current = sections.find((section) => section.id === value)
  const heading = title ?? current?.label
  return (
    <div
      data-slot="settings-layout"
      className={cn(
        "grid min-h-0 min-w-0 grid-rows-[auto_minmax(0,1fr)] md:grid-cols-[15.5rem_minmax(0,1fr)] md:grid-rows-1",
        className,
      )}
      {...props}
    >
      <div
        data-slot="settings-layout-nav"
        className="grid min-h-0 min-w-0 content-start gap-0.5 overflow-y-auto border-b border-border bg-background p-2.5 [scrollbar-width:thin] md:border-e md:border-b-0"
      >
        {search && <div className="mb-1.5 min-w-0">{search}</div>}
        {sections.length === 0 ? (
          <div data-slot="settings-layout-empty" className="min-w-0 p-2 text-xs text-muted-foreground">
            {emptyNav}
          </div>
        ) : (
          <SourceList label={navLabel}>
            {groupSections(sections).map((group) => (
              <SourceListGroup key={group.label} label={group.label || undefined}>
                {group.items.map((section) => (
                  <SourceListItem
                    key={section.id}
                    className={navItemClass}
                    icon={navIcon(section)}
                    label={section.label}
                    description={section.description}
                    badge={section.badge}
                    disabled={section.disabled}
                    selected={section.id === value}
                    onClick={() => onValueChange(section.id)}
                  />
                ))}
              </SourceListGroup>
            ))}
          </SourceList>
        )}
        {links && links.length > 0 && (
          <SourceList label={linksLabel}>
            <SourceListGroup label={linksLabel}>
              {links.map((link) => (
                <SourceListItem
                  key={link.id}
                  className={navItemClass}
                  icon={navIcon(link)}
                  label={link.label}
                  description={link.description}
                  disabled={link.disabled}
                  badge={link.badge ?? linkChevron}
                  onClick={onLinkClick ? () => onLinkClick(link.id) : undefined}
                />
              ))}
            </SourceListGroup>
          </SourceList>
        )}
        {footer}
      </div>
      <section
        data-slot="settings-layout-content"
        aria-labelledby={heading ? headingId : undefined}
        className="min-h-0 min-w-0 overflow-y-auto [scrollbar-width:thin]"
      >
        <div className="grid max-w-180 min-w-0 gap-4.5 px-5.5 pt-4.5 pb-8">
          {(heading || description) && (
            <header className="grid min-w-0 gap-1.5">
              {heading && (
                <h2
                  id={headingId}
                  className="min-w-0 text-xl leading-tight font-semibold tracking-tight [overflow-wrap:anywhere]"
                  dir="auto"
                >
                  {heading}
                </h2>
              )}
              {description && (
                <p className="max-w-[64ch] min-w-0 text-sm leading-normal text-muted-foreground [overflow-wrap:anywhere]">
                  {description}
                </p>
              )}
            </header>
          )}
          {children}
        </div>
      </section>
    </div>
  )
}

export interface SettingsGroupProps extends Omit<ComponentProps<"section">, "title"> {
  title?: ReactNode
  action?: ReactNode
  description?: ReactNode
  tone?: "default" | "danger"
  /** `plain` draws lines between the rows and no box, with a larger title. */
  look?: "box" | "plain"
  headingAs?: "h2" | "h3" | "h4"
}

function SettingsGroup({
  title,
  description,
  action,
  tone = "default",
  look = "box",
  headingAs: Heading = "h3",
  className,
  children,
  ...props
}: SettingsGroupProps) {
  const titleId = useId()
  const plain = look === "plain"
  return (
    <section
      data-slot="settings-group"
      data-tone={tone}
      data-look={look}
      aria-labelledby={title ? titleId : undefined}
      className={cn("grid min-w-0", plain ? "gap-3" : "gap-1.5", className)}
      {...props}
    >
      {(title || action || description) && (
        <div className={cn("flex min-w-0 flex-wrap gap-2", plain ? "items-center gap-x-4" : "items-baseline px-1")}>
          {(title || description) && (
            <div className={cn("grid min-w-0 flex-1 gap-1", plain && "basis-40")}>
              {title && (
                <Heading
                  id={titleId}
                  className={cn(
                    "min-w-0",
                    plain
                      ? "text-title font-medium [overflow-wrap:anywhere]"
                      : "truncate text-2xs leading-snug font-semibold text-muted-foreground",
                    tone === "danger" && "text-danger",
                  )}
                >
                  {title}
                </Heading>
              )}
              {description && (
                <div
                  className={cn(
                    "max-w-[68ch] min-w-0 text-pretty text-muted-foreground [overflow-wrap:anywhere]",
                    plain ? "text-sm" : "text-xs",
                  )}
                >
                  {description}
                </div>
              )}
            </div>
          )}
          {action && <div className="ms-auto flex max-w-full min-w-0 items-center gap-2">{action}</div>}
        </div>
      )}
      <div
        data-slot="settings-group-box"
        className={cn(
          "grid min-w-0 divide-y divide-border",
          plain
            ? "border-y border-border empty:hidden [&_[data-slot=link-row]]:px-0 [&>[data-slot=settings-row]]:min-h-13 [&>[data-slot=settings-row]]:px-0"
            : "overflow-hidden rounded-lg border border-border bg-surface",
          !plain && tone === "danger" && "border-danger/35",
        )}
      >
        {children}
      </div>
    </section>
  )
}

export interface SettingsRowProps extends Omit<ComponentProps<"div">, "title"> {
  label: ReactNode
  description?: ReactNode
  icon?: ReactNode
  iconTone?: SettingsTone
}

function SettingsRow({ label, description, icon, iconTone, className, children, ...props }: SettingsRowProps) {
  const item = Boolean(icon)
  const labelTitle = typeof label === "string" ? label : undefined
  return (
    <div
      data-slot="settings-row"
      data-item={item || undefined}
      className={cn(
        "flex min-w-0 flex-wrap items-center px-3 py-2",
        item ? "min-h-13 gap-x-2.5 gap-y-2" : "min-h-11 gap-x-4 gap-y-1.5",
        className,
      )}
      {...props}
    >
      {icon && <SettingsIcon tone={iconTone}>{icon}</SettingsIcon>}
      <div className={cn("grid min-w-0 flex-1 gap-px leading-snug", item ? "basis-32" : "basis-48")}>
        <div
          className={cn("min-w-0 text-sm font-medium", item ? "truncate" : "[overflow-wrap:anywhere]")}
          dir="auto"
          title={item ? labelTitle : undefined}
        >
          {label}
        </div>
        {description && (
          <div className={cn("min-w-0 text-xs text-muted-foreground", item ? "truncate" : "[overflow-wrap:anywhere]")}>
            {description}
          </div>
        )}
      </div>
      {children && (
        <div className="ms-auto flex max-w-full min-w-0 flex-wrap items-center justify-end gap-1.5">{children}</div>
      )}
    </div>
  )
}

export interface SettingsActionProps extends ComponentProps<"div"> {
  hint?: ReactNode
}

function SettingsAction({ hint, className, children, ...props }: SettingsActionProps) {
  return (
    <div
      data-slot="settings-action"
      className={cn("flex min-w-0 flex-wrap items-center gap-2.5 px-3 py-2 text-xs", className)}
      {...props}
    >
      {children}
      {hint && <span className="min-w-0 text-muted-foreground [overflow-wrap:anywhere]">{hint}</span>}
    </div>
  )
}

export interface SettingsNoteProps extends ComponentProps<"div"> {
  icon?: ReactNode
}

function SettingsNote({ icon, className, children, ...props }: SettingsNoteProps) {
  return (
    <div
      data-slot="settings-note"
      className={cn(
        "flex min-w-0 items-start gap-2 rounded-lg bg-ok-soft px-3 py-2.5 text-xs leading-normal text-ok",
        className,
      )}
      {...props}
    >
      {icon && (
        <span aria-hidden className="mt-0.5 shrink-0 [&_svg]:size-3.5">
          {icon}
        </span>
      )}
      <div className="min-w-0 [overflow-wrap:anywhere]">{children}</div>
    </div>
  )
}

export { SettingsAction, SettingsGroup, SettingsIcon, SettingsLayout, SettingsNote, SettingsRow }

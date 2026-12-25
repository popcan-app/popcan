import { ArrowLeft, ChevronDown } from "lucide-react"
import {
  use,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type ComponentProps,
  type ReactNode,
  type Ref,
  type RefObject,
} from "react"
import { cn } from "../../lib/utils"
import { Button, IconButton, type ButtonProps } from "../button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
} from "../dropdown-menu"
import { MoreMenu } from "../more-menu"
import { SegmentedControl, SegmentedControlItem } from "../segmented-control"
import { fitHeader, type HeaderFit } from "./page-header-fit"
import { keepMovedFocus, ShellMenuContext, ShowPageContext } from "./shell-context"
import { MenuButton } from "./shell-top"

export interface PageTab {
  id: string
  label: string
  disabled?: boolean
}

export interface PageAction {
  id: string
  label: string
  icon?: ReactNode
  iconOnly?: boolean
  variant?: ButtonProps["variant"]
  tone?: "default" | "danger"
  disabled?: boolean
  loading?: boolean
  onSelect: () => void
}

export interface PageHeaderLabels {
  backLabel: string
  tabsLabel: string
  moreLabel: string
}

export const pageHeaderLabels: PageHeaderLabels = {
  backLabel: "Back",
  tabsLabel: "View",
  moreLabel: "More actions",
}

export interface PageHeaderProps extends Omit<ComponentProps<"header">, "title">, Partial<PageHeaderLabels> {
  title: ReactNode
  titleRef?: Ref<HTMLHeadingElement>
  pageKey?: string
  onBack?: () => void
  status?: ReactNode
  /** The bell of a top page, shown on narrow screens when the shell has no line of its own. */
  inbox?: ReactNode
  tabs?: readonly PageTab[]
  tab?: string
  onTabChange?: (id: string) => void
  actions?: readonly PageAction[]
}

const noTabs: readonly PageTab[] = []
const noActions: readonly PageAction[] = []
const folded = "invisible absolute start-0 top-0"

function rem(): number {
  return Number.parseFloat(getComputedStyle(document.documentElement).fontSize) || 16
}

function widthOf(line: HTMLElement, slot: string): number {
  return line.querySelector<HTMLElement>(`[data-slot="${slot}"]`)?.offsetWidth ?? 0
}

function measure(line: HTMLElement): HeaderFit {
  const unit = rem()
  const gap = unit * 1.25
  const back = widthOf(line, "page-header-back") + widthOf(line, "page-header-menu")
  return fitHeader({
    width: line.clientWidth,
    lead: back > 0 ? back + gap : 0,
    title: line.querySelector("h1")?.scrollWidth ?? 0,
    status: line.querySelector('[data-slot="page-header-status"]')?.scrollWidth ?? 0,
    tabs: widthOf(line, "page-header-tabs"),
    picker: unit * 8,
    more: unit * 2.25,
    gap,
    actionGap: unit * 0.375,
    actions: [...line.querySelectorAll<HTMLElement>('[data-slot="page-header-action"]')].map((x) => x.offsetWidth),
  })
}

function useHeaderFit() {
  const ref = useRef<HTMLDivElement>(null)
  const [fit, setFit] = useState<HeaderFit>({ tabs: true, actions: Number.POSITIVE_INFINITY })
  const update = useRef(() => {
    if (!ref.current) return
    const next = measure(ref.current)
    setFit((prev) => (prev.tabs === next.tabs && prev.actions === next.actions ? prev : next))
  })
  useLayoutEffect(() => update.current())
  useEffect(() => {
    if (!ref.current) return undefined
    const observer = new ResizeObserver(() => update.current())
    observer.observe(ref.current)
    const title = ref.current.querySelector("h1")
    if (title) observer.observe(title)
    return () => observer.disconnect()
  }, [])
  return { ref, fit }
}

function useTitleFocus(line: RefObject<HTMLElement | null>, pageKey: string | undefined) {
  const showPage = use(ShowPageContext)
  const last = useRef<string | undefined>(undefined)
  useEffect(() => {
    const heading = line.current?.querySelector("h1")
    if (pageKey === undefined || !heading) return
    const before = last.current
    last.current = pageKey
    if (showPage) showPage(pageKey, heading)
    else if (before !== undefined && before !== pageKey) heading.focus({ preventScroll: true })
  }, [pageKey, showPage, line])
}

function ActionButton({ action }: { action: PageAction }) {
  const { label, icon, iconOnly = false, variant, tone, disabled, loading, onSelect } = action
  if (iconOnly) {
    return (
      <IconButton label={label} variant={variant} disabled={disabled} loading={loading} onClick={onSelect}>
        {icon}
      </IconButton>
    )
  }
  return (
    <Button
      variant={variant ?? (tone === "danger" ? "danger-ghost" : "secondary")}
      disabled={disabled}
      loading={loading}
      onClick={onSelect}
    >
      {icon}
      <span className="truncate">{label}</span>
    </Button>
  )
}

function PageHeader({
  title,
  titleRef,
  pageKey,
  onBack,
  status,
  inbox,
  tabs = noTabs,
  tab,
  onTabChange,
  actions = noActions,
  backLabel = pageHeaderLabels.backLabel,
  tabsLabel = pageHeaderLabels.tabsLabel,
  moreLabel = pageHeaderLabels.moreLabel,
  className,
  children,
  ...props
}: PageHeaderProps) {
  const { ref, fit } = useHeaderFit()
  useTitleFocus(ref, pageKey)
  const menu = use(ShellMenuContext)
  const top = menu !== null && !onBack
  const currentTab = tabs.find(({ id }) => id === tab)
  const rest = actions.slice(fit.actions)
  return (
    <header
      data-slot="page-header"
      className={cn(
        "flex min-h-13 min-w-0 shrink-0 flex-wrap items-center gap-x-5 gap-y-1.5 border-b border-border px-5 py-1.5 @max-3xl/app-shell:px-4",
        menu && "@max-3xl/app-shell:gap-x-1 @max-3xl/app-shell:py-1 @max-3xl/app-shell:pe-2",
        className,
      )}
      {...props}
    >
      <div
        ref={ref}
        data-slot="page-header-line"
        className={cn(
          "relative flex min-h-9 min-w-0 flex-[1_1_16rem] items-center gap-x-5",
          menu && "@max-3xl/app-shell:flex-[1_1_9rem]",
        )}
      >
        {top && (
          <span data-slot="page-header-menu" className="-ms-2 -me-3 hidden shrink-0 @max-3xl/app-shell:flex">
            <MenuButton menu={menu} />
          </span>
        )}
        {onBack && (
          <span data-slot="page-header-back" className="-ms-1.5 -me-3 flex shrink-0">
            <IconButton label={backLabel} onClick={onBack}>
              <ArrowLeft aria-hidden className="rtl:-scale-x-100" />
            </IconButton>
          </span>
        )}
        <h1
          ref={titleRef}
          tabIndex={-1}
          dir="auto"
          title={typeof title === "string" ? title : undefined}
          className="min-w-0 truncate rounded-sm text-xl font-medium tracking-tight"
        >
          {title}
        </h1>
        {status && (
          <div
            data-slot="page-header-status"
            dir="auto"
            className="min-w-0 shrink-[2] truncate text-sm text-muted-foreground"
          >
            {status}
          </div>
        )}
        {tabs.length > 0 && (
          <div data-slot="page-header-tabs" className={cn("w-max shrink-0", !fit.tabs && folded)}>
            <SegmentedControl fold="never" aria-label={tabsLabel} value={tab} onValueChange={onTabChange}>
              {tabs.map(({ id, label, disabled }) => (
                <SegmentedControlItem key={id} value={id} disabled={disabled}>
                  {label}
                </SegmentedControlItem>
              ))}
            </SegmentedControl>
          </div>
        )}
        {tabs.length > 0 && !fit.tabs && (
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button variant="ghost" className="w-32 min-w-0 shrink justify-between">
                <span className="min-w-0 truncate">
                  <span className="sr-only">{tabsLabel} </span>
                  {currentTab?.label}
                </span>
                <ChevronDown aria-hidden />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent onCloseAutoFocus={keepMovedFocus}>
              <DropdownMenuRadioGroup value={tab} onValueChange={onTabChange}>
                {tabs.map(({ id, label, disabled }) => (
                  <DropdownMenuRadioItem key={id} value={id} disabled={disabled}>
                    {label}
                  </DropdownMenuRadioItem>
                ))}
              </DropdownMenuRadioGroup>
            </DropdownMenuContent>
          </DropdownMenu>
        )}
        {actions.length > 0 && (
          <div data-slot="page-header-actions" className="ms-auto flex shrink-0 items-center gap-1.5">
            {actions.map((action, index) => (
              <span
                key={action.id}
                data-slot="page-header-action"
                className={cn("flex w-max shrink-0", index >= fit.actions && folded)}
              >
                <ActionButton action={action} />
              </span>
            ))}
            {rest.length > 0 && (
              <MoreMenu
                size="md"
                label={moreLabel}
                items={rest.map(({ id, label, icon, tone, disabled, loading, onSelect }) => ({
                  id,
                  label,
                  icon,
                  tone,
                  disabled: disabled || loading,
                  onSelect,
                }))}
                onCloseAutoFocus={keepMovedFocus}
                className="large:size-9 large:px-0 large:[&_[data-slot=icon-button-label]]:hidden"
              />
            )}
          </div>
        )}
      </div>
      {top && inbox && (
        <div data-slot="page-header-inbox" className="hidden shrink-0 @max-3xl/app-shell:flex">
          {inbox}
        </div>
      )}
      {children && (
        <div data-slot="page-header-extra" className="flex max-w-full min-w-0 flex-wrap items-center gap-1.5">
          {children}
        </div>
      )}
    </header>
  )
}

export { PageHeader }

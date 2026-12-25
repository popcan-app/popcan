import {
  MoreMenu,
  PageHeader,
  SegmentedControl,
  SegmentedControlItem,
  type MoreMenuItem,
  type PageAction,
  type PageTab,
} from "@popcan/ui"
import { isValidElement, use, useEffect, useLayoutEffect, useRef, type ReactNode } from "react"
import { createPortal } from "react-dom"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { announce } from "../lib/announcer"
import { useDocumentTitle } from "../lib/document-title"
import { useNarrow } from "../lib/use-narrow"
import { sectionOf, type SectionId } from "./sections"
import { PageSlotsContext } from "./slots"
import { useShellStatus } from "./status"

export interface HeaderTabs {
  label: string
  value: string
  onChange: (id: string) => void
  items: readonly PageTab[]
}

/** What of a list stands alone on a narrow screen, where it takes the line of the page. */
export interface Inside {
  id: string
  title: ReactNode
  onBack: () => void
  backLabel?: string
  menu?: readonly MoreMenuItem[]
  leading?: ReactNode
}

export interface PageShellProps {
  section: SectionId
  /** Tells pages of one section apart, so that each gets the focus when it opens. */
  pageKey?: string
  title?: ReactNode
  /** Whether the title stands in for a name that is still being read. The name is said when it comes. */
  unnamed?: boolean
  /** Tabs as data stand under the title on a narrow screen and fold into a menu when a wide line is full; anything else stands in a row of its own when it does not fit. */
  tabs?: HeaderTabs | ReactNode
  actions?: readonly PageAction[] | ReactNode
  /** What a page can do besides its one action, behind "More". */
  menu?: readonly MoreMenuItem[]
  leading?: ReactNode
  inside?: Inside
  onBack?: () => void
  backLabel?: string
  status?: ReactNode
  inspector?: ReactNode
  inspectorLabel?: string
  children: ReactNode
}

export function asTabs(tabs: PageShellProps["tabs"]): HeaderTabs | undefined {
  return typeof tabs === "object" && tabs !== null && !isValidElement(tabs) && "items" in tabs ? tabs : undefined
}

export function asActions(actions: PageShellProps["actions"]): readonly PageAction[] | undefined {
  if (!Array.isArray(actions)) return undefined
  const list: readonly unknown[] = actions
  const data = list.every((a) => typeof a === "object" && a !== null && !isValidElement(a) && "onSelect" in a)
  return data ? (list as readonly PageAction[]) : undefined
}

function useSayName(page: string, name: string, unnamed: boolean) {
  const waits = useRef<string>(undefined)
  useEffect(() => {
    const before = waits.current
    waits.current = unnamed ? page : undefined
    if (!unnamed && before === page) announce(name)
  }, [page, name, unnamed])
}

/** A page inside the shell: its header and inspector go to the shell's places, its content stays where it is. */
export function PageShell({ inside, ...page }: PageShellProps) {
  const narrow = useNarrow()
  const {
    section,
    pageKey = section,
    title,
    unnamed = false,
    tabs,
    actions,
    menu,
    leading,
    onBack,
    backLabel = kitProps.pageHeader.backLabel,
    status,
    inspector,
    inspectorLabel = kitProps.appShell.inspectorLabel,
    children,
  } = narrow && inside
    ? {
        ...page,
        tabs: undefined,
        actions: undefined,
        leading: undefined,
        status: undefined,
        menu: undefined,
        backLabel: undefined,
        ...inside,
        pageKey: `${page.pageKey ?? page.section}/${inside.id}`,
      }
    : page
  const slots = use(PageSlotsContext)
  const name = t(`shell.section.${sectionOf(section).id}`)
  useDocumentTitle(typeof title === "string" && title ? title : name, useShellStatus().data?.serverName)
  useSayName(pageKey, typeof title === "string" ? title : name, unnamed)
  const setInspector = slots?.setInspector
  const label = inspector ? inspectorLabel : undefined
  useLayoutEffect(() => {
    setInspector?.(label)
    return () => setInspector?.(undefined)
  }, [setInspector, label])
  const tabData = asTabs(tabs)
  const actionData = asActions(actions)
  const extra = [
    leading,
    tabData ? undefined : (tabs as ReactNode),
    actionData ? undefined : (actions as ReactNode),
    menu?.length,
  ].filter(Boolean)
  const tabsLabel = tabData?.label ?? kitProps.pageHeader.tabsLabel
  const line = (
    <PageHeader
      {...kitProps.pageHeader}
      className={section === "home" ? "max-md:sr-only" : undefined}
      pageKey={pageKey}
      title={title ?? name}
      onBack={onBack}
      backLabel={backLabel}
      status={narrow ? undefined : status}
      inbox={slots?.inbox}
      tabs={narrow ? undefined : tabData?.items}
      tab={tabData?.value}
      onTabChange={tabData?.onChange}
      tabsLabel={tabsLabel}
      actions={actionData}
    >
      {extra.length > 0 ? (
        <>
          {leading}
          {tabData ? null : (tabs as ReactNode)}
          {actionData ? null : (actions as ReactNode)}
          {menu && menu.length > 0 && <MoreMenu label={kitProps.pageHeader.moreLabel} size="md" items={menu} />}
        </>
      ) : undefined}
    </PageHeader>
  )
  const under = narrow && (tabData || status)
  const header = (
    <>
      {line}
      {under && (
        <div className="grid min-w-0 shrink-0 gap-2 border-b border-border px-4 py-2">
          {tabData && (
            <SegmentedControl
              aria-label={tabsLabel}
              value={tabData.value}
              onValueChange={tabData.onChange}
              className="w-full *:flex-1"
            >
              {tabData.items.map(({ id, label: text, disabled }) => (
                <SegmentedControlItem key={id} value={id} disabled={disabled}>
                  {text}
                </SegmentedControlItem>
              ))}
            </SegmentedControl>
          )}
          {status && (
            <div className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]" dir="auto">
              {status}
            </div>
          )}
        </div>
      )}
    </>
  )
  if (!slots)
    return (
      <>
        {header}
        {children}
        {inspector}
      </>
    )
  return (
    <>
      {slots.header && createPortal(header, slots.header)}
      {slots.inspector && inspector ? createPortal(inspector, slots.inspector) : null}
      {children}
    </>
  )
}

/** The header of a page that is not there yet or did not load. The focus waits for the page's own title. */
export function PageStandIn({
  section,
  title,
  children,
}: {
  section?: SectionId
  title?: string
  children: ReactNode
}) {
  const slots = use(PageSlotsContext)
  return (
    <>
      {slots?.header &&
        createPortal(
          <PageHeader
            {...kitProps.pageHeader}
            className={section === "home" ? "max-md:sr-only" : undefined}
            title={section ? t(`shell.section.${section}`) : title}
            inbox={slots.inbox}
          />,
          slots.header,
        )}
      {children}
    </>
  )
}

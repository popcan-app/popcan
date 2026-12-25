import { PageHeader, type PageAction, type PageTab } from "@popcan/ui"
import { isValidElement, use, useEffect, useLayoutEffect, useRef, type ReactNode } from "react"
import { createPortal } from "react-dom"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { announce } from "../lib/announcer"
import { useDocumentTitle } from "../lib/document-title"
import { sectionOf, type SectionId } from "./sections"
import { PageSlotsContext } from "./slots"
import { useShellStatus } from "./status"

export interface HeaderTabs {
  label: string
  value: string
  onChange: (id: string) => void
  items: readonly PageTab[]
}

export interface PageShellProps {
  section: SectionId
  /** Tells pages of one section apart, so that each gets the focus when it opens. */
  pageKey?: string
  title?: ReactNode
  /** Whether the title stands in for a name that is still being read. The name is said when it comes. */
  unnamed?: boolean
  /** Tabs as data fold into a menu when the line is narrow; anything else stands in a row of its own when it does not fit. */
  tabs?: HeaderTabs | ReactNode
  actions?: readonly PageAction[] | ReactNode
  leading?: ReactNode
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
export function PageShell({
  section,
  pageKey = section,
  title,
  unnamed = false,
  tabs,
  actions,
  leading,
  onBack,
  backLabel = kitProps.pageHeader.backLabel,
  status,
  inspector,
  inspectorLabel = kitProps.appShell.inspectorLabel,
  children,
}: PageShellProps) {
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
  ].filter(Boolean)
  const header = (
    <PageHeader
      {...kitProps.pageHeader}
      pageKey={pageKey}
      title={title ?? name}
      onBack={onBack}
      backLabel={backLabel}
      status={status}
      tabs={tabData?.items}
      tab={tabData?.value}
      onTabChange={tabData?.onChange}
      tabsLabel={tabData?.label ?? kitProps.pageHeader.tabsLabel}
      actions={actionData}
    >
      {extra.length > 0 ? (
        <>
          {leading}
          {tabData ? null : (tabs as ReactNode)}
          {actionData ? null : (actions as ReactNode)}
        </>
      ) : undefined}
    </PageHeader>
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
export function PageStandIn({ section, children }: { section: SectionId; children: ReactNode }) {
  const slots = use(PageSlotsContext)
  return (
    <>
      {slots?.header &&
        createPortal(<PageHeader {...kitProps.pageHeader} title={t(`shell.section.${section}`)} />, slots.header)}
      {children}
    </>
  )
}

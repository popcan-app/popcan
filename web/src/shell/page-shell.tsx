import {
  ActivityPanel,
  ActivitySection,
  AppIcon,
  AppWindow,
  CountBadge,
  IconButton,
  LiveRunCard,
  LiveRunStack,
  QueueRow,
  ScheduleRow,
  SearchTrigger,
  Sidebar,
  SidebarBrand,
  SourceList,
  SourceListGroup,
  SourceListItem,
  StatusBar,
  StatusBarItem,
  StatusBarSpacer,
  StatusDot,
  Toolbar,
} from "@popcan/ui"
import { Cylinder, Search } from "lucide-react"
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react"
import { settingsPut, type Run, type Status } from "../api/api.gen"
import { t } from "../i18n"
import { attempt } from "../lib/act"
import { useDocumentTitle } from "../lib/document-title"
import { clock } from "../lib/format"
import { DEFAULT_SIDEBAR, sidebarWidth as prefSidebarWidth } from "../lib/prefs"
import { navigate } from "../lib/router"
import { useDebounced } from "../lib/use-debounced"
import { openCommandPalette } from "./commands"
import { sectionOf, sectionsIn, type Placement, type Section, type SectionId } from "./sections"
import { connectionOf, useShellStatus, type Connection } from "./status"
import { kitProps } from "../i18n/kit.gen"

export interface PageShellProps {
  section: SectionId
  title?: ReactNode
  subtitle?: ReactNode
  leading?: ReactNode
  tabs?: ReactNode
  actions?: ReactNode
  inspector?: ReactNode
  inspectorLabel?: string
  status?: ReactNode
  activity?: boolean
  children: ReactNode
}

function NavItem({ section, current, count }: { section: Section; current: boolean; count: number }) {
  const Icon = section.icon
  const label = t(`shell.section.${section.id}`)
  const badge =
    count > 0 && section.countKey ? (
      <CountBadge count={count} label={t(section.countKey, { count })} tone={section.agent ? "agent-soft" : "brand"} />
    ) : undefined
  return (
    <SourceListItem
      icon={<Icon />}
      label={label}
      selected={current}
      badge={badge}
      onClick={() => navigate(section.path)}
    />
  )
}

const PLACEMENTS: readonly Placement[] = ["main", "yours", "tasks", "develop", "phoneSetup", "account"]

function Navigation({ current, counts }: { current: SectionId; counts: Record<string, number> }) {
  return (
    <SourceList label={t("shell.nav.label")} highlightOnFocus>
      {PLACEMENTS.map((placement) => (
        <SourceListGroup key={placement} label={placement === "main" ? undefined : t(`shell.group.${placement}`)}>
          {sectionsIn(placement).map((s) => (
            <NavItem key={s.id} section={s} current={s.id === current} count={counts[s.id] ?? 0} />
          ))}
        </SourceListGroup>
      ))}
    </SourceList>
  )
}

const CONNECTION_DOT = { connecting: "off", connected: "ok", lost: "error" } as const

export function connectionText(connection: Connection, st: Status | undefined, updated: number | undefined): string {
  if (connection === "connecting") return t("shell.status.connecting")
  if (connection === "connected") return t("shell.status.connected", { host: st?.serverName || st?.host || "…" })
  return updated ? t("shell.status.lostAt", { time: clock(updated / 1000) }) : t("shell.status.lost")
}

function runIcon(run: Run) {
  return <AppIcon name={run.app || run.skill} size="sm" />
}

function Activity({ live, queued, scheduled }: { live: Run[]; queued: Run[]; scheduled: Run[] }) {
  return (
    <ActivityPanel
      {...kitProps.activityPanel}
      counts={{ live: live.length, queued: queued.length, scheduled: scheduled.length }}
    >
      {live.length > 0 ? (
        <LiveRunStack
          {...kitProps.liveRunStack}
          preview={live.slice(1, 4).map((r) => (
            <span key={r.id}>{runIcon(r)}</span>
          ))}
        >
          {live.map((r) => (
            <LiveRunCard
              {...kitProps.liveRunCard}
              key={r.id}
              skill={r.skill}
              agent={r.agent}
              device={r.profile ? t("devices.profiles.user", { id: r.profile }) : t("shell.section.phone")}
              app={r.app ? { name: r.app, icon: runIcon(r) } : undefined}
              steps={r.steps}
              totalSteps={r.total || undefined}
              onWatch={() => navigate(`/phone?display=${r.display}`)}
            />
          ))}
        </LiveRunStack>
      ) : null}
      {queued.length + scheduled.length > 0 ? (
        <ActivitySection {...kitProps.activitySection} label={t("shell.activity.upNext")}>
          {queued.map((r) => (
            <QueueRow key={r.id} icon={runIcon(r)} label={r.skill} description={r.app} position={r.position} />
          ))}
          {scheduled.map((r) => (
            <ScheduleRow {...kitProps.scheduleRow} key={r.id} label={r.skill} description={r.app} time={r.time} />
          ))}
        </ActivitySection>
      ) : null}
    </ActivityPanel>
  )
}

let shownSection: SectionId | undefined

function useHeadingFocus(section: SectionId) {
  const root = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const before = shownSection
    shownSection = section
    if (before === undefined || before === section) return
    const h1 = root.current?.querySelector<HTMLElement>('[data-slot="toolbar-title"] h1')
    if (!h1) return
    h1.tabIndex = -1
    h1.focus({ preventScroll: true })
  }, [section])
  return root
}

const sidebarHeader = (
  <>
    <SidebarBrand logo={<Cylinder />} name="popcan" tagline={t("shell.sidebar.tagline")} />
    <IconButton label={t("shell.sidebar.search")} onClick={openCommandPalette}>
      <Search aria-hidden />
    </IconButton>
  </>
)

export function PageShell({
  section,
  title,
  subtitle,
  leading,
  tabs,
  actions,
  inspector,
  inspectorLabel,
  status,
  activity = true,
  children,
}: PageShellProps) {
  const shell = useShellStatus()
  const st = shell.data
  const connection = connectionOf(shell)
  const [dragged, setDragged] = useState<number | null>(null)
  const sidebarWidth = dragged ?? prefSidebarWidth(st?.prefs)
  const [inspectorWidth, setInspectorWidth] = useState(300)
  const saveWidth = useDebounced(
    (w: number) => void attempt(() => settingsPut({ key: "appearance.sidebarWidth" }, { value: String(w) })),
    600,
  )
  const setSidebarWidth = (w: number) => {
    const next = Math.round(w)
    setDragged(next)
    saveWidth(next)
  }
  const counts = st?.counts ?? {}
  const live = st?.activity.live ?? []
  const queued = st?.activity.queued ?? []
  const scheduled = st?.activity.scheduled ?? []
  const info = sectionOf(section)
  const root = useHeadingFocus(section)
  useDocumentTitle(typeof title === "string" && title ? title : t(`shell.section.${info.id}`), st?.serverName)
  const sidebar = (
    <Sidebar
      header={sidebarHeader}
      dock={activity ? <Activity live={live} queued={queued} scheduled={scheduled} /> : undefined}
    >
      <Navigation current={section} counts={counts} />
    </Sidebar>
  )
  const toolbar = useMemo(
    () => (
      <Toolbar
        title={title ?? t(`shell.section.${info.id}`)}
        subtitle={subtitle}
        leading={leading}
        tabs={tabs}
        actions={
          <>
            <SearchTrigger {...kitProps.searchTrigger} shortcut="⌘K" onClick={openCommandPalette} />
            {actions}
          </>
        }
      />
    ),
    [title, info.id, subtitle, leading, tabs, actions],
  )
  const statusBar = (
    <StatusBar {...kitProps.statusBar}>
      <StatusBarItem role="status" icon={<StatusDot status={CONNECTION_DOT[connection]} label={null} />}>
        {connectionText(connection, st, shell.updated)}
      </StatusBarItem>
      <StatusBarItem className="tabular-nums">
        {t("shell.status.devices", { running: st?.running ? 1 : 0 })}
      </StatusBarItem>
      {status ? <StatusBarItem>{status}</StatusBarItem> : null}
      <StatusBarSpacer />
      {st && st.agents > 0 ? (
        <StatusBarItem icon={<StatusDot status="busy" label={null} />}>
          {t("shell.status.agents", { count: st.agents })}
        </StatusBarItem>
      ) : null}
      {st && st.freeBytes > 0 ? (
        <StatusBarItem className="tabular-nums">
          {t("shell.status.free", { size: Math.floor(st.freeBytes / 1e9) })}
        </StatusBarItem>
      ) : null}
    </StatusBar>
  )
  return (
    <div ref={root} className="h-dvh min-h-0">
      <AppWindow
        {...kitProps.appWindow}
        sidebar={sidebar}
        sidebarSize={{
          width: sidebarWidth,
          onWidthChange: setSidebarWidth,
          min: 220,
          max: 380,
          defaultWidth: DEFAULT_SIDEBAR,
        }}
        toolbar={toolbar}
        inspector={inspector}
        inspectorLabel={inspectorLabel}
        inspectorSize={
          inspector
            ? { width: inspectorWidth, onWidthChange: setInspectorWidth, min: 260, max: 440, defaultWidth: 300 }
            : undefined
        }
        statusBar={statusBar}
      >
        {children}
      </AppWindow>
    </div>
  )
}

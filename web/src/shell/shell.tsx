import { PopcanMark } from "@popcan/brand"
import { appShellSidebar, AppShell, ConnectionBanner, ModeSwitch, ShellBar, Sidebar, SidebarTop } from "@popcan/ui"
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react"
import { settingsPut } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { attempt } from "../lib/act"
import { clock } from "../lib/format"
import { readLastPage, rememberPage, shortcutsOn, sidebarWidth } from "../lib/prefs"
import { followLink, match, navigate, useLocation } from "../lib/router"
import { useDebounced } from "../lib/use-debounced"
import { asksForNew } from "../pages/skills-address"
import { useOpened } from "../stats/opened"
import { openCommandPalette } from "./commands"
import { InboxBell } from "./inbox-bell"
import { PausedLine } from "./paused"
import { modeOf, pageOfMode, type SectionId } from "./sections"
import { Account, Develop, Everyday, usePins } from "./sidebar"
import { PageSlotsContext } from "./slots"
import { connectionOf, useShellStatus } from "./status"

const mark = <PopcanMark size={21} decorative />

const FOLDED = "[&_[data-slot=app-shell-sidebar]]:hidden [&_[data-slot=app-shell-sidebar]+*]:hidden"

const INSPECTOR = { min: 260, max: 440, defaultWidth: 300 }

/** The one window of the panel. It stays while pages come and go; a page fills its header and inspector through PageShell. */
export function Shell({
  section,
  owner,
  children,
}: {
  section: SectionId | undefined
  owner?: string
  children: ReactNode
}) {
  const shell = useShellStatus()
  const status = shell.data
  const location = useLocation()
  const [menuOpen, setMenuOpen] = useState(false)
  const [header, setHeader] = useState<HTMLElement | null>(null)
  const [inspector, setInspectorPlace] = useState<HTMLElement | null>(null)
  const [inspectorLabel, setInspector] = useState<string>()
  const [inspectorWidth, setInspectorWidth] = useState(INSPECTOR.defaultWidth)
  const [folded, setFolded] = useState(false)
  const [dragged, setDragged] = useState<number>()
  const root = useRef<HTMLDivElement>(null)
  const saveWidth = useDebounced(
    (w: number) => void attempt(() => settingsPut({ key: "appearance.sidebarWidth" }, { value: String(w) })),
    600,
  )
  const pins = usePins(status?.prefs, shell.reload)
  useOpened(section)
  const mode = section ? modeOf(section) : "everyday"
  const skills = match("/skills/*", location)
  const dialog = skills !== null && asksForNew(skills.query)
  const lost = connectionOf(shell) === "lost"

  useEffect(() => {
    if (section && !dialog) rememberPage(location, mode)
  }, [section, dialog, location, mode])
  useLayoutEffect(() => {
    if (!section) return
    const content = root.current?.querySelector('[data-slot="app-shell-content"]')
    content?.scrollTo(0, 0)
    content?.parentElement?.scrollTo(0, 0)
  }, [section])

  const go = useCallback((path: string) => {
    setMenuOpen(false)
    navigate(path)
  }, [])
  const inbox = useMemo(() => <InboxBell size="lg" status={status} go={go} />, [status, go])
  const slots = useMemo(() => ({ header, inspector, setInspector, setFolded, inbox }), [header, inspector, inbox])
  const top = {
    mark,
    onSearch: openCommandPalette,
    searchShortcut: shortcutsOn(status?.prefs) ? "Meta+K Control+K" : undefined,
  }
  const sidebar = (
    <Sidebar
      variant="quiet"
      onClick={followLink}
      header={
        <SidebarTop
          {...kitProps.sidebarTop}
          {...top}
          inbox={<InboxBell status={status} go={go} />}
          modes={
            <ModeSwitch
              {...kitProps.modeSwitch}
              mode={mode}
              onModeChange={(next) => navigate(pageOfMode(next, readLastPage(next)))}
            />
          }
        />
      }
      footer={<Account status={status} owner={owner} reload={shell.reload} go={go} />}
    >
      {mode === "develop" ? (
        <Develop status={status} section={section} go={go} />
      ) : (
        <Everyday status={status} failed={lost} section={section} location={location} pins={pins} go={go} />
      )}
    </Sidebar>
  )
  return (
    <PageSlotsContext value={slots}>
      <div ref={root} className="h-dvh min-h-0">
        <AppShell
          {...kitProps.appShell}
          className={folded ? FOLDED : undefined}
          sidebar={sidebar}
          sidebarWidth={dragged ?? sidebarWidth(status?.prefs)}
          onSidebarWidthChange={(w) => {
            const next = Math.min(appShellSidebar.max, Math.max(appShellSidebar.min, Math.round(w)))
            setDragged(next)
            saveWidth(next)
          }}
          bar={
            section === "home" ? (
              <ShellBar {...kitProps.shellBar} {...top} onClick={followLink} inbox={inbox} />
            ) : undefined
          }
          banner={
            lost ? (
              <ConnectionBanner {...kitProps.connectionBanner} onRetry={shell.reload}>
                {shell.updated ? t("shell.connection.since", { time: clock(shell.updated / 1000) }) : undefined}
              </ConnectionBanner>
            ) : status?.prefs?.["agents.work"] === "false" ? (
              <PausedLine go={go} />
            ) : undefined
          }
          header={<div ref={setHeader} className="contents" />}
          inspector={inspectorLabel === undefined ? undefined : <div ref={setInspectorPlace} className="contents" />}
          inspectorLabel={inspectorLabel ?? kitProps.appShell.inspectorLabel}
          inspectorSize={{ ...INSPECTOR, width: inspectorWidth, onWidthChange: setInspectorWidth }}
          menuOpen={menuOpen}
          onMenuOpenChange={setMenuOpen}
        >
          {children}
        </AppShell>
      </div>
    </PageSlotsContext>
  )
}

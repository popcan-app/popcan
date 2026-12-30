import { CommandPalette, type PaletteCommand } from "@popcan/ui"
import { ArrowUp, Phone, Plus, Smartphone } from "lucide-react"
import { useEffect, useSyncExternalStore } from "react"
import { deleteSession } from "./session"
import { t } from "../i18n"
import { shortcutsOn } from "../lib/prefs"
import { navigate } from "../lib/router"
import { helpShown, useHelp } from "./help"
import { useShellStatus } from "./status"
import { pagesToFind, placeOf, settingsPath } from "../pages/settings/map"
import { SECTIONS, sectionThere } from "./sections"
import { kitProps } from "../i18n/kit.gen"

let open = false
const listeners = new Set<() => void>()
function set(v: boolean) {
  open = v
  for (const l of listeners) l()
}
export function openCommandPalette() {
  set(true)
}

export function Commands() {
  const isOpen = useSyncExternalStore(
    (l) => {
      listeners.add(l)
      return () => listeners.delete(l)
    },
    () => open,
    () => false,
  )
  const status = useShellStatus().data
  const shortcuts = shortcutsOn(status?.prefs)
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (shortcuts && (e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault()
        set(!open)
      }
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  }, [shortcuts])
  const help = helpShown(useHelp().data)
  const go: PaletteCommand[] = SECTIONS.filter((s) => (help || s.id !== "help") && sectionThere(s.id, status)).map(
    (s) => {
      const Icon = s.icon
      return { id: `go:${s.path}`, label: t(`shell.section.${s.id}`), icon: <Icon /> }
    },
  )
  go.splice(
    go.findIndex((c) => c.id === "go:/apps") + 1,
    0,
    { id: "go:/apps/updates", label: t("apps.updates.title"), icon: <ArrowUp /> },
    { id: "go:/apps/file", label: t("apps.add.file"), icon: <Plus /> },
  )
  go.splice(go.findIndex((c) => c.id === "go:/phone") + 1, 0, {
    id: "go:/phone/screen",
    label: t("apps.phone.screen.title"),
    icon: <Smartphone />,
  })
  go.splice(go.findIndex((c) => c.id === "go:/calls") + 1, 0, {
    id: "go:/calls/numbers",
    label: t("inbox.calls.tabs.numbers"),
    icon: <Phone />,
  })
  const settings: PaletteCommand[] = pagesToFind([]).map((id) => ({
    id: `go:${settingsPath(id)}`,
    label: t(placeOf(id).label),
    description: t(placeOf(id).about),
  }))
  const actions: PaletteCommand[] = [{ id: "signout", label: t("commands.signOut") }]
  return (
    <CommandPalette
      {...kitProps.commandPalette}
      open={isOpen}
      onOpenChange={set}
      label={t("commands.label")}
      placeholder={t("commands.placeholder")}
      emptyText={t("commands.empty")}
      groups={[
        { id: "go", label: t("commands.group.go"), items: go },
        { id: "settings", label: t("shell.section.settings"), items: settings },
        { id: "actions", label: t("commands.group.actions"), items: actions },
      ]}
      onSelect={(id) => {
        set(false)
        if (id.startsWith("go:")) navigate(id.slice(3))
        else if (id === "signout") void deleteSession()
      }}
    />
  )
}

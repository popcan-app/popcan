import { CommandPalette, type PaletteCommand } from "@popcan/ui"
import { ArrowUp, Plus, Smartphone } from "lucide-react"
import { useEffect, useSyncExternalStore } from "react"
import { deleteSession } from "./session"
import { t } from "../i18n"
import { shortcutsOn } from "../lib/prefs"
import { navigate } from "../lib/router"
import { useShellStatus } from "./status"
import { SECTIONS } from "./sections"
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
  const shortcuts = shortcutsOn(useShellStatus().data?.prefs)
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
  const go: PaletteCommand[] = SECTIONS.map((s) => {
    const Icon = s.icon
    return { id: `go:${s.path}`, label: t(`shell.section.${s.id}`), icon: <Icon /> }
  })
  go.splice(
    go.findIndex((c) => c.id === "go:/apps") + 1,
    0,
    { id: "go:/apps/phone", label: t("apps.phone.title"), icon: <Smartphone /> },
    { id: "go:/apps/phone/screen", label: t("apps.phone.screen.title"), icon: <Smartphone /> },
    { id: "go:/apps/updates", label: t("apps.updates.title"), icon: <ArrowUp /> },
    { id: "go:/apps/install", label: t("apps.install.title"), icon: <Plus /> },
  )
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

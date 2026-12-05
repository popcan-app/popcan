import { CommandPalette, type PaletteCommand } from "@popcan/ui"
import { useEffect, useSyncExternalStore } from "react"
import { deleteSession } from "./session"
import { t } from "../i18n"
import { navigate } from "../lib/router"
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
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault()
        set(!open)
      }
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  }, [])
  const go: PaletteCommand[] = SECTIONS.map((s) => {
    const Icon = s.icon
    return { id: `go:${s.path}`, label: t(`shell.section.${s.id}`), icon: <Icon /> }
  })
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

import type { LauncherApp } from "./launcher-order"

export interface LauncherHandlers {
  onOpen?: (app: LauncherApp) => void
  onStop?: (app: LauncherApp) => void
  onUninstall?: (app: LauncherApp) => void
  onBlockedChange?: (app: LauncherApp, blocked: boolean) => void
}

export interface LauncherLabels {
  open: string
  stop: string
  uninstall: string
  block: string
  unblock: string
  running: string
  blocked: string
  more: (name: string) => string
  hiddenTiles: (count: number) => string
  showAll: string
  empty: string
}

export const defaultLauncherLabels: LauncherLabels = {
  open: "Open",
  stop: "Stop",
  uninstall: "Uninstall",
  block: "Block",
  unblock: "Unblock",
  running: "Running",
  blocked: "Blocked",
  more: (name) => `More for ${name}`,
  hiddenTiles: (count) => `${count} more`,
  showAll: "Show all",
  empty: "No apps",
}

export type TileActionId = "open" | "stop" | "uninstall" | "block"

export interface TileAction {
  id: TileActionId
  label: string
  danger: boolean
  disabled: boolean
  separatorBefore: boolean
  run: () => void
}

export function tileActions(app: LauncherApp, handlers: LauncherHandlers, labels: LauncherLabels): TileAction[] {
  const actions: TileAction[] = []
  const { onOpen, onStop, onUninstall, onBlockedChange } = handlers
  if (onOpen) {
    actions.push({
      id: "open",
      label: labels.open,
      danger: false,
      disabled: false,
      separatorBefore: false,
      run: () => onOpen(app),
    })
  }
  if (onStop) {
    actions.push({
      id: "stop",
      label: labels.stop,
      danger: false,
      disabled: !app.running,
      separatorBefore: false,
      run: () => onStop(app),
    })
  }
  if (onBlockedChange) {
    actions.push({
      id: "block",
      label: app.blocked ? labels.unblock : labels.block,
      danger: false,
      disabled: false,
      separatorBefore: actions.length > 0,
      run: () => onBlockedChange(app, !app.blocked),
    })
  }
  if (onUninstall) {
    actions.push({
      id: "uninstall",
      label: labels.uninstall,
      danger: true,
      disabled: Boolean(app.system),
      separatorBefore: actions.length > 0 && !onBlockedChange,
      run: () => onUninstall(app),
    })
  }
  return actions
}

export type StageControlId =
  | "back"
  | "home"
  | "recents"
  | "sound"
  | "more"
  | "volumeUp"
  | "volumeDown"
  | "power"
  | "rotate"
  | "keyboard"
  | "clipboardPaste"
  | "clipboardCopy"
  | "screenshot"
  | "fullscreen"

export interface StageControlsLabels extends Record<StageControlId, string> {
  label: string
}

export const stageControlsLabels: StageControlsLabels = {
  label: "Phone controls",
  back: "Back",
  home: "Home",
  recents: "Recents",
  sound: "Sound",
  more: "More controls",
  volumeUp: "Volume up",
  volumeDown: "Volume down",
  power: "Power",
  rotate: "Rotate",
  keyboard: "Type on the phone",
  clipboardPaste: "Paste to the phone",
  clipboardCopy: "Copy from the phone",
  screenshot: "Screenshot",
  fullscreen: "Full screen",
}

export type DisabledReasons = Partial<Record<StageControlId, string>>

export function disabledReason(
  id: StageControlId,
  reasons: DisabledReasons | undefined,
  all: string | undefined,
  handled: boolean,
): string | undefined {
  return reasons?.[id] ?? all ?? (handled ? undefined : "")
}

export function labelFor(id: StageControlId, labels: Partial<Record<StageControlId, string>> | undefined): string {
  const custom = labels?.[id]
  return custom === undefined || custom.trim() === "" ? stageControlsLabels[id] : custom
}

export type KeyboardMode = "device" | "passthrough"

export const keyboardModes: readonly KeyboardMode[] = ["device", "passthrough"]

export const keyboardModeLabels: Record<KeyboardMode, string> = {
  device: "On-screen keyboard",
  passthrough: stageControlsLabels.keyboard,
}

export function isKeyboardMode(value: string): value is KeyboardMode {
  return keyboardModes.some((mode) => mode === value)
}

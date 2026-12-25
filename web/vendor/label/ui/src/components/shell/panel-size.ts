export interface PanelSize {
  width: number
  onWidthChange?: (width: number) => void
  min?: number
  max?: number
  defaultWidth?: number
  label?: string
}

export function panelWidth(width: number): string {
  return `${Math.max(0, width) / 16}rem`
}

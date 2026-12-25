export interface HeaderSizes {
  width: number
  lead: number
  title: number
  status: number
  tabs: number
  picker: number
  more: number
  gap: number
  actionGap: number
  actions: readonly number[]
}

export interface HeaderFit {
  tabs: boolean
  actions: number
}

const titleShare = 0.5
const statusShare = 0.25

function actionsThatFit({ actions, actionGap, more }: HeaderSizes, room: number): number {
  for (let shown = actions.length; shown > 0; shown--) {
    const parts = actions.slice(0, shown)
    if (shown < actions.length) parts.push(more)
    const need = parts.reduce((sum, part) => sum + part, 0) + actionGap * (parts.length - 1)
    if (need <= room) return shown
  }
  return 0
}

/** The title keeps up to half of the line, then the tabs fold when they would push out the first action. */
export function fitHeader(sizes: HeaderSizes): HeaderFit {
  const { width, lead, title, status, tabs, picker, more, gap, actionGap, actions } = sizes
  if (!(width > 0)) return { tabs: true, actions: actions.length }
  const fixed =
    lead + Math.min(title, width * titleShare) + (status > 0 ? gap + Math.min(status, width * statusShare) : 0)
  const roomBeside = (part: number) => width - fixed - (part > 0 ? gap + part : 0) - (actions.length > 0 ? gap : 0)
  const first = actions.length === 0 ? 0 : (actions[0] ?? 0) + (actions.length > 1 ? actionGap + more : 0)
  const row = tabs <= picker || roomBeside(tabs) >= first
  return { tabs: row, actions: actionsThatFit(sizes, roomBeside(row ? tabs : picker)) }
}

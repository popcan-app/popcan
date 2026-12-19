export const popover =
  "z-50 min-w-0 rounded-xl bg-popover/90 text-popover-foreground shadow-float inset-ring inset-ring-border/80 backdrop-blur-glass backdrop-saturate-150 animate-pop-in data-[state=closed]:animate-pop-out data-[side=bottom]:[--pop-y:-4px] data-[side=top]:[--pop-y:4px] data-[side=left]:[--pop-x:4px] data-[side=right]:[--pop-x:-4px]"

export const menuContent = `${popover} rounded-lg-plus max-w-80 min-w-50 overflow-x-hidden overflow-y-auto p-1.25 [scrollbar-width:thin]`

export const menuItem =
  "relative flex min-h-7 min-w-0 items-center gap-2.5 rounded-sm-plus px-2.5 text-sm outline-hidden select-none data-highlighted:bg-primary data-highlighted:text-primary-foreground data-disabled:opacity-45 [&_svg]:size-4 [&_svg]:shrink-0 [&_svg]:text-muted-foreground data-highlighted:[&_svg]:text-current"

export const menuItemDanger =
  "text-danger data-highlighted:bg-danger data-highlighted:text-danger-foreground [&_svg]:text-current"

export const menuItemIcon = "[&_svg]:size-3.5 [&_svg]:text-current"

export const menuInset = "ps-8.5"

export const menuIndicator = "absolute start-2.5 grid size-3.5 place-items-center"

export const menuLabel = "px-2.5 pt-1.5 pb-1 text-label font-semibold text-muted-foreground [overflow-wrap:anywhere]"

export const menuSeparator = "mx-1.5 my-1 h-px bg-border"

export const menuShortcut =
  "ms-auto shrink-0 rounded-sm bg-foreground/7 px-1.25 py-0.75 font-sans text-2xs leading-none font-medium text-muted-foreground tabular-nums in-data-highlighted:bg-current/18 in-data-highlighted:text-current"

export const scrim =
  "fixed inset-0 z-50 bg-dim animate-fade-in data-[state=closed]:animate-fade-out motion-safe:backdrop-blur-[2px]"

export const dialogSizes = { sm: "max-w-sm", md: "max-w-115", lg: "max-w-2xl" } as const

export const dialogBox =
  "fixed inset-0 z-50 m-auto flex h-fit max-h-[85dvh] w-[calc(100%-1.5rem)] min-w-0 flex-col overflow-hidden rounded-2xl bg-popover text-popover-foreground shadow-overlay inset-ring inset-ring-border/70 outline-hidden animate-dialog-in data-[state=closed]:animate-dialog-out [--pop-y:8px]"

export const dialogPanel =
  "mt-[10dvh] mb-auto max-h-[80dvh] rounded-3xl squircle-strong bg-popover/96 shadow-dialog inset-ring-0 backdrop-blur-glass backdrop-saturate-150 [&_[data-variant=secondary]]:bg-hover [&_[data-variant=secondary]]:shadow-none"

export const dialogActions =
  "flex flex-wrap items-center justify-end gap-2 *:data-[slot=button]:min-h-8 *:data-[slot=button]:rounded-lg *:data-[slot=button]:px-3.5"

export const dialogTitle = "text-md font-semibold tracking-[-0.01em] [overflow-wrap:anywhere]"

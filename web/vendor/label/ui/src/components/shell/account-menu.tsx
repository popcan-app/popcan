import { ChevronsUpDown } from "lucide-react"
import { Fragment, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "../dropdown-menu"
import type { MoreMenuItem } from "../more-menu"
import { keepMovedFocus } from "./shell-context"

export interface AccountMenuItem extends MoreMenuItem {
  note?: string
}

export interface AccountMenuLabels {
  accountLabel: string
}

export const accountMenuLabels: AccountMenuLabels = {
  accountLabel: "Account menu",
}

export interface AccountMenuProps extends Omit<ComponentProps<"div">, "children">, Partial<AccountMenuLabels> {
  name: string
  server?: string
  avatar?: ReactNode
  items: readonly AccountMenuItem[]
  action?: ReactNode
  defaultOpen?: boolean
}

function initial(name: string): string {
  const [first] = new Intl.Segmenter().segment(name.trim())
  return first?.segment.toUpperCase() ?? ""
}

function AccountMenu({
  name,
  server,
  avatar,
  items,
  action,
  defaultOpen,
  accountLabel = accountMenuLabels.accountLabel,
  className,
  ...props
}: AccountMenuProps) {
  return (
    <div data-slot="account-menu" className={cn("flex min-w-0 items-center gap-1", className)} {...props}>
      <DropdownMenu defaultOpen={defaultOpen}>
        <DropdownMenuTrigger asChild>
          <button
            type="button"
            data-slot="account-menu-trigger"
            className="flex min-h-9 min-w-0 flex-1 items-center gap-2.5 rounded-md-plus px-1.5 py-1 text-start hover:bg-hover data-[state=open]:bg-selected"
          >
            <span
              aria-hidden
              className="grid size-6.5 shrink-0 place-items-center overflow-hidden rounded-full bg-foreground/12 text-xs font-semibold"
            >
              {avatar ?? initial(name)}
            </span>
            <span className="grid min-w-0 flex-1 leading-tight">
              <span className="truncate text-sm font-medium" dir="auto" title={name}>
                {name}
              </span>
              {server && (
                <span className="truncate text-2xs text-muted-foreground" dir="auto" title={server}>
                  {server}
                </span>
              )}
            </span>
            <span className="sr-only">{accountLabel}</span>
            <ChevronsUpDown aria-hidden className="size-3.5 shrink-0 text-muted-foreground" />
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuContent side="top" onCloseAutoFocus={keepMovedFocus} className="w-60">
          {items.map((item, index) => (
            <Fragment key={item.id}>
              {item.separated && index > 0 && <DropdownMenuSeparator />}
              <DropdownMenuItem tone={item.tone} disabled={item.disabled} onSelect={item.onSelect}>
                {item.icon}
                <span className="min-w-0 flex-1 truncate" dir="auto" title={item.label}>
                  {item.label}
                </span>
                {item.note && (
                  <span
                    data-slot="account-menu-note"
                    className="max-w-1/2 shrink-0 truncate ps-2 text-xs text-muted-foreground tabular-nums in-data-highlighted:text-current"
                  >
                    {item.note}
                  </span>
                )}
              </DropdownMenuItem>
            </Fragment>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
      {action}
    </div>
  )
}

export { AccountMenu }

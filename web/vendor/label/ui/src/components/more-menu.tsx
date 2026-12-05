import { Ellipsis } from "lucide-react"
import { Fragment, type ReactNode } from "react"
import { IconButton, type IconButtonProps } from "./button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  type DropdownMenuContentProps,
} from "./dropdown-menu"

export interface MoreMenuItem {
  id: string
  label: string
  icon?: ReactNode
  tone?: "default" | "danger"
  disabled?: boolean
  separated?: boolean
  onSelect: () => void
}

export interface MoreMenuProps extends Omit<IconButtonProps, "children" | "onSelect"> {
  label: string
  items?: readonly MoreMenuItem[]
  icon?: ReactNode
  align?: DropdownMenuContentProps["align"]
  open?: boolean
  defaultOpen?: boolean
  onOpenChange?: (open: boolean) => void
  onCloseAutoFocus?: DropdownMenuContentProps["onCloseAutoFocus"]
  children?: ReactNode
}

const noItems: readonly MoreMenuItem[] = []
const ellipsis = <Ellipsis aria-hidden />

function MoreMenu({
  label,
  items = noItems,
  icon = ellipsis,
  align = "end",
  open,
  defaultOpen,
  onOpenChange,
  onCloseAutoFocus,
  size = "sm",
  variant = "ghost",
  children,
  ...props
}: MoreMenuProps) {
  return (
    <DropdownMenu open={open} defaultOpen={defaultOpen} onOpenChange={onOpenChange}>
      <DropdownMenuTrigger asChild>
        <IconButton data-slot="more-menu" label={label} size={size} variant={variant} {...props}>
          {icon}
        </IconButton>
      </DropdownMenuTrigger>
      <DropdownMenuContent align={align} onCloseAutoFocus={onCloseAutoFocus}>
        {items.map((item, index) => (
          <Fragment key={item.id}>
            {item.separated && index > 0 && <DropdownMenuSeparator />}
            <DropdownMenuItem tone={item.tone} disabled={item.disabled} onSelect={item.onSelect}>
              {item.icon}
              {item.label}
            </DropdownMenuItem>
          </Fragment>
        ))}
        {children}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

export { MoreMenu }

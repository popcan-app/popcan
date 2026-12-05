import { Check, ChevronRight } from "lucide-react"
import { ContextMenu as ContextMenuPrimitive } from "radix-ui"
import type { ComponentProps, ReactNode } from "react"
import {
  menuContent,
  menuIndicator,
  menuInset,
  menuItem,
  menuItemDanger,
  menuItemIcon,
  menuLabel,
  menuSeparator,
  menuShortcut,
} from "../lib/overlay"
import { cn } from "../lib/utils"

const ContextMenu = ContextMenuPrimitive.Root
const ContextMenuTrigger = ContextMenuPrimitive.Trigger
const ContextMenuGroup = ContextMenuPrimitive.Group
const ContextMenuRadioGroup = ContextMenuPrimitive.RadioGroup
const ContextMenuSub = ContextMenuPrimitive.Sub

function ItemText({ children, shortcut }: { children: ReactNode; shortcut?: string }) {
  return (
    <>
      {typeof children === "string" ? (
        <span className="min-w-0 flex-1 truncate" dir="auto" title={children}>
          {children}
        </span>
      ) : (
        children
      )}
      {shortcut && <kbd className={menuShortcut}>{shortcut}</kbd>}
    </>
  )
}

export type ContextMenuContentProps = ComponentProps<typeof ContextMenuPrimitive.Content>

function ContextMenuContent({ className, ...props }: ContextMenuContentProps) {
  return (
    <ContextMenuPrimitive.Portal>
      <ContextMenuPrimitive.Content
        data-slot="context-menu"
        collisionPadding={8}
        className={cn(
          menuContent,
          "max-h-(--radix-context-menu-content-available-height) origin-(--radix-context-menu-content-transform-origin)",
          className,
        )}
        {...props}
      />
    </ContextMenuPrimitive.Portal>
  )
}

export interface ContextMenuItemProps extends ComponentProps<typeof ContextMenuPrimitive.Item> {
  shortcut?: string
  tone?: "default" | "danger"
  inset?: boolean
}

function ContextMenuItem({ className, shortcut, tone = "default", inset, children, ...props }: ContextMenuItemProps) {
  return (
    <ContextMenuPrimitive.Item
      data-slot="context-menu-item"
      className={cn(menuItem, menuItemIcon, tone === "danger" && menuItemDanger, inset && menuInset, className)}
      {...props}
    >
      <ItemText shortcut={shortcut}>{children}</ItemText>
    </ContextMenuPrimitive.Item>
  )
}

export interface ContextMenuCheckboxItemProps extends ComponentProps<typeof ContextMenuPrimitive.CheckboxItem> {
  shortcut?: string
}

function ContextMenuCheckboxItem({ className, shortcut, children, ...props }: ContextMenuCheckboxItemProps) {
  return (
    <ContextMenuPrimitive.CheckboxItem
      data-slot="context-menu-checkbox-item"
      className={cn(menuItem, menuItemIcon, menuInset, className)}
      {...props}
    >
      <span className={menuIndicator}>
        <ContextMenuPrimitive.ItemIndicator>
          <Check aria-hidden />
        </ContextMenuPrimitive.ItemIndicator>
      </span>
      <ItemText shortcut={shortcut}>{children}</ItemText>
    </ContextMenuPrimitive.CheckboxItem>
  )
}

export type ContextMenuRadioItemProps = ComponentProps<typeof ContextMenuPrimitive.RadioItem>

function ContextMenuRadioItem({ className, children, ...props }: ContextMenuRadioItemProps) {
  return (
    <ContextMenuPrimitive.RadioItem
      data-slot="context-menu-radio-item"
      className={cn(menuItem, menuItemIcon, menuInset, className)}
      {...props}
    >
      <span className={menuIndicator}>
        <ContextMenuPrimitive.ItemIndicator className="size-1.5 rounded-full bg-current" />
      </span>
      <ItemText>{children}</ItemText>
    </ContextMenuPrimitive.RadioItem>
  )
}

export type ContextMenuLabelProps = ComponentProps<typeof ContextMenuPrimitive.Label>

function ContextMenuLabel({ className, ...props }: ContextMenuLabelProps) {
  return <ContextMenuPrimitive.Label data-slot="context-menu-label" className={cn(menuLabel, className)} {...props} />
}

export type ContextMenuSeparatorProps = ComponentProps<typeof ContextMenuPrimitive.Separator>

function ContextMenuSeparator({ className, ...props }: ContextMenuSeparatorProps) {
  return (
    <ContextMenuPrimitive.Separator
      data-slot="context-menu-separator"
      className={cn(menuSeparator, className)}
      {...props}
    />
  )
}

export type ContextMenuSubTriggerProps = ComponentProps<typeof ContextMenuPrimitive.SubTrigger>

function ContextMenuSubTrigger({ className, children, ...props }: ContextMenuSubTriggerProps) {
  return (
    <ContextMenuPrimitive.SubTrigger
      data-slot="context-menu-sub-trigger"
      className={cn(menuItem, menuItemIcon, "data-[state=open]:bg-selected", className)}
      {...props}
    >
      <ItemText>{children}</ItemText>
      <ChevronRight aria-hidden className="ms-auto rtl:rotate-180" />
    </ContextMenuPrimitive.SubTrigger>
  )
}

export type ContextMenuSubContentProps = ComponentProps<typeof ContextMenuPrimitive.SubContent>

function ContextMenuSubContent({ className, ...props }: ContextMenuSubContentProps) {
  return (
    <ContextMenuPrimitive.Portal>
      <ContextMenuPrimitive.SubContent
        data-slot="context-menu-sub-content"
        collisionPadding={8}
        className={cn(
          menuContent,
          "max-h-(--radix-context-menu-content-available-height) origin-(--radix-context-menu-content-transform-origin)",
          className,
        )}
        {...props}
      />
    </ContextMenuPrimitive.Portal>
  )
}

export {
  ContextMenu,
  ContextMenuCheckboxItem,
  ContextMenuContent,
  ContextMenuGroup,
  ContextMenuItem,
  ContextMenuLabel,
  ContextMenuRadioGroup,
  ContextMenuRadioItem,
  ContextMenuSeparator,
  ContextMenuSub,
  ContextMenuSubContent,
  ContextMenuSubTrigger,
  ContextMenuTrigger,
}

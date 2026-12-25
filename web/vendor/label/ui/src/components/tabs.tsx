import { motion } from "motion/react"
import { Tabs as TabsPrimitive } from "radix-ui"
import { createContext, use, useId, useMemo, type ComponentProps } from "react"
import { useControllable } from "../lib/use-controllable"
import { cn } from "../lib/utils"
import { spring } from "../motion/tokens"

const TabsContext = createContext({ id: "", value: "" })

export type TabsProps = ComponentProps<typeof TabsPrimitive.Root>

function Tabs({ value, defaultValue, onValueChange, className, ...props }: TabsProps) {
  const id = useId()
  const [current, setCurrent] = useControllable(value, defaultValue ?? "", onValueChange)
  const context = useMemo(() => ({ id, value: current }), [id, current])
  return (
    <TabsContext value={context}>
      <TabsPrimitive.Root
        data-slot="tabs"
        value={current}
        onValueChange={setCurrent}
        className={cn("flex min-w-0 flex-col gap-3", className)}
        {...props}
      />
    </TabsContext>
  )
}

export type TabsListProps = ComponentProps<typeof TabsPrimitive.List>

function TabsList({ className, ...props }: TabsListProps) {
  return (
    <TabsPrimitive.List
      data-slot="tabs-list"
      className={cn(
        "inline-flex max-w-full min-w-0 items-stretch self-start overflow-x-auto rounded-lg bg-hover p-0.5 [scrollbar-width:none]",
        className,
      )}
      {...props}
    />
  )
}

export type TabsTriggerProps = ComponentProps<typeof TabsPrimitive.Trigger>

function TabsTrigger({ className, children, value, ...props }: TabsTriggerProps) {
  const tabs = use(TabsContext)
  return (
    <TabsPrimitive.Trigger
      data-slot="tabs-trigger"
      value={value}
      className={cn(
        "relative isolate inline-flex min-h-6 max-w-full shrink-0 items-center justify-center gap-1.5 rounded-md px-2.5 text-sm font-medium whitespace-nowrap text-muted-foreground",
        "data-[state=active]:text-foreground not-disabled:hover:text-foreground disabled:opacity-45 [&_svg]:size-4 [&_svg]:shrink-0",
        className,
      )}
      {...props}
    >
      {tabs.value === value && (
        <motion.span
          layoutId={`${tabs.id}-indicator`}
          transition={spring.indicator}
          aria-hidden
          data-slot="tabs-indicator"
          className="absolute inset-0 -z-10 rounded-md bg-indicator shadow-indicator"
        />
      )}
      {typeof children === "string" ? <span className="truncate">{children}</span> : children}
    </TabsPrimitive.Trigger>
  )
}

export type TabsContentProps = ComponentProps<typeof TabsPrimitive.Content>

function TabsContent({ className, ...props }: TabsContentProps) {
  return <TabsPrimitive.Content data-slot="tabs-content" className={cn("min-w-0", className)} {...props} />
}

export { Tabs, TabsContent, TabsList, TabsTrigger }

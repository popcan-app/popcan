import { Database } from "lucide-react"
import { Tabs as TabsPrimitive } from "radix-ui"
import type { ComponentProps, ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"

export interface FileTab {
  name: string
  description?: string
  disabled?: boolean
}

export interface FileTabsProps extends Omit<
  ComponentProps<typeof TabsPrimitive.Root>,
  "value" | "defaultValue" | "onValueChange" | "children"
> {
  label: string
  files: readonly FileTab[]
  value?: string
  defaultValue?: string
  onValueChange?: (name: string) => void
  children?: ReactNode
}

function FileTabs({ label, files, value, defaultValue, onValueChange, className, children, ...props }: FileTabsProps) {
  const [current, setCurrent] = useControllable(value, defaultValue ?? files[0]?.name ?? "", onValueChange)
  return (
    <TabsPrimitive.Root
      data-slot="file-tabs"
      value={current}
      onValueChange={setCurrent}
      className={cn("flex min-w-0 flex-col", className)}
      {...props}
    >
      <TabsPrimitive.List
        data-slot="file-tabs-list"
        aria-label={label}
        className="flex max-w-full min-w-0 items-end gap-0.5 overflow-x-auto border-b border-border px-2.5 pt-1.5 [scrollbar-width:none]"
      >
        {files.map((file) => (
          <TabsPrimitive.Trigger
            key={file.name}
            data-slot="file-tabs-trigger"
            value={file.name}
            disabled={file.disabled}
            {...(children === undefined && { "aria-controls": undefined })}
            title={file.description ? `${file.name} · ${file.description}` : file.name}
            className="inline-flex min-h-7.5 max-w-56 min-w-0 shrink-0 items-center gap-1.5 rounded-t-md px-2.5 text-sm text-muted-foreground outline-hidden not-disabled:hover:text-foreground focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring disabled:opacity-45 data-[state=active]:bg-muted data-[state=active]:text-foreground"
          >
            <Database aria-hidden className="size-3.5 shrink-0" />
            <span className="min-w-0 truncate font-mono text-xs">{file.name}</span>
          </TabsPrimitive.Trigger>
        ))}
      </TabsPrimitive.List>
      {children !== undefined && current !== "" && (
        <TabsPrimitive.Content data-slot="file-tabs-content" value={current} className="min-w-0 outline-hidden">
          {children}
        </TabsPrimitive.Content>
      )}
    </TabsPrimitive.Root>
  )
}

export { FileTabs }

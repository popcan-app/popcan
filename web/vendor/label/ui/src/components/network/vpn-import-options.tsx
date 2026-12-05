import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { SettingsIcon } from "../settings/settings-layout"

export interface VpnImportOption {
  id: string
  title: string
  description?: string
  icon?: ReactNode
  disabled?: boolean
}

export interface VpnImportOptionsProps extends Omit<ComponentProps<"section">, "children" | "title"> {
  title: string
  options: readonly VpnImportOption[]
  onImport: (id: string) => void
}

function VpnImportOptions({ title, options, onImport, className, ...props }: VpnImportOptionsProps) {
  return (
    <section data-slot="vpn-import-options" className={cn("grid min-w-0 gap-1.5", className)} {...props}>
      <h2 className="px-1 text-2xs font-semibold text-muted-foreground">{title}</h2>
      <ul className="grid min-w-0 grid-cols-[repeat(auto-fill,minmax(13.75rem,1fr))] gap-2.5">
        {options.map((option) => (
          <li key={option.id} className="grid min-w-0">
            <Button
              data-slot="vpn-import-option"
              disabled={option.disabled}
              onClick={() => onImport(option.id)}
              className="min-h-14 min-w-0 items-center justify-start gap-2.5 rounded-xl px-3 py-2.5 text-start whitespace-normal"
            >
              {option.icon && <SettingsIcon tone="primary">{option.icon}</SettingsIcon>}
              <span className="grid min-w-0 flex-1 leading-snug">
                <span className="truncate text-sm font-medium" dir="auto" title={option.title}>
                  {option.title}
                </span>
                {option.description && (
                  <span className="text-label font-normal text-muted-foreground" dir="auto">
                    {option.description}
                  </span>
                )}
              </span>
            </Button>
          </li>
        ))}
      </ul>
    </section>
  )
}

export { VpnImportOptions }

import { InboxButton, Popover, PopoverContent, PopoverTrigger } from "@popcan/ui"
import { lazy, useState } from "react"
import type { Status } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { Later } from "./later"
import type { Go } from "./sidebar"

const InboxList = lazy(() => import("./inbox-list"))

/** How many things wait for the owner, low space among them. */
export function needsCount(status: Status | undefined): number {
  return (status?.counts.needs ?? 0) + (status?.lowSpace ? 1 : 0)
}

export function InboxBell({ status, size, go }: { status: Status | undefined; size?: "lg"; go: Go }) {
  const [open, setOpen] = useState(false)
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <InboxButton {...kitProps.inboxButton} size={size} count={needsCount(status)} />
      </PopoverTrigger>
      <PopoverContent
        aria-label={t("requests.bell.label")}
        align="start"
        className="flex max-h-[min(44rem,var(--radix-popover-content-available-height))] w-105 flex-col p-0 max-md:w-[calc(100vw-1rem)]"
      >
        <Later>
          <InboxList
            status={status}
            go={(path) => {
              setOpen(false)
              go(path)
            }}
          />
        </Later>
      </PopoverContent>
    </Popover>
  )
}

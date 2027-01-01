import { useId, useMemo } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { Sheet, SheetClose, SheetContent, type SheetContentProps } from "../sheet"
import { OfferPicture } from "./offer-tile"

export interface OfferSheetCategory {
  id: string
  name: string
  count?: number
  image?: string
}

export interface OfferSheetProps extends Pick<SheetContentProps, "onCloseAutoFocus"> {
  open: boolean
  onOpenChange: (open: boolean) => void
  sorts: readonly { id: string; label: string }[]
  sort: string
  onSort: (id: string) => void
  categories?: readonly OfferSheetCategory[]
  category?: string
  onCategory?: (id: string) => void
  title?: string
  sortLabel?: string
  categoryLabel?: string
  closeLabel?: string
}

export interface OfferSheetLabels {
  title: string
  sortLabel: string
  categoryLabel: string
  closeLabel: string
}

export const offerSheetLabels: OfferSheetLabels = {
  title: "Sort and filter",
  sortLabel: "Sort",
  categoryLabel: "Category",
  closeLabel: "Close",
}

const choice =
  "min-w-0 bg-surface-2 text-start text-sm text-foreground outline-hidden focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring aria-pressed:bg-foreground aria-pressed:text-background"

function OfferSheet({
  open,
  onOpenChange,
  sorts,
  sort,
  onSort,
  categories,
  category = "",
  onCategory,
  onCloseAutoFocus,
  title = offerSheetLabels.title,
  sortLabel = offerSheetLabels.sortLabel,
  categoryLabel = offerSheetLabels.categoryLabel,
  closeLabel = offerSheetLabels.closeLabel,
}: OfferSheetProps) {
  const id = useId()
  const choose = (set: () => void) => {
    set()
    onOpenChange(false)
  }
  const close = useMemo(
    () => (
      <SheetClose asChild>
        <Button variant="neutral" size="lg" className="min-h-12 w-full">
          {closeLabel}
        </Button>
      </SheetClose>
    ),
    [closeLabel],
  )
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent
        side="bottom"
        title={title}
        closeLabel={closeLabel}
        hideClose
        onCloseAutoFocus={onCloseAutoFocus}
        footer={close}
      >
        <div data-slot="offer-sheet" className="grid min-w-0 gap-6 py-2">
          <section aria-labelledby={`${id}-sort`} className="grid min-w-0 gap-2.5">
            <h3 id={`${id}-sort`} className="text-xs font-medium text-muted-foreground">
              {sortLabel}
            </h3>
            <div className="flex min-w-0 flex-wrap gap-1.75">
              {sorts.map((s) => (
                <button
                  key={s.id}
                  type="button"
                  aria-pressed={s.id === sort}
                  onClick={() => choose(() => onSort(s.id))}
                  className={cn(choice, "min-h-11 max-w-full rounded-full px-3.5 [overflow-wrap:anywhere]")}
                >
                  {s.label}
                </button>
              ))}
            </div>
          </section>
          {categories && categories.length > 0 && onCategory && (
            <section aria-labelledby={`${id}-category`} className="grid min-w-0 gap-2.5">
              <h3 id={`${id}-category`} className="text-xs font-medium text-muted-foreground">
                {categoryLabel}
              </h3>
              <div className="grid min-w-0 grid-cols-2 gap-2">
                {categories.map((c) => (
                  <button
                    key={c.id}
                    type="button"
                    aria-pressed={c.id === category}
                    onClick={() => choose(() => onCategory(c.id))}
                    className={cn(
                      choice,
                      "flex min-h-14 items-center gap-2.5 rounded-xl p-1.5 first:col-span-full",
                      !c.image && "px-3.5",
                    )}
                  >
                    {c.image && <OfferPicture id={c.id} image={c.image} size="row" className="h-11 w-13" />}
                    <span className="grid min-w-0">
                      <span dir="auto" className="leading-tight font-medium hyphens-auto [overflow-wrap:anywhere]">
                        {c.name}
                      </span>
                      {c.count !== undefined && <span className="text-xs tabular-nums">{c.count}</span>}
                    </span>
                  </button>
                ))}
              </div>
            </section>
          )}
        </div>
      </SheetContent>
    </Sheet>
  )
}

export { OfferSheet }

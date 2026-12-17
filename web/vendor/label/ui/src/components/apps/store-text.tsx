import { useId, type ComponentProps } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { Collapse } from "../../motion/collapse"
import { TextButton } from "../text-button"
import { releaseItems, splitContent, storeBlocks, type StoreBlock, type StoreContent } from "./store-content"

function Blocks({ blocks }: { blocks: readonly StoreBlock[] }) {
  const keyed = blocks.map((block, index) => ({ key: `${index}-${block.type}`, block }))
  return (
    <div className="grid min-w-0 gap-2.5 text-base leading-relaxed [overflow-wrap:anywhere]">
      {keyed.map(({ key, block }) => {
        if (block.type === "heading") {
          return (
            <h3 key={key} dir="auto" className="min-w-0 pt-1 text-sm font-semibold">
              {block.text}
            </h3>
          )
        }
        if (block.type === "paragraph") {
          return (
            <p key={key} dir="auto" className="min-w-0 whitespace-pre-line">
              {block.text}
            </p>
          )
        }
        const List = block.ordered ? "ol" : "ul"
        return (
          <List
            key={key}
            className={cn("grid min-w-0 gap-1 ps-5 marker:text-ok", block.ordered ? "list-decimal" : "list-disc")}
          >
            {block.items
              .map((item, index) => ({ id: `${index}-${item.slice(0, 24)}`, item }))
              .map(({ id, item }) => (
                <li key={id} dir="auto" className="min-w-0">
                  {item}
                </li>
              ))}
          </List>
        )
      })}
    </div>
  )
}

export interface StoreTextLabels {
  more: string
  less: string
}

export const storeTextLabels: StoreTextLabels = {
  more: "Show more",
  less: "Show less",
}

export interface StoreTextProps extends Omit<ComponentProps<"div">, "content" | "children"> {
  content: StoreContent
  limit?: number
  open?: boolean
  defaultOpen?: boolean
  onOpenChange?: (open: boolean) => void
  labels?: Partial<StoreTextLabels>
}

function StoreText({
  content,
  limit = 480,
  open: openProp,
  defaultOpen = false,
  onOpenChange,
  labels: labelOverrides,
  className,
  ...props
}: StoreTextProps) {
  const labels = { ...storeTextLabels, ...labelOverrides }
  const restId = useId()
  const [open, setOpen] = useControllable(openProp, defaultOpen, onOpenChange)
  const { lead, rest } = splitContent(storeBlocks(content), limit)
  if (lead.length === 0) return null
  return (
    <div data-slot="store-text" className={cn("grid max-w-[65ch] min-w-0", className)} {...props}>
      <Blocks blocks={lead} />
      {rest.length > 0 && (
        <>
          <Collapse open={open} id={restId}>
            <div className="pt-2.5">
              <Blocks blocks={rest} />
            </div>
          </Collapse>
          <TextButton
            className="mt-2 min-h-6 justify-self-start text-sm font-medium"
            aria-expanded={open}
            aria-controls={restId}
            onClick={() => setOpen(!open)}
          >
            {open ? labels.less : labels.more}
          </TextButton>
        </>
      )}
    </div>
  )
}

export interface ReleaseNotesProps extends Omit<ComponentProps<"ul">, "content" | "children"> {
  content: string | readonly string[]
  maxItems?: number
  size?: "sm" | "md"
}

function ReleaseNotes({ content, maxItems = 50, size = "md", className, ...props }: ReleaseNotesProps) {
  const items = releaseItems(content, maxItems)
  if (items.length === 0) return null
  return (
    <ul
      data-slot="release-notes"
      className={cn(
        "grid min-w-0 list-disc gap-1 ps-4.5 marker:text-ok [overflow-wrap:anywhere]",
        size === "sm" ? "text-xs text-muted-foreground" : "text-sm",
        className,
      )}
      {...props}
    >
      {items
        .map((item, index) => ({ id: `${index}-${item.slice(0, 24)}`, item }))
        .map(({ id, item }) => (
          <li key={id} dir="auto" className="min-w-0">
            {item}
          </li>
        ))}
    </ul>
  )
}

export { ReleaseNotes, StoreText }

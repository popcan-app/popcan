import { Users } from "lucide-react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Empty } from "../empty"
import { LoadError } from "../load-error"
import { Skeleton } from "../skeleton"
import { favoritesKey, groupContacts, previewText } from "./comms-format"
import { ContactAvatar } from "./contact-avatar"
import { moveListFocus } from "./list-focus"
import { LoadMore } from "./load-more"

export interface ContactSummary {
  id: string
  name: string
  detail?: string
  favorite?: boolean
  badge?: ReactNode
}

export type ContactListState = "ready" | "loading" | "error"

export interface ContactListProps extends Omit<ComponentProps<"nav">, "onSelect" | "children"> {
  label: string
  contacts: readonly ContactSummary[]
  selectedId?: string
  onSelect?: (id: string) => void
  locale?: string
  favoritesLabel?: string
  otherLabel?: string
  state?: ContactListState
  error?: ReactNode
  onRetry?: () => void
  emptyTitle?: ReactNode
  emptyDescription?: ReactNode
  hasMore?: boolean
  onLoadMore?: () => void
  loadingMore?: boolean
  loadMoreLabel?: string
  summary?: string
  loadingLabel?: string
  maxItems?: number
  headingAs?: "h2" | "h3" | "h4"
}

const itemSelector = '[data-slot="contact-list-item"]'

const usersIcon = <Users />

function ContactItem({
  contact,
  selected,
  onSelect,
}: {
  contact: ContactSummary
  selected: boolean
  onSelect?: (id: string) => void
}) {
  const name = previewText(contact.name, 200)
  const detail = contact.detail ? previewText(contact.detail, 200) : ""
  return (
    <li className="min-w-0">
      <button
        type="button"
        data-slot="contact-list-item"
        aria-current={selected ? "true" : undefined}
        onClick={onSelect ? () => onSelect(contact.id) : undefined}
        className="flex min-h-11.5 w-full min-w-0 items-center gap-2.5 rounded-lg px-2 py-1.5 text-start outline-hidden not-disabled:hover:bg-hover focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-ring aria-[current=true]:bg-selected"
      >
        <ContactAvatar name={name} seed={contact.id} />
        <span className="grid min-w-0 flex-1 leading-snug">
          <span dir="auto" title={name} className="min-w-0 truncate text-sm font-medium">
            {name}
          </span>
          {detail && (
            <span dir="auto" title={detail} className="min-w-0 truncate text-2xs text-muted-foreground">
              {detail}
            </span>
          )}
        </span>
        {contact.badge && <span className="flex shrink-0 items-center">{contact.badge}</span>}
      </button>
    </li>
  )
}

function ContactGroupSection({
  heading,
  contacts,
  selectedId,
  onSelect,
  Heading,
}: {
  heading: string
  contacts: readonly ContactSummary[]
  selectedId?: string
  onSelect?: (id: string) => void
  Heading: "h2" | "h3" | "h4"
}) {
  const headingId = useId()
  return (
    <div data-slot="contact-list-group" className="group/contacts grid min-w-0 gap-px">
      <Heading
        id={headingId}
        className="min-w-0 truncate px-1 pt-3.5 pb-1.5 text-2xs font-semibold text-muted-foreground group-first/contacts:pt-0.5"
      >
        {heading}
      </Heading>
      <ul aria-labelledby={headingId} className="grid min-w-0 gap-px">
        {contacts.map((contact) => (
          <ContactItem key={contact.id} contact={contact} selected={contact.id === selectedId} onSelect={onSelect} />
        ))}
      </ul>
    </div>
  )
}

export interface ContactListLabels {
  favoritesLabel: string
  emptyTitle: string
  loadingLabel: string
}

export const contactListLabels: ContactListLabels = {
  favoritesLabel: "Favourites",
  emptyTitle: "No contacts",
  loadingLabel: "Loading",
}

function ContactList({
  label,
  contacts,
  selectedId,
  onSelect,
  locale = "en",
  favoritesLabel = contactListLabels.favoritesLabel,
  otherLabel = "#",
  state = "ready",
  error,
  onRetry,
  emptyTitle = contactListLabels.emptyTitle,
  emptyDescription,
  hasMore = false,
  onLoadMore,
  loadingMore = false,
  loadMoreLabel,
  summary,
  loadingLabel = contactListLabels.loadingLabel,
  maxItems = 500,
  headingAs = "h3",
  className,
  onKeyDown,
  ...props
}: ContactListProps) {
  const shown = contacts.slice(0, Math.max(0, Math.floor(maxItems)))
  const groups = groupContacts(shown, locale)
  return (
    <nav
      data-slot="contact-list"
      data-state={state}
      aria-label={label}
      aria-busy={state === "loading" || loadingMore || undefined}
      className={cn("grid min-w-0 content-start p-1.5", className)}
      onKeyDown={(event) => {
        onKeyDown?.(event)
        moveListFocus(event, itemSelector)
      }}
      {...props}
    >
      {state === "loading" ? (
        <div role="status" aria-label={loadingLabel} className="grid gap-1">
          {[0, 1, 2, 3].map((row) => (
            <div key={row} className="flex items-center gap-2.5 px-2 py-1.5">
              <Skeleton className="size-7.5 rounded-full" />
              <Skeleton className="w-1/2" />
            </div>
          ))}
        </div>
      ) : state === "error" ? (
        <LoadError description={error} onRetry={onRetry} />
      ) : groups.length === 0 ? (
        <Empty icon={usersIcon} title={emptyTitle} description={emptyDescription} />
      ) : (
        <>
          {groups.map((group) => (
            <ContactGroupSection
              key={group.key}
              heading={group.key === favoritesKey ? favoritesLabel : group.key === "#" ? otherLabel : group.key}
              contacts={group.items}
              selectedId={selectedId}
              onSelect={onSelect}
              Heading={headingAs}
            />
          ))}
          <LoadMore
            hasMore={hasMore}
            onLoadMore={onLoadMore}
            loading={loadingMore}
            label={loadMoreLabel}
            summary={summary}
          />
        </>
      )}
    </nav>
  )
}

export { ContactList }

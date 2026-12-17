import {
  BadgeCheck,
  Bug,
  CircleAlert,
  Code,
  Globe,
  HandCoins,
  History,
  Languages,
  Mail,
  ShieldAlert,
  ShieldCheck,
  ShieldQuestionMark,
  TriangleAlert,
} from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { previewText } from "../comms/comms-format"
import type { PermissionItem } from "../permissions-delta"
import { linkTarget } from "../portal/portal-format"
import { RiskyPill } from "../settings/capability-picker"
import { LinkRow, LinkRowList } from "./link-row"
import { storeHref } from "./store-content"

export type StoreNoteTone = "ok" | "warn" | "danger"

export interface StoreNote {
  id: string
  tone?: StoreNoteTone
  title: string
  description?: string
}

export interface StoreNotesLabels {
  none: string
  noneDescription: string
}

export const storeNotesLabels: StoreNotesLabels = {
  none: "No warnings",
  noneDescription: "The store marks ads, trackers and paid services",
}

const noteIcons: Record<StoreNoteTone, ReactNode> = {
  ok: <BadgeCheck className="text-ok" />,
  warn: <TriangleAlert className="text-warn" />,
  danger: <CircleAlert className="text-danger" />,
}

export interface StoreNotesProps extends Omit<ComponentProps<"ul">, "children"> {
  notes: readonly StoreNote[]
  labels?: Partial<StoreNotesLabels>
}

function StoreNotes({ notes, labels: labelOverrides, className, ...props }: StoreNotesProps) {
  const labels = { ...storeNotesLabels, ...labelOverrides }
  const shown: readonly StoreNote[] =
    notes.length > 0 ? notes : [{ id: "none", tone: "ok", title: labels.none, description: labels.noneDescription }]
  return (
    <ul data-slot="store-notes" className={cn("grid min-w-0 gap-2", className)} {...props}>
      {shown.map(({ id, tone = "warn", title, description }) => (
        <li
          key={id}
          data-slot="store-note"
          data-tone={tone}
          className="flex min-w-0 items-start gap-2.5 rounded-xl bg-muted px-3 py-2.5 leading-snug"
        >
          <span aria-hidden className="mt-px flex shrink-0 [&_svg]:size-4.5">
            {noteIcons[tone]}
          </span>
          <span className="grid min-w-0 flex-1 gap-0.5 [overflow-wrap:anywhere]">
            <span className="text-sm font-medium" dir="auto">
              {previewText(title, 200)}
            </span>
            {description && (
              <span className="text-xs text-muted-foreground" dir="auto">
                {previewText(description, 600)}
              </span>
            )}
          </span>
        </li>
      ))}
    </ul>
  )
}

export interface RequestedPermissionsLabels {
  none: string
  risky: string
  more: (count: number) => string
}

export const requestedPermissionsLabels: RequestedPermissionsLabels = {
  none: "It asks for nothing",
  risky: "Risky",
  more: (count) => `${count} more`,
}

export interface RequestedPermissionsProps extends Omit<ComponentProps<"ul">, "children"> {
  permissions: readonly PermissionItem[]
  maxItems?: number
  labels?: Partial<RequestedPermissionsLabels>
}

function RequestedPermissions({
  permissions,
  maxItems = 100,
  labels: labelOverrides,
  className,
  ...props
}: RequestedPermissionsProps) {
  const labels = { ...requestedPermissionsLabels, ...labelOverrides }
  const shown = permissions.slice(0, Math.max(1, maxItems))
  const hidden = permissions.length - shown.length
  if (permissions.length === 0) {
    return (
      <p data-slot="requested-permissions-empty" className={cn("text-sm text-muted-foreground", className)}>
        {labels.none}
      </p>
    )
  }
  return (
    <ul data-slot="requested-permissions" className={cn("grid min-w-0 divide-y divide-border", className)} {...props}>
      {shown.map((item) => (
        <li
          key={item.id}
          className="flex min-w-0 items-start justify-between gap-3 py-2 leading-snug first:pt-0 last:pb-0"
        >
          <span className="grid min-w-0 flex-1 [overflow-wrap:anywhere]">
            <span className="text-sm font-medium" dir="auto">
              {previewText(item.label, 120)}
            </span>
            {item.description && (
              <span className="text-xs text-muted-foreground" dir="auto">
                {previewText(item.description, 300)}
              </span>
            )}
          </span>
          {item.risky && <RiskyPill label={labels.risky} />}
        </li>
      ))}
      {hidden > 0 && <li className="pt-2 text-xs text-muted-foreground tabular-nums">{labels.more(hidden)}</li>}
    </ul>
  )
}

export const storeLinkKinds = [
  "website",
  "email",
  "privacy",
  "source",
  "issues",
  "changelog",
  "translate",
  "donate",
] as const

export type StoreLinkKind = (typeof storeLinkKinds)[number]

export interface StoreLink {
  kind: StoreLinkKind
  href: string
  description?: string
}

const linkIcons: Record<StoreLinkKind, ReactNode> = {
  website: <Globe />,
  email: <Mail />,
  privacy: <ShieldCheck />,
  source: <Code />,
  issues: <Bug />,
  changelog: <History />,
  translate: <Languages />,
  donate: <HandCoins />,
}

export interface StoreLinksLabels {
  kinds: Record<StoreLinkKind, string>
}

export const storeLinksLabels: StoreLinksLabels = {
  kinds: {
    website: "Website",
    email: "Write to them",
    privacy: "Privacy policy",
    source: "Source code",
    issues: "Report a problem",
    changelog: "All changes",
    translate: "Help translate",
    donate: "Donate",
  },
}

export interface StoreLinksProps extends Omit<ComponentProps<typeof LinkRowList>, "children"> {
  links: readonly StoreLink[]
  labels?: Partial<StoreLinksLabels>
}

function StoreLinks({ links, labels: labelOverrides, ...props }: StoreLinksProps) {
  const labels = { ...storeLinksLabels, ...labelOverrides }
  const safe = links.flatMap((link) => {
    const href = storeHref(link.href)
    return href ? [{ ...link, href }] : []
  })
  if (safe.length === 0) return null
  return (
    <LinkRowList data-slot="store-links" {...props}>
      {safe.map((link) => (
        <LinkRow
          key={`${link.kind}-${link.href}`}
          href={link.href}
          {...(link.kind === "email" ? {} : linkTarget(link.href))}
          icon={linkIcons[link.kind]}
          label={labels.kinds[link.kind]}
          description={link.description === undefined ? undefined : previewText(link.description, 120)}
        />
      ))}
    </LinkRowList>
  )
}

export type SignerState = "will-check" | "checked" | "unknown" | "different"

export interface SignerNoteLabels {
  "will-check": (maker: string) => string
  checked: (maker: string) => string
  unknown: string
  different: (maker: string) => string
}

export const signerNoteLabels: SignerNoteLabels = {
  "will-check": (maker) => `Popcan checks that ${maker} signed the file before it installs.`,
  checked: (maker) => `Signed by ${maker}.`,
  unknown: "Popcan can't tell who signed this file.",
  different: (maker) => `Somebody else signed this file, not ${maker}. Popcan won't install it.`,
}

export interface SignerNoteProps extends Omit<ComponentProps<"p">, "children"> {
  maker: string
  state?: SignerState
  fingerprint?: string
  labels?: Partial<SignerNoteLabels>
}

const signerIcons: Record<SignerState, ReactNode> = {
  "will-check": <ShieldCheck aria-hidden className="text-ok" />,
  checked: <ShieldCheck aria-hidden className="text-ok" />,
  unknown: <ShieldQuestionMark aria-hidden className="text-warn" />,
  different: <ShieldAlert aria-hidden className="text-danger" />,
}

function SignerNote({
  maker,
  state = "will-check",
  fingerprint,
  labels: labelOverrides,
  className,
  ...props
}: SignerNoteProps) {
  const labels = { ...signerNoteLabels, ...labelOverrides }
  const name = previewText(maker, 80)
  return (
    <p
      data-slot="signer-note"
      data-state={state}
      className={cn(
        "flex min-w-0 items-start gap-2.5 px-1 text-xs text-muted-foreground [&_svg]:mt-px [&_svg]:size-4 [&_svg]:shrink-0",
        className,
      )}
      {...props}
    >
      {signerIcons[state]}
      <span className="grid min-w-0 [overflow-wrap:anywhere]">
        <span dir="auto">{state === "unknown" ? labels.unknown : labels[state](name)}</span>
        {fingerprint && (
          <code className="font-mono text-2xs" dir="ltr">
            {previewText(fingerprint, 200)}
          </code>
        )}
      </span>
    </p>
  )
}

export { RequestedPermissions, SignerNote, StoreLinks, StoreNotes }

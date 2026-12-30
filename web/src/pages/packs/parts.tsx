import { cn, CopyButton, Tag, type ButtonProps } from "@popcan/ui"
import { useState, type ReactNode } from "react"
import type { PackRow } from "../../api/api.gen"
import { packIcon } from "../../api/pack-files"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { copy } from "../../lib/act"
import { followLink } from "../../lib/router"
import { Checked, Icon } from "../server-apps/bits"
import { Act } from "../settings/quiet"
import { authorNames, rowState } from "./model"
import { packPath } from "./paths"

type From = Pick<PackRow, "mark" | "source" | "sourceName" | "header">

export function Mark({ of }: { of: From }) {
  if (of.mark === "checked") return <Checked />
  return (
    <Tag tone="outline">
      <bdi>{of.mark === "community" ? t("packs.mark.community") : of.sourceName || t("packs.title")}</bdi>
    </Tag>
  )
}

export const PackIcon = ({
  of,
  className,
  size,
}: { of: From } & Pick<Parameters<typeof Icon>[0], "className" | "size">) => (
  <Icon
    app={{ title: of.header.name, iconPath: packIcon(of.source, of.header.id) }}
    className={className}
    size={size}
  />
)

export const Goes = ({ to, children, ...look }: { to: string; children: ReactNode } & ButtonProps) => (
  <Act {...look} asChild>
    <a href={to} onClick={followLink}>
      {children}
    </a>
  </Act>
)

/** One pack in a list: what it is, whose it is and how it stands here. */
export function PackItem({ row }: { row: PackRow }) {
  const state = rowState(row)
  const needs = row.waiting !== undefined || row.state === "failed" || row.state === "stopped"
  return (
    <li className="relative flex min-h-15 min-w-0 items-start gap-3 rounded-xl py-2 before:absolute before:-inset-x-2.5 before:inset-y-0 before:rounded-xl hover:before:bg-hover">
      <PackIcon of={row} className="relative size-11" />
      <div className="relative grid min-w-0 flex-1 justify-items-start gap-1">
        <h3 className="max-w-full min-w-0">
          <a
            href={packPath(row.source, row.header.id)}
            onClick={followLink}
            dir="auto"
            className="block max-w-full truncate text-base font-medium outline-hidden after:absolute after:-inset-2 focus-visible:after:rounded-xl focus-visible:after:outline-2 focus-visible:after:outline-ring"
          >
            {row.header.name}
          </a>
        </h3>
        <span dir="auto" className="line-clamp-2 text-sm text-pretty text-muted-foreground">
          {row.header.text}
        </span>
        <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground">
          <Mark of={row} />
          {row.mark !== "checked" && row.header.authors.length > 0 && (
            <bdi>{t("packs.mark.by", { names: authorNames(row.header.authors) })}</bdi>
          )}
          {state && <span className={cn(needs && "font-medium text-foreground")}>{state}</span>}
        </span>
      </div>
    </li>
  )
}

export const PackItems = ({ label, rows }: { label: string; rows: readonly PackRow[] }) => (
  <ul aria-label={label} className="grid min-w-0 grid-cols-2 gap-x-7 gap-y-2.5 max-md:grid-cols-1">
    {rows.map((r) => (
      <PackItem key={`${r.source}/${r.header.id}`} row={r} />
    ))}
  </ul>
)

/** A line of text to copy as it is: a key or a command. */
export function CopyText({ text, label }: { text: string; label: string }) {
  const [copied, setCopied] = useState(false)
  return (
    <div className="flex min-w-0 items-center gap-2 rounded-lg bg-hover px-3 py-2">
      <code dir="ltr" className="min-w-0 flex-1 text-start font-mono text-sm select-all [overflow-wrap:anywhere]">
        {text}
      </code>
      <CopyButton
        {...kitProps.copyButton}
        className="max-md:size-11"
        copied={copied}
        copyLabel={label}
        onClick={() => copy(text, () => setCopied(true))}
      />
    </div>
  )
}

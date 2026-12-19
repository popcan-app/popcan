import { FileCode, ShieldAlert } from "lucide-react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { CodeBlock } from "../data-display/code-block"
import { Pill } from "../tag"
import { RunList, type RunListProps, type RunSummary } from "./run-list"
import { keepFirst } from "./skills-format"

export interface SkillCapability {
  id: string
  label: string
  risky?: boolean
  description?: string
}

export interface SkillParam {
  name: string
  type: string
  defaultValue?: string
  required?: boolean
  description?: string
}

export interface SkillOutputPreview {
  text?: string
  language?: string
  barcode?: ReactNode
  caption?: string
}

export interface SkillDetailLabels {
  source: string
  openSource: string
  capabilities: string
  risky: string
  noCapabilities: string
  params: string
  paramName: string
  paramType: string
  paramDefault: string
  paramDescription: string
  required: string
  noParams: string
  output: string
  noOutput: string
  runs: string
  moreParams: (count: number) => string
}

export const skillDetailLabels: SkillDetailLabels = {
  source: "Source",
  openSource: "Open source",
  capabilities: "Capabilities",
  risky: "risky",
  noCapabilities: "No capabilities",
  params: "Parameters",
  paramName: "Name",
  paramType: "Type",
  paramDefault: "Default",
  paramDescription: "Description",
  required: "required",
  noParams: "No parameters",
  output: "Output",
  noOutput: "No output yet",
  runs: "Runs",
  moreParams: (count) => (count === 1 ? "1 more parameter" : `${count} more parameters`),
}

export interface SkillDetailProps extends Omit<ComponentProps<"article">, "children" | "title"> {
  name: string
  description?: string
  entry: string
  sourceText?: string
  onOpenSource?: () => void
  capabilities: readonly SkillCapability[]
  params: readonly SkillParam[]
  output?: SkillOutputPreview
  runs: readonly RunSummary[]
  onOpenRun?: (id: string) => void
  runsPaging?: RunListProps["paging"]
  runsLoading?: boolean
  actions?: ReactNode
  labels?: Partial<SkillDetailLabels>
  maxParams?: number
  moreParams?: (count: number) => string
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  const id = useId()
  return (
    <div role="group" data-slot="skill-detail-section" aria-labelledby={id} className="grid min-w-0 gap-2">
      <h3 id={id} className="mx-1 min-w-0 truncate text-2xs font-semibold text-muted-foreground">
        {title}
      </h3>
      {children}
    </div>
  )
}

const shieldIcon = <ShieldAlert aria-hidden />

function SkillDetail({
  name,
  description,
  entry,
  sourceText,
  onOpenSource,
  capabilities,
  params,
  output,
  runs,
  onOpenRun,
  runsPaging,
  runsLoading = false,
  actions,
  labels: labelOverrides,
  maxParams = 100,
  moreParams,
  className,
  ...props
}: SkillDetailProps) {
  const labels = { ...skillDetailLabels, ...labelOverrides }
  const titleId = useId()
  const { shown: shownParams, hidden: hiddenParams } = keepFirst(params, maxParams)
  const risky = capabilities.filter((capability) => capability.risky)
  const safe = capabilities.filter((capability) => !capability.risky)
  const hasOutput = Boolean(output && (output.text || output.barcode))

  return (
    <article
      data-slot="skill-detail"
      aria-labelledby={titleId}
      className={cn("grid min-w-0 gap-5", className)}
      {...props}
    >
      <header className="flex min-w-0 flex-wrap items-start gap-3">
        <div className="grid min-w-0 flex-1 gap-1">
          <h2 id={titleId} dir="auto" className="min-w-0 text-base font-semibold [overflow-wrap:anywhere]">
            {name}
          </h2>
          {description && (
            <p dir="auto" className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]">
              {description}
            </p>
          )}
        </div>
        {actions && <div className="flex max-w-full flex-wrap items-center gap-2">{actions}</div>}
      </header>

      <Section title={labels.source}>
        <div className="flex min-w-0 flex-wrap items-center gap-2 rounded-lg border border-border bg-surface p-2">
          <FileCode aria-hidden className="size-4 shrink-0 text-muted-foreground" />
          <span className="grid min-w-0 flex-1">
            <span dir="ltr" className="truncate text-start font-mono text-xs" title={entry}>
              {entry}
            </span>
            {sourceText && <span className="truncate text-xs text-muted-foreground tabular-nums">{sourceText}</span>}
          </span>
          {onOpenSource && (
            <Button size="sm" variant="ghost" onClick={onOpenSource}>
              {labels.openSource}
            </Button>
          )}
        </div>
      </Section>

      <Section title={labels.capabilities}>
        {capabilities.length === 0 ? (
          <p className="text-sm text-muted-foreground">{labels.noCapabilities}</p>
        ) : (
          <ul className="flex min-w-0 flex-wrap gap-1.5">
            {[...risky, ...safe].map((capability) => (
              <li
                key={capability.id}
                data-slot="skill-capability"
                data-risky={capability.risky || undefined}
                className="min-w-0 max-w-full"
              >
                <Pill tone={capability.risky ? "warn" : "neutral"} title={capability.description ?? capability.label}>
                  {capability.risky && shieldIcon}
                  <span dir="auto" className="min-w-0 truncate">
                    {capability.label}
                  </span>
                  {capability.risky && <span className="shrink-0 font-normal opacity-80">· {labels.risky}</span>}
                </Pill>
              </li>
            ))}
          </ul>
        )}
      </Section>

      <Section title={labels.params}>
        {params.length === 0 ? (
          <p className="text-sm text-muted-foreground">{labels.noParams}</p>
        ) : (
          <div className="min-w-0 overflow-x-auto rounded-lg border border-border bg-surface [scrollbar-width:thin]">
            <table aria-label={labels.params} className="w-full min-w-0 border-separate border-spacing-0 text-sm">
              <thead>
                <tr className="text-xs text-muted-foreground">
                  <th scope="col" className="border-b border-border px-3 py-1.5 text-start font-medium">
                    {labels.paramName}
                  </th>
                  <th scope="col" className="border-b border-border px-3 py-1.5 text-start font-medium">
                    {labels.paramType}
                  </th>
                  <th scope="col" className="border-b border-border px-3 py-1.5 text-start font-medium">
                    {labels.paramDefault}
                  </th>
                  <th scope="col" className="border-b border-border px-3 py-1.5 text-start font-medium">
                    {labels.paramDescription}
                  </th>
                </tr>
              </thead>
              <tbody>
                {shownParams.map((param) => (
                  <tr key={param.name} data-slot="skill-param" className="align-top">
                    <th scope="row" className="px-3 py-1.5 text-start font-normal">
                      <span className="block max-w-48 truncate font-mono text-xs" title={param.name}>
                        {param.name}
                      </span>
                      {param.required && <span className="text-2xs text-danger">{labels.required}</span>}
                    </th>
                    <td className="px-3 py-1.5 font-mono text-xs whitespace-nowrap text-muted-foreground">
                      {param.type}
                    </td>
                    <td className="px-3 py-1.5 font-mono text-xs [overflow-wrap:anywhere]">
                      {param.defaultValue ?? "—"}
                    </td>
                    <td dir="auto" className="min-w-40 px-3 py-1.5 text-xs [overflow-wrap:anywhere]">
                      {param.description ?? ""}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        {hiddenParams > 0 && (
          <p data-slot="skill-detail-more-params" className="text-2xs text-muted-foreground tabular-nums">
            {(moreParams ?? labels.moreParams)(hiddenParams)}
          </p>
        )}
      </Section>

      <Section title={labels.output}>
        {hasOutput && output ? (
          <div className="flex min-w-0 flex-wrap items-start gap-3">
            {output.text !== undefined && output.text !== "" && (
              <CodeBlock
                code={output.text}
                language={output.language}
                label={labels.output}
                maxHeight="sm"
                maxLines={200}
                className="min-w-0 flex-1 basis-64"
              />
            )}
            {output.barcode && (
              <figure
                data-slot="skill-output-barcode"
                className="grid max-w-full min-w-0 justify-items-center gap-1 rounded-lg bg-paper p-3 text-paper-foreground shadow-raise"
              >
                {output.barcode}
                {output.caption && (
                  <figcaption className="max-w-48 min-w-0 truncate font-mono text-2xs" title={output.caption}>
                    {output.caption}
                  </figcaption>
                )}
              </figure>
            )}
          </div>
        ) : (
          <p className="text-sm text-muted-foreground">{labels.noOutput}</p>
        )}
      </Section>

      <Section title={labels.runs}>
        <RunList label={labels.runs} runs={runs} onOpen={onOpenRun} paging={runsPaging} loading={runsLoading} />
      </Section>
    </article>
  )
}

export { SkillDetail }

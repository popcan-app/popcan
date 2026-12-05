import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { CodeBlock, type CodeSnippet } from "../data-display/code-block"
import { CopyField } from "../data-display/copy-field"

const noSnippets: readonly CodeSnippet[] = []

export interface McpEndpointProps extends Omit<ComponentProps<"section">, "title" | "onCopy"> {
  url: string
  urlLabel?: string
  title?: ReactNode
  description?: ReactNode
  onCopyUrl?: (url: string) => void
  urlCopied?: boolean
  snippets?: readonly CodeSnippet[]
  snippetsLabel?: string
  snippet?: string
  defaultSnippet?: string
  onSnippetChange?: (id: string) => void
  onCopySnippet?: (code: string) => void
  snippetCopied?: boolean
  footer?: ReactNode
}

export interface McpEndpointLabels {
  urlLabel: string
  snippetsLabel: string
}

export const mcpEndpointLabels: McpEndpointLabels = {
  urlLabel: "Endpoint address",
  snippetsLabel: "Client setup",
}

function McpEndpoint({
  url,
  urlLabel = mcpEndpointLabels.urlLabel,
  title,
  description,
  onCopyUrl,
  urlCopied = false,
  snippets = noSnippets,
  snippetsLabel = mcpEndpointLabels.snippetsLabel,
  snippet,
  defaultSnippet,
  onSnippetChange,
  onCopySnippet,
  snippetCopied = false,
  footer,
  className,
  ...props
}: McpEndpointProps) {
  const titleId = useId()
  return (
    <section
      data-slot="mcp-endpoint"
      aria-labelledby={title ? titleId : undefined}
      aria-label={title ? undefined : urlLabel}
      className={cn("grid min-w-0 gap-3", className)}
      {...props}
    >
      {(title || description) && (
        <div className="grid min-w-0 gap-0.5">
          {title && (
            <h3 id={titleId} className="min-w-0 text-sm font-semibold [overflow-wrap:anywhere]">
              {title}
            </h3>
          )}
          {description && (
            <p className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">{description}</p>
          )}
        </div>
      )}
      <div className="grid min-w-0 gap-1.5">
        <span aria-hidden className="min-w-0 truncate text-xs font-medium text-muted-foreground">
          {urlLabel}
        </span>
        <CopyField label={urlLabel} value={url} onCopy={onCopyUrl} copied={urlCopied} />
      </div>
      {snippets.length > 0 && (
        <CodeBlock
          label={snippetsLabel}
          snippets={snippets}
          value={snippet}
          defaultValue={defaultSnippet}
          onValueChange={onSnippetChange}
          onCopy={onCopySnippet}
          copied={snippetCopied}
          wrap
          maxHeight="sm"
          maxLines={200}
          title={snippets.length === 1 ? snippets[0]?.label : undefined}
        />
      )}
      {footer}
    </section>
  )
}

export { McpEndpoint }

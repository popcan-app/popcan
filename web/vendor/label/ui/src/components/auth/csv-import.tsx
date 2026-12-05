import { CircleAlert, FileSpreadsheet, RotateCcw } from "lucide-react"
import { useId, useMemo, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import type { Rejection } from "../data-display/files"
import { DropZone } from "../data-display/drop-zone"
import { Field } from "../field"
import { Select, SelectContent, SelectItem, SelectTrigger } from "../select"
import { Skeleton } from "../skeleton"
import { Switch } from "../switch"
import { assignField, columnHeaders, missingFields, type CsvField } from "./csv"

export type CsvImportStatus = "empty" | "parsing" | "ready" | "error"

export interface CsvImportProps extends Omit<ComponentProps<"div">, "children"> {
  status: CsvImportStatus
  onFiles: (accepted: File[], rejected: Rejection<File>[]) => void
  fields: readonly CsvField[]
  rows?: readonly (readonly string[])[]
  columns?: number
  mapping?: readonly (string | null)[]
  onMappingChange?: (mapping: (string | null)[]) => void
  hasHeader?: boolean
  onHasHeaderChange?: (hasHeader: boolean) => void
  fileName?: string
  totalRows?: number
  notice?: ReactNode
  error?: ReactNode
  onImport?: () => void
  onReset?: () => void
  pending?: boolean
  accept?: string
  maxSize?: number
  maxPreviewRows?: number
  maxColumns?: number
  dropTitle?: ReactNode
  dropDescription?: ReactNode
  previewLabel?: string
  headerLabel?: string
  skipLabel?: string
  importLabel?: string
  resetLabel?: string
  columnLabel?: (column: number) => string
  mapLabel?: (column: string) => string
  missingLabel?: (fields: string) => string
  rowsLabel?: (shown: number, total: number) => string
}

const noRows: readonly (readonly string[])[] = []
const noMapping: readonly (string | null)[] = []
const skipValue = "__skip__"

export interface CsvImportLabels {
  dropTitle: string
  previewLabel: string
  headerLabel: string
  skipLabel: string
  importLabel: string
  resetLabel: string
  columnLabel: (column: number) => string
  mapLabel: (column: string) => string
  missingLabel: (fields: string) => string
  rowsLabel: (shown: number, total: number) => string
}

export const csvImportLabels: CsvImportLabels = {
  dropTitle: "Drop a CSV file here",
  previewLabel: "Preview",
  headerLabel: "First row is a header",
  skipLabel: "Skip",
  importLabel: "Import",
  resetLabel: "Choose another file",
  columnLabel: (column) => `Column ${column}`,
  mapLabel: (column) => `Import ${column} as`,
  missingLabel: (fields) => `Choose a column for ${fields}`,
  rowsLabel: (shown, total) => `First ${shown} of ${total} rows`,
}

function CsvImport({
  status,
  onFiles,
  fields,
  rows = noRows,
  columns,
  mapping = noMapping,
  onMappingChange,
  hasHeader = true,
  onHasHeaderChange,
  fileName,
  totalRows,
  notice,
  error,
  onImport,
  onReset,
  pending = false,
  accept = ".csv,text/csv",
  maxSize = 5_000_000,
  maxPreviewRows = 5,
  maxColumns = 32,
  dropTitle = csvImportLabels.dropTitle,
  dropDescription,
  previewLabel = csvImportLabels.previewLabel,
  headerLabel = csvImportLabels.headerLabel,
  skipLabel = csvImportLabels.skipLabel,
  importLabel = csvImportLabels.importLabel,
  resetLabel = csvImportLabels.resetLabel,
  columnLabel = csvImportLabels.columnLabel,
  mapLabel = csvImportLabels.mapLabel,
  missingLabel = csvImportLabels.missingLabel,
  rowsLabel = csvImportLabels.rowsLabel,
  className,
  ...props
}: CsvImportProps) {
  const missingId = useId()
  const width = Math.min(Math.max(0, columns ?? rows.reduce((most, row) => Math.max(most, row.length), 0)), maxColumns)
  const headers = columnHeaders(rows, width, hasHeader, (index) => columnLabel(index + 1))
  const body = rows.slice(hasHeader ? 1 : 0).slice(0, Math.max(0, maxPreviewRows))
  const total = totalRows ?? Math.max(0, rows.length - (hasHeader ? 1 : 0))
  const missing = missingFields(fields, mapping.slice(0, width))
  const hasError = error !== undefined && error !== null && error !== false && error !== ""
  const dropStatus = useMemo(
    () =>
      hasError && (
        <span className="flex min-w-0 items-start gap-1 text-danger [&_svg]:mt-px [&_svg]:size-3.5 [&_svg]:shrink-0">
          <CircleAlert aria-hidden />
          <span className="min-w-0 [overflow-wrap:anywhere]">{error}</span>
        </span>
      ),
    [hasError, error],
  )
  const columnList = headers.map((header, index) => ({ header, index }))
  const bodyRows = body.map((cells, offset) => ({ cells, number: offset }))

  return (
    <div data-slot="csv-import" data-status={status} className={cn("grid min-w-0 gap-3", className)} {...props}>
      {status === "empty" || status === "error" ? (
        <DropZone
          onFiles={onFiles}
          accept={accept}
          maxSize={maxSize}
          multiple={false}
          title={dropTitle}
          description={dropDescription}
          status={dropStatus}
        />
      ) : (
        <>
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <span className="flex min-w-0 flex-1 items-center gap-2 text-sm font-medium [&_svg]:size-4 [&_svg]:shrink-0 [&_svg]:text-muted-foreground">
              <FileSpreadsheet aria-hidden />
              {fileName && (
                <span className="min-w-0 truncate" dir="auto" title={fileName}>
                  {fileName}
                </span>
              )}
            </span>
            {onReset && (
              <Button size="sm" variant="quiet" disabled={pending} onClick={onReset}>
                <RotateCcw aria-hidden />
                <span className="truncate">{resetLabel}</span>
              </Button>
            )}
          </div>
          {status === "parsing" ? (
            <div data-slot="csv-import-loading" aria-busy className="grid min-w-0 gap-1.5">
              <Skeleton className="h-7 w-full" />
              <Skeleton className="h-7 w-full" />
              <Skeleton className="h-7 w-2/3" />
            </div>
          ) : (
            <>
              {onHasHeaderChange && (
                <Field layout="row" label={headerLabel}>
                  <Switch checked={hasHeader} disabled={pending} onCheckedChange={onHasHeaderChange} />
                </Field>
              )}
              <div className="min-w-0 overflow-x-auto rounded-lg inset-ring inset-ring-border">
                <table data-slot="csv-import-preview" className="w-full min-w-max border-collapse text-sm">
                  <caption className="sr-only">{previewLabel}</caption>
                  <thead className="bg-surface-2">
                    <tr>
                      {columnList.map(({ header, index }) => (
                        <th key={index} scope="col" className="min-w-36 px-2 py-1.5 text-start align-top font-medium">
                          <span className="grid min-w-0 gap-1">
                            <span className="block max-w-48 truncate text-xs" dir="auto" title={header}>
                              {header}
                            </span>
                            <Select
                              value={mapping[index] ?? skipValue}
                              disabled={pending || !onMappingChange}
                              onValueChange={(value) =>
                                onMappingChange?.(
                                  assignField(
                                    Array.from({ length: width }, (_, i) => mapping[i] ?? null),
                                    index,
                                    value === skipValue ? null : value,
                                  ),
                                )
                              }
                            >
                              <SelectTrigger aria-label={mapLabel(header)} />
                              <SelectContent>
                                <SelectItem value={skipValue}>{skipLabel}</SelectItem>
                                {fields.map((field) => (
                                  <SelectItem key={field.id} value={field.id}>
                                    {field.label}
                                  </SelectItem>
                                ))}
                              </SelectContent>
                            </Select>
                          </span>
                        </th>
                      ))}
                    </tr>
                  </thead>
                  <tbody>
                    {bodyRows.map(({ cells: row, number }) => (
                      <tr key={number} className="border-t border-border">
                        {columnList.map(({ index }) => {
                          const cell = row[index] ?? ""
                          return (
                            <td key={index} className="px-2 py-1.5 align-top">
                              <span className="block max-w-48 truncate" dir="auto" title={cell}>
                                {cell}
                              </span>
                            </td>
                          )
                        })}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              <p className="min-w-0 text-xs text-muted-foreground tabular-nums">
                {rowsLabel(Math.min(body.length, total), total)}
              </p>
              {notice && <p className="min-w-0 text-xs text-warn [overflow-wrap:anywhere]">{notice}</p>}
              <div data-slot="csv-import-messages" aria-live="polite" className="-mt-3 min-w-0 not-empty:mt-0">
                {missing.length > 0 && (
                  <p id={missingId} className="min-w-0 text-xs text-danger [overflow-wrap:anywhere]">
                    {missingLabel(missing.map((field) => field.label).join(", "))}
                  </p>
                )}
                {hasError && <p className="min-w-0 text-sm text-danger [overflow-wrap:anywhere]">{error}</p>}
              </div>
              {onImport && (
                <div className="flex min-w-0 justify-end">
                  <Button
                    variant="primary"
                    loading={pending}
                    disabled={pending || missing.length > 0 || body.length === 0}
                    aria-describedby={missing.length > 0 ? missingId : undefined}
                    onClick={onImport}
                  >
                    {importLabel}
                  </Button>
                </div>
              )}
            </>
          )}
        </>
      )}
    </div>
  )
}

export { CsvImport }

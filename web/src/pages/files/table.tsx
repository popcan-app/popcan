import {
  AppIcon,
  cn,
  DataTable,
  FileIcon,
  FileThumb,
  formatModified,
  formatSize,
  MoreMenu,
  type DataTableColumn,
  type MoreMenuItem,
} from "@popcan/ui"
import { kit, kitProps } from "../../i18n/kit.gen"
import { useNarrow } from "../../lib/use-narrow"
import { iconUrl } from "../apps-model"
import type { PhoneApps } from "../stash/apps"
import { kindText, type PhoneFile } from "./model"

export function AppMark({ app, apps, live }: { app: string; apps: PhoneApps; live: boolean }) {
  return (
    <AppIcon
      name={apps.nameOf(app)}
      src={live ? iconUrl(app.split("@")[0] ?? app) : undefined}
      paint={apps.paintOf(app)}
      size="sm"
    />
  )
}

/** The files of a folder or of an app as rows, each with the app it came from. */
export function FilesTable({
  label,
  files,
  now,
  apps,
  live,
  folderOf,
  selectedId,
  onSelect,
  onOpen,
  checkedIds,
  onCheckedIdsChange,
  menu,
}: {
  label: string
  files: readonly PhoneFile[]
  now: number
  apps: PhoneApps
  live: boolean
  /** Names the folder of a file while the rows are of more than one */
  folderOf?: (file: PhoneFile) => string
  selectedId: string | null
  onSelect: (file: PhoneFile) => void
  onOpen: (file: PhoneFile) => void
  checkedIds: readonly string[]
  onCheckedIdsChange: (ids: string[]) => void
  menu: (file: PhoneFile) => MoreMenuItem[]
}) {
  const narrow = useNarrow()
  const text = kit.fileBrowser
  const name = (file: PhoneFile) => {
    const { from } = file
    const folder = folderOf?.(file)
    return (
      <button
        type="button"
        data-slot="files-name"
        aria-current={file.id === selectedId || undefined}
        onClick={() => onSelect(file)}
        onDoubleClick={() => file.kind === "folder" && onOpen(file)}
        onKeyDown={(event) => {
          if (event.key !== "Enter" || file.kind !== "folder") return
          event.preventDefault()
          onOpen(file)
        }}
        className={cn(
          "flex min-h-9 w-full min-w-0 items-center gap-2.5 rounded-md text-start outline-hidden focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-ring",
          file.id === selectedId && "font-medium",
        )}
      >
        {file.kind === "image" ? (
          <FileThumb name={file.name} src={file.thumbnailSrc} className="size-7.5" />
        ) : (
          <FileIcon name={file.name} kind={file.kind} />
        )}
        <span className="grid min-w-0 flex-1 gap-0.5">
          <span dir="auto" className="[overflow-wrap:anywhere]">
            {file.name}
          </span>
          {(from || folder) && (
            <span className="flex min-w-0 items-center gap-1.5 text-xs font-normal text-muted-foreground">
              {from?.app && <AppMark app={from.app} apps={apps} live={live} />}
              <span dir="auto" className="min-w-0 [overflow-wrap:anywhere]">
                {[from?.app && apps.nameOf(from.app), from && kindText(from.kind), folder].filter(Boolean).join(" · ")}
              </span>
            </span>
          )}
        </span>
      </button>
    )
  }
  const more = (file: PhoneFile) => {
    const items = menu(file)
    return items.length > 0 ? <MoreMenu label={kit.fileActionsMenu.trigger(file.name)} items={items} /> : null
  }
  const columns: DataTableColumn<PhoneFile>[] = [
    { id: "name", header: text.name, cell: name, className: "w-full" },
    {
      id: "size",
      header: text.size,
      align: "end",
      className: "whitespace-nowrap text-muted-foreground",
      cell: (file) => (file.kind === "folder" ? "—" : formatSize(file.size)),
    },
  ]
  if (!narrow)
    columns.push({
      id: "modified",
      header: text.modified,
      className: "whitespace-nowrap text-muted-foreground",
      cell: (file) => formatModified(file.modifiedAt, { now }),
    })
  columns.push({
    id: "more",
    header: "",
    headerHidden: true,
    cell: more,
  })
  return (
    <DataTable
      {...kitProps.dataTable}
      label={label}
      layout="table"
      columns={columns}
      rows={files}
      getRowId={(file) => file.id}
      rowLabel={text.selectText}
      selectAllLabel={text.selectAll}
      selectedIds={checkedIds}
      onSelectedIdsChange={onCheckedIdsChange}
    />
  )
}

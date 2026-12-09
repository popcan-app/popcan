import {
  Breadcrumbs,
  BulkBar,
  Button,
  CopyMoveDialog,
  DeleteFilesDialog,
  Empty,
  FileActionsMenu,
  FileBrowser,
  FilePreview,
  IconButton,
  Input,
  LoadError,
  NewFolderDialog,
  RenameDialog,
  SegmentedControl,
  SegmentedControlItem,
  StorageTree,
  UploadDialog,
  type ConflictPolicy,
  type DropZoneItem,
  type FileAction,
  type FileBrowserView,
  type FileEntry,
  type StorageRoot,
  type StorageSelection,
  type TransferMode,
} from "@popcan/ui"
import {
  Cloud,
  FileQuestion,
  Folder,
  FolderPlus,
  Power,
  Search,
  SearchX,
  Smartphone,
  Tablet,
  Upload,
} from "lucide-react"
import { useEffect, useRef, useState, type ReactNode } from "react"
import {
  devicesPackagesInstall,
  filesDelete,
  filesInstall,
  filesList,
  filesMkdir,
  filesRename,
  filesTransfer,
  filesUsage,
  type Device,
} from "../api/api.gen"
import { ApiError } from "../api/request"
import { downloadFile, downloadUrl, readFileStart, uploadFile, type FileUpload } from "../api/files"
import { t } from "../i18n"
import { kit, kitProps } from "../i18n/kit.gen"
import { navigate } from "../lib/router"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import type { RouteProps } from "../routes"
import { PageShell } from "../shell/page-shell"
import {
  archiveUrl,
  bulkDownload,
  conflicts,
  decodeText,
  filesHref,
  folderChain,
  gigabytes,
  IMAGE_PREVIEW_BYTES,
  imageType,
  installTarget,
  joinPath,
  LIST_LIMIT,
  MAX_UPLOAD_BYTES,
  MAX_UPLOAD_FILES,
  mergeFolders,
  nameOf,
  previewKind,
  segments,
  selectionPath,
  SHARED_ID,
  TEXT_PREVIEW_BYTES,
  toEntry,
  topFolder,
  where,
  withThumbnails,
} from "./files-model"
import { listEveryDevice } from "./nodes-model"

const inspectorActions: readonly FileAction[] = ["rename", "copy", "move", "delete"]

function errorText(err: unknown): string {
  if (err instanceof ApiError) {
    if (err.status === 409) return t("files.error.conflict")
    if (err.status === 403) return t("files.error.rejected")
    if (err.status === 507) return t("files.error.storage")
    if (err.status === 413) return t("files.error.tooLarge")
    if (err.status === 503) return t("files.error.busy")
    if (err.status === 404) return t("files.error.notFound")
  }
  return t("app.error")
}

function go(id: string, p: string) {
  navigate(filesHref(id, p))
}

async function deleteAll(device: string, ids: readonly string[]): Promise<unknown> {
  let failed: unknown
  for (const id of ids) {
    try {
      await filesDelete({ id: device, path: id, recursive: true })
    } catch (err) {
      failed = err
    }
  }
  return failed
}

function deviceIcon(d: Device) {
  return d.kind === "tablet" ? <Tablet /> : <Smartphone />
}

function isLive(d: Device): boolean {
  return d.state === "running" && d.connected
}

interface Preview {
  text?: string
  imageSrc?: string
  loading: boolean
}

function usePreview(device: string, entry: FileEntry | null, version: number): Preview {
  const kind = entry ? previewKind(entry) : "none"
  const path = entry && kind !== "none" ? entry.id : ""
  const key = path ? `${device}\u0000${path}\u0000${version}` : ""
  const [state, setState] = useState<{ key: string; text?: string; imageSrc?: string }>({ key: "" })
  useEffect(() => {
    if (!key) return () => {}
    const ctrl = new AbortController()
    let url: string | undefined
    const size = kind === "image" ? IMAGE_PREVIEW_BYTES : TEXT_PREVIEW_BYTES
    readFileStart(device, path, size, ctrl.signal)
      .then((buf) => {
        if (kind === "image") {
          url = URL.createObjectURL(new Blob([buf], { type: imageType(nameOf(path)) ?? "application/octet-stream" }))
          setState({ key, imageSrc: url })
        } else {
          setState({ key, text: decodeText(buf) })
        }
      })
      .catch(() => {
        if (!ctrl.signal.aborted) setState({ key })
      })
    return () => {
      ctrl.abort()
      if (url) URL.revokeObjectURL(url)
    }
  }, [key, device, path, kind])
  if (!key) return { loading: false }
  if (state.key !== key) return { loading: true }
  return { text: state.text, imageSrc: state.imageSrc, loading: false }
}

function Inspector({
  device,
  entry,
  location,
  version,
  now,
  alive,
  target,
  onInstall,
  onOpen,
  onAction,
  onSaved,
}: {
  device: string
  entry: FileEntry | null
  location: string
  version: number
  now: number
  alive: boolean
  target?: { id: string; name: string }
  onInstall: (entry: FileEntry, target: { id: string; name: string }) => void
  onOpen: (entry: FileEntry) => void
  onAction: (action: FileAction, id: string) => void
  onSaved: (message?: string) => void
}) {
  const preview = usePreview(device, alive ? entry : null, version)
  const [editing, setEditing] = useState(false)
  const [draft, setDraft] = useState("")
  const [saving, setSaving] = useState(false)
  const editable = entry?.kind === "text" && (entry.size ?? 0) <= TEXT_PREVIEW_BYTES && preview.text !== undefined
  const save = () => {
    if (!entry) return
    setSaving(true)
    uploadFile(device, entry.id, new Blob([draft], { type: "text/plain" }), true, () => {})
      .done.then(() => {
        setEditing(false)
        onSaved()
      })
      .catch((err: unknown) => onSaved(errorText(err)))
      .finally(() => setSaving(false))
  }
  return (
    <FilePreview
      {...kitProps.filePreview}
      entry={entry}
      now={now}
      loading={preview.loading}
      location={location}
      empty={
        <Empty
          icon={<FileQuestion />}
          title={t("files.preview.empty.title")}
          description={t("files.preview.empty.description")}
        />
      }
      text={preview.text}
      imageSrc={preview.imageSrc}
      imageLabel={entry?.name}
      textEditing={
        editable
          ? {
              editing,
              draft,
              saving,
              onDraftChange: setDraft,
              onEdit: () => {
                setDraft(preview.text ?? "")
                setEditing(true)
              },
              onSave: save,
              onCancel: () => setEditing(false),
            }
          : undefined
      }
      apk={
        entry?.kind === "apk"
          ? {
              appName: entry.name,
              packageName: target ? t("apps.install.device", { device: target.name }) : t("apps.install.noDevice"),
              onInstall: target && alive ? () => onInstall(entry, target) : undefined,
            }
          : undefined
      }
      onOpen={entry?.kind === "folder" ? () => onOpen(entry) : undefined}
      onDownload={alive && entry && entry.kind !== "folder" ? () => downloadFile(device, entry.id) : undefined}
      onCopyTo={alive && entry ? () => onAction("copy", entry.id) : undefined}
      actions={
        alive && entry ? (
          <FileActionsMenu
            {...kitProps.fileActionsMenu}
            entryId={entry.id}
            name={entry.name}
            actions={inspectorActions}
            onAction={onAction}
          />
        ) : undefined
      }
    />
  )
}

interface Transfer {
  mode: TransferMode
  ids: string[]
}

function TransferDialog({
  transfer,
  device,
  path,
  roots,
  onClose,
  onDone,
}: {
  transfer: Transfer
  device: string
  path: string
  roots: readonly StorageRoot[]
  onClose: () => void
  onDone: (message?: string) => void
}) {
  const [destination, setDestination] = useState<StorageSelection | null>(null)
  const [policy, setPolicy] = useState<ConflictPolicy>("keep-both")
  const [working, setWorking] = useState(false)
  const [error, setError] = useState<string>()
  const names = transfer.ids.map(nameOf)
  const destKey = destination ? `${destination.rootId}\u0000${selectionPath(destination)}` : ""
  const there = useQuery(`files-dest:${destKey}`, () =>
    destination
      ? filesList({ id: destination.rootId, path: selectionPath(destination), limit: LIST_LIMIT }).then(
          (l) => l.entries,
        )
      : Promise.resolve([]),
  )
  const destPath = destination ? selectionPath(destination) : "/"
  const below = (there.data ?? []).filter((e) => e.type === "dir").map((e) => joinPath(destPath, e.name))
  const choices = roots.map((r) =>
    r.id === destination?.rootId
      ? { ...r, folders: mergeFolders(r.folders ?? [], [...folderChain(destPath), ...below]) }
      : r,
  )
  const itemName =
    names.length > 2
      ? t("files.transfer.moreItems", { names: names.slice(0, 2).join(", "), count: names.length - 2 })
      : names.join(", ")
  const confirm = (dest: StorageSelection, p: ConflictPolicy) => {
    setWorking(true)
    setError(undefined)
    filesTransfer(
      { id: device },
      { mode: transfer.mode, paths: transfer.ids, toDevice: dest.rootId, toFolder: selectionPath(dest), policy: p },
    )
      .then((r) => {
        if (r.failed.length > 0) {
          setError(t("files.transfer.failed", { count: r.failed.length }))
          setWorking(false)
          onDone(t("files.transfer.failed", { count: r.failed.length }))
          return
        }
        onDone()
      })
      .catch((err: unknown) => {
        setError(errorText(err))
        setWorking(false)
      })
  }
  return (
    <CopyMoveDialog
      {...kitProps.copyMoveDialog}
      open
      onOpenChange={(open) => {
        if (!open && !working) onClose()
      }}
      mode={transfer.mode}
      itemCount={names.length}
      itemName={itemName}
      roots={choices}
      source={{ rootId: device, folderId: path === "/" ? undefined : path }}
      destination={destination}
      onDestinationChange={setDestination}
      conflicts={
        destination && there.data
          ? conflicts(
              names,
              there.data.map((e) => e.name),
            )
          : 0
      }
      conflictPolicy={policy}
      onConflictPolicyChange={setPolicy}
      working={working}
      error={error}
      onConfirm={confirm}
    />
  )
}

function Uploader({
  device,
  path,
  label,
  disabled,
  onUploaded,
}: {
  device: string
  path: string
  label: string
  disabled: boolean
  onUploaded: () => void
}) {
  const [items, setItems] = useState<DropZoneItem[]>([])
  const running = useRef(new Map<string, FileUpload>())
  const next = useRef(0)
  const patch = (id: string, p: Partial<DropZoneItem>) =>
    setItems((all) => all.map((it) => (it.id === id ? { ...it, ...p } : it)))
  const upload = (files: File[]) => {
    const fresh = files.map((file) => ({ file, id: `u${(next.current += 1)}` }))
    setItems((all) => [
      ...all,
      ...fresh.map(({ file, id }) => ({
        id,
        name: file.name,
        size: file.size,
        status: "uploading" as const,
        progress: 0,
      })),
    ])
    for (const { file, id } of fresh) {
      const job = uploadFile(device, joinPath(path, file.name), file, false, (progress) => patch(id, { progress }))
      running.current.set(id, job)
      job.done
        .then(() => {
          patch(id, { status: "done", progress: 1 })
          onUploaded()
        })
        .catch((err: unknown) => patch(id, { status: "error", progress: null, error: errorText(err) }))
        .finally(() => running.current.delete(id))
    }
  }
  const cancel = () => {
    for (const job of running.current.values()) job.abort()
    running.current.clear()
    setItems([])
  }
  return (
    <UploadDialog
      {...kitProps.uploadDialog}
      trigger={
        <Button variant="primary" disabled={disabled}>
          <Upload aria-hidden />
          {t("files.toolbar.upload")}
        </Button>
      }
      destination={t("files.upload.destination", { where: label })}
      maxSize={MAX_UPLOAD_BYTES}
      maxFiles={MAX_UPLOAD_FILES}
      disabled={disabled}
      items={items}
      onUpload={(accepted) => upload(accepted)}
      onRemove={(id) => {
        running.current.get(id)?.abort()
        setItems((all) => all.filter((it) => it.id !== id))
      }}
      onCancel={cancel}
      onDone={() => setItems([])}
    />
  )
}

interface Scoped<T> {
  key: string
  value: T
}

export default function FilesPage({ match }: RouteProps) {
  const now = useNow(60_000)
  const list = useQuery("every-device", () => listEveryDevice(), 10_000)
  const all = list.data ?? []
  const live = all.filter(isLive)
  const wanted = match.query.get("device")
  const device = wanted === SHARED_ID ? undefined : all.find((d) => d.id === wanted)
  const deviceId = device?.id ?? (wanted && !list.data ? wanted : SHARED_ID)
  const alive = device ? isLive(device) : deviceId === SHARED_ID
  const path = match.query.get("path") ?? "/"
  const loc = `${deviceId}\u0000${path}`
  const [version, setVersion] = useState(0)
  const [view, setView] = useState<FileBrowserView>("list")
  const [query, setQuery] = useState("")
  const [selected, setSelected] = useState<Scoped<string | null>>({ key: "", value: null })
  const [checked, setChecked] = useState<Scoped<string[]>>({ key: "", value: [] })
  const [renaming, setRenaming] = useState<string | null>(null)
  const [deleting, setDeleting] = useState<string[] | null>(null)
  const [transfer, setTransfer] = useState<Transfer | null>(null)
  const [folderOpen, setFolderOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const [notice, setNotice] = useState<Scoped<string | undefined>>({ key: "", value: undefined })
  const reload = () => setVersion((v) => v + 1)
  const say = (message?: string) => setNotice({ key: loc, value: message })

  const listing = useQuery(`files:${loc}:${alive}:${version}`, () =>
    filesList({ id: deviceId, path, limit: LIST_LIMIT }),
  )
  const liveIds = live.map((d) => d.id).join(",")
  const allIds = all.map((d) => d.id).join(",")
  const tops = useQuery(`files-roots:${allIds}:${liveIds}:${version}`, async () => {
    const pairs = await Promise.all(
      [SHARED_ID, ...all.map((d) => d.id)].map(async (id) => {
        const awake = id === SHARED_ID || live.some((d) => d.id === id)
        const [folders, usage] = await Promise.all([
          filesList({ id, path: "/", limit: LIST_LIMIT }).then(
            (l) => l.entries.filter((e) => e.type === "dir").map((e) => e.name),
            () => [] as string[],
          ),
          awake ? filesUsage({ id }).catch(() => undefined) : undefined,
        ])
        return [id, { folders, usage: usage?.known && usage.total > 0 ? usage : undefined }] as const
      }),
    )
    return new Map(pairs)
  })

  const plain = (listing.data?.entries ?? []).map((e) => toEntry(e, path))
  const entries = alive ? withThumbnails(deviceId, plain) : plain
  const selectedId = selected.key === loc ? selected.value : null
  const checkedIds = checked.key === loc ? checked.value : []
  const current = entries.find((e) => e.id === selectedId) ?? null
  const label = device?.name ?? t("files.volume.shared.label")
  const target = installTarget(deviceId, live)
  const location = where(path, label)

  const rootOf = (id: string, name: string, subtitle: string, icon: ReactNode): StorageRoot => {
    const top = tops.data?.get(id)
    return {
      id,
      label: name,
      subtitle,
      icon,
      tone: id === deviceId ? "primary" : "muted",
      used: top?.usage?.used,
      total: top?.usage?.total,
      folders: (top?.folders ?? []).map((folder) => ({
        id: `/${folder}`,
        name: folder,
        system: id !== SHARED_ID && folder === "Android",
      })),
    }
  }
  const roots: StorageRoot[] = [
    rootOf(SHARED_ID, t("files.volume.shared.label"), t("files.volume.shared.server"), <Cloud />),
    ...all.map((d) =>
      rootOf(d.id, d.name, isLive(d) ? t("files.volume.internal") : t("files.volume.internalAsleep"), deviceIcon(d)),
    ),
  ]
  const usage = tops.data?.get(deviceId)?.usage

  const open = (entry: FileEntry) => {
    if (entry.kind === "folder") go(deviceId, entry.id)
    else setSelected({ key: loc, value: entry.id })
  }
  const onAction = (action: FileAction, id: string) => {
    const entry = entries.find((e) => e.id === id)
    if (!entry) return
    if (action === "open") open(entry)
    else if (!alive) return
    else if (action === "download") downloadFile(deviceId, id)
    else if (action === "rename") setRenaming(id)
    else if (action === "copy" || action === "move") setTransfer({ mode: action, ids: [id] })
    else setDeleting([id])
  }
  const afterChange = (message?: string) => {
    say(message)
    reload()
  }

  const install = (entry: FileEntry, to: { id: string; name: string }) => {
    say(t("apps.install.uploading", { name: entry.name }))
    filesInstall({ id: deviceId }, { path: entry.id, toDevice: to.id })
      .then((up) => devicesPackagesInstall({ id: up.device }, { uploads: [up.upload] }))
      .then((r) =>
        say(
          r.installed
            ? t("apps.install.done", { package: r.package ?? "" })
            : t("apps.install.failed", { code: r.code ?? "" }),
        ),
      )
      .catch((err: unknown) => say(errorText(err)))
  }
  const download = () => {
    const bulk = bulkDownload(checkedIds, entries)
    if (bulk.kind === "archive") downloadUrl(archiveUrl(deviceId, bulk.ids, path === "/" ? label : nameOf(path)))
    else for (const id of bulk.ids) downloadFile(deviceId, id)
  }

  const renamed = renaming ? (entries.find((e) => e.id === renaming) ?? null) : null
  const names = entries.map((e) => e.name)
  const listingTotal = listing.data?.total ?? 0

  const tabs = (
    <SegmentedControl
      aria-label={t("files.toolbar.view.label")}
      value={view}
      onValueChange={(v) => setView(v === "grid" ? "grid" : "list")}
    >
      <SegmentedControlItem value="list">{t("files.toolbar.view.list")}</SegmentedControlItem>
      <SegmentedControlItem value="grid">{t("files.toolbar.view.grid")}</SegmentedControlItem>
    </SegmentedControl>
  )
  const actions = (
    <>
      <Uploader key={loc} device={deviceId} path={path} label={location} disabled={!alive} onUploaded={reload} />
      <NewFolderDialog
        {...kitProps.newFolderDialog}
        open={folderOpen}
        onOpenChange={setFolderOpen}
        trigger={
          <IconButton label={t("files.toolbar.newFolder")} disabled={!alive}>
            <FolderPlus aria-hidden />
          </IconButton>
        }
        location={t("files.newFolder.location", { where: location })}
        existingNames={names}
        creating={busy}
        onCreate={(name) => {
          setBusy(true)
          filesMkdir({ id: deviceId }, { path: joinPath(path, name) })
            .then(() => {
              setFolderOpen(false)
              afterChange()
            })
            .catch((err: unknown) => say(errorText(err)))
            .finally(() => setBusy(false))
        }}
      />
    </>
  )

  if (list.error && !list.data) {
    return (
      <PageShell section="files">
        <LoadError {...kitProps.loadError} onRetry={list.reload} />
      </PageShell>
    )
  }

  const status =
    listingTotal > entries.length
      ? kit.fileBrowser.cappedText({ shown: String(entries.length), total: String(listingTotal) })
      : usage
        ? t("files.page.status", {
            count: entries.length,
            used: gigabytes(usage.used),
            total: gigabytes(usage.total),
          })
        : kit.fileBrowser.itemCount(entries.length)

  return (
    <PageShell
      section="files"
      subtitle={notice.key === loc && notice.value ? notice.value : label}
      tabs={tabs}
      actions={actions}
      inspector={
        <Inspector
          key={`${loc}\u0000${current?.id ?? ""}`}
          device={deviceId}
          entry={current}
          location={location}
          version={version}
          now={now}
          alive={alive}
          target={target}
          onInstall={install}
          onOpen={open}
          onAction={onAction}
          onSaved={afterChange}
        />
      }
      inspectorLabel={t("files.preview.label")}
      status={status}
    >
      <div className="flex h-full min-h-0 min-w-0">
        <div className="w-62.5 shrink-0 overflow-y-auto border-e border-border bg-background p-2">
          <StorageTree
            {...kitProps.storageTree}
            label={t("files.tree.label")}
            roots={roots}
            selected={{ rootId: deviceId, folderId: topFolder(path) }}
            onSelect={(s) => go(s.rootId, selectionPath(s))}
          />
        </div>
        <div className="flex min-h-0 min-w-0 flex-1 flex-col">
          <div className="flex min-h-9.5 min-w-0 flex-wrap items-center gap-2 border-b border-border px-3 py-1.5">
            <Breadcrumbs
              {...kitProps.breadcrumbs}
              className="min-w-0 flex-1"
              segments={segments(path, label)}
              onNavigate={(id) => go(deviceId, id)}
            />
            <Input
              type="search"
              variant="search"
              className="w-45"
              start={<Search aria-hidden />}
              placeholder={t("files.toolbar.search.placeholder")}
              aria-label={t("files.toolbar.search.label")}
              value={query}
              onChange={(event) => setQuery(event.target.value)}
            />
          </div>
          <div className="min-h-0 min-w-0 flex-1 overflow-y-auto px-2.5 py-1.5">
            <FileBrowser
              {...kitProps.fileBrowser}
              label={t("files.list.label")}
              view={view}
              entries={entries}
              query={query}
              now={now}
              loading={listing.loading && !listing.data}
              maxItems={LIST_LIMIT}
              selectedId={selectedId}
              onSelect={(entry) => setSelected({ key: loc, value: entry.id })}
              onOpen={open}
              checkedIds={checkedIds}
              onCheckedIdsChange={(ids) => setChecked({ key: loc, value: ids })}
              onAction={onAction}
              actionLabels={kitProps.fileActionsMenu.labels}
              empty={
                <Empty
                  icon={<Folder />}
                  title={t("files.list.empty.title")}
                  description={t("files.list.empty.description")}
                />
              }
              filteredEmpty={
                <Empty
                  icon={<SearchX />}
                  title={t("files.list.noMatches.title")}
                  description={t("files.list.noMatches.description")}
                />
              }
              asleep={
                device && !alive ? (
                  <Empty
                    icon={<Power />}
                    title={t("files.list.asleep.title", { name: label })}
                    description={
                      listing.data?.cached ? t("files.list.asleep.description") : t("files.list.asleep.noListing")
                    }
                  />
                ) : undefined
              }
              error={
                alive && listing.error && !listing.data ? (
                  <LoadError {...kitProps.loadError} onRetry={listing.reload} />
                ) : undefined
              }
            />
          </div>
          {alive && checkedIds.length > 0 ? (
            <div className="min-w-0 px-2.5 py-2">
              <BulkBar
                {...kitProps.bulkBar}
                count={checkedIds.length}
                onDownload={download}
                onCopy={() => setTransfer({ mode: "copy", ids: checkedIds })}
                onMove={() => setTransfer({ mode: "move", ids: checkedIds })}
                onDelete={() => setDeleting(checkedIds)}
                onClear={() => setChecked({ key: loc, value: [] })}
              />
            </div>
          ) : null}
        </div>
      </div>
      {renamed ? (
        <RenameDialog
          {...kitProps.renameDialog}
          open
          onOpenChange={(isOpen) => {
            if (!isOpen) setRenaming(null)
          }}
          location={t("files.newFolder.location", { where: location })}
          name={renamed.name}
          folder={renamed.kind === "folder"}
          existingNames={names}
          renaming={busy}
          onRename={(name) => {
            setBusy(true)
            filesRename({ id: deviceId }, { path: renamed.id, name })
              .then((r) => {
                setRenaming(null)
                setSelected({ key: loc, value: r.to })
                afterChange()
              })
              .catch((err: unknown) => say(errorText(err)))
              .finally(() => setBusy(false))
          }}
        />
      ) : null}
      {deleting ? (
        <DeleteFilesDialog
          {...kitProps.deleteFilesDialog}
          open
          onOpenChange={(isOpen) => {
            if (!isOpen && !busy) setDeleting(null)
          }}
          items={deleting.map((id) => ({ id, name: nameOf(id) }))}
          deleting={busy}
          onConfirm={() => {
            setBusy(true)
            void deleteAll(deviceId, deleting)
              .then((failed) => {
                setDeleting(null)
                setChecked({ key: loc, value: checkedIds.filter((id) => !deleting.includes(id)) })
                afterChange(failed ? errorText(failed) : undefined)
              })
              .finally(() => setBusy(false))
          }}
        />
      ) : null}
      {transfer ? (
        <TransferDialog
          transfer={transfer}
          device={deviceId}
          path={path}
          roots={roots.filter((r) => r.id === SHARED_ID || live.some((d) => d.id === r.id))}
          onClose={() => setTransfer(null)}
          onDone={(message) => {
            if (!message) setTransfer(null)
            setChecked({ key: loc, value: [] })
            afterChange(message)
          }}
        />
      ) : null}
    </PageShell>
  )
}

import {
  Breadcrumbs,
  BulkBar,
  Button,
  CopyMoveDialog,
  DeleteFilesDialog,
  Dialog,
  DialogContent,
  Empty,
  FileActionsMenu,
  FileBrowser,
  FilePreview,
  filterFiles,
  Input,
  KeyValueList,
  KeyValueRow,
  LoadError,
  NewFolderDialog,
  PhoneLayout,
  RenameDialog,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  sortFiles,
  StorageTree,
  UploadDialog,
  type ConflictPolicy,
  type DropZoneItem,
  type FileAction,
  type FileBrowserView,
  type FileEntry,
  type MoreMenuItem,
  type PageAction,
  type StorageRoot,
  type StorageSelection,
  type TransferMode,
} from "@popcan/ui"
import {
  Copy,
  Download,
  FileQuestion,
  Folder,
  FolderInput,
  FolderOpen,
  FolderPlus,
  LayoutGrid,
  List,
  Pencil,
  Power,
  Search,
  SearchX,
  Smartphone,
  Tablet,
  Trash2,
  Upload,
} from "lucide-react"
import { useEffect, useRef, useState, type ReactNode } from "react"
import {
  appsFilesInstall,
  appsJobs,
  deviceGet,
  filesDelete,
  filesInstall,
  filesList,
  filesMkdir,
  filesRename,
  filesTransfer,
  filesUsage,
  type Device,
  type FilesMoved,
} from "../api/api.gen"
import { downloadFile, downloadUrl, readFileStart, uploadFile, type FileUpload } from "../api/files"
import { ApiError } from "../api/request"
import { t } from "../i18n"
import { kit, kitProps } from "../i18n/kit.gen"
import { held, useHeld } from "../lib/held"
import { navigate } from "../lib/router"
import { useNarrow } from "../lib/use-narrow"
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
  installOf,
  imageType,
  joinPath,
  LIST_LIMIT,
  MAX_UPLOAD_BYTES,
  MAX_UPLOAD_FILES,
  mergeFolders,
  movedDrafts,
  nameOf,
  parentOf,
  previewKind,
  segments,
  selectionPath,
  TEXT_PREVIEW_BYTES,
  textToSave,
  toEntry,
  topFolder,
  where,
  withFileDraft,
  withThumbnails,
  type FileDraft,
  type FileDrafts,
  type FileText,
} from "./files-model"
import { appPath, failText, jobText } from "./apps-model"
import { appChoices, appFilesHref, byText, fromOf, profileOf, savedBy, savers, type PhoneFile } from "./files/model"
import { SendButton, sendItems, SendNote, useSender, type Sender } from "./files/send"
import { AppMark, FilesTable } from "./files/table"
import { usePhoneApps, type PhoneApps } from "./stash/apps"

const PHONE_ROOT = "phone"
const inspectorActions = ["rename", "copy", "move", "delete"] as const satisfies readonly FileAction[]
/** Copies, archives, small pictures and installs know the storage of the main profile alone. */
const ownActions = ["rename", "delete"] as const satisfies readonly FileAction[]
const folderActions = ["open", ...inspectorActions] as const satisfies readonly FileAction[]
const fileActions = ["download", ...inspectorActions] as const satisfies readonly FileAction[]
const ALL_APPS = "all"
const fileIcons: Partial<Record<FileAction, ReactNode>> = {
  open: <FolderOpen aria-hidden />,
  download: <Download aria-hidden />,
  rename: <Pencil aria-hidden />,
  copy: <Copy aria-hidden />,
  move: <FolderInput aria-hidden />,
  delete: <Trash2 aria-hidden />,
}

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

function go(p: string) {
  navigate(filesHref(p))
}

async function deleteAll(ids: readonly string[], profile: number): Promise<unknown> {
  let failed: unknown
  for (const id of ids) {
    try {
      await filesDelete({ path: id, recursive: true, profile: profile || undefined })
    } catch (err) {
      failed = err
    }
  }
  return failed
}

function deviceIcon(d: Device | undefined) {
  return d?.kind === "tablet" ? <Tablet /> : <Smartphone />
}

function isLive(d: Device | undefined): boolean {
  return d !== undefined && d.state === "running" && d.connected
}

const heldDrafts = held<FileDrafts>({}, (all) => Object.values(all).some((d) => d.text !== d.before))

function useDrafts() {
  return { drafts: useHeld(heldDrafts), change: heldDrafts.change }
}

interface Preview {
  text?: FileText
  /** The version of the file the text was read from */
  version?: string
  imageSrc?: string
  loading: boolean
}

function usePreview(entry: FileEntry | null, version: number, profile: number): Preview {
  const kind = entry ? previewKind(entry) : "none"
  const path = entry && kind !== "none" ? entry.id : ""
  const key = path ? `${path}\u0000${profile}\u0000${version}` : ""
  const [state, setState] = useState<{ key: string; text?: FileText; version?: string; imageSrc?: string }>({ key: "" })
  useEffect(() => {
    if (!key) return () => {}
    const ctrl = new AbortController()
    let url: string | undefined
    const size = kind === "image" ? IMAGE_PREVIEW_BYTES : TEXT_PREVIEW_BYTES
    readFileStart(path, size, ctrl.signal, profile)
      .then(({ bytes, version: read }) => {
        if (kind === "image") {
          url = URL.createObjectURL(new Blob([bytes], { type: imageType(nameOf(path)) ?? "application/octet-stream" }))
          setState({ key, imageSrc: url })
        } else {
          setState({ key, text: decodeText(bytes), version: read })
        }
      })
      .catch(() => {
        if (!ctrl.signal.aborted) setState({ key })
      })
    return () => {
      ctrl.abort()
      if (url) URL.revokeObjectURL(url)
    }
  }, [key, path, kind, profile])
  if (!key) return { loading: false }
  if (state.key !== key) return { loading: true }
  return { text: state.text, version: state.version, imageSrc: state.imageSrc, loading: false }
}

function Inspector({
  entry,
  location,
  version,
  now,
  alive,
  onInstall,
  onOpen,
  onAction,
  draft,
  onDraft,
  onSaved,
  onDropped,
  onFailed,
  sender,
  apps,
  profile,
  narrow = false,
}: {
  entry: PhoneFile | null
  location: string
  version: number
  now: number
  alive: boolean
  onInstall: (entry: FileEntry) => void
  onOpen: (entry: FileEntry) => void
  onAction: (action: FileAction, id: string) => void
  draft: FileDraft | undefined
  onDraft: (path: string, draft: FileDraft | undefined) => void
  onSaved: () => void
  /** The edit was dropped: the file may not be the one that was read any more */
  onDropped: () => void
  onFailed: (message: string) => void
  sender: Sender
  apps: PhoneApps
  /** The Android profile whose storage the file is in; only that of the main one can be written to */
  profile: number
  /** The line on top has the actions */
  narrow?: boolean
}) {
  const preview = usePreview(alive ? entry : null, version, profile)
  const [saving, setSaving] = useState(false)
  const [changed, setChanged] = useState(false)
  const read = preview.text
  const editable =
    alive &&
    profile === 0 &&
    entry?.kind === "text" &&
    (draft !== undefined || (read?.editable === true && !!preview.version))
  const save = (over: boolean) => {
    if (!entry || !draft) return
    setChanged(false)
    const text = textToSave(draft.before, draft.text)
    setSaving(true)
    uploadFile(entry.id, new Blob([text], { type: "text/plain" }), over, () => {}, over ? undefined : draft.version)
      .done.then(() => {
        onDraft(entry.id, undefined)
        onSaved()
      })
      .catch((err: unknown) => {
        if (!(err instanceof ApiError && err.status === 412)) return onFailed(errorText(err))
        setChanged(true)
      })
      .finally(() => setSaving(false))
  }
  return (
    <>
      <FilePreview
        {...kitProps.filePreview}
        entry={entry}
        now={now}
        loading={preview.loading && !(editable && draft)}
        location={location}
        empty={
          <Empty
            icon={<FileQuestion />}
            title={t("files.preview.empty.title")}
            description={t("files.preview.empty.description")}
          />
        }
        text={read?.text}
        imageSrc={preview.imageSrc}
        imageLabel={entry?.name}
        textEditing={
          editable
            ? {
                editing: draft !== undefined,
                draft: draft?.text ?? "",
                saving,
                onDraftChange: (text) => draft && onDraft(entry.id, { ...draft, text }),
                onEdit: () =>
                  read && onDraft(entry.id, { before: read.text, text: read.text, version: preview.version ?? "" }),
                onSave: () => save(false),
                onCancel: () => {
                  onDraft(entry.id, undefined)
                  onDropped()
                },
              }
            : undefined
        }
        apk={
          entry?.kind === "apk"
            ? {
                appName: entry.name,
                packageName: alive ? t("apps.install.device") : t("apps.install.noDevice"),
                onInstall: alive && profile === 0 ? () => onInstall(entry) : undefined,
              }
            : undefined
        }
        onOpen={entry?.kind === "folder" ? () => onOpen(entry) : undefined}
        onDownload={alive && entry && entry.kind !== "folder" ? () => downloadFile(entry.id, profile) : undefined}
        onCopyTo={alive && entry && profile === 0 ? () => onAction("copy", entry.id) : undefined}
        actions={
          alive && entry ? (
            <>
              {entry.kind !== "folder" && <SendButton sender={sender} path={entry.id} />}
              {!narrow && (
                <FileActionsMenu
                  {...kitProps.fileActionsMenu}
                  entryId={entry.id}
                  name={entry.name}
                  actions={profile > 0 ? ownActions : inspectorActions}
                  onAction={onAction}
                />
              )}
            </>
          ) : undefined
        }
      />
      {entry?.from?.app && (
        <KeyValueList className="mx-3.5 mb-3.5">
          <KeyValueRow
            label={byText(entry.from.kind)}
            value={
              <a
                href={appPath(entry.from.app)}
                className="inline-flex max-w-full min-w-0 items-center gap-1.5 rounded-sm underline-offset-2 outline-hidden hover:underline focus-visible:outline-2 focus-visible:outline-ring"
              >
                <AppMark app={entry.from.app} apps={apps} live={alive} />
                <span dir="auto" className="min-w-0 truncate">
                  {apps.nameOf(entry.from.app)}
                </span>
              </a>
            }
          />
        </KeyValueList>
      )}
      {entry && <SendNote sender={sender} path={entry.id} />}
      {changed ? (
        <Dialog open onOpenChange={(open) => !open && setChanged(false)}>
          <DialogContent
            {...kitProps.dialogContent}
            title={t("files.changed.title")}
            description={t("files.changed.text")}
            footer={
              <>
                <Button onClick={() => setChanged(false)}>{t("files.changed.keep")}</Button>
                <Button variant="danger" onClick={() => save(true)}>
                  {t("files.changed.replace")}
                </Button>
              </>
            }
          />
        </Dialog>
      ) : null}
    </>
  )
}

interface Transfer {
  mode: TransferMode
  ids: string[]
}

function TransferDialog({
  transfer,
  path,
  root,
  onClose,
  onMoved,
  onDone,
}: {
  transfer: Transfer
  path: string
  root: StorageRoot
  onClose: () => void
  onMoved: (files: readonly FilesMoved[]) => void
  onDone: (message?: string) => void
}) {
  const [destination, setDestination] = useState<StorageSelection | null>(null)
  const [policy, setPolicy] = useState<ConflictPolicy>("keep-both")
  const [working, setWorking] = useState(false)
  const [error, setError] = useState<string>()
  const names = transfer.ids.map(nameOf)
  const destPath = destination ? selectionPath(destination) : "/"
  const there = useQuery(`files-dest:${destination ? destPath : ""}`, () =>
    destination ? filesList({ path: destPath, limit: LIST_LIMIT }).then((l) => l.entries) : Promise.resolve([]),
  )
  const below = (there.data ?? []).filter((e) => e.type === "dir").map((e) => joinPath(destPath, e.name))
  const choices = [
    destination ? { ...root, folders: mergeFolders(root.folders ?? [], [...folderChain(destPath), ...below]) } : root,
  ]
  const itemName =
    names.length > 2
      ? t("files.transfer.moreItems", { names: names.slice(0, 2).join(", "), count: names.length - 2 })
      : names.join(", ")
  const confirm = (dest: StorageSelection, p: ConflictPolicy) => {
    setWorking(true)
    setError(undefined)
    filesTransfer({ mode: transfer.mode, paths: transfer.ids, toFolder: selectionPath(dest), policy: p })
      .then((r) => {
        if (transfer.mode === "move") onMoved(r.done)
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
      source={{ rootId: PHONE_ROOT, folderId: path === "/" ? undefined : path }}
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
  path,
  label,
  disabled,
  open,
  onOpenChange,
  onUploaded,
}: {
  path: string
  label: string
  disabled: boolean
  open: boolean
  onOpenChange: (open: boolean) => void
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
      const job = uploadFile(joinPath(path, file.name), file, false, (progress) => patch(id, { progress }))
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
      open={open}
      onOpenChange={onOpenChange}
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

const JOB_MS = 3_000

interface Scoped<T> {
  key: string
  value: T
}

export default function FilesPage({ match }: RouteProps) {
  const now = useNow(60_000)
  const phone = useQuery("device", () => deviceGet(), 10_000)
  const device = phone.data
  const alive = isLive(device)
  const path = match.query.get("path") ?? "/"
  const ofApp = match.query.get("app") || undefined
  const loc = ofApp ? `app:${ofApp}` : path
  const apps = usePhoneApps()
  const profile = profileOf(ofApp)
  const sender = useSender(profile)
  const [version, setVersion] = useState(0)
  const [view, setView] = useState<FileBrowserView>("list")
  const [query, setQuery] = useState("")
  const [selected, setSelected] = useState<Scoped<string | null>>({ key: "", value: null })
  const [checked, setChecked] = useState<Scoped<string[]>>({ key: "", value: [] })
  const [renaming, setRenaming] = useState<string | null>(null)
  const [deleting, setDeleting] = useState<string[] | null>(null)
  const [transfer, setTransfer] = useState<Transfer | null>(null)
  const [folderOpen, setFolderOpen] = useState(false)
  const [uploadOpen, setUploadOpen] = useState(false)
  const narrow = useNarrow()
  const [busy, setBusy] = useState(false)
  const [notice, setNotice] = useState<Scoped<string | undefined>>({ key: "", value: undefined })
  const say = (message?: string) => setNotice({ key: loc, value: message })
  const [job, setJob] = useState<string>()
  useQuery(
    `files-job:${job ?? ""}`,
    async () => {
      if (!job) return
      const install = installOf(await appsJobs(), job)
      if (install) say(install.text)
      if (!install || install.ended) setJob(undefined)
    },
    job ? JOB_MS : 0,
  )

  const listing = useQuery(`files:${loc}:${alive}`, async () => {
    if (ofApp) {
      const saved = await savedBy(ofApp)
      return { ...saved, cached: !alive }
    }
    const list = await filesList({ path, limit: LIST_LIMIT })
    const files = list.entries.map((e): PhoneFile => ({ ...toEntry(e, path), from: fromOf(e.saved) }))
    return { files, total: list.total, cached: list.cached === true }
  })
  const saving = useQuery("files-savers", savers)
  const rootInfo = useQuery(`files-root:${alive}`, async () => {
    const [folders, usage] = await Promise.all([
      filesList({ path: "/", limit: LIST_LIMIT }).then(
        (l) => l.entries.filter((e) => e.type === "dir").map((e) => e.name),
        () => [] as string[],
      ),
      alive ? filesUsage().catch(() => undefined) : undefined,
    ])
    return { folders, usage: usage?.known && usage.total > 0 ? usage : undefined }
  })

  const reload = () => {
    setVersion((v) => v + 1)
    listing.reload()
    saving.reload()
    rootInfo.reload()
  }
  const { drafts, change: changeDrafts } = useDrafts()

  const plain = listing.data?.files ?? []
  const entries: PhoneFile[] = alive && profile === 0 ? withThumbnails(plain) : plain
  const selectedId = selected.key === loc ? selected.value : null
  const checkedIds = checked.key === loc ? checked.value : []
  const current = entries.find((e) => e.id === selectedId) ?? null
  const label = device?.name ?? t("files.volume.internal")
  const location = where(ofApp && current ? parentOf(current.id) : path, label)
  const usage = rootInfo.data?.usage

  const root: StorageRoot = {
    id: PHONE_ROOT,
    label,
    subtitle: alive ? t("files.volume.internal") : t("files.volume.internalAsleep"),
    icon: deviceIcon(device),
    tone: "primary",
    used: usage?.used,
    total: usage?.total,
    folders: (rootInfo.data?.folders ?? []).map((folder) => ({
      id: `/${folder}`,
      name: folder,
      system: folder === "Android",
    })),
  }

  const open = (entry: FileEntry) => {
    if (entry.kind === "folder") go(entry.id)
    else setSelected({ key: loc, value: entry.id })
  }
  const onAction = (action: FileAction, id: string) => {
    const entry = entries.find((e) => e.id === id)
    if (!entry) return
    if (action === "open") open(entry)
    else if (!alive) return
    else if (action === "download") downloadFile(id, profile)
    else if (action === "rename") setRenaming(id)
    else if (action === "copy" || action === "move") setTransfer({ mode: action, ids: [id] })
    else setDeleting([id])
  }
  const afterChange = (message?: string) => {
    say(message)
    reload()
  }

  const install = (entry: FileEntry) => {
    say(t("apps.install.uploading", { name: entry.name }))
    filesInstall({ path: entry.id })
      .then(async (file) => {
        if (!file.installable) return say(failText(file.verdict))
        const started = await appsFilesInstall({ file: file.id }, {})
        say(jobText(started))
        setJob(started.id)
      })
      .catch((err: unknown) => say(errorText(err)))
  }
  const download = () => {
    const bulk = profile > 0 ? { kind: "files" as const, ids: checkedIds } : bulkDownload(checkedIds, entries)
    if (bulk.kind === "archive")
      downloadUrl(archiveUrl(bulk.ids, loc === "/" ? label : ofApp ? apps.nameOf(ofApp) : nameOf(path)))
    else for (const id of bulk.ids) downloadFile(id, profile)
  }

  const renamed = renaming ? (entries.find((e) => e.id === renaming) ?? null) : null
  const names = entries.map((e) => e.name)
  const listingTotal = listing.data?.total ?? 0

  const tabs = {
    label: t("files.toolbar.view.label"),
    value: view,
    onChange: (v: string) => setView(v === "grid" ? "grid" : "list"),
    items: [
      { id: "list", label: t("files.toolbar.view.list") },
      { id: "grid", label: t("files.toolbar.view.grid") },
    ],
  }
  const actions: PageAction[] = [
    {
      id: "upload",
      label: t("files.toolbar.upload"),
      icon: <Upload aria-hidden />,
      variant: narrow ? "ghost" : "primary",
      disabled: !alive,
      onSelect: () => setUploadOpen(true),
    },
  ]
  if (!narrow)
    actions.unshift({
      id: "folder",
      label: t("files.toolbar.newFolder"),
      icon: <FolderPlus aria-hidden />,
      variant: "ghost",
      disabled: !alive,
      onSelect: () => setFolderOpen(true),
    })
  const pageMenu: MoreMenuItem[] = [
    {
      id: "folder",
      label: t("files.toolbar.newFolder"),
      icon: <FolderPlus aria-hidden />,
      disabled: !alive,
      onSelect: () => setFolderOpen(true),
    },
    {
      id: "view",
      label: view === "grid" ? t("files.toolbar.view.asList") : t("files.toolbar.view.asGrid"),
      icon: view === "grid" ? <List aria-hidden /> : <LayoutGrid aria-hidden />,
      onSelect: () => setView(view === "grid" ? "list" : "grid"),
    },
  ]
  const fileLabels = kitProps.fileActionsMenu.labels
  const sending: Sender = {
    ...sender,
    send: (file, target) => {
      setSelected({ key: loc, value: file })
      sender.send(file, target)
    },
  }
  const actionsOf = (entry: FileEntry): readonly FileAction[] => {
    if (profile > 0) return ["download", ...ownActions]
    if (!alive) return ["open"]
    return entry.kind === "folder" ? folderActions : fileActions
  }
  const fileMenu = (entry: FileEntry): MoreMenuItem[] => {
    const folder = entry.kind === "folder"
    if (!alive && !folder) return []
    const items = actionsOf(entry).map((id): MoreMenuItem => ({
      id,
      label: fileLabels[id],
      icon: fileIcons[id],
      tone: id === "delete" ? "danger" : undefined,
      separated: id === "delete",
      onSelect: () => onAction(id, entry.id),
    }))
    return folder ? items : items.toSpliced(-1, 0, ...sendItems(sending, entry.id))
  }

  if (phone.error && !phone.data) {
    return (
      <PageShell section="files">
        <LoadError {...kitProps.loadError} onRetry={phone.reload} />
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

  const inspector = (
    <Inspector
      key={`${loc}\u0000${current?.id ?? ""}`}
      entry={current}
      location={location}
      version={version}
      now={now}
      alive={alive}
      onInstall={install}
      onOpen={open}
      onAction={onAction}
      draft={current && profile === 0 ? drafts[current.id] : undefined}
      onDraft={(p, d) => changeDrafts((all) => withFileDraft(all, p, d))}
      onSaved={() => afterChange()}
      onDropped={reload}
      onFailed={say}
      sender={sender}
      apps={apps}
      profile={profile}
      narrow={narrow}
    />
  )
  const choices = appChoices(saving.data ?? [], ofApp, apps.nameOf)
  const found = filterFiles(entries, { query }) as PhoneFile[]
  const rows = ofApp
    ? found.toSorted((a, b) => (b.modifiedAt ?? 0) - (a.modifiedAt ?? 0))
    : (sortFiles(found) as PhoneFile[])
  const listLabel = ofApp ? t("files.app.label", { app: apps.nameOf(ofApp) }) : t("files.list.label")
  const asleep =
    device && !alive ? (
      <Empty
        icon={<Power />}
        title={t("files.list.asleep.title")}
        description={listing.data?.cached ? t("files.list.asleep.description") : t("files.list.asleep.noListing")}
      />
    ) : undefined
  const select = (entry: FileEntry) => (narrow ? open(entry) : setSelected({ key: loc, value: entry.id }))
  const check = (ids: string[]) => setChecked({ key: loc, value: ids })
  const browser = (
    <div className="flex h-full min-h-0 min-w-0 flex-col">
      <div className="flex min-h-9.5 min-w-0 flex-wrap items-center gap-2 border-b border-border px-3 py-1.5">
        {!narrow && ofApp && (
          <h2 dir="auto" className="min-w-0 flex-1 truncate text-sm font-medium">
            {listLabel}
          </h2>
        )}
        {!narrow && !ofApp && (
          <Breadcrumbs
            {...kitProps.breadcrumbs}
            className="min-w-0 flex-1"
            segments={segments(path, label)}
            onNavigate={go}
          />
        )}
        <Input
          type="search"
          variant="search"
          className="w-45 max-md:w-full"
          start={<Search aria-hidden />}
          placeholder={t("files.toolbar.search.placeholder")}
          aria-label={t("files.toolbar.search.label")}
          value={query}
          onChange={(event) => setQuery(event.target.value)}
        />
        {choices.length > 0 && (
          <Select
            value={ofApp ?? ALL_APPS}
            onValueChange={(app) => navigate(app === ALL_APPS ? "/files" : appFilesHref(app))}
          >
            <SelectTrigger className="w-45 max-md:w-full" aria-label={t("files.app.filter")} />
            <SelectContent>
              <SelectItem value={ALL_APPS}>{t("files.app.all")}</SelectItem>
              {choices.map((c) => (
                <SelectItem key={c.app} value={c.app} icon={<AppMark app={c.app} apps={apps} live={alive} />}>
                  {c.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        )}
      </div>
      <div className="min-h-0 min-w-0 flex-1 overflow-y-auto px-2.5 py-1.5">
        {view === "list" && rows.length > 0 ? (
          <>
            {asleep && <div className="min-w-0 pb-1">{asleep}</div>}
            <FilesTable
              label={listLabel}
              files={rows}
              now={now}
              apps={apps}
              live={alive}
              folderOf={ofApp ? (file) => where(parentOf(file.id), label) : undefined}
              selectedId={selectedId}
              onSelect={select}
              onOpen={open}
              checkedIds={checkedIds}
              onCheckedIdsChange={check}
              menu={fileMenu}
            />
          </>
        ) : (
          <FileBrowser
            {...kitProps.fileBrowser}
            label={listLabel}
            view={view}
            entries={entries}
            query={query}
            now={now}
            loading={listing.loading && !listing.data}
            maxItems={LIST_LIMIT}
            selectedId={selectedId}
            onSelect={select}
            onOpen={open}
            checkedIds={checkedIds}
            onCheckedIdsChange={check}
            onAction={onAction}
            fileActions={actionsOf}
            actionLabels={kitProps.fileActionsMenu.labels}
            empty={
              ofApp ? (
                <Empty icon={<Folder />} title={t("files.app.empty", { app: apps.nameOf(ofApp) })} />
              ) : (
                <Empty
                  icon={<Folder />}
                  title={t("files.list.empty.title")}
                  description={t("files.list.empty.description")}
                />
              )
            }
            filteredEmpty={
              <Empty
                icon={<SearchX />}
                title={t("files.list.noMatches.title")}
                description={t("files.list.noMatches.description")}
              />
            }
            asleep={asleep}
            error={
              alive && listing.error && !listing.data ? (
                <LoadError {...kitProps.loadError} onRetry={listing.reload} />
              ) : undefined
            }
          />
        )}
      </div>
      {alive && checkedIds.length > 0 ? (
        <div className="min-w-0 px-2.5 py-2">
          <BulkBar
            {...kitProps.bulkBar}
            count={checkedIds.length}
            onDownload={download}
            onCopy={profile > 0 ? undefined : () => setTransfer({ mode: "copy", ids: checkedIds })}
            onMove={profile > 0 ? undefined : () => setTransfer({ mode: "move", ids: checkedIds })}
            onDelete={() => setDeleting(checkedIds)}
            onClear={() => setChecked({ key: loc, value: [] })}
          />
        </div>
      ) : null}
    </div>
  )
  const alone = narrow && current && current.kind !== "folder" ? current : undefined

  return (
    <PageShell
      section="files"
      pageKey={narrow ? `files:${loc}` : undefined}
      title={narrow ? (ofApp ? listLabel : path !== "/" ? nameOf(path) : undefined) : undefined}
      onBack={narrow && loc !== "/" ? () => go(ofApp ? "/" : parentOf(path)) : undefined}
      backLabel={narrow ? t("files.page.back") : undefined}
      leading={
        <span role="status" dir="auto" className="min-w-0 text-sm [overflow-wrap:anywhere] empty:hidden">
          {notice.key === loc ? notice.value : null}
        </span>
      }
      tabs={narrow ? undefined : tabs}
      actions={ofApp ? undefined : actions}
      menu={narrow ? pageMenu.filter((item) => !ofApp || item.id === "view") : undefined}
      inside={
        alone && {
          id: alone.id,
          title: alone.name,
          onBack: () => setSelected({ key: loc, value: null }),
          backLabel: t("files.page.back"),
          menu: fileMenu(alone),
        }
      }
      inspector={narrow ? undefined : inspector}
      inspectorLabel={t("files.preview.label")}
      status={status}
    >
      {narrow ? (
        <>
          {alone && (
            <div className="h-full min-h-0 overflow-y-auto">
              {notice.key === loc && notice.value && (
                <p role="status" dir="auto" className="px-4 pt-3 text-sm [overflow-wrap:anywhere]">
                  {notice.value}
                </p>
              )}
              {inspector}
            </div>
          )}
          <div hidden={alone !== undefined} className="h-full min-h-0">
            {browser}
          </div>
        </>
      ) : (
        <PhoneLayout
          {...kitProps.phoneLayout}
          view="detail"
          onBack={() => {}}
          listWidth="15.625rem"
          listLabel={t("files.tree.label")}
          detailLabel={t("files.list.label")}
          backLabel={t("files.tree.label")}
          list={
            <div className="min-w-0 p-2">
              <StorageTree
                {...kitProps.storageTree}
                label={t("files.tree.label")}
                roots={[root]}
                selected={ofApp ? null : { rootId: PHONE_ROOT, folderId: topFolder(path) }}
                onSelect={(s) => go(selectionPath(s))}
              />
            </div>
          }
          detail={browser}
        />
      )}
      <Uploader
        key={loc}
        path={path}
        label={location}
        disabled={!alive}
        open={uploadOpen}
        onOpenChange={setUploadOpen}
        onUploaded={reload}
      />
      <NewFolderDialog
        {...kitProps.newFolderDialog}
        open={folderOpen}
        onOpenChange={setFolderOpen}
        location={t("files.newFolder.location", { where: location })}
        existingNames={names}
        creating={busy}
        onCreate={(name) => {
          setBusy(true)
          filesMkdir({ path: joinPath(path, name) })
            .then(() => {
              setFolderOpen(false)
              afterChange()
            })
            .catch((err: unknown) => say(errorText(err)))
            .finally(() => setBusy(false))
        }}
      />
      {renamed ? (
        <RenameDialog
          {...kitProps.renameDialog}
          open
          onOpenChange={(isOpen) => {
            if (!isOpen) setRenaming(null)
          }}
          location={t("files.newFolder.location", { where: where(parentOf(renamed.id), label) })}
          name={renamed.name}
          folder={renamed.kind === "folder"}
          existingNames={names}
          renaming={busy}
          onRename={(name) => {
            setBusy(true)
            filesRename({ path: renamed.id, name, profile: profile || undefined })
              .then((r) => {
                setRenaming(null)
                if (profile === 0) changeDrafts((all) => movedDrafts(all, renamed.id, r.to))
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
            void deleteAll(deleting, profile)
              .then((failed) => {
                if (!failed && profile === 0)
                  changeDrafts((all) => deleting.reduce((left, id) => movedDrafts(left, id, undefined), all))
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
          path={ofApp ? parentOf(transfer.ids[0] ?? "/") : path}
          root={root}
          onClose={() => setTransfer(null)}
          onMoved={(files) =>
            changeDrafts((all) => files.reduce((left, file) => movedDrafts(left, file.from, file.to), all))
          }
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

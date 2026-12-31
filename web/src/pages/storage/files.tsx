import {
  Breadcrumbs,
  BulkBar,
  Checkbox,
  Empty,
  Field,
  FileBrowser,
  fileKindOf,
  Input,
  LoadError,
  Progress,
  type FileEntry,
} from "@popcan/ui"
import { FolderOpen, SearchX, Upload as UploadIcon } from "lucide-react"
import { useEffect, useRef, useState, type ReactNode } from "react"
import {
  bucketFilesCount,
  bucketFilesDelete,
  bucketFilesList,
  type BucketCount,
  type BucketDetail,
  type BucketFiles,
} from "../../api/api.gen"
import { downloadUrl } from "../../api/files"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { bytes, when } from "../../lib/format"
import { useHeld } from "../../lib/held"
import { navigate } from "../../lib/router"
import { useDebounced } from "../../lib/use-debounced"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { decodeText, imageType } from "../files-model"
import { Dlg, DlgActions } from "../settings/quiet"
import { saidWhen } from "../settings/said"
import { Btn, Heads, Say, tried } from "./bits"
import { appOf, filesText, LARGE_FOLDER } from "./model"
import { bucketPath } from "./paths"
import { fileUrl, readFile } from "./raw"
import { addUploads, dropUpload, replaceUpload, uploads, type Upload } from "./uploads"

const MINUTE = 60_000
const TYPING_MS = 250
const TEXT_BYTES = 64 << 10
const lastOf = (name: string) => name.slice(name.lastIndexOf("/", name.length - 2) + 1)
/** So many names fit in one request. */
const NAMES = 500
const isFolder = (id: string) => id.endsWith("/")

const entriesOf = (
  { folders, files }: Pick<BucketFiles, "folders" | "files">,
  pictures: string | undefined,
): FileEntry[] => [
  ...folders.map((id) => ({ id, name: lastOf(id).slice(0, -1), kind: "folder" as const })),
  ...files.map((f) => ({
    id: f.name,
    name: lastOf(f.name),
    kind: fileKindOf(f.name),
    size: f.size,
    modifiedAt: f.changed * 1000,
    ...(pictures !== undefined && imageType(f.name) && { thumbnailSrc: fileUrl(pictures, f.name, true) }),
  })),
]

function Going({ bucket }: { bucket: string }) {
  const all = useHeld(uploads).all.filter((u) => u.bucket === bucket)
  const now = all.find((u) => u.state === "goes" || u.state === "cut")
  const waiting = all.filter((u) => u.state === "waits").length
  if (all.length === 0) return null
  const asked = all.filter((u) => u.state === "exists")
  const failed = all.filter((u) => u.state === "failed")
  const amounts = (u: Upload) => ({ name: lastOf(u.name), done: bytes(u.done), total: bytes(u.file.size) })
  return (
    <>
      {now && (
        <section aria-label={t("storage.upload.title")} className="grid min-w-0 gap-2.5 rounded-2xl bg-surface-2 p-4">
          <div className="flex min-w-0 items-center gap-3">
            <p className="min-w-0 flex-1 text-base font-medium [overflow-wrap:anywhere]">
              {now.state === "cut" ? t("storage.upload.cut") : t("storage.upload.going", { name: lastOf(now.name) })}
            </p>
            <Btn small onClick={() => dropUpload(now.id)}>
              {t("common.action.cancel")}
            </Btn>
          </div>
          <Progress
            value={now.done}
            max={Math.max(now.file.size, 1)}
            label={t("storage.upload.going", { name: lastOf(now.name) })}
            className="bg-foreground/12"
          />
          <p role="status" className="text-sm text-muted-foreground tabular-nums">
            {now.state === "cut"
              ? t("storage.upload.cutText", amounts(now))
              : `${t("storage.upload.amount", amounts(now))} ${waiting > 0 ? t("storage.upload.waiting", { count: waiting }) : t("storage.upload.leave")}`}
          </p>
        </section>
      )}
      {asked.map((u) => (
        <Heads
          key={u.id}
          title={t("storage.upload.exists", { name: lastOf(u.name) })}
          end={
            <span className="flex flex-wrap gap-2">
              <Btn small main onClick={() => replaceUpload(u.id)}>
                {t("storage.upload.replace")}
              </Btn>
              <Btn small onClick={() => dropUpload(u.id)}>
                {t("storage.upload.skip")}
              </Btn>
            </span>
          }
        >
          <p>{t("storage.upload.existsText")}</p>
        </Heads>
      ))}
      {failed.map((u) => (
        <Heads
          key={u.id}
          tone="danger"
          title={t("storage.upload.failed", { name: lastOf(u.name) })}
          end={
            <Btn small onClick={() => dropUpload(u.id)}>
              {t("storage.upload.dismiss")}
            </Btn>
          }
        >
          <p>{u.why}</p>
        </Heads>
      ))}
    </>
  )
}

type Names = Parameters<typeof bucketFilesCount>[1]

function namesIn(names: readonly string[]): Names[] {
  const all: Names[] = []
  for (let i = 0; i < names.length; i += NAMES) {
    const some = names.slice(i, i + NAMES)
    const folders = some.filter(isFolder)
    const files = some.filter((n) => !isFolder(n))
    all.push({ ...(files.length > 0 && { files }), ...(folders.length > 0 && { folders }) })
  }
  return all
}

async function countAll(bucket: string, names: readonly string[]): Promise<BucketCount> {
  const sum = { files: 0, bytes: 0, more: false }
  for (const ask of namesIn(names)) {
    const some = await bucketFilesCount({ bucket }, ask)
    sum.files += some.files
    sum.bytes += some.bytes
    sum.more = some.more
    if (some.more) break
  }
  return sum
}

/** Says what was not deleted also when a later request is refused. */
async function deleteAll(bucket: string, names: readonly string[], large: boolean, onDone: (failed: number) => void) {
  let failed: number | undefined
  try {
    for (const ask of namesIn(names)) {
      const some = await bucketFilesDelete({ bucket }, { ...ask, ...(large && { large }) })
      failed = (failed ?? 0) + some.failed.length
    }
  } finally {
    if (failed !== undefined) onDone(failed)
  }
}

function Removing({
  b,
  names,
  onDone,
  onClose,
}: {
  b: BucketDetail
  names: readonly string[]
  onDone: (failed: number) => void
  onClose: () => void
}) {
  const now = useNow(MINUTE)
  const [sure, setSure] = useState(false)
  const folders = names.filter(isFolder)
  const files = names.filter((n) => !isFolder(n))
  const count = useQuery(`bucket-count:${b.name}:${names.join("\n")}`, () => countAll(b.name, names))
  const large =
    folders.length > 0 &&
    (count.error !== undefined || (count.data ? count.data.more || count.data.files > LARGE_FOLDER : false))
  const remove = () => {
    onClose()
    void tried(() => deleteAll(b.name, names, large, onDone))
  }
  const both = folders.length > 0 && files.length > 0
  return (
    <Dlg
      onClose={onClose}
      title={t(both ? "storage.files.deleteBoth" : "storage.files.delete", {
        folders: folders.length,
        files: files.length,
      })}
      footer={
        <DlgActions
          danger
          onCancel={onClose}
          onDo={remove}
          disabled={(!count.data && !count.error) || (large && !sure)}
          label={t("common.action.delete")}
        />
      }
    >
      <p role="status" className="text-base font-medium tabular-nums">
        {count.data
          ? t(count.data.more ? "storage.files.countedMore" : "storage.files.counted", {
              files: filesText(count.data.files),
              size: bytes(count.data.bytes),
            })
          : t(count.error ? "storage.files.countFailed" : "storage.files.counting")}
      </p>
      <Say>
        {!b.gone && b.app && `${t("storage.files.deleteApp", { app: appOf(b) })} `}
        {b.backup.on && b.backup.last > 0
          ? t("storage.files.deleteBackup", { when: saidWhen(b.backup.last, now) })
          : t("storage.files.deleteNoBackup")}
      </Say>
      {large && (
        <Field layout="choice" label={t("storage.files.large")}>
          <Checkbox checked={sure} onCheckedChange={(on) => setSure(on === true)} />
        </Field>
      )}
    </Dlg>
  )
}

const NoPreview = () => <Say>{t("storage.files.noPreview")}</Say>

/** Text of a file as plain text, never as a page. */
function TextOf({ bucket, name }: { bucket: string; name: string }) {
  const q = useQuery(`bucket-text:${bucket}:${name}`, () => readFile(bucket, name))
  if (q.error) return <NoPreview />
  if (!q.data) return <Say>{t("app.loading")}</Say>
  return (
    <pre
      dir="auto"
      className="max-h-80 min-w-0 overflow-auto rounded-xl bg-hover p-4 font-mono text-sm whitespace-pre-wrap [overflow-wrap:anywhere]"
    >
      {decodeText(q.data).text}
    </pre>
  )
}

function Preview({ bucket, entry }: { bucket: string; entry: FileEntry }) {
  const [broken, setBroken] = useState(false)
  const picture = imageType(entry.name) !== undefined
  if (picture && !broken)
    return (
      <img
        src={fileUrl(bucket, entry.id, true)}
        alt={t("storage.files.preview", { name: entry.name })}
        onError={() => setBroken(true)}
        className="max-h-96 w-full rounded-xl object-contain"
      />
    )
  if (entry.kind === "text" && (entry.size ?? 0) <= TEXT_BYTES) return <TextOf bucket={bucket} name={entry.id} />
  return <NoPreview />
}

function One({
  b,
  entry,
  onDelete,
  onClose,
}: {
  b: BucketDetail
  entry: FileEntry
  onDelete: () => void
  onClose: () => void
}) {
  const now = useNow(MINUTE)
  return (
    <Dlg
      onClose={onClose}
      title={entry.name}
      description={t("storage.files.changed", {
        size: bytes(entry.size ?? 0),
        when: saidWhen((entry.modifiedAt ?? 0) / 1000, now),
      })}
      footer={
        <>
          <Btn small onClick={onClose}>
            {t("common.action.close")}
          </Btn>
          <Btn small plain onClick={onDelete}>
            {t("common.action.delete")}
          </Btn>
          <Btn small main onClick={() => downloadUrl(fileUrl(b.name, entry.id))}>
            {t("common.action.download")}
          </Btn>
        </>
      }
    >
      <Preview bucket={b.name} entry={entry} />
    </Dlg>
  )
}

const crumbs = (folder: string) => {
  const parts = folder.split("/").slice(0, -1)
  return [
    { id: "", label: t("storage.files.all") },
    ...parts.map((label, i) => ({ id: `${parts.slice(0, i + 1).join("/")}/`, label })),
  ]
}

const Shut = ({ title, text }: { title: string; text: string }) => (
  <Empty icon={<FolderOpen />} title={title} description={text} />
)

/** What stands in place of the files while nobody can read them. */
export function shutOf(b: BucketDetail): ReactNode {
  if (b.state === "away") return <Shut title={t("storage.files.hidden")} text={t("storage.files.hiddenText")} />
  if (b.state === "gone" || b.state === "waits" || b.state === "making")
    return <Shut title={t("storage.files.closed")} text={t("storage.files.closedText", { app: appOf(b) })} />
  return undefined
}

interface More {
  of: BucketFiles
  pages: BucketFiles[]
}

export function Files({ b, folder }: { b: BucketDetail; folder: string }) {
  const { name } = b
  const now = useNow(MINUTE)
  const [typed, setTyped] = useState("")
  const [begins, setBegins] = useState("")
  const [picked, setPicked] = useState<readonly string[]>([])
  const [opened, setOpened] = useState<FileEntry>()
  const [removing, setRemoving] = useState<readonly string[]>()
  const [failed, setFailed] = useState(0)
  const [more, setMore] = useState<More>()
  const [busy, setBusy] = useState(false)
  const file = useRef<HTMLInputElement>(null)
  const search = useDebounced(setBegins, TYPING_MS)
  const q = useQuery(`bucket-files:${name}:${folder}:${begins}`, () =>
    bucketFilesList({ bucket: name, ...(folder && { folder }), ...(begins && { begins }) }),
  )
  const { reload } = q
  const arrived = useHeld(uploads).arrived[name] ?? 0
  useEffect(() => {
    if (arrived > 0) reload()
  }, [arrived, reload])

  const pages = q.data ? [q.data, ...(more?.of === q.data ? more.pages : [])] : []
  const next = pages.at(-1)?.next
  const pictures = b.kind === "own" ? name : undefined
  const entries = pages.flatMap((x) => entriesOf(x, pictures))
  const there = new Set(entries.map((e) => e.id))
  const checked = picked.filter((id) => there.has(id))
  const single = checked.length === 1 && !isFolder(checked[0] ?? "") ? checked[0] : undefined
  const go = (to: string) => navigate(bucketPath(name, to ? "files" : undefined, to ? { folder: to } : {}))
  const open = (e: FileEntry) => (e.kind === "folder" ? go(e.id) : setOpened(e))
  const showMore = () => {
    const of = q.data
    if (!of || !next) return
    setBusy(true)
    void tried(async () => {
      const page = await bucketFilesList({
        bucket: name,
        ...(folder && { folder }),
        ...(begins && { begins }),
        next,
      })
      setMore((m) => ({ of, pages: [...(m?.of === of ? m.pages : []), page] }))
    }).then(() => setBusy(false))
  }
  const plain = !folder && !begins && !typed
  return (
    <div className="grid min-w-0 gap-4">
      <Going bucket={name} />
      {failed > 0 && (
        <Heads
          tone="danger"
          title={t("storage.files.failed", { count: failed })}
          end={
            <Btn small onClick={() => setFailed(0)}>
              {t("common.action.close")}
            </Btn>
          }
        >
          <p>{t("storage.files.failedText")}</p>
        </Heads>
      )}
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        <div className="grid min-w-0 flex-[1_1_12rem] gap-2">
          {folder && <Breadcrumbs {...kitProps.breadcrumbs} segments={crumbs(folder)} onNavigate={go} />}
          <Input
            aria-label={t("storage.files.search")}
            placeholder={t("storage.files.begins")}
            value={typed}
            autoCapitalize="none"
            autoComplete="off"
            spellCheck={false}
            onChange={(e) => {
              setTyped(e.target.value)
              search(e.target.value)
            }}
            className="min-h-9 max-w-64 max-md:min-h-11 max-md:max-w-none"
          />
        </div>
        {!b.gone && b.state !== "no-writes" && (
          <>
            <Btn small onClick={() => file.current?.click()}>
              <UploadIcon aria-hidden className="size-4" />
              {t("storage.files.upload")}
            </Btn>
            <input
              ref={file}
              type="file"
              multiple
              hidden
              aria-label={t("storage.files.upload")}
              onChange={(e) => {
                addUploads(name, folder, [...(e.target.files ?? [])])
                e.target.value = ""
              }}
            />
          </>
        )}
      </div>
      {checked.length > 0 && (
        <BulkBar
          {...kitProps.bulkBar}
          count={checked.length}
          onDownload={single === undefined ? undefined : () => downloadUrl(fileUrl(name, single))}
          onDelete={() => setRemoving(checked)}
          onClear={() => setPicked([])}
        />
      )}
      <FileBrowser
        {...kitProps.fileBrowser}
        label={t("storage.files.label")}
        className="max-md:[&_[data-slot=file-list-name]]:min-h-13"
        entries={entries}
        now={now}
        maxItems={Number.MAX_SAFE_INTEGER}
        formatDate={(at) => (at === undefined ? "" : when(at / 1000, now))}
        loading={q.loading && !q.data}
        checkedIds={checked}
        onCheckedIdsChange={setPicked}
        onSelect={open}
        onOpen={open}
        fileActions={(e) => (e.kind === "folder" ? ["open", "delete"] : ["download", "delete"])}
        actionLabels={kitProps.fileActionsMenu.labels}
        onAction={(action, id) => {
          if (action === "delete") setRemoving([id])
          else if (action === "open") go(id)
          else if (action === "download") downloadUrl(fileUrl(name, id))
        }}
        error={q.error && !q.data ? <LoadError {...kitProps.loadError} onRetry={q.reload} /> : undefined}
        empty={
          begins ? (
            <Empty
              icon={<SearchX />}
              title={t("storage.files.none", { text: begins })}
              description={t("storage.files.noneText")}
            />
          ) : (
            <Empty
              icon={<FolderOpen />}
              title={t(plain ? "storage.files.empty" : "storage.files.emptyFolder")}
              description={plain && b.app && !b.gone ? t("storage.files.emptyText", { app: appOf(b) }) : undefined}
            />
          )
        }
      />
      {next && (
        <div>
          <Btn small loading={busy} onClick={showMore}>
            {t("storage.files.more")}
          </Btn>
        </div>
      )}
      {opened && (
        <One
          b={b}
          entry={opened}
          onClose={() => setOpened(undefined)}
          onDelete={() => {
            setRemoving([opened.id])
            setOpened(undefined)
          }}
        />
      )}
      {removing && (
        <Removing
          b={b}
          names={removing}
          onClose={() => setRemoving(undefined)}
          onDone={(n) => {
            setFailed(n)
            setPicked([])
            reload()
          }}
        />
      )}
    </div>
  )
}

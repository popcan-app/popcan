import { cn, FileTree, Input, MoreMenu, type FileTreeNode, type MoreMenuItem } from "@popcan/ui"
import { Plus } from "lucide-react"
import { useId, useRef, useState, type DragEvent } from "react"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { ErrorLine } from "../../lib/act"
import { chosenFiles, droppedFiles, type Dropped } from "../../lib/dropped"
import { bytes } from "../../lib/format"
import { followLink } from "../../lib/router"
import { settingsPath } from "../settings/map"
import { Act, Ask, Dlg, DlgActions } from "../settings/quiet"
import { OVERRIDE } from "./model"
import { movedIn, pointed } from "./moved-in"
import {
  cleanName,
  COMPOSE,
  fileId,
  FILES,
  folderId,
  folderOf,
  idsAt,
  nameFault,
  nextNew,
  ownIdOf,
  ownNow,
  renamed,
  treeOf,
  withEdit,
  withoutFile,
  type OwnEdits,
} from "./own-files"
import { serverAppPath } from "./paths"
import type { Desk } from "./use-desk"

const FORM = "server-file-name"
const textIn = (data: ArrayBuffer): string | undefined => {
  try {
    const text = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true }).decode(data)
    return text.includes("\0") ? undefined : text
  } catch {
    return undefined
  }
}

interface Brought {
  path: string
  size: number
  /** Not there for one that is not read, since it cannot stay */
  data?: ArrayBuffer
}

/** Reads what was dropped, and no more than an app can have. */
async function contentsOf(dropped: readonly Dropped[], at: string, limits: Desk["limits"]): Promise<Brought[]> {
  const out: Brought[] = []
  let left = limits.most
  let count = limits.mostFiles
  for (const { path, file } of dropped) {
    const one: Brought = { path, size: file.size }
    out.push(one)
    if (file.size > limits.mostOne || nameFault(cleanName(at ? `${at}/${path}` : path), [], [])) continue
    if (count === 0 || file.size > left) break
    count--
    left -= file.size
    one.data = await file.arrayBuffer()
  }
  return out
}

type Naming = { what: "file" | "folder"; at: string } | { what: "rename"; path: string }

function NameDialog({
  naming,
  files,
  folders,
  onName,
  onClose,
}: {
  naming: Naming
  files: readonly string[]
  folders: readonly string[]
  onName: (path: string) => void
  onClose: () => void
}) {
  const id = useId()
  const [value, setValue] = useState(naming.what === "rename" ? naming.path : naming.at === "" ? "" : `${naming.at}/`)
  const [missed, setMissed] = useState(false)
  const fault = nameFault(value, files, folders)
  const clean = cleanName(value)
  const better = fault && clean !== value && nameFault(clean, files, folders) === undefined ? clean : undefined
  return (
    <Dlg
      onClose={onClose}
      title={t(`serverapps.files.${naming.what}.title`)}
      footer={
        <DlgActions
          onCancel={onClose}
          form={FORM}
          label={t(naming.what === "rename" ? "serverapps.files.rename.do" : "serverapps.files.make")}
        />
      }
    >
      <form
        id={FORM}
        className="grid min-w-0 gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          if (fault) setMissed(true)
          else onName(value)
        }}
      >
        <label htmlFor={id} className="text-sm font-medium">
          {t("serverapps.files.nameLabel")}
        </label>
        <Input
          id={id}
          dir="ltr"
          autoFocus
          autoCapitalize="off"
          autoComplete="off"
          spellCheck={false}
          value={value}
          aria-invalid={missed && fault !== undefined}
          onChange={(e) => setValue(e.target.value)}
        />
        <p className="text-sm text-muted-foreground">{t("serverapps.files.nameHint")}</p>
        <ErrorLine text={missed && fault ? t(fault) : undefined} />
        {missed && better !== undefined && (
          <Act type="button" className="justify-self-start" onClick={() => setValue(better)}>
            {t("serverapps.files.better", { name: better })}
          </Act>
        )}
      </form>
    </Dlg>
  )
}

/** The files of an app: its compose file, the owner's changes and what lies beside them. */
export function FilesSide({
  desk,
  selected,
  onOpen,
  onUse,
  onClosed,
  className,
}: {
  desk: Desk
  selected: string
  onOpen: (id: string) => void
  /** Writes a line for a file or folder into the compose file */
  onUse: (path: string) => void
  /** These files are gone */
  onClosed: (ids: readonly string[]) => void
  className?: string
}) {
  const { now, edits, folders, limits, blind } = desk
  const single = useRef<HTMLInputElement>(null)
  const whole = useRef<HTMLInputElement>(null)
  const [folder, setFolder] = useState<string>()
  const [open, setOpen] = useState<readonly string[]>([folderId("")])
  const [naming, setNaming] = useState<Naming>()
  const [removing, setRemoving] = useState<string>()
  const [over, setOver] = useState(false)
  const [said, setSaid] = useState<readonly string[]>([])
  const [large, setLarge] = useState(false)

  const file = folder === undefined ? now.find((f) => fileId(f.id) === selected) : undefined
  const chosen = folder ?? file?.path
  const at = folder ?? file?.path.split("/").slice(0, -1).join("/") ?? ""
  const paths = now.map((f) => f.path)
  const from = naming?.what === "rename" ? naming.path : undefined
  const apart = (path: string) => from === undefined || (path !== from && !path.startsWith(`${from}/`))

  const unfold = (path: string) => {
    const parts = path.split("/")
    const above = parts.map((_, i) => folderId(parts.slice(0, i + 1).join("/")))
    setOpen((ids) => [...new Set([...ids, folderId(""), ...above])])
  }
  const change = (own: OwnEdits, more?: readonly string[]) => desk.change({ own, ...(more && { folders: more }) })

  const bring = async (dropped: readonly Dropped[]) => {
    const moved = at === "" ? movedIn(dropped) : undefined
    const found = await contentsOf(moved?.rest ?? dropped, at, limits)
    const compose = await moved?.compose.text()
    const override = await moved?.override?.text()
    const { files: kept, now: mine, edits: before, folders: made } = desk.latest()
    let own = before
    let count = mine.length
    let sum = mine.reduce((all, f) => all + f.size, 0)
    let tooLarge = false
    let first: string | undefined
    const words: string[] = []
    for (const { path: name, size, data } of found) {
      const asked = at ? `${at}/${name}` : name
      const path = cleanName(asked)
      const same = mine.find((f) => f.path === path)
      const fault = nameFault(path, same ? [] : mine.map((f) => f.path), made)
      if (size > limits.mostOne) {
        words.push(t("serverapps.files.tooLarge", { name, size: bytes(limits.mostOne) }))
        tooLarge = true
        continue
      }
      if (fault) {
        words.push(`${name}: ${t(fault)}`)
        continue
      }
      const grows = size - (same?.size ?? 0)
      if (!data || (!same && count >= limits.mostFiles) || sum + grows > limits.most) {
        words.push(t("serverapps.files.full", { count: limits.mostFiles, size: bytes(limits.most) }))
        tooLarge = true
        break
      }
      if (path !== asked) words.push(t("serverapps.files.cleaned", { name, path }))
      const text = textIn(data)
      const id = same?.id ?? nextNew(own)
      own = withEdit(own, id, {
        ...(same ? {} : { path }),
        ...(text === undefined ? { blob: new Blob([data]) } : { text }),
      })
      first ??= fileId(id)
      if (!same) count++
      sum += grows
      unfold(path.split("/").slice(0, -1).join("/"))
    }
    let files = kept
    if (moved?.env) words.unshift(t("serverapps.files.movedEnv"))
    if (moved && files.compose.trim()) words.unshift(t("serverapps.files.movedText"))
    else if (compose !== undefined) {
      const beside = ownNow([], own).map((f) => f.path)
      files = {
        ...files,
        compose: pointed(compose, beside),
        ...(override && { override: pointed(override, beside) }),
      }
      words.unshift(t("serverapps.files.moved", { count: beside.length }))
      first = COMPOSE
    }
    setSaid([...new Set(words)])
    setLarge(tooLarge)
    if (own === before && files === kept) return
    desk.change({ own, ...(files !== kept && { files }) })
    if (first && (found.length === 1 || first === COMPOSE)) onOpen(first)
  }
  const named = (path: string) => {
    if (naming?.what === "folder") {
      change(edits, [...folders, path])
      unfold(path)
      setFolder(path)
    } else if (naming?.what === "file") {
      const id = nextNew(edits)
      change(withEdit(edits, id, { path, text: "" }))
      unfold(path.split("/").slice(0, -1).join("/"))
      setFolder(undefined)
      onOpen(fileId(id))
    } else if (naming?.what === "rename") {
      const old = naming.path
      change(
        renamed(edits, now, old, path),
        folders.map((f) => (f === old || f.startsWith(`${old}/`) ? path + f.slice(old.length) : f)),
      )
      if (folder === old) setFolder(path)
      unfold(path.split("/").slice(0, -1).join("/"))
    }
    setNaming(undefined)
  }
  const remove = (path: string) => {
    const ids = idsAt(now, path)
    change(
      ids.reduce(withoutFile, edits),
      folders.filter((f) => f !== path && !f.startsWith(`${path}/`)),
    )
    onClosed(ids.map(fileId))
    setFolder(undefined)
    setRemoving(undefined)
  }

  const add: MoreMenuItem[] = [
    { id: "file", label: t("serverapps.files.file.title"), onSelect: () => setNaming({ what: "file", at }) },
    { id: "folder", label: t("serverapps.files.folder.title"), onSelect: () => setNaming({ what: "folder", at }) },
    {
      id: "choose",
      label: t("serverapps.files.choose"),
      separated: true,
      onSelect: () => single.current?.click(),
    },
    { id: "whole", label: t("serverapps.files.chooseFolder"), onSelect: () => whole.current?.click() },
  ]
  const more: MoreMenuItem[] =
    chosen === undefined || chosen === ""
      ? []
      : [
          { id: "use", label: t("serverapps.files.use"), onSelect: () => onUse(chosen) },
          {
            id: "rename",
            label: t("serverapps.files.rename.title"),
            onSelect: () => setNaming({ what: "rename", path: chosen }),
          },
          ...(file
            ? [
                {
                  id: "run",
                  label: t(file.run ? "serverapps.files.runOff" : "serverapps.files.runOn"),
                  onSelect: () => change(withEdit(edits, file.id, { run: !file.run })),
                },
              ]
            : []),
          {
            id: "remove",
            label: t("serverapps.files.remove"),
            tone: "danger",
            separated: true,
            onSelect: () => (folder === undefined ? remove(chosen) : setRemoving(chosen)),
          },
        ]
  const nodes: FileTreeNode[] = [
    { id: COMPOSE, name: COMPOSE, kind: "file" },
    { id: OVERRIDE, name: OVERRIDE, kind: "file" },
    { id: folderId(""), name: FILES, kind: "folder", children: treeOf(now, folders) },
  ]
  const drop = (e: DragEvent) => {
    if (!e.dataTransfer.types.includes("Files")) return
    e.preventDefault()
    setOver(false)
    if (!blind) void droppedFiles(e.dataTransfer).then(bring)
  }
  return (
    <section
      aria-label={t("serverapps.files.title")}
      data-over={over || undefined}
      onDragOver={(e) => {
        if (blind || !e.dataTransfer.types.includes("Files")) return
        e.preventDefault()
        setOver(true)
      }}
      onDragLeave={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setOver(false)
      }}
      onDrop={drop}
      className={cn(
        "flex min-h-0 min-w-0 flex-col gap-2 overflow-y-auto py-3 [scrollbar-width:thin] data-over:bg-selected",
        className,
      )}
    >
      <div className="flex min-h-8 items-center gap-1 ps-4 pe-2">
        <h2 className="min-w-0 flex-1 truncate text-sm font-medium">{t("serverapps.files.title")}</h2>
        {more.length > 0 && chosen !== undefined && (
          <MoreMenu label={t("serverapps.files.more", { name: chosen })} className="max-md:size-11" items={more} />
        )}
        {!blind && (
          <MoreMenu
            label={t("serverapps.files.add")}
            icon={<Plus aria-hidden />}
            className="max-md:size-11"
            items={add}
          />
        )}
      </div>
      <FileTree
        {...kitProps.fileTree}
        label={t("serverapps.files.title")}
        nodes={nodes}
        expanded={open}
        onExpandedChange={setOpen}
        selectFolders
        selectedId={folder === undefined ? selected : folderId(folder)}
        onSelect={(id) => {
          setFolder(folderOf(id))
          if (id === COMPOSE || id === OVERRIDE || ownIdOf(id) !== undefined) onOpen(id)
        }}
        className="max-md:[&_[role=treeitem]]:min-h-11"
      />
      <input
        ref={single}
        type="file"
        multiple
        hidden
        aria-label={t("serverapps.files.choose")}
        onChange={(e) => {
          void bring(chosenFiles(e.target.files))
          e.target.value = ""
        }}
      />
      <input
        ref={(node) => {
          whole.current = node
          node?.setAttribute("webkitdirectory", "")
        }}
        type="file"
        multiple
        hidden
        aria-label={t("serverapps.files.chooseFolder")}
        onChange={(e) => {
          void bring(chosenFiles(e.target.files))
          e.target.value = ""
        }}
      />
      <div role="status" className="grid gap-1 px-4 text-xs text-muted-foreground empty:hidden">
        {said.map((text) => (
          <p key={text} className="[overflow-wrap:anywhere]">
            {text}
          </p>
        ))}
        {large && desk.app && (
          <a
            href={serverAppPath(desk.app, "data")}
            onClick={followLink}
            className="justify-self-start text-foreground underline underline-offset-4 max-md:min-h-11"
          >
            {t("serverapps.files.toData")}
          </a>
        )}
      </div>
      <div className="mt-auto grid gap-2 px-4 pt-3 text-xs text-muted-foreground">
        {desk.error ? (
          <>
            <ErrorLine text={t("serverapps.files.unread")} />
            <Act className="justify-self-start" onClick={desk.reload}>
              {kitProps.loadError.retryLabel}
            </Act>
          </>
        ) : (
          now.length === 0 && <p>{t("serverapps.files.empty")}</p>
        )}
        <GitLine app={desk.app} />
      </div>
      {naming && (
        <NameDialog
          naming={naming}
          files={paths.filter(apart)}
          folders={folders.filter(apart)}
          onName={named}
          onClose={() => setNaming(undefined)}
        />
      )}
      <Ask
        open={removing !== undefined}
        onClose={() => setRemoving(undefined)}
        title={t("serverapps.files.removeFolder", { name: removing ?? "" })}
        description={t("serverapps.files.removeFolderText", { count: idsAt(now, removing ?? "").length })}
        confirm={t("serverapps.files.remove")}
        tone="danger"
        onConfirm={() => removing !== undefined && remove(removing)}
      />
    </section>
  )
}

/** Where the files lie, with the way to the settings of git. */
export const GitLine = ({ app }: { app: string }) => (
  <p className="text-pretty">
    {app ? t("serverapps.files.git", { folder: `server/${app}` }) : t("serverapps.files.gitNew")}{" "}
    <a
      href={settingsPath("advanced/git")}
      onClick={followLink}
      className="rounded-sm text-foreground underline decoration-control underline-offset-4 hover:decoration-current focus-visible:outline-2 focus-visible:outline-ring"
    >
      {t("serverapps.files.gitSettings")}
    </a>
  </p>
)

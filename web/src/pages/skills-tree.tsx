import { Button, Dialog, DialogContent, Field, FileTree, IconButton, Input, LoadError } from "@popcan/ui"
import { FolderPlus } from "lucide-react"
import { useEffect, useState } from "react"
import { t } from "../i18n"
import { kit, kitProps } from "../i18n/kit.gen"
import { useHeld } from "../lib/held"
import { useLocation } from "../lib/router"
import {
  editFile,
  filePath,
  foldersOf,
  newFileError,
  newFilePath,
  openFiles,
  placeOf,
  shownSkill,
  skillPath,
  starterOf,
  treeOf,
  workOf,
} from "./skills-model"
import { heldActive, heldEdits, heldExpanded, heldOpened, heldTabs, noFiles, useSkills, useSnap } from "./skills-store"

function NewFolderDialog({
  open,
  onOpenChange,
  slug,
  taken,
  onCreate,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  slug: string
  taken: readonly string[]
  onCreate: (path: string) => void
}) {
  const [folder, setFolder] = useState("")
  const [file, setFile] = useState("index.ts")
  const problem = newFileError(folder, file, taken)
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        {...kitProps.dialogContent}
        title={t("skillsp.folder.title")}
        description={t("skillsp.folder.description", { skill: slug })}
      >
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            if (problem) return
            onCreate(newFilePath(folder, file))
            setFolder("")
            setFile("index.ts")
            onOpenChange(false)
          }}
        >
          <Field label={t("skillsp.folder.name")}>
            <Input value={folder} maxLength={160} autoComplete="off" onChange={(e) => setFolder(e.target.value)} />
          </Field>
          <Field
            label={t("skillsp.folder.file")}
            error={folder.trim() && problem ? t(`skillsp.folder.error.${problem}`) : undefined}
          >
            <Input value={file} maxLength={100} autoComplete="off" onChange={(e) => setFile(e.target.value)} />
          </Field>
          <div className="flex justify-end gap-2">
            <Button type="button" variant="ghost" onClick={() => onOpenChange(false)}>
              {t("common.action.cancel")}
            </Button>
            <Button type="submit" variant="primary" disabled={problem !== undefined}>
              {t("tasks.new.create")}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}

/**
 * The skills and their files. `current` is the panel's address, the one in the browser when left out;
 * `onOpen` gets the address of what was chosen.
 */
export function SkillsTree({ current, onOpen }: { current?: string; onOpen: (path: string) => void }) {
  const location = useLocation()
  const place = placeOf(current ?? location)
  const list = useSkills()
  const skills = list.data ?? []
  const skill = place ? shownSkill(skills, place.slug) : undefined
  const slug = skill?.slug ?? ""
  const { snap } = useSnap(skill)
  const edits = useHeld(heldEdits)
  const tabs = useHeld(heldTabs)
  const active = useHeld(heldActive)
  const expanded = useHeld(heldExpanded)
  const [folderOpen, setFolderOpen] = useState(false)
  const work = workOf(slug, snap?.files ?? noFiles, edits)
  const paths = snap ? work.current.map((f) => f.path) : []
  const { file } = openFiles(slug, snap ? work.current : [], tabs, place?.file, active[slug])
  const pending = skills.reduce((n, s) => n + s.functions.filter((f) => f.status === "pending").length, 0)
  const wanted = place?.file
  useEffect(() => {
    if (wanted) heldExpanded.change((ids) => [...new Set([...ids, ...foldersOf(wanted)])])
  }, [wanted])
  const open = (id: string) => {
    heldOpened.change((n) => n + 1)
    onOpen(filePath(id))
  }

  return (
    <div data-slot="skills-tree" className="flex min-w-0 flex-col">
      <div className="flex min-h-9.5 min-w-0 items-center gap-1 px-3 py-1.5">
        <h2 className="min-w-0 flex-1 truncate text-xs font-semibold">
          <a href={skillPath(undefined)} className="rounded-sm hover:underline">
            {t("shell.section.skills")}
          </a>
        </h2>
        <IconButton
          label={t("skillsp.folder.title")}
          size="sm"
          disabled={!skill || !snap}
          onClick={() => setFolderOpen(true)}
        >
          <FolderPlus aria-hidden />
        </IconButton>
      </div>
      {list.error && !list.data ? (
        <LoadError {...kitProps.loadError} onRetry={list.reload} />
      ) : !list.data ? (
        <p role="status" className="px-3 py-2 text-sm text-muted-foreground">
          {t("app.loading")}
        </p>
      ) : skills.length === 0 ? (
        <div className="grid min-w-0 gap-0.5 px-3 py-2 text-sm">
          <p>{t("skillsp.empty.title")}</p>
          <p className="text-xs text-muted-foreground">{t("skillsp.empty.description")}</p>
        </div>
      ) : (
        <>
          <p className="px-3 pb-1 text-2xs text-muted-foreground">
            {t("skillsp.summary", { count: skills.length, pending })}
          </p>
          <FileTree
            {...kitProps.fileTree}
            label={t("skillsp.files")}
            nodes={treeOf(skills, skill?.slug, paths, work.statuses, edits)}
            statusLabels={kit.gitStatusMark.statusLabels}
            expanded={skill ? [slug, ...expanded] : expanded}
            onExpandedChange={(ids) => {
              heldExpanded.change(() => ids.filter((id) => id.includes("/")))
              const opened = ids.find((id) => !id.includes("/") && id !== skill?.slug)
              if (opened) onOpen(skillPath(opened))
            }}
            selectedId={file ?? skill?.slug}
            onSelect={open}
          />
        </>
      )}
      {skill && snap && (
        <NewFolderDialog
          key={slug}
          open={folderOpen}
          onOpenChange={setFolderOpen}
          slug={slug}
          taken={paths}
          onCreate={(path) => {
            const id = `${slug}/${path}`
            heldEdits.change((all) => editFile(all, id, starterOf(path), undefined))
            open(id)
          }}
        />
      )}
    </div>
  )
}

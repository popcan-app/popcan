import {
  AlertDialog,
  AlertDialogContent,
  ArtifactList,
  Button,
  CodeEditor,
  Dialog,
  DialogContent,
  InspectorGroup,
  LoadError,
} from "@popcan/ui"
import { Download, Trash2 } from "lucide-react"
import { useEffect, useState } from "react"
import { skillsArtifactDelete, skillsArtifacts, type SkillArtifact } from "../api/api.gen"
import { artifactUrl, readArtifact } from "../api/artifacts"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { download } from "../lib/download"
import { when } from "../lib/format"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import { skillError } from "./skills-model"

interface Content {
  text?: string
  image?: string
}

async function load(slug: string, artifact: SkillArtifact): Promise<Content> {
  const bytes = await readArtifact(slug, artifact.id)
  if (artifact.kind === "png") return { image: URL.createObjectURL(new Blob([bytes], { type: "image/png" })) }
  return { text: new TextDecoder().decode(bytes) }
}

function ArtifactContent({ slug, artifact }: { slug: string; artifact: SkillArtifact }) {
  const content = useQuery(`skills-artifact:${slug}:${artifact.id}:${artifact.savedAt}`, () => load(slug, artifact))
  const image = content.data?.image
  useEffect(() => {
    if (!image) return undefined
    return () => URL.revokeObjectURL(image)
  }, [image])
  if (content.error) return <LoadError {...kitProps.loadError} onRetry={content.reload} />
  if (!content.data) return <p className="text-sm text-muted-foreground">{t("app.loading")}</p>
  if (image) {
    return (
      <img
        src={image}
        alt={artifact.name}
        className="mx-auto max-h-[50dvh] max-w-full rounded-md border border-border object-contain"
      />
    )
  }
  return (
    <CodeEditor
      {...kitProps.codeEditor}
      ariaLabel={artifact.name}
      value={content.data.text ?? ""}
      language="plain"
      readOnly
      wrap
      maxLength={2 * 1024 * 1024}
      className="h-[50dvh] rounded-md border border-border"
    />
  )
}

export function SkillArtifacts({ slug }: { slug: string }) {
  const now = useNow(60_000)
  const list = useQuery(`skills-artifacts:${slug}`, () => skillsArtifacts({ slug }), 15_000)
  const [open, setOpen] = useState<SkillArtifact>()
  const [asking, setAsking] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [error, setError] = useState<string>()
  const artifacts = list.data ?? []

  const save = (a: SkillArtifact | undefined) => {
    if (!a) return
    setError(undefined)
    download(artifactUrl(slug, a.id), a.name).catch((err: unknown) => setError(skillError(err)))
  }
  const remove = () => {
    if (!open) return
    setDeleting(true)
    setError(undefined)
    skillsArtifactDelete({ slug, id: open.id })
      .then(() => {
        setOpen(undefined)
        list.reload()
      })
      .catch((err: unknown) => setError(skillError(err)))
      .finally(() => {
        setDeleting(false)
        setAsking(false)
      })
  }
  const alert = error && (
    <p role="alert" className="mt-2 text-sm text-danger">
      {error}
    </p>
  )

  return (
    <InspectorGroup>
      <p className="mb-2 text-sm text-muted-foreground">{t("skillsp.artifacts.about")}</p>
      {list.error && !list.data ? (
        <LoadError {...kitProps.loadError} onRetry={list.reload} />
      ) : (
        <ArtifactList
          {...kitProps.artifactList}
          label={t("skillsp.side.artifacts")}
          loading={list.loading && !list.data}
          artifacts={artifacts.map((a) => ({
            id: a.id,
            name: a.name,
            sizeBytes: a.sizeBytes,
            description: a.description,
            savedText: when(a.savedAt, now),
            savedAt: new Date(a.savedAt * 1000).toISOString(),
          }))}
          onOpen={(id) => {
            setError(undefined)
            setOpen(artifacts.find((a) => a.id === id))
          }}
          onDownload={(id) => save(artifacts.find((a) => a.id === id))}
        />
      )}
      {!open && alert}
      <Dialog open={open !== undefined} onOpenChange={(o) => !o && setOpen(undefined)}>
        {open && (
          <DialogContent
            {...kitProps.dialogContent}
            showClose
            size="lg"
            title={open.name}
            footer={
              <>
                <Button variant="danger-ghost" onClick={() => setAsking(true)}>
                  <Trash2 aria-hidden />
                  {t("common.action.delete")}
                </Button>
                <Button onClick={() => save(open)}>
                  <Download aria-hidden />
                  {t("skillsp.artifacts.download")}
                </Button>
              </>
            }
          >
            <ArtifactContent slug={slug} artifact={open} />
            {alert}
          </DialogContent>
        )}
      </Dialog>
      <AlertDialog open={asking} onOpenChange={(o) => !deleting && setAsking(o)}>
        {open && (
          <AlertDialogContent
            {...kitProps.alertDialogContent}
            title={t("skillsp.artifacts.delete.title", { name: open.name })}
            description={t("skillsp.artifacts.delete.description")}
            confirmLabel={t("common.action.delete")}
            confirming={deleting}
            onConfirm={(e) => {
              e.preventDefault()
              remove()
            }}
          />
        )}
      </AlertDialog>
    </InspectorGroup>
  )
}

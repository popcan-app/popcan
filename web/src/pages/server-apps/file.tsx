import { lazy, Suspense, useState } from "react"
import type { ServerAppFiles } from "../../api/api.gen"
import { t } from "../../i18n"

const FileView = lazy(() => import("./file-view"))

export const Opening = () => (
  <p role="status" className="px-4 py-3 text-sm text-muted-foreground">
    {t("app.loading")}
  </p>
)

/** The file of an app behind a line to open. The editor comes only then. */
export function FileText({ files }: { files: ServerAppFiles }) {
  const [open, setOpen] = useState(false)
  return (
    <details className="min-w-0" onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary className="min-h-8 cursor-pointer py-1 text-sm font-medium max-md:min-h-11">
        {t("serverapps.file.title")}
      </summary>
      {open && (
        <Suspense fallback={<Opening />}>
          <FileView files={files} />
        </Suspense>
      )}
    </details>
  )
}

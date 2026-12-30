import { lazy, Suspense, useState } from "react"
import type { PackView } from "../../api/api.gen"
import { t } from "../../i18n"
import { Opening } from "../server-apps/file"
import { ChooseField } from "../settings/quiet"

const FilesView = lazy(() => import("./files-view"))

/** The files of a pack behind a line to open. */
export function PackFiles({ v }: { v: PackView }) {
  const [open, setOpen] = useState(false)
  const [chosen, setChosen] = useState("")
  const path = v.files.includes(chosen) ? chosen : v.files[0]
  if (!path) return null
  return (
    <details className="min-w-0" onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary className="min-h-8 cursor-pointer py-1 text-sm font-medium max-md:min-h-11">
        {t("packs.files.title")}
      </summary>
      {open && (
        <div className="grid min-w-0 gap-3 pt-3">
          <ChooseField
            label={t("packs.files.choose")}
            value={path}
            onValueChange={setChosen}
            options={v.files.map((f) => ({ value: f, label: f }))}
          />
          <Suspense fallback={<Opening />}>
            <FilesView source={v.source} pack={v.header.id} digest={v.digest} path={path} />
          </Suspense>
        </div>
      )}
    </details>
  )
}

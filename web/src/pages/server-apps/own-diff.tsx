import { serverAppsHistoryDiff } from "../../api/api.gen"
import { t } from "../../i18n"
import { useQuery } from "../../lib/use-query"
import { Read } from "./failed"
import { FileDiff } from "./history"
import { FILES } from "./own-files"

const FEW = 3

/** What a version that waits changes in the files beside the compose file, against what runs and not against the version before. */
export function OwnDiff({ app, hash, fresh }: { app: string; hash: string; fresh: boolean }) {
  const q = useQuery(`server-app-waits:${app}:${hash}`, () => serverAppsHistoryDiff({ app, from: "runs" }))
  return (
    <Read q={q}>
      {(diff) => {
        const files = diff.files.filter((f) => f.path.startsWith(`${FILES}/`))
        if (files.length === 0) return null
        return (
          <details open={files.length <= FEW} className="min-w-0">
            <summary className="min-h-8 cursor-pointer py-1 text-sm font-medium max-md:min-h-11">
              {t(fresh ? "serverapps.review.filesNew" : "serverapps.review.files")}{" "}
              <span className="text-muted-foreground tabular-nums">{files.length}</span>
            </summary>
            <div className="grid min-w-0 gap-5 py-3">
              {files.map((f) => (
                <FileDiff key={f.path} file={f} />
              ))}
            </div>
          </details>
        )
      }}
    </Read>
  )
}

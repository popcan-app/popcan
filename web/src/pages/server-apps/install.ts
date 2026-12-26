import {
  serverAppsApply,
  serverAppsDraftPut,
  type ServerAppCheck,
  type ServerAppDetail,
  type ServerAppFiles,
} from "../../api/api.gen"
import { sameFiles } from "./model"

/** Keeps the file and starts the job. Answers with a check when the file means something else than the one that was looked at. */
export async function install({
  check,
  files,
  detail,
  secrets,
  yes,
  machine,
}: {
  check: ServerAppCheck
  files: ServerAppFiles
  detail?: ServerAppDetail
  secrets: Record<string, string>
  yes: boolean
  machine: string
}): Promise<ServerAppCheck | undefined> {
  const { app, plan } = check
  if (!plan) return check
  const again = detail?.state === "removed"
  if (!again) {
    const have = detail?.draft?.hash === plan.hash && sameFiles(detail.files, files)
    const put = have ? check : await serverAppsDraftPut({ app }, files)
    if (put.plan?.hash !== plan.hash || put.plan.needsOwner !== plan.needsOwner) return put
  }
  await serverAppsApply(
    { app },
    {
      plan: plan.hash,
      ...(yes && { yes }),
      ...(again && { again }),
      ...(machine && { machine }),
      ...(Object.keys(secrets).length > 0 && { secrets }),
    },
  )
  return undefined
}

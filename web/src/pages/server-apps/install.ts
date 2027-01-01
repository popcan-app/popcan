import {
  serverAppsApply,
  serverAppsCheck,
  serverAppsDraftPut,
  serverAppsFilesChange,
  serverAppsUpdate,
  serverAppsVersions,
  serverShelfGet,
  type ServerAppCheck,
  type ServerAppDetail,
  type ServerAppDraft,
  type ServerAppEdit,
  type ServerAppVersions,
} from "../../api/api.gen"
import { needsTick, sameFiles } from "./model"
import { asksNothing } from "./shop-model"

/** The app that runs would not notice, so there is nothing to apply. */
export const onlyKeeps = ({ plan }: ServerAppCheck, detail: ServerAppDetail | undefined): boolean =>
  detail !== undefined && detail.state !== "removed" && detail.plan !== "" && !detail.asks && plan?.changes.length === 0

const only = (values: Record<string, string>, names: readonly string[]) =>
  Object.fromEntries(Object.entries(values).filter(([name]) => names.includes(name)))

/** Keeps the file and starts the job. Answers with a check when the file means something else than the one that was looked at. */
export async function install({
  check,
  files,
  detail,
  secrets,
  yes,
  machine,
  storage = {},
  seat = "",
  edit,
  onKept,
}: {
  check: ServerAppCheck
  files: ServerAppDraft
  detail?: ServerAppDetail
  secrets: Record<string, string>
  yes: boolean
  machine: string
  storage?: Record<string, string>
  /** The disk a new app goes to, empty for the one its server starts from */
  seat?: string
  /** Own files that changed with the file, all kept as one version */
  edit?: ServerAppEdit
  onKept?: () => void
}): Promise<ServerAppCheck | undefined> {
  const { app, plan } = check
  if (!plan) return check
  const again = detail?.state === "removed"
  if (!again) {
    const have = !edit && detail?.draft?.hash === plan.hash && sameFiles(detail.files, files)
    const put = have
      ? check
      : edit
        ? await serverAppsFilesChange({ app }, edit)
        : await serverAppsDraftPut({ app }, files)
    onKept?.()
    if (put.plan?.hash !== plan.hash || put.plan.needsOwner !== plan.needsOwner) return put
    if (onlyKeeps(check, detail)) return undefined
  }
  // What was typed or chosen for a part that is off now is not sent.
  const typed = only(
    secrets,
    check.secrets.map((s) => s.name),
  )
  const chosen = only(storage, check.storage?.asks.map((a) => a.slot) ?? [])
  await serverAppsApply(
    { app },
    {
      plan: plan.hash,
      ...(yes && { yes }),
      ...(again && { again }),
      ...(machine && { machine }),
      ...(seat && { seat }),
      ...(Object.keys(typed).length > 0 && { secrets: typed }),
      ...(Object.keys(chosen).length > 0 && { storage: chosen }),
    },
  )
  return undefined
}

/** Installs a checked app at once. Answers false when its page has to say or ask something first. */
export async function installNow(app: string): Promise<boolean> {
  const { files, kept, source } = await serverShelfGet({ app })
  if (kept || source) return false
  const check = await serverAppsCheck(files)
  if (check.include.length > 0 || !asksNothing(check)) return false
  return (await install({ check, files, secrets: {}, yes: false, machine: "" })) === undefined
}

/** Whether an update has nothing to read or to agree to first. */
export const isPlain = (found: ServerAppVersions | undefined): boolean =>
  found?.plan !== undefined &&
  found.misfit !== "parts" &&
  !found.plan.changes.some(needsTick) &&
  !found.versions.some((v) => v.kind === "big" || v.person)

/** Updates an app at once. Answers false when there is something to read or to agree to first. */
export async function updateNow(app: string): Promise<boolean> {
  const found = await serverAppsVersions({ app })
  if (!found.plan || !isPlain(found)) return false
  await serverAppsUpdate({ app }, { plan: found.plan.hash })
  return true
}

import type { ButtonProps } from "@popcan/ui"
import type { ServerApp } from "../../api/api.gen"
import { t } from "../../i18n"
import { followLink } from "../../lib/router"
import { openPath, type Said } from "../member/paths"
import { Act } from "../settings/quiet"
import { canOpen } from "./model"
import { serverAppPath } from "./paths"

export const openTab = (app: string, said?: Said) => void window.open(openPath(app, said), "_blank", "noopener")

/** Opens the page of an app inside the panel. */
export function OpenApp({
  app,
  label,
  ...look
}: { app: Pick<ServerApp, "id" | "state" | "address">; label?: string } & Pick<ButtonProps, "variant" | "size">) {
  if (!canOpen(app)) return null
  return (
    <Act {...look} asChild>
      <a href={serverAppPath(app.id, "open")} onClick={followLink} aria-label={label}>
        {t("serverapps.action.open")}
      </a>
    </Act>
  )
}

import type { AppRow } from "../../api/api.gen"
import { iconUrl, nameOf } from "../apps-model"

export interface Look {
  name: string
  iconSrc?: string
  paint?: string
}

/** Icons come from the phone, so they are asked for only while it answers. */
export function lookOf(
  row: Pick<AppRow, "label" | "package" | "user" | "colour" | "versionCode">,
  icons: boolean,
): Look {
  return { name: nameOf(row), iconSrc: icons ? iconUrl(row.package) : undefined, paint: row.colour || undefined }
}

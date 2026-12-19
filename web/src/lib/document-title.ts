import { useEffect } from "react"
import { t } from "../i18n"

export function documentTitle(page: string, server: string | undefined): string {
  return t("a11y.documentTitle", { page, server: server?.trim() || "Popcan" })
}

export function useDocumentTitle(page: string | undefined, server?: string): void {
  useEffect(() => {
    if (page) document.title = documentTitle(page, server)
  }, [page, server])
}

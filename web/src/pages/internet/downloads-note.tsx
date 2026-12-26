import { Callout } from "@popcan/ui"
import { Download } from "lucide-react"
import { netApplyStatus } from "../../api/api.gen"
import { useQuery } from "../../lib/use-query"
import { downloadsText } from "./exits-model"

const icon = <Download />

export function DownloadsNote({ app }: { app: (target: string) => string }) {
  const status = useQuery("net:downloads", () => netApplyStatus(), 10_000)
  const text = downloadsText(status.data?.downloads, app)
  if (!text) return null
  return (
    <Callout tone="warn" icon={icon} title={text.title}>
      <div className="grid gap-1">
        <p>
          <bdi>{text.why}</bdi>
        </p>
        {text.shared ? <p>{text.shared}</p> : null}
        <p>{text.fix}</p>
      </div>
    </Callout>
  )
}

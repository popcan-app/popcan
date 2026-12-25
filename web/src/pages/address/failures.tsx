import { CodeBlock } from "@popcan/ui"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { hostOf, type AddressKind, type Found, type Place, type ProblemId } from "./address-model"
import { Act, Text, useCopied } from "./bits"

const DO = {
  unreachable: ["do1", "do2", "do3"],
  panelPort: ["do1"],
  pagesPort: ["do1"],
  otherHost: ["do1"],
  noTls: ["do1", "do2"],
  noLive: ["do1"],
  proxyUnset: [],
  proxySilent: ["do1"],
} as const satisfies Record<ProblemId, readonly string[]>

function steps(problem: ProblemId, values: Record<string, string>): string[] {
  switch (problem) {
    case "unreachable":
      return DO.unreachable.map((x) => t(`settings.address.fail.unreachable.${x}`, values))
    case "noTls":
      return DO.noTls.map((x) => t(`settings.address.fail.noTls.${x}`, values))
    case "proxyUnset":
      return []
    default:
      return [t(`settings.address.fail.${problem}.do1`, values), t("settings.address.fail.reload")]
  }
}

function linesFor(problem: ProblemId, server: string, place: Place): string | undefined {
  switch (problem) {
    case "panelPort":
      return `proxy_pass http://${server}:${place.port};`
    case "pagesPort":
      return `proxy_pass http://${server}:${place.port + 1};`
    case "otherHost":
      return "proxy_set_header Host $http_host;"
    case "noLive":
      return 'proxy_http_version 1.1;\nproxy_set_header Upgrade $http_upgrade;\nproxy_set_header Connection "upgrade";'
    case "proxySilent":
      return "proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;\nproxy_set_header X-Forwarded-Proto $scheme;"
    default:
      return undefined
  }
}

/** The IP address a proxy on another machine sends to, or a stand-in when it is not known. */
export function serverOf(place: Place): string {
  if (place.kind === "self") return "127.0.0.1"
  return place.url ? new URL(place.url).hostname : "192.0.2.20"
}

export function Failure({
  found,
  rest,
  addresses,
  place,
  busy,
  onAgain,
  onTrust,
  onEdit,
  onGuide,
}: {
  found: Found
  rest: readonly Found[]
  addresses: Record<AddressKind, string>
  place: Place
  busy: boolean
  onAgain: () => void
  onTrust: (proxy: string) => void
  onEdit: () => void
  onGuide: () => void
}) {
  const [copied, setCopied] = useCopied()
  const { problem, proxy = "" } = found
  const values = {
    host: hostOf(addresses[found.kind]),
    came: found.host ?? "",
    proxy,
    port: String(place.port),
    pagesPort: String(place.port + 1),
  }
  const code = linesFor(problem, serverOf(place), place)
  const again = (variant: "neutral" | "ghost") => (
    <Act variant={variant} loading={busy} onClick={onAgain}>
      {t("settings.address.check.again")}
    </Act>
  )
  return (
    <section className="grid min-w-0 gap-4">
      <div className="grid min-w-0 gap-1.5">
        <h3 className="text-xl font-medium tracking-tight [overflow-wrap:anywhere]">
          {t(`settings.address.fail.${problem}.title`, values)}
        </h3>
        <Text>{t(`settings.address.fail.${problem}.means`, values)}</Text>
      </div>
      {DO[problem].length > 0 && (
        <ol className="grid max-w-[62ch] list-decimal gap-2 ps-5 text-base marker:text-muted-foreground">
          {steps(problem, values).map((line) => (
            <li key={line} className="ps-1.5 [overflow-wrap:anywhere]">
              {line}
            </li>
          ))}
        </ol>
      )}
      {code && (
        <CodeBlock
          {...kitProps.codeBlock}
          code={code}
          title="nginx"
          label={t("settings.address.check.lines")}
          copied={copied === code}
          copyLabel={t("settings.address.check.copyLines")}
          onCopy={setCopied}
        />
      )}
      <div className="flex min-w-0 flex-wrap gap-2 pt-1">
        {problem === "proxyUnset" && proxy ? (
          <>
            <Act variant="neutral" disabled={busy} onClick={() => onTrust(proxy)}>
              {t("settings.address.check.trust", { proxy })}
            </Act>
            {again("ghost")}
          </>
        ) : problem === "noTls" ? (
          <>
            <Act variant="neutral" onClick={onEdit}>
              {t("settings.address.check.edit")}
            </Act>
            {again("ghost")}
          </>
        ) : (
          again("neutral")
        )}
        {problem !== "proxyUnset" && <Act onClick={onGuide}>{t("settings.address.own.guide")}</Act>}
      </div>
      {rest.length > 0 && (
        <div className="grid max-w-[62ch] gap-1.5 pt-3">
          <h4 className="text-base font-medium">{t("settings.address.check.then")}</h4>
          <ul className="grid list-disc gap-1.5 ps-5 text-base text-muted-foreground">
            {rest.map((f) => (
              <li key={f.kind + f.problem} className="ps-1.5 [overflow-wrap:anywhere]">
                {t(`settings.address.fail.${f.problem}.brief`, { host: hostOf(addresses[f.kind]) })}
              </li>
            ))}
          </ul>
        </div>
      )}
    </section>
  )
}

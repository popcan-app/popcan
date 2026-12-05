import { ArrowRight } from "lucide-react"
import { useId, useState, type ComponentProps, type FormEvent, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { Field } from "../field"
import { Input } from "../input"
import { SectionHeading } from "../section-heading"
import { Select, SelectContent, SelectItem, SelectTrigger } from "../select"
import { checkRouteHost } from "./route-match"

export interface RouteTestOption {
  value: string
  label: string
}

export interface RouteTestRequest {
  device: string
  app: string
  host: string
}

export interface RouteTestResult {
  rule: number | null
  exit: ReactNode
}

export interface RouteTestFormLabels {
  title: string
  device: string
  app: string
  address: string
  placeholder: string
  test: string
  matches: string
  rule: (position: number) => string
  fallback: string
  invalidAddress: string
}

export const routeTestFormLabels: RouteTestFormLabels = {
  title: "Test a request",
  device: "Device",
  app: "App",
  address: "Address",
  placeholder: "example.com",
  test: "Test",
  matches: "Matches",
  rule: (position) => `rule ${position}`,
  fallback: "Everything else",
  invalidAddress: "Enter a host name or an IP address, without http:// or a path.",
}

export interface RouteTestFormProps extends Omit<ComponentProps<"section">, "children" | "onSubmit" | "title"> {
  devices: readonly RouteTestOption[]
  apps: readonly RouteTestOption[]
  defaultDevice?: string
  defaultApp?: string
  defaultAddress?: string
  onTest: (request: RouteTestRequest) => void
  result?: RouteTestResult | null
  testing?: boolean
  headingAs?: "h2" | "h3" | "h4"
  labels?: Partial<RouteTestFormLabels>
}

function RouteTestForm({
  devices,
  apps,
  defaultDevice,
  defaultApp,
  defaultAddress = "",
  onTest,
  result,
  testing = false,
  headingAs = "h2",
  labels,
  className,
  ...props
}: RouteTestFormProps) {
  const text = { ...routeTestFormLabels, ...labels }
  const headingId = useId()
  const [device, setDevice] = useState(defaultDevice ?? devices[0]?.value ?? "")
  const [app, setApp] = useState(defaultApp ?? apps[0]?.value ?? "")
  const [address, setAddress] = useState(defaultAddress)
  const [tried, setTried] = useState(false)
  const host = checkRouteHost(address)
  const shownDevice = devices.some((option) => option.value === device) ? device : (devices[0]?.value ?? "")
  const shownApp = apps.some((option) => option.value === app) ? app : (apps[0]?.value ?? "")
  const invalid = tried && address.trim() !== "" && !host.ok
  const ready = shownDevice !== "" && shownApp !== "" && host.ok

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    setTried(true)
    if (!host.ok || !ready || testing) return
    onTest({ device: shownDevice, app: shownApp, host: host.host })
  }

  return (
    <section
      data-slot="route-test-form"
      aria-labelledby={headingId}
      className={cn("grid min-w-0 gap-1.5", className)}
      {...props}
    >
      <SectionHeading as={headingAs} headingId={headingId} title={text.title} />
      <form
        noValidate
        onSubmit={submit}
        className="grid min-w-0 gap-2.5 rounded-lg border border-border bg-surface p-3"
      >
        <div className="flex min-w-0 flex-wrap items-start gap-2.5">
          <Field label={text.device} className="w-40 max-w-full min-w-0">
            <Select value={shownDevice} onValueChange={setDevice} disabled={devices.length === 0}>
              <SelectTrigger />
              <SelectContent>
                {devices.map((option) => (
                  <SelectItem key={option.value} value={option.value}>
                    {option.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
          <Field label={text.app} className="w-40 max-w-full min-w-0">
            <Select value={shownApp} onValueChange={setApp} disabled={apps.length === 0}>
              <SelectTrigger />
              <SelectContent>
                {apps.map((option) => (
                  <SelectItem key={option.value} value={option.value}>
                    {option.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
          <Field
            label={text.address}
            error={invalid ? text.invalidAddress : undefined}
            className="min-w-0 flex-1 basis-50"
          >
            <Input
              className="font-mono"
              dir="ltr"
              inputMode="url"
              autoComplete="off"
              spellCheck={false}
              placeholder={text.placeholder}
              value={address}
              onChange={(event) => setAddress(event.currentTarget.value)}
            />
          </Field>
          <Button
            type="submit"
            size="sm"
            variant="primary"
            className="mt-5"
            loading={testing}
            disabled={address.trim() === "" || devices.length === 0 || apps.length === 0}
          >
            {text.test}
          </Button>
        </div>
        <div
          data-slot="route-test-result"
          aria-live="polite"
          className="flex min-w-0 flex-wrap items-center gap-2 text-body empty:sr-only"
        >
          {result ? (
            <>
              <span className="text-muted-foreground">{text.matches}</span>
              <span className="font-semibold tabular-nums">
                {result.rule === null ? text.fallback : text.rule(result.rule)}
              </span>
              <ArrowRight aria-hidden className="size-3.5 shrink-0 text-muted-foreground rtl:rotate-180" />
              <span className="min-w-0">{result.exit}</span>
            </>
          ) : null}
        </div>
      </form>
    </section>
  )
}

export { RouteTestForm }

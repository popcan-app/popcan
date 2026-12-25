import {
  Button,
  Dialog,
  DialogContent,
  findExit,
  RadioGroup,
  RadioGroupItem,
  Switch,
  cn,
  type RouteExit,
} from "@popcan/ui"
import { ArrowRight, Plus } from "lucide-react"
import { useState, type ReactNode } from "react"
import type { Rule, RulesView } from "../../api/api.gen"
import { t } from "../../i18n"
import { kit, kitProps } from "../../i18n/kit.gen"
import { H2, Line, Lines } from "../../lib/page-parts"
import { conditionValue, defaultProblem, hitsText, MAX_RULES, ruleErrors, type ConditionNames } from "./route-model"

const words = kit.routingRuleEditor

/** The rules on a narrow screen: a row opens everything about its rule, and the switch stays outside. */
export function RuleLines({
  view,
  exits,
  names,
  disabled,
  test,
  onSwitch,
  onRest,
  onAdd,
  onEdit,
}: {
  view: RulesView
  exits: readonly RouteExit[]
  names: ConditionNames
  disabled: boolean
  test: ReactNode
  onSwitch: (rule: Rule, on: boolean) => void
  onRest: (exit: string) => void
  onAdd: () => void
  onEdit: (id: string) => void
}) {
  const [over, setOver] = useState<"rest" | "test">()
  const errors = ruleErrors(view.problems)
  const problem = defaultProblem(view.problems)
  const rest = view.default || "direct"
  return (
    <section className="grid min-w-0 gap-3">
      <H2
        end={
          <Button
            variant="ghost"
            className="bg-hover"
            disabled={disabled || view.rules.length >= MAX_RULES}
            onClick={onAdd}
          >
            <Plus aria-hidden />
            {words.add}
          </Button>
        }
      >
        {words.title}
      </H2>
      <p className="text-sm text-muted-foreground">{words.hint}</p>
      {view.rules.length > 0 && (
        <ol aria-label={words.list} className="min-w-0 divide-y divide-border border-y border-border">
          {view.rules.map((rule, n) => (
            <li key={rule.id} className="flex min-w-0 items-center gap-2">
              <button
                type="button"
                onClick={() => onEdit(rule.id)}
                className={cn(
                  "-ms-2 flex min-h-16 min-w-0 flex-1 items-baseline gap-3 rounded-lg px-2 py-3 text-start outline-hidden hover:bg-hover focus-visible:outline-2 focus-visible:outline-ring",
                  !rule.enabled && "text-muted-foreground",
                )}
              >
                <span className="w-4 shrink-0 text-xs text-muted-foreground tabular-nums">{n + 1}</span>
                <span className="grid min-w-0 flex-1 gap-1">
                  <span dir="auto" className="text-sm font-medium [overflow-wrap:anywhere]">
                    {rule.conditions.map((c) => conditionValue(c, names)).join(` ${words.and} `)}
                  </span>
                  <span className="flex min-w-0 items-center gap-1.5 text-sm">
                    <ArrowRight aria-hidden className="size-3.5 shrink-0 text-muted-foreground rtl:-scale-x-100" />
                    <span className={cn("min-w-0 truncate", rule.enabled && rule.exit === "block" && "text-danger")}>
                      {findExit(exits, rule.exit).label}
                    </span>
                  </span>
                  <span dir="auto" className="text-xs text-muted-foreground [overflow-wrap:anywhere]">
                    {[hitsText(rule, view.hits), rule.note].filter(Boolean).join(" · ")}
                  </span>
                  {errors[rule.id] && <span className="text-xs text-danger">{errors[rule.id]}</span>}
                </span>
              </button>
              <span className="grid min-h-11 min-w-11 place-items-center">
                <Switch
                  aria-label={words.enabled(n + 1)}
                  checked={rule.enabled}
                  disabled={disabled}
                  onCheckedChange={(on) => onSwitch(rule, on)}
                />
              </span>
            </li>
          ))}
        </ol>
      )}
      <Lines className={cn(view.rules.length > 0 && "border-t-0")}>
        <Line
          title={words.everythingElse}
          text={problem && <span className="text-danger">{problem}</span>}
          end={<span className="text-muted-foreground">{findExit(exits, rest).label}</span>}
          onOpen={() => setOver("rest")}
        />
        <Line
          title={t("internetp.route.testTitle")}
          text={t("internetp.route.testText")}
          onOpen={() => setOver("test")}
        />
      </Lines>
      {over && (
        <Dialog open onOpenChange={(open) => !open && setOver(undefined)}>
          <DialogContent
            {...kitProps.dialogContent}
            title={over === "rest" ? words.everythingElse : t("internetp.route.testTitle")}
            showClose
          >
            {over === "test" ? (
              test
            ) : (
              <RadioGroup
                variant="row"
                aria-label={words.everythingElse}
                value={rest}
                disabled={disabled}
                className="[&_label]:min-h-12"
                onValueChange={(exit) => {
                  setOver(undefined)
                  onRest(exit)
                }}
              >
                {exits.map((exit) => (
                  <RadioGroupItem key={exit.id} value={exit.id} label={exit.label} />
                ))}
              </RadioGroup>
            )}
          </DialogContent>
        </Dialog>
      )}
    </section>
  )
}

import { test, testWidget } from "popcan/test"
import widget from "./index.tsx"
import fixture from "./fixture.json"

test("fits with a week of rates", () => testWidget(widget, fixture))
test("fits when stale", () => testWidget(widget, { sources: { rates: { ...fixture.sources.rates, stale: true } } }))
test("fits before the first load", () => testWidget(widget))

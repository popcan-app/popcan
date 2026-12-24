import { test, testWidget } from "popcan/test"
import widget from "./index.tsx"
import fixture from "./fixture.json"

test("fits before the first tap", () => testWidget(widget))
test("fits after some taps", () => testWidget(widget, fixture))
test("fits with a big bill", () => testWidget(widget, { state: { bill: 9999, people: 1, tip: "20", whole: false } }))

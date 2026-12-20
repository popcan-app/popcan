import { test, testWidget } from "popcan/test"
import widget from "./index.tsx"
import fixture from "./fixture.json"

test("fits", () => testWidget(widget, fixture))
test("fits on a bad day", () => testWidget(widget, { sources: { air: { data: { aqi: 140, pm25: 88.2 } } } }))

import { test, testWidget } from "popcan/test"
import widget from "./index.tsx"
import fixture from "./fixture.json"

test("fits with a forecast", () => testWidget(widget, fixture))
test("fits before the first load", () => testWidget(widget))

import { test, testWidget } from "popcan/test"
import { today } from "./widgets"

test("fits", () => testWidget(today))

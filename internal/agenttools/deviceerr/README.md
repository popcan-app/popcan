# agenttools/deviceerr

The one table from errors of the device API to those of `agenttools`, used for the phone's screen (`internal/app`) and its web pages (`internal/webcontent`).

- `Map`: errors that already are of `agenttools` pass through; the device's codes get their error; everything else, a timeout and a broken connection included, is `ErrUnavailable` joined with the cause, which skills count as an outage.
- `no_editor` is `ErrNoField`, a refusal: no text field has the focus, and an app that reads keys itself takes them from `device_key`.
- `Element`: the same for an action on an element named by a selector. The device waits for the element, so its `timeout` there is `ErrNotFound`: the screen changed, the phone did not fail.
- `Refused`: `ErrRejected` that names the window covering the point, when Android dropped the touch.

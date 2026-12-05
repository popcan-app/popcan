# agenttoolstest

The conformance suite of the `agenttools.Devices` contract: `Run(t, factory)`. Every implementation (the fake here, the device fleet adapter the devices work adds) calls it from its tests. It checks that device ids are well formed, that unknown devices and displays answer `ErrNotFound`, and that a command outside the closed catalog is refused.

`RunWeb(t, factory)` is the suite of `agenttools.WebContent`: unknown devices answer `ErrNotFound`, page titles, URLs and every format's content come back without control or bidi characters and within `MaxBytes`, an unknown format is `ErrInvalid`, and navigation to `javascript:`, `file:`, `data:`, `intent:`, `chrome:`, `content:`, `about:` other than `about:blank`, URLs with user info or line breaks is `ErrInvalid`. `Clean` is the check it uses.

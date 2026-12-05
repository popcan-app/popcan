# agenttools/fake

In-memory `agenttools.Devices` and `agenttools.WebContent` for tests and development: one device `pixel-1` with displays 0 and 2, a small UI tree, two apps, and a generated 36×80 PNG screenshot. Input calls are recorded (`Log`, at most 1000 entries; text is recorded by length only). `Shell` answers only `getprop`; everything else is `ErrUnsupported`. Safe for concurrent use.

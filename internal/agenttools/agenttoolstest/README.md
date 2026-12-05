# agenttoolstest

The conformance suite of the `agenttools.Devices` contract: `Run(t, factory)`. Every implementation (the fake here, the device fleet adapter the devices work adds) calls it from its tests. It checks that device ids are well formed, that unknown devices and displays answer `ErrNotFound`, and that a command outside the closed catalog is refused.

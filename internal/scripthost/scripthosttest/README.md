# scripthosttest

The conformance suite of `scripthost.Engine`: `Run(t, factory)`. It covers describing, calling and testing a skill, capabilities, limits, bad input, linting, and what happens to host errors: a host function's error keeps its identity (`errors.Is`) when it is one of `scripthost`'s kinds, any other becomes `ErrScript`, and a panic in a host function is `ErrPanic`. Attacks that depend on how an engine contains a script are in `runner`'s own tests.

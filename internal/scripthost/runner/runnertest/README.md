# runnertest

`New(t)` gives tests a real `scripthost.Engine`: the vendored bundle of `runner`, run by `bun` from `PATH` (`mise exec --` puts the pinned one there). All tests of a process share one supervisor. Without bun the test fails and says what to do; it never skips. `Command(t)` is the supervisor's command line, for tests that need their own pool.

# storetest

Database files for tests. `File` and `In` write a migrated, empty `popcan.db` (in a new temporary folder, or in the given one) and return its path. The migrations run once per process, so a test that needs a file does not pay for them again; `store.Open` still looks for migrations to apply. `In` fails the test when the file exists. Only tests import it.

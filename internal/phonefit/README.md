# phonefit

Makes the data of a phone that is off fit the other type of processor (amd64 or arm64), without Android. `popcan sidecar fit JOB` runs it in a short-lived container that has the data at `/data` and no network. `Job.Look` changes nothing and says what would happen, also while the phone runs; `Changed` then says that something would.

Without it Android starts, but nothing with code for a processor does: no Play services, no browser, no WebView.

What `Fit` does, in this order:

1. An app without code for the new processor is switched off for every user and keeps its files and data. How it was set before is noted in `/data/system`, so the way back switches it on again. Installing a fitting file over it switches it on too.
2. An app with a `Swap` gets that file in place of all its APKs. The file waits in `Drop` in the phone's shared storage under the name of its SHA-256, which is checked while it is copied. It must have code for the new processor, or none. An app that has another version than when the file was chosen does not get it.
   An app named in `Job.Kept` gets back the files it had here before, when a run with `Job.Save` put them into `/kept` and the app has the same version and signers. They are checked by their SHA-256.
3. Libraries Android had unpacked are unpacked again from the APKs, and what was compiled goes.
4. Caches with compiled code are emptied.
5. `system/packages.xml` gets the new processor for every app, last: a run that is cut off before that is repeated whole, and what it wrote is flushed before the list is. A repeat after it finds everything done.

- The fingerprint in `packages.xml` stays. A changed one makes Android look at all apps again, and it then takes no file with a lower version number, which some apps have for one of the processors.
- The three lists are Android's binary XML (`abx.go`). A form this package does not know is `ErrFormat`, before anything is changed.
- Whether a `Swap` has the right signer is for the caller to check: Android does not look at the signature of an app that lies there already.
- Everything goes through `os.Root`, so a link in the data leads nowhere outside, and folders that are links are not emptied.
- Limits: 256 MiB a list, 5000 apps, 200 000 names in an APK, 2 GiB of libraries an app, 500 files a job, 4 MiB an answer. `FuzzDecodeABX` covers the format.

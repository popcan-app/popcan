# packs/first

The copy of the repository Community inside the binary. A new server offers these packs before it ever read the repository, and without the internet it goes on offering them.

`scripts/community.sh vendor` replaces `community/` with `packs/`, the licence and the notice of a commit of the checkout beside this one, or of `COMMUNITY_REF`. `community/COMMUNITY_VERSION` has the commit and a hash over the files; the test here and `scripts/community.sh check` compare it, so nobody edits the copy by hand. `none` means that nothing was vendored yet.

`packs/sources` reads it, as the first state of the source `community`.

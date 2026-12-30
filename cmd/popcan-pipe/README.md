# popcan-pipe

`popcan-pipe [-to SOCKET -way NAME=PORT...] [SOCKET SERVICE:PORT...]` is `internal/serverapps/pipe` as a program of its own. One runs beside every server app that has a page or keeps files in a bucket for as long as the app does, and as a part of `popcan` each would hold about 20 MB. It imports nothing outside the standard library and `internal/serverapps/pipe`; keep it so. It is in the image of the server, beside `popcan`.

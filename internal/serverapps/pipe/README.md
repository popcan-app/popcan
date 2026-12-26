# pipe

`popcan-pipe SOCKET SERVICE:PORT...` (`cmd/popcan-pipe`) runs in the network of one server app, without any right, and joins connections to its socket with ports of the app. The first line names one of the ports it was started with; it answers `+` or `-` and from then on passes bytes in both directions. It knows no rules of Popcan and no secret.

`Ask` is the other side. `Listen` makes the socket with mode 660; its group comes from the folder.

# pipe

`popcan-pipe SOCKET SERVICE:PORT...` (`cmd/popcan-pipe`) runs in the network of one server app, without any right, and joins connections to its socket with ports of the app. The first line names one of the ports it was started with; it answers `+` or `-` and from then on passes bytes in both directions. It knows no rules of Popcan and no secret.

In the other direction (`Lead`) it listens on ports of its own, where the app finds Popcan as `spec.PopcanHost`, and joins each connection with a socket of Popcan. It names the service in the first line and waits for the `+`; `Answer` is that side. Without anybody at the socket the app is connected and cut. A reset of the app arrives as an ordinary end, so only a length says that a body is whole.

`Ask` is the other side. `Listen` makes the socket with mode 660; its group comes from the folder.

The kernel's buffers of its sockets count against the memory of its container. They are bounded to 64 KiB each way (the kernel doubles that), and it takes 256 connections at once; more are refused. With every one of them stuck in both directions it took 96 MB of its 128 (`TestITServerAppsHoldManyBusyConnections`). Whoever changes one of the three numbers measures again.

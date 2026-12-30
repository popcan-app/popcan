# objectsapi

The operations of storages, buckets, their files and moves. They ask the services of `objects.Services`; one that is missing answers 501 with the code `not-built`, and all of them answer 409 with the code `off` while server apps are off.

Everything is for the session of the owner. The two lists are also there with `server.read`, without addresses, keys and what the owner typed. Deleting a storage or a bucket, new keys and going back with a loss need a recent sign-in.

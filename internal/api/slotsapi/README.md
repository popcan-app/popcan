# slotsapi

`GET /api/v1/devices/{id}/slots` (displays, leases, queue with reasons), `POST …/slots/{display}/{pause|resume|stop|takeover|release}` (owner actions; `stop` revokes at once) and `POST …/presence` (the panel reports owner input on display 0 so agents keep off it).

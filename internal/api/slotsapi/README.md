# slotsapi

`GET /api/v1/slots` (displays, leases, queue with reasons), `POST /api/v1/slots/{display}/{pause|resume|stop|takeover|release}` (owner actions; `stop` revokes at once) and `POST /api/v1/slots/presence` (the panel reports owner input on display 0 so agents keep off it).

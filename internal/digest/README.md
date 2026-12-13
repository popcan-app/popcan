# digest

The report the agent platform appends to the result of every tool that acts on a device (`device_tap`, `device_swipe`, `device_key`, `device_text`, `device_act`, `device_launch_app`, `device_stop_app`, `web_navigate`, `web_search`): what changed on screen and on the network since the last report of the same work.

- `Cursor` lives on the work (`work.Work.Attached`): the screen it last saw, the last flow it reported and the endpoint shapes it already showed (at most 512). A new work starts empty, so its first report lists the screen.
- `Mode` is `brief` (the default, at most 2,500 bytes, 12 changed nodes, 10 endpoints), `full` (8,000 bytes, 40 nodes, 24 endpoints, request and response contracts with samples) or `none`. A chat sets its mode (`agent_chats.observe`); one tool call can override it with its `observe` argument.
- The screen part names the app and title, then either the screen (first look), `+`/`−` lines of the nodes that appeared and went away, or `unchanged`. Without screen text (`privacy.screenText`) only nodes with resource ids are listed, without text.
- The network part groups at most 64 new flows of the work by endpoint (`sketch.Endpoint`) with flow ids, counts, status codes and sizes; a brief report shows a response sketch only when the endpoint's shape is new or changed. Static files and hosts that were not decrypted fold into one line each. When the owner turned `privacy.agentData` off it says the traffic is hidden.
- Every report fits its budget: it is cut at a line and ends with where to look further (`device_ui_tree`, `traffic_grep`).

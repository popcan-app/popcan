# network

Keeps the traffic state of every device: its CA (created on first use, stored in `device_ca`), the decrypt policies
(stored in `traffic_policies`), task windows, pinning evidence and the flow ring. `Watch` tells the fleet when a
device's decrypt set changed so it can push the new app list to the device.

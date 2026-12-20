# Focus timer

The action stores when the session ends; the render reads the last session and gives the timer block its `ends` and `total`, and the panel counts down by itself. The widget is drawn again each minute (`dependsOn: { clock: "1m" }`) only to swap the button back when the time is up.

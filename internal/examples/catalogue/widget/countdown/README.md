# Countdown to a day

The simplest kind of widget: everything comes from its settings and the clock. `config` holds the defaults the owner can change; the render works out the days left from `clock.date`, so it is drawn again once a day and never runs code on the server.

# 1.1.4

## Added

- Schedule a one-time fireworks show from the Windows server manager. Enter a date and time in Beijing time, preview the closest upcoming in-game 19:00, and confirm. The show plays in public channels of the main plaza. Hosts can review or cancel pending shows.
- Send a one-time scrolling announcement to online players from the same panel. Custom announcements are limited to one every five minutes. A show booked far enough ahead sends a single reminder about five minutes before it starts.

## Fixed

- Hosts can discard pending mail previews, including interrupted sends. The manager reconciles the selected batch with the running instance before removing it. Previously delivered batches retain their receipts.

## Updates and compatibility

- Future fireworks plans survive a restart and realign to the new instance clock. Missed shows expire. The existing automatic fireworks schedule remains available.
- Update from **Version Update** in the Windows server manager. The signed update preserves the instance directory, accounts, invitation keys and saves. Existing 1.1.3 clients can connect without a client update.

# 1.1.6

## Added

- Players can pair a compatible Studio tool with their active game session through in-game chat. Any player in the channel can see temporary sets, including players who arrive after placement.
- Each player can stage up to 256 pieces of furniture, with a shared limit of 1,024 pieces per channel. Players can clear their set in one operation. Leaving the channel clears their temporary furniture and frees its seats.
- Crews can coordinate readiness, countdowns and cues. Owners can grant editing access to selected props or offer a transfer that the recipient accepts.

## Updating and compatibility

Stop the instance in the Windows server manager, back up the instance directory, then open **版本更新** (Version Update) and install 1.1.6. Restart the same instance to use the new engine. Existing player Keys and saves carry over. Journey Desk 1.1.6 can continue to connect normally.

Studio uses the existing dispatch address. Hosts with a path-based reverse proxy should forward `POST /dispatch/studio/v1` and its authorization header to the game service. A request without a pairing token returns HTTP 401 when the route is available. The player-side Studio tool is distributed separately for testing.

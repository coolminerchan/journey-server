# 1.1.9

## Added

- Host independent Bilibili screenings in each public channel of Garden Plaza and ROTA Grand Stage. The server synchronizes the selected video, part, playback time and screen position. Each viewer streams directly from Bilibili.
- Players can start a video with `/点播 BV号` or a full Bilibili video link in current-channel chat, check it with `/大屏`, and stop it with `/停播`. Late arrivals join at the channel's current playback position.
- In Garden Plaza, any player can send `/传送屏幕` to bring the shared screen about four metres in front of their character. ROTA Grand Stage uses the fixed central LED panel facing the audience.

## Updating and compatibility

Have players sign out, stop the instance in the Windows server manager, and back up the instance directory. Install 1.1.9 from **版本更新** (Version Update) and restart the same instance. Existing accounts, saves and invitation Keys carry over.

Players need Journey Desk 1.1.8 to see the screens. The administrator can distribute the existing invitations. The screen service uses the existing dispatch endpoint.

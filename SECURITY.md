# Security and privacy

## Report a problem

Contact the maintainer privately. If the repository has GitHub private vulnerability reporting enabled, use **Security → Report a vulnerability**. Include the version, affected component and a minimal description. Keep tokens, host URLs, saves, screenshots containing keys, raw logs and player data out of public issues. Use an isolated local test lobby for investigation.

## Boundaries

- The game controls simulation and validates orders. The relay grants temporary seats and handles credentials, media, commands and diagnostics. Only connect to a relay operator you trust. A relay can see the data the mod sends and affect gameplay.
- Treat the installation key in RimWorld settings, browser cookies, pairing links and viewer session keys as credentials. Keep the setup link private. Check the six characters shown in game before approving. Share the viewer invite only. Disconnect the game to retire the active room. If an installation key leaks, replace it before reconnecting.
- The browser may prefetch complete terrain sections beyond the visible area. Fog of war is a display feature. Someone inspecting their own cache could view unrevealed terrain. Current pawn contacts and orders still depend on the authorised game scan.
- Twitch sign-in uses a public client ID, PKCE and server-side sessions. A client secret is not required. The relay keeps tokens in memory and rechecks active sessions. Never record request bodies, credentials, cookies, OAuth query strings or full request URLs in logs. Restrict diagnostic downloads to the host.
- Use a private data directory outside the web root. The Go relay expires idle hosted rooms after 30 minutes, and cleans up inactive hosted settings and daily diagnostics after approximately 30 days. Operators control separate backups and proxy log retention.

## Running a relay

Use the Go server for hosting. The historical C# server is for localhost comparisons only. Bind to loopback behind TLS. Preserve Host, Origin and the WebSocket upgrade. Set explicit rate, connection, CPU and memory limits. Keep test guests, development logins and direct game registrations off for public hosting. Leave the game registration list empty for Twitch-only hosting. Monitor memory under concurrent raids. The retained media budget does not cap total process memory.

Use only a dedicated HTTPS origin you control. Do not host user-supplied files on that origin. Store operator settings outside source control. Use a separate Twitch app for local development. Never bundle a save, another mod's binaries or extracted game assets with a source release.

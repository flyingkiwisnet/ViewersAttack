# Viewers Attack! Go relay

The Go relay uses Go 1.26.12 or newer and github.com/gorilla/websocket v1.5.3. It embeds only explicitly listed assets in `wwwroot`. Update the embed list in main.go when adding assets. Rebuild after browser changes. The C# mod negotiates independent shared snapshots with the Go relay and retains JSON compatibility. See [getting started](../README.md).

## Viewer limits

Each lobby can hold 150 viewers. **Max viewers** limits active raiders per raid to 1–30 and defaults to 10. The relay caps older saved values at 30 when loading them. **Viewer share** still ranges from 0% to 100%. The lower of the share and the cap determines how many seats are available. Unassigned viewers stay queued.

## Start or roll back

On Windows, use **Start-Local.cmd** in the project root for Go. **Start-CSharp.cmd** runs the original ASP.NET Core application from the same directory. Both launchers enable fake accounts by default for local testing. Set VA_DEV_MODE to 0 before launching for Twitch only.

Switch between games or test raids. Stop the previous process first. Both services normally use port 47831. Reopen the lobby from RimWorld and sign in again. Lobby codes derive from the installation key for this origin. The Steam build preserves existing hosted links. Local and custom origins now derive separate keys and need fresh links once. The game, host and viewers need no protocol changes. Saved settings in `lobbies/<code>.json` and the original `host-settings.json` defaults work with either relay. In-memory tickets, logins, blocks, queues, reports and raids do not transfer. Keep the original application and tests until live playtests are complete.

## Build and test

Run in the Relay directory.

```sh
go test ./...
go vet ./...
go build -trimpath -o viewers-attack .
```

The Go tests include simulated 4, 10 and 100 viewer draws, concurrent polling, stalled connections, order acknowledgement, media visibility, mission rules, moderation, reports, settings and a local Twitch provider fixture. Use `go test -race ./...` on a machine with a supported C toolchain. The original suite is available from the project root via `dotnet run --project Tests/RaidChecks.csproj -c Release`.

Run [Build-Linux.ps1](Build-Linux.ps1) from PowerShell to produce standalone Linux amd64 and arm64 builds and SHA-256 checksums in `dist`. To build from Linux directly, for example on an x86-64 machine, run the following from this directory.

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o viewers-attack-linux-amd64 .
chmod +x viewers-attack-linux-amd64
VA_DATA_DIR="$HOME/.local/share/viewers-attack" ./viewers-attack-linux-amd64
```

Use a writable data directory for the service account. You can copy the existing `lobbies` folder and `host-settings.json` there while the old relay is stopped. The executable contains all required website assets. It listens only on IPv4 loopback.

| Environment | Behaviour |
|---|---|
| VA_PORT | Loopback port, default 47831. A second browser-only sandbox can use 47832 and a separate VA_DATA_DIR. The local mod uses 47831. |
| VA_DATA_DIR | Persistent data directory. Defaults to the process working directory. |
| VA_TWITCH_CLIENT_ID | Public Twitch application ID. Environment takes precedence over the data directory appsettings.json, then any compiled default. The source export has no default. Never include a client secret. |
| VA_DEV_MODE | Set to 1 for local fake users and simulation lobbies. Disabled by default for direct binary launches. |
| VA_PUBLIC_ORIGIN | On the server, set the HTTPS origin without a path. In RimWorld select **Custom server** and enter the same address. The optional game environment variable overrides the saved choice for that session. Steam defaults to the official server. Source builds have no preset. Public origins always disable development mode. |
| VA_TWITCH_HOSTS | Controls which Twitch accounts can host on an HTTPS relay. Requires a Twitch client ID. See below. |
| VA_GAME_HASHES | Optional comma-separated SHA-256 hex digests of private test installation keys. These installations pair directly. |
| VA_TEST_GUESTS | Set to 1 for unverified guest viewers in local or registered test lobbies. Anyone with that viewer link can join. Twitch-hosted lobbies always require Twitch. |

## Twitch host access

| VA_TWITCH_HOSTS value | Who can create or reconnect a lobby |
| --- | --- |
| Unset or `0` | Twitch hosting is off. |
| `allowlist` | Nobody. Sign in from the game to see your own Twitch user ID. |
| `allowlist:12345678,87654321` | Only these Twitch user IDs. A single ID also works. |
| `1` | Any signed-in Twitch account. Existing open relays keep this behaviour. |

Use the numeric user ID shown on the setup page. The relay checks the ID returned by Twitch when granting access. Changing channel names has no effect. Viewers can sign in and join without being on the list. In `/info`, `hostRestricted` is true for both allowlist modes. The list itself stays on the server.

Restart the relay when idle to apply changes. This ends current sign-ins and game connections. The relay rejects malformed lists and refuses to start in allowlist mode with `VA_GAME_HASHES` configured, since those registrations bypass Twitch. Local development is unchanged.

## Disconnect and expiry

For Twitch-hosted rooms, a successful game probe returns a per-room `X-VA-Link`. A game can close its own room via `POST /pair` with the installation key and `X-VA-Disconnect` set to that link ID. The authenticated host console uses `POST /host` with the disconnect action and current link ID. Either operation closes viewer and control sockets, cancels pending pairing requests and releases the account. The browser Twitch login stays active. The account and installation can reopen the same viewer URL. A newly opened room gets a fresh link ID.

The hosted service records successful game activity on the lobby settings file's modification time in periodic checks and on disconnect. Daily cleanup removes inactive settings files after 30 days. Active rooms, unrelated files, links and local development data are excluded. Browser polls cannot extend a hosted room's lifetime. Diagnostics have their own 30-day rotation.

## Before remote testing

Viewers join over HTTP. The Go relay then pushes private scans and accepts commands over /ws. Forward HTTP/1.1 Upgrade and Connection headers for this location, preserve Host and Origin, and keep the HTTPS Twitch callback at /auth/callback. An open socket requires browser heartbeats and the same session and viewer key. The WS indicator changes to HTTP on fallback. The browser retries the socket after ten seconds. Commands are never replayed. Host, game, pictures and sounds still use HTTP. Run node Tests/ViewerStream.cjs from the project root with Playwright and Chrome installed and a fresh local Go relay using VA_PORT=47986 and VA_DEV_MODE=1. Never enable fake accounts in production.


## Relay safeguards and compatibility

The hosted Go service uses a single Twitch callback at `/auth/callback` for viewers and hosts. A new game probes `/pair` using its private installation key. A setup request produces a single-use 60-second ticket. The browser exchanges it at `/claim` for a five-minute setup cookie. After signing in, the streamer compares the code and confirms the game. The relay allocates a room only at confirmation. The game can then upload state for up to 12 hours. Browser host controls and history require the host cookie and the same Twitch identity. Each account and installation can have one active link. Reconnecting the same pair restores its viewer URL and settings.

Registered development installations bypass Twitch host approval. For each such entry, hash the exact 32 ASCII characters of the installation key without trailing whitespace. Keep the key private. With both registration methods disabled the server refuses all public game connections. Local games pair directly. The C# fallback is for private comparison.

To test the browser flow from this directory, make Chrome, Node and Playwright available. Set `VA_HOST_BROWSER=1` and run `go test -count=1 -run '^TestHostBrowser$' .`.

Pairing again rotates the host grant. Host sessions expire after 12 hours. Active Twitch sessions revalidate after 55 minutes. Without revalidation, the session expires after an hour. Provider outages temporarily suspend access. The relay retires hosted rooms after 30 minutes without a successful game frame and permits eight rooms with up to 150 participants each. Hosted rooms share a 128 MiB budget for retained decoded images, retired section bases and audio. Reserve additional memory for compressed caches, request bodies, live snapshots and runtime overhead. This is separate from the host's controller limit.

Go advertises gzip and separate media support in game responses. The mod then sends compressed state updates up to 12 MiB decoded and up to three concurrent uploads to /media (2 MiB maximum each). Configure the HTTPS proxy to preserve the game headers and permit these sizes. Above 11 MiB the mod reduces detail and can omit scans until state fits again. Duplicate viewer polls reuse their last scan. The C# server uses the original inline protocol.

Before public use, measure upload, latency and memory over a sustained raid. Keep the normal cap at 10 controllers during initial testing.

## Performance diagnostics

The Go relay writes one CSV per active lobby per UTC day in VA_DATA_DIR/diagnostics. The host console offers today's download. Files cover the last 30 UTC dates. Samples cover five seconds of activity, skipping empty intervals. Counts and byte totals cover the interval. Divide by seconds for rates. Media upload bytes are included in game upload bytes. Picture and sound bytes are included in viewer download bytes. These count HTTP payloads and outbound WebSocket frames after compression, excluding TCP and TLS overhead. Compare picture_bytes with picture_raw_bytes for lossless gzip savings.

Ping columns summarize connected browsers' latest smoothed round trips at sample time. Acknowledgement p95 covers the last minute. Game preparation time and tick rate are the latest sample. CPU percentage uses one logical core as 100% on Linux. Heap and CPU are process-wide. No player names, account IDs, tokens, coordinates, graphics or sounds are written to these CSVs. Logs are aggregate, not a record of individual commands.

The Go server advertises X-VA-Pipeline. While controlling pawns, the mod permits up to five concurrent updates at a target spacing of 75 ms. Sequence numbers fence late frames and responses. The C# relay continues to use sequential exchanges. A game restart is required after installing the mod DLL.

## Staging cache and terrain revisions

The Go relay negotiates cache support with the mod. While a ready check is open, the mod predicts nearby terrain sections, likely approach sections and raider portraits, facings and equipment. During planning it focuses on assigned pawns. Visible work takes precedence. Speculative work stops during assault. Speculative uploads use at most two of three slots. The background pacing target is 6 Mbit/s during ready checks and 2 Mbit/s after assignment, averaged over encoded payloads. Visible graphics and sound take priority and can exceed these rates. Predictions never add entries to a viewer's manifest.

The mod compares dirty terrain sections against the previous RGBA image. Identical images keep their revision. It sends a compressed XOR patch only when smaller than the compressed replacement. An unavailable base triggers a full retry. The browser can confirm an unchanged visible cell from one of the four most recent parent revisions with a two-byte marker instead of receiving its pixels again. The relay checks current sight before either response.

Host diagnostics show current raid totals. New daily CSVs use a -v16 suffix. The download also includes earlier v6–v15 rows for the day with later columns left blank. Counters are per sample except fields ending in _total. cache_hits counts served picture requests with data, cache_misses counts picture 404s including stale requests, cache_images and cache_bytes are current decoded image totals. preload_images and preload_bytes count speculative uploads and their compressed bytes. preload_used counts each prefetched revision once when first served. Compare sums across the whole raid. delta_updates, delta_bytes, delta_saved_bytes and delta_fallbacks measure terrain patches before JSON encoding and full retry requests. reused_cells counts unchanged visible cells whose pixels the browser already had.

ws_frames counts pushed and solicited stream responses across viewers. terrain_bytes and sprite_bytes split picture_bytes by payload. Legacy HTTP terrain uses a reversible green-channel and adjacent-pixel predictor only when it improves gzip. The browser parks cells outside sight for up to 64 sections and displays them only once visible and confirmed. The mod checks visible portrait pixels before changing revision and briefly retains recent contact images.

Graphics _total fields are cumulative per game component. Compare successive rows within a session. Map flags count events that removed at least one ready section. One event may contain multiple flags and affect several sections across a seam. Facing invalidations count individual cached directions. Unchanged counts measure identical recaptures, and updated counts include first captures. A dropped hidden section may never be recaptured. The previous v2 CSV files remain on disk until normal expiry.

## Viewer graphics preloading

A fresh viewer WebSocket negotiates va.pack.v2 with va.pack.v1 fallback and opts in when RimWorld graphics are enabled. Each binary message begins with two little-endian uint32 values (delivery sequence and picture revision), followed by sprite RGBA or up to 48 visible cell records, compressed as a raw DEFLATE stream in v2. The browser acknowledges every fourth packet. The relay limits outstanding packets to sixteen during staging and ten during assault and gives state and commands priority. Only first delivery uses this path. Revision changes to known terrain use HTTP with the existing delta checks. On reconnect HTTP uses the browser's existing cache. After 850 ms without delivery, missing pictures can recover over HTTP. During active delivery this grace period can extend to 2.5 seconds.

pack_frames and pack_bytes count binary deliveries and are included in pictures and picture_bytes. ws_frames continues to count state messages. Every polling heartbeat with native graphics can contribute one coverage sample. Sum blank_cells and divide by summed visible_cells for the fraction awaiting graphics across samples. unpublished_cells is the subset without a section in the current game manifest. Cells with a previous image still displayed during a revision count as covered. Run Tests/GraphicsPack.cjs with a fresh local development relay on port 47986 for the delayed acknowledgement and lost image test.

## Concurrent media

The X-VA-Parallel response header enables overlapping media and game updates. Preserve X-VA-Sequence on both routes. An early /media request waits up to 650 ms for its frame or a newer one without using a game slot. Current game, raid and retained revisions are checked before acknowledging. The mod retries a missing delta base or expired wait once with full pixels. Older Go relays retain the single-batch handshake. The mod keeps Unity readback on the game thread with one terrain section and two pawn images per scan. Compression and network I/O run separately. Outstanding revisions and their delta bases stay pinned until individual batches complete. On failure, only affected pictures and audio are retried, and the mod limits uploads to one for three seconds.

The host shows current media batches in flight. CSV media_peak records the highest batch count reported during the interval, including compression and pending replies. media_failures_total counts failed batches since game component creation after retries. Compare staging coverage, upload rates, command acknowledgements and failure totals across raids.

## Shared graphics compression

The v2 WebSocket and HTTP clients (X-VA-Filter set to 2) support raw DEFLATE via DecompressionStream. The server can still return an uncompressed HTTP body without a filter header. Older clients keep their original formats. State, sound and game uploads are unchanged.

The relay verifies the session, active pawn, revision and visibility before encoding. It groups visible records by section index divided by 12 and never pads groups with unseen cells. Each group can use plain RGBA or separated green, red-minus-green, blue-minus-green and alpha differences. The smaller compressed version wins. Bit 14 marks a transformed cell and bit 15 still marks reuse. Byte-aligned DEFLATE fragments form one stream for the browser.

The relay keys a per-raid cache by payload type and SHA-256 of the exact authorized records, including indices and reuse markers. Identical groups and sprites share compression work across simultaneous requests. The cache retains up to 8 MiB of compressed bytes or 4096 entries and clears at raid end. No compressed graphics persist to disk.

CSV compression_hits counts reused blocks, including concurrent requests and repeat requests from the same viewer. compression_misses counts newly encoded blocks. predictor_saved_bytes compares selected fragments with plain RGBA compressed using the same grouping and settings. Use terrain_bytes and picture_raw_bytes to compare actual traffic across runs, allowing for differences in visibility and map changes.

## Independent raid snapshots and v14 diagnostics

The Go relay advertises `X-VA-Snapshot: 1` on game replies. When a frame has scans, the mod can send a gzipped VAS1 body to the existing authenticated game endpoint. No changes to ports, DNS or viewer URLs are required. Idle exchanges and incompatible scans retain the JSON path. A protocol rejection (400, 413, 415 or 422) disables packed frames for that game component. The next scan falls back to JSON. The original JSON delta headers never apply to a VAS1 body.

Each snapshot includes full metadata, shared tables of contacts, picture descriptors, shots and targets, and a terrain plane of observed cell and landscape codes. Binary lists retain each pawn's authorised record order. Action flags, hidden sources and clipped trails are part of the table key. Target cells are observer-relative. Each view supplies a separate visibility mask, or literal terrain when the observations conflict or only a pod preview is available. The relay expands the individual views before room processing. Browsers never receive the shared tables or plane. The separate media, command and acknowledgement connections keep their own delivery rules.

During unpaused assault the mod defers scan capture while a body is being written, and temporarily narrows the five-request window after a late response or an RTT spike. It captures fresh state when capacity returns, with a 150 ms escape from the extra throttle when the normal window allows. The mod does not cancel a prepared frame, media manifest or report.

Use a single raid when analysing the CSV. New fields have the following meanings.

- `state_upload_bytes` subtracts recorded media from total game bytes. `snapshot_frames` and `snapshot_bytes` count accepted packed frames. `snapshot_fallbacks` counts accepted JSON scans flagged by the updated mod. `snapshot_rejected` counts rejected snapshot decodes and `state_stale_bytes` counts uploads discarded by the sequence check.
- `snapshot_refs` and `snapshot_records` count list entries and shared table rows. `snapshot_mask_views` and `snapshot_literal_views` separate mask and literal scans. `snapshot_visible_cells` counts mask bits and `snapshot_unique_cells` counts occupied plane positions, including any filled before switching a conflicting view to literal data.
- `state_encode_avg_ms` includes compression on a host worker. `state_process_avg_ms` covers decompression through relay room processing, including lock waits. `state_skipped_total` estimates missed 75 ms slots from late unpaused capture starts for the game component, including game-thread delays.
- The `state_age` and `viewer_age` sample counts and p50/p95 values estimate time since capture at relay acceptance and viewer reporting. The mod uses a recent low-RTT midpoint to align monotonic clocks. Viewer reports add half the viewer RTT and elapsed time since receipt. These estimates are sensitive to asymmetric links and exclude actual screen presentation. Missing samples leave percentiles blank.
- `compare_samples_total`, `compare_legacy_bytes_total` and `compare_snapshot_bytes_total` are cumulative per raid. Use the last populated comparison in the assault, never the sum of rows. The estimated steady-state saving is one minus the snapshot bytes divided by legacy bytes. A single background worker compares scans around offsets 8 and 24 of a 32-frame window with a local legacy delta baseline. The old payload is never uploaded. This excludes baseline refresh cost, media and retries.

To run cross-language tests, set VA_WIRE_DIR to an absolute temporary directory, run `dotnet run --project Tests` at the root, then `go test -count=1 ./...` from Relay with the same variable. The local guest simulation supports `--snapshots Tests/bin/Debug/net10.0/RaidChecks.dll` after its viewer and slot counts. This option uses the C# encoder for the game scans. Host timings from the test harness include process communication.

## Relay processing and memory in v15

The relay reads common permission data once per shared row. It builds each authorised view and records field boundaries before locking the room. WebSocket updates compare those fields to the previous view on the same connection and always include shots on changed views. Pawn or raid changes, format changes and periodic refreshes send a full view. Duplicate samples still use the existing same-view response.

Parallel media uploads decompress and apply terrain changes against immutable pixels outside the room lock. Before publishing, the relay checks the session, retained revision, dimensions, parent buffer and cache budget again. A missing or replaced parent requires a full retry. Inline legacy uploads and dependencies within a batch may still decode under the lock.

For accepted shared snapshots and marked fallback frames, the CSV includes `state_process_p95_ms` and average and p95 milliseconds for five consecutive stages.

- `state_inflate` measures decompression after reading the request body.
- `state_decode` covers the shared header, record tables and terrain plane, or the outer legacy frame.
- `state_rebuild` covers private views, permissions and validation.
- `state_lock_wait` measures waiting to enter the lobby.
- `state_room` covers the lobby tick and game exchange up to acceptance. It excludes response encoding and network delivery.

Stage averages should add up to the overall average within rounding. Percentiles describe each stage separately and cannot be added. Missing samples are blank. As with relay CPU and heap, the following readings cover the entire process. Do not sum them across lobbies.

- `relay_alloc_bytes_s` and `relay_alloc_objects_s` are allocation rates over the interval.
- `relay_gc_cycles` counts completed collections. `relay_gc_pause_ms` totals stop-the-world time over the interval. `relay_gc_cpu_pct` estimates active GC CPU as a percentage of one core, excluding idle marking. The runtime updates the CPU estimate at collection boundaries.
- `relay_next_gc_bytes` is the current target heap size for the next collection.

With the C# fixtures above, run `go test -run '^$' -bench '^BenchmarkSnapshotDelivery$' -benchmem .` from Relay. The viewer benchmark alternates full and unchanged-field updates for 25 viewers. It excludes network, compression, media and browser time.

## Terrain v4 and v17 diagnostics

The updated mod opts into caching complete static sections for the current sight area and a bounded approach corridor. Clients still paint only cells in the current sight mask. An inspecting client can read cached scenery outside sight. Live contacts, orders and world coordinates of forecasts are excluded from terrain messages. Cache entries expire with the assignment. Host capture fixes plant sway on private material copies without changing player preferences or game-owned materials.

The v3 gameplay socket remains the negotiation channel. A capable client sends terrainV4 and opens a second same-origin /ws connection with terrain=4 and subprotocol va.terrain.v4 once assigned. The first message binds the same lobby, key, raid and pawn. A v4 failure leaves gameplay connected. Use the v3=1 viewer query parameter or the -v3 load tester option for comparisons. If either endpoint lacks v4 support, normal v3 negotiation continues.

The binary envelope is a little-endian uint32 sequence and uint32 image ID. A positive ID carries an ordinary compressed sprite. Zero introduces terrain kind 6, followed by a uint32 revision, uint8 slot and uint32 parent. A zero parent sends the existing 289 planar records in one raw DEFLATE stream. Decode the planes to cell-major RGBA records before storing. A positive parent sends raw DEFLATE of XOR against those decoded records, with zero index bytes. Only apply it to the installed parent in that slot. A receipt carries seq and ok. Install before acknowledging. A negative terrain receipt requests a checkpoint. Sequence gaps, repeat failures or receipt stalls close the bulk connection. There are 48 slots per seat, one in-flight revision per location, and up to five shared compressed patch variants per current revision. Additional baselines can use a one-off patch. Once older pixels rotate out of the relay, a raid-scoped journal can combine up to 64 linked sparse edits into one exact update. It keeps up to 1,024 edits with a 12 MiB total change-data budget. It falls back to a full image for missing links and oversized changes. It picks the smaller encoded body, subject to a 192 KiB cache limit per patch.

The initial plan covers published visible sections and fills to 16 with nearby ranked sections when available, seeking at least three ahead even with a wide sight area. Combat continuously refreshes up to five forward locations. The normal five-second planning period can extend up to eight more seconds for immediate raids, subject to the timeout and manual host controls. Prepared raids continue normally. The planner never depends on viewer zoom.

CSV v16 adds v4_sessions, v4_full and v4_patches with byte counters, v4_installed, v4_repairs, v4_coalesced, v4_expired and v4_ack_max_ms. v4_ahead and v4_ahead_bytes are subsets of full and patch transfers. v4_rebases and v4_rebase_bytes are full sends with an older installed image. v4_stable_draws_total counts host mesh draws with the static material path. Confirm it rises on vegetation maps. Legacy client_cache_bytes counts only v3 forecasts. Use terrain_bytes for all versions. The measurement script supports both generations.

The graphics socket reduces queued data during startup or slow receipts. Nine seconds without receipt progress closes a pending transfer. The client retries the graphics connection twice with a fresh slot inventory, keeping current map pixels while it reconnects. A third failure switches to v3 for that assignment. The browser keeps up to 256 recent immutable sprite canvases per assignment. Only current authorised contacts can use them. The load tester models the same cache by image ID.

Clients that advertise viewDelta and viewPatch can receive an exact UTF-8 viewSeed followed by base64 viewPatch messages on the ordered gameplay socket. Each patch copies byte ranges from the previous authorised scan or inserts literal bytes. A new seed is required for a change of pawn, raid, or socket, and periodically after 63 updates. Unchanged scans reuse sameView. Small or oversized scans can travel as ordinary JSON. A malformed patch resets the connection. Older clients retain the previous field-level protocol.

CSV v17 adds the following interval counters. Previous exports leave these fields blank.
- v4_chain_patches and v4_chain_bytes measure patches built using retained edits. v4_extra_patches counts direct one-off patches beyond the shared variants.
- v4_missing_base and v4_dense_full split full replacements between unavailable baselines and patches exceeding the size or cache limit. Their sum should equal v4_rebases.
- v4_retries counts successful graphics retry connections, a subset of v4_sessions. v4_fallbacks counts assigned viewers switching to legacy delivery. sprite_cache_hits counts sprite revisions supplied by the local cache on entering the manifest.
- view_copy_frames counts scan patches and exact reuses. view_raw_bytes_saved is the estimated reduction relative to full raw scans before socket compression. view_seeds counts independent seeds. Compare actual downstream state using viewer_download_bytes minus picture_bytes and sound_bytes.

Local checks include Tests/TerrainV4.cjs against the development relay and the --terrain-pack switch on Tests/LoadTest.cjs with the guest relay. The latter exercises 16 initial sections per viewer. See Benchmarks/TerrainReview.md for the pre-v4 investigation.

### Optional host capture check

Leave VA_TERRAIN_PROBE unset for timing and load tests. For a separate local graphics check, launch RimWorld with VA_TERRAIN_PROBE=1 and use a vegetated raid. The mod samples the first terrain section whose neighbourhood uses a wind material every three seconds. These extra camera readbacks affect frame time. Only short hashes and diagnostic fields appear in the local player log. No diagnostic images leave the game.

Compare several paused samples, advance without a local edit, then remove a tree or damage a nearby wall. The live hash uses ordinary materials. The six stable hashes show cumulative draws through terrain, scatter, edges, snow, printed things and building damage. The last hash covers the full stable composite. Look for varying live hashes with an identical final stable hash during idle time and a new stable hash after a real edit. Dirty bits 0 through 5 denote things, buildings, damage, terrain, snow and fog. A trigger can cover a neighbouring section. Take a fresh baseline after loading another map.

## Snapshot diagnostics in CSV v18

For a single raid, compare the approach and combat periods separately. Sum counters within each period before dividing. Use `snapshot_bytes / snapshot_frames` for the actual mean upload body size. Headers, rejected requests, old sequences and separate graphics or sound uploads are excluded. The v18 columns are appended to the existing export. Earlier rows have blank values in these columns.

Every accepted VAS1 frame contributes to `snapshot_raw_bytes`, the four `snapshot_*_rows` shared table counts and `snapshot_trail_points` in shared shot rows. Each shared row is one distinct representation in the frame. A single enemy or shot may have multiple representations due to visibility.

The mod samples at most one packed frame per second on the upload worker, including during planning. It sends only a version and numbers in `X-VA-Detail` with that frame. The relay accepts a breakdown only if its raw sizes add up to the decoded length. An invalid sample increments `snapshot_detail_invalid` and leaves gameplay unaffected. Older mods still work. Check `snapshot_detail_samples` before using any of the following interval totals.

- `snapshot_sample_views`, `snapshot_sample_raw_bytes` and `snapshot_sample_wire_bytes` count the views, original body bytes and actual uploaded body bytes for the sampled subset. Compare sample and overall mean body sizes to detect sampling bias.
- Each `snap_*_raw_bytes` field counts exact bytes within the sampled VAS1 bodies. Each `snap_*_gzip_bytes` field measures a group compressed on its own at the host's fastest gzip setting. Rank these by size per sample. They have separate compression dictionaries and framing, so adding them will give a different result from the actual upload.
- `plane` covers shared cell and landscape codes, `masks` covers the observer IDs and visibility masks, and `literal` covers unshared cell or landscape strings. Image and sound data travel separately.
- `contacts`, `pictures`, `shots` and `objects` cover the four shared tables. Their singular `*_refs` groups cover per-view index lists, including observer-relative target cells for objects.
- `effects` covers gas and fire. `pickups`, `abilities` (including casting), `sounds` and `combat` (turrets, bubbles and blasts) cover the other private lists. `manifest` covers retained graphics, sound IDs and forecasts. `other` covers framing, keys, the remaining pawn details and metadata.
- `snap_gas_cells` and `snap_fire_cells` count observations, including overlapping views. A cell with both contributes to each. `snap_unique_effect_cells` counts distinct affected coordinates per sample across viewers. `snap_pickups`, `snap_ability_targets`, `snap_sounds`, `snap_shot_refs` and `snap_trail_refs` also include repeated observations.
- `snap_probe_us / snapshot_detail_samples` gives the mean cost of the breakdown in microseconds on the network worker. Host encode timings include that work.

Allow two concurrent WebSockets for each assigned v4 viewer when sizing a proxy's per-address limit for local load testing, plus spare connections for the host, browser and reconnects. Check `v4_sessions`, `v4_retries` and `v4_fallbacks` alongside the proxy's /ws status codes.

## Combat snapshots and CSV v19

The relay advertises `X-VA-Combat: 1` alongside snapshot support. The mod first negotiates with an ordinary request. It can send VAS1 to older servers and falls back to VAS1 for inconsistent observations, unsupported ranges or a rejected VAS2 packet. The terrain and sprite paths are unchanged.

VAS2 keeps the VAS1 header, terrain plane and reference lists. Between the plane and lists are two little-endian uint32 lengths and the following blocks.

- The effect block starts with an acknowledged uint64 sequence (zero for a fresh grid) and a uint32 change count. Each sorted record contains x and z as two uint16 values, the four gas densities in a uint32 and fire size in a uint16. Zero gas and zero fire remove a cell. Each non-null view has a byte for null, empty or populated effects (0, 1 or 2). Only mode 2 has an additional bit per local scan cell, low bit first. The relay also checks visibility before projecting these cells.
- The trajectory block has a uint32 count of shared positions followed by float32 x and z and int64 time for each. Each shot row has a byte count (255 means null) and a path of uint16 indices with the high bit marking a segment start, plus signed int16 millisecond corrections. Source, incoming status and visible segments remain private to the observer's row.

The mod only uses accepted grids, prefers a fresh grid when the change list is as large, and refreshes within 64 sequence numbers. Each lobby retains up to 12 immutable grids scoped to the current game and raid. A missing grid returns HTTP 412. The next capture can send a fresh grid. Late replies and rejected snapshots never replace a newer baseline.

Gameplay WebSockets supporting view patches can request `effectDelta`. An `effectData` block carries a seed (0) or a change list (1), then sorted uint16 local cell, uint32 gas and uint16 fire triples as base64. Zero values clear the cell. Reconnects, assignment changes and periodic refreshes force fresh state. HTTP, previews and older clients receive conventional effect objects. No shared world grid or other observer's trajectory is sent to a browser.

The new CSV columns are interval totals. Check `combat_frames` against `snapshot_frames` to confirm negotiation. Divide `grid_observations` by `grid_cells` for overlap, and compare `grid_changes` with `grid_cells` to see how much changed (including deletions and full seeds). `grid_deltas` counts differential frames and `grid_resyncs` counts missing bases. Compare `trajectory_points` with `snapshot_trail_points` for shared path reuse. `grid_raw_bytes` and `trajectory_raw_bytes` measure binary blocks before gzip. `viewer_effect_seeds`, `viewer_effect_deltas` and `viewer_effect_raw_bytes` measure the private stream before base64 and socket compression. V18 sample categories still include the entire snapshot, with binary blocks counted in effects and shots.

Generate the C# fixtures with VA_WIRE_DIR as above, then use `go test -run TestCombat -bench BenchmarkCombatDecode .` from Relay. Run Tests/Effects.cjs with the path to RaidChecks.dll against the dev relay. For the guest load test, add --combat to --snapshots and --terrain-pack.
 .` in a POSIX shell. The test uses an isolated HTTPS relay and simulated Twitch accounts.

Pairing again rotates the host grant. Host sessions expire after 12 hours. Active Twitch sessions revalidate after 55 minutes. Without revalidation, the session expires after an hour. Provider outages temporarily suspend access. The relay retires abandoned rooms after 30 minutes and permits eight rooms with up to 150 participants each. Hosted rooms share a 128 MiB budget for retained decoded images, retired section bases and audio. Reserve additional memory for compressed caches, request bodies, live snapshots and runtime overhead. This is separate from the host's controller limit.

Go advertises gzip and separate media support in game responses. The mod then sends compressed state updates up to 12 MiB decoded and up to three concurrent uploads to /media (2 MiB maximum each). Configure the HTTPS proxy to preserve the game headers and permit these sizes. Above 11 MiB the mod reduces detail and can omit scans until state fits again. Duplicate viewer polls reuse their last scan. The C# server uses the original inline protocol.

Before public use, measure upload, latency and memory over a sustained raid. Keep the normal cap at 10 controllers during initial testing.

## Performance diagnostics

The Go relay writes one CSV per active lobby per UTC day in VA_DATA_DIR/diagnostics. The host console offers today's download. Files cover the last 30 UTC dates. Samples cover five seconds of activity, skipping empty intervals. Counts and byte totals cover the interval. Divide by seconds for rates. Media upload bytes are included in game upload bytes. Picture and sound bytes are included in viewer download bytes. These count HTTP payloads and outbound WebSocket frames after compression, excluding TCP and TLS overhead. Compare picture_bytes with picture_raw_bytes for lossless gzip savings.

Ping columns summarize connected browsers' latest smoothed round trips at sample time. Acknowledgement p95 covers the last minute. Game preparation time and tick rate are the latest sample. CPU percentage uses one logical core as 100% on Linux. Heap and CPU are process-wide. No player names, account IDs, tokens, coordinates, graphics or sounds are written to these CSVs. Logs are aggregate, not a record of individual commands.

The Go server advertises X-VA-Pipeline. While controlling pawns, the mod permits up to five concurrent updates at a target spacing of 75 ms. Sequence numbers fence late frames and responses. The C# relay continues to use sequential exchanges. A game restart is required after installing the mod DLL.

## Staging cache and terrain revisions

The Go relay negotiates cache support with the mod. While a ready check is open, the mod predicts nearby terrain sections, likely approach sections and raider portraits, facings and equipment. During planning it focuses on assigned pawns. Visible work takes precedence. Speculative work stops during assault. Speculative uploads use at most two of three slots. The background pacing target is 6 Mbit/s during ready checks and 2 Mbit/s after assignment, averaged over encoded payloads. Visible graphics and sound take priority and can exceed these rates. Predictions never add entries to a viewer's manifest.

The mod compares dirty terrain sections against the previous RGBA image. Identical images keep their revision. It sends a compressed XOR patch only when smaller than the compressed replacement. An unavailable base triggers a full retry. The browser can confirm an unchanged visible cell from one of the four most recent parent revisions with a two-byte marker instead of receiving its pixels again. The relay checks current sight before either response.

Host diagnostics show current raid totals. New daily CSVs use a -v16 suffix. The download also includes earlier v6–v15 rows for the day with later columns left blank. Counters are per sample except fields ending in _total. cache_hits counts served picture requests with data, cache_misses counts picture 404s including stale requests, cache_images and cache_bytes are current decoded image totals. preload_images and preload_bytes count speculative uploads and their compressed bytes. preload_used counts each prefetched revision once when first served. Compare sums across the whole raid. delta_updates, delta_bytes, delta_saved_bytes and delta_fallbacks measure terrain patches before JSON encoding and full retry requests. reused_cells counts unchanged visible cells whose pixels the browser already had.

ws_frames counts pushed and solicited stream responses across viewers. terrain_bytes and sprite_bytes split picture_bytes by payload. Legacy HTTP terrain uses a reversible green-channel and adjacent-pixel predictor only when it improves gzip. The browser parks cells outside sight for up to 64 sections and displays them only once visible and confirmed. The mod checks visible portrait pixels before changing revision and briefly retains recent contact images.

Graphics _total fields are cumulative per game component. Compare successive rows within a session. Map flags count events that removed at least one ready section. One event may contain multiple flags and affect several sections across a seam. Facing invalidations count individual cached directions. Unchanged counts measure identical recaptures, and updated counts include first captures. A dropped hidden section may never be recaptured. The previous v2 CSV files remain on disk until normal expiry.

## Viewer graphics preloading

A fresh viewer WebSocket negotiates va.pack.v2 with va.pack.v1 fallback and opts in when RimWorld graphics are enabled. Each binary message begins with two little-endian uint32 values (delivery sequence and picture revision), followed by sprite RGBA or up to 48 visible cell records, compressed as a raw DEFLATE stream in v2. The browser acknowledges every fourth packet. The relay limits outstanding packets to sixteen during staging and ten during assault and gives state and commands priority. Only first delivery uses this path. Revision changes to known terrain use HTTP with the existing delta checks. On reconnect HTTP uses the browser's existing cache. After 850 ms without delivery, missing pictures can recover over HTTP. During active delivery this grace period can extend to 2.5 seconds.

pack_frames and pack_bytes count binary deliveries and are included in pictures and picture_bytes. ws_frames continues to count state messages. Every polling heartbeat with native graphics can contribute one coverage sample. Sum blank_cells and divide by summed visible_cells for the fraction awaiting graphics across samples. unpublished_cells is the subset without a section in the current game manifest. Cells with a previous image still displayed during a revision count as covered. Run Tests/GraphicsPack.cjs with a fresh local development relay on port 47986 for the delayed acknowledgement and lost image test.

## Concurrent media

The X-VA-Parallel response header enables overlapping media and game updates. Preserve X-VA-Sequence on both routes. An early /media request waits up to 650 ms for its frame or a newer one without using a game slot. Current game, raid and retained revisions are checked before acknowledging. The mod retries a missing delta base or expired wait once with full pixels. Older Go relays retain the single-batch handshake. The mod keeps Unity readback on the game thread with one terrain section and two pawn images per scan. Compression and network I/O run separately. Outstanding revisions and their delta bases stay pinned until individual batches complete. On failure, only affected pictures and audio are retried, and the mod limits uploads to one for three seconds.

The host shows current media batches in flight. CSV media_peak records the highest batch count reported during the interval, including compression and pending replies. media_failures_total counts failed batches since game component creation after retries. Compare staging coverage, upload rates, command acknowledgements and failure totals across raids.

## Shared graphics compression

The v2 WebSocket and HTTP clients (X-VA-Filter set to 2) support raw DEFLATE via DecompressionStream. The server can still return an uncompressed HTTP body without a filter header. Older clients keep their original formats. State, sound and game uploads are unchanged.

The relay verifies the session, active pawn, revision and visibility before encoding. It groups visible records by section index divided by 12 and never pads groups with unseen cells. Each group can use plain RGBA or separated green, red-minus-green, blue-minus-green and alpha differences. The smaller compressed version wins. Bit 14 marks a transformed cell and bit 15 still marks reuse. Byte-aligned DEFLATE fragments form one stream for the browser.

The relay keys a per-raid cache by payload type and SHA-256 of the exact authorized records, including indices and reuse markers. Identical groups and sprites share compression work across simultaneous requests. The cache retains up to 8 MiB of compressed bytes or 4096 entries and clears at raid end. No compressed graphics persist to disk.

CSV compression_hits counts reused blocks, including concurrent requests and repeat requests from the same viewer. compression_misses counts newly encoded blocks. predictor_saved_bytes compares selected fragments with plain RGBA compressed using the same grouping and settings. Use terrain_bytes and picture_raw_bytes to compare actual traffic across runs, allowing for differences in visibility and map changes.

## Independent raid snapshots and v14 diagnostics

The Go relay advertises `X-VA-Snapshot: 1` on game replies. When a frame has scans, the mod can send a gzipped VAS1 body to the existing authenticated game endpoint. No changes to ports, DNS or viewer URLs are required. Idle exchanges and incompatible scans retain the JSON path. A protocol rejection (400, 413, 415 or 422) disables packed frames for that game component. The next scan falls back to JSON. The original JSON delta headers never apply to a VAS1 body.

Each snapshot includes full metadata, shared tables of contacts, picture descriptors, shots and targets, and a terrain plane of observed cell and landscape codes. Binary lists retain each pawn's authorised record order. Action flags, hidden sources and clipped trails are part of the table key. Target cells are observer-relative. Each view supplies a separate visibility mask, or literal terrain when the observations conflict or only a pod preview is available. The relay expands the individual views before room processing. Browsers never receive the shared tables or plane. The separate media, command and acknowledgement connections keep their own delivery rules.

During unpaused assault the mod defers scan capture while a body is being written, and temporarily narrows the five-request window after a late response or an RTT spike. It captures fresh state when capacity returns, with a 150 ms escape from the extra throttle when the normal window allows. The mod does not cancel a prepared frame, media manifest or report.

Use a single raid when analysing the CSV. New fields have the following meanings.

- `state_upload_bytes` subtracts recorded media from total game bytes. `snapshot_frames` and `snapshot_bytes` count accepted packed frames. `snapshot_fallbacks` counts accepted JSON scans flagged by the updated mod. `snapshot_rejected` counts rejected snapshot decodes and `state_stale_bytes` counts uploads discarded by the sequence check.
- `snapshot_refs` and `snapshot_records` count list entries and shared table rows. `snapshot_mask_views` and `snapshot_literal_views` separate mask and literal scans. `snapshot_visible_cells` counts mask bits and `snapshot_unique_cells` counts occupied plane positions, including any filled before switching a conflicting view to literal data.
- `state_encode_avg_ms` includes compression on a host worker. `state_process_avg_ms` covers decompression through relay room processing, including lock waits. `state_skipped_total` estimates missed 75 ms slots from late unpaused capture starts for the game component, including game-thread delays.
- The `state_age` and `viewer_age` sample counts and p50/p95 values estimate time since capture at relay acceptance and viewer reporting. The mod uses a recent low-RTT midpoint to align monotonic clocks. Viewer reports add half the viewer RTT and elapsed time since receipt. These estimates are sensitive to asymmetric links and exclude actual screen presentation. Missing samples leave percentiles blank.
- `compare_samples_total`, `compare_legacy_bytes_total` and `compare_snapshot_bytes_total` are cumulative per raid. Use the last populated comparison in the assault, never the sum of rows. The estimated steady-state saving is one minus the snapshot bytes divided by legacy bytes. A single background worker compares scans around offsets 8 and 24 of a 32-frame window with a local legacy delta baseline. The old payload is never uploaded. This excludes baseline refresh cost, media and retries.

To run cross-language tests, set VA_WIRE_DIR to an absolute temporary directory, run `dotnet run --project Tests` at the root, then `go test -count=1 ./...` from Relay with the same variable. The local guest simulation supports `--snapshots Tests/bin/Debug/net10.0/RaidChecks.dll` after its viewer and slot counts. This option uses the C# encoder for the game scans. Host timings from the test harness include process communication.

## Relay processing and memory in v15

The relay reads common permission data once per shared row. It builds each authorised view and records field boundaries before locking the room. WebSocket updates compare those fields to the previous view on the same connection and always include shots on changed views. Pawn or raid changes, format changes and periodic refreshes send a full view. Duplicate samples still use the existing same-view response.

Parallel media uploads decompress and apply terrain changes against immutable pixels outside the room lock. Before publishing, the relay checks the session, retained revision, dimensions, parent buffer and cache budget again. A missing or replaced parent requires a full retry. Inline legacy uploads and dependencies within a batch may still decode under the lock.

For accepted shared snapshots and marked fallback frames, the CSV includes `state_process_p95_ms` and average and p95 milliseconds for five consecutive stages.

- `state_inflate` measures decompression after reading the request body.
- `state_decode` covers the shared header, record tables and terrain plane, or the outer legacy frame.
- `state_rebuild` covers private views, permissions and validation.
- `state_lock_wait` measures waiting to enter the lobby.
- `state_room` covers the lobby tick and game exchange up to acceptance. It excludes response encoding and network delivery.

Stage averages should add up to the overall average within rounding. Percentiles describe each stage separately and cannot be added. Missing samples are blank. As with relay CPU and heap, the following readings cover the entire process. Do not sum them across lobbies.

- `relay_alloc_bytes_s` and `relay_alloc_objects_s` are allocation rates over the interval.
- `relay_gc_cycles` counts completed collections. `relay_gc_pause_ms` totals stop-the-world time over the interval. `relay_gc_cpu_pct` estimates active GC CPU as a percentage of one core, excluding idle marking. The runtime updates the CPU estimate at collection boundaries.
- `relay_next_gc_bytes` is the current target heap size for the next collection.

With the C# fixtures above, run `go test -run '^$' -bench '^BenchmarkSnapshotDelivery$' -benchmem .` from Relay. The viewer benchmark alternates full and unchanged-field updates for 25 viewers. It excludes network, compression, media and browser time.

## Terrain v4 and v17 diagnostics

The updated mod opts into caching complete static sections for the current sight area and a bounded approach corridor. Clients still paint only cells in the current sight mask. An inspecting client can read cached scenery outside sight. Live contacts, orders and world coordinates of forecasts are excluded from terrain messages. Cache entries expire with the assignment. Host capture fixes plant sway on private material copies without changing player preferences or game-owned materials.

The v3 gameplay socket remains the negotiation channel. A capable client sends terrainV4 and opens a second same-origin /ws connection with terrain=4 and subprotocol va.terrain.v4 once assigned. The first message binds the same lobby, key, raid and pawn. A v4 failure leaves gameplay connected. Use the v3=1 viewer query parameter or the -v3 load tester option for comparisons. If either endpoint lacks v4 support, normal v3 negotiation continues.

The binary envelope is a little-endian uint32 sequence and uint32 image ID. A positive ID carries an ordinary compressed sprite. Zero introduces terrain kind 6, followed by a uint32 revision, uint8 slot and uint32 parent. A zero parent sends the existing 289 planar records in one raw DEFLATE stream. Decode the planes to cell-major RGBA records before storing. A positive parent sends raw DEFLATE of XOR against those decoded records, with zero index bytes. Only apply it to the installed parent in that slot. A receipt carries seq and ok. Install before acknowledging. A negative terrain receipt requests a checkpoint. Sequence gaps, repeat failures or receipt stalls close the bulk connection. There are 48 slots per seat, one in-flight revision per location, and up to five shared compressed patch variants per current revision. Additional baselines can use a one-off patch. Once older pixels rotate out of the relay, a raid-scoped journal can combine up to 64 linked sparse edits into one exact update. It keeps up to 1,024 edits with a 12 MiB total change-data budget. It falls back to a full image for missing links and oversized changes. It picks the smaller encoded body, subject to a 192 KiB cache limit per patch.

The initial plan covers published visible sections and fills to 16 with nearby ranked sections when available, seeking at least three ahead even with a wide sight area. Combat continuously refreshes up to five forward locations. The normal five-second planning period can extend up to eight more seconds for immediate raids, subject to the timeout and manual host controls. Prepared raids continue normally. The planner never depends on viewer zoom.

CSV v16 adds v4_sessions, v4_full and v4_patches with byte counters, v4_installed, v4_repairs, v4_coalesced, v4_expired and v4_ack_max_ms. v4_ahead and v4_ahead_bytes are subsets of full and patch transfers. v4_rebases and v4_rebase_bytes are full sends with an older installed image. v4_stable_draws_total counts host mesh draws with the static material path. Confirm it rises on vegetation maps. Legacy client_cache_bytes counts only v3 forecasts. Use terrain_bytes for all versions. The measurement script supports both generations.

The graphics socket reduces queued data during startup or slow receipts. Nine seconds without receipt progress closes a pending transfer. The client retries the graphics connection twice with a fresh slot inventory, keeping current map pixels while it reconnects. A third failure switches to v3 for that assignment. The browser keeps up to 256 recent immutable sprite canvases per assignment. Only current authorised contacts can use them. The load tester models the same cache by image ID.

Clients that advertise viewDelta and viewPatch can receive an exact UTF-8 viewSeed followed by base64 viewPatch messages on the ordered gameplay socket. Each patch copies byte ranges from the previous authorised scan or inserts literal bytes. A new seed is required for a change of pawn, raid, or socket, and periodically after 63 updates. Unchanged scans reuse sameView. Small or oversized scans can travel as ordinary JSON. A malformed patch resets the connection. Older clients retain the previous field-level protocol.

CSV v17 adds the following interval counters. Previous exports leave these fields blank.
- v4_chain_patches and v4_chain_bytes measure patches built using retained edits. v4_extra_patches counts direct one-off patches beyond the shared variants.
- v4_missing_base and v4_dense_full split full replacements between unavailable baselines and patches exceeding the size or cache limit. Their sum should equal v4_rebases.
- v4_retries counts successful graphics retry connections, a subset of v4_sessions. v4_fallbacks counts assigned viewers switching to legacy delivery. sprite_cache_hits counts sprite revisions supplied by the local cache on entering the manifest.
- view_copy_frames counts scan patches and exact reuses. view_raw_bytes_saved is the estimated reduction relative to full raw scans before socket compression. view_seeds counts independent seeds. Compare actual downstream state using viewer_download_bytes minus picture_bytes and sound_bytes.

Local checks include Tests/TerrainV4.cjs against the development relay and the --terrain-pack switch on Tests/LoadTest.cjs with the guest relay. The latter exercises 16 initial sections per viewer. See Benchmarks/TerrainReview.md for the pre-v4 investigation.

### Optional host capture check

Leave VA_TERRAIN_PROBE unset for timing and load tests. For a separate local graphics check, launch RimWorld with VA_TERRAIN_PROBE=1 and use a vegetated raid. The mod samples the first terrain section whose neighbourhood uses a wind material every three seconds. These extra camera readbacks affect frame time. Only short hashes and diagnostic fields appear in the local player log. No diagnostic images leave the game.

Compare several paused samples, advance without a local edit, then remove a tree or damage a nearby wall. The live hash uses ordinary materials. The six stable hashes show cumulative draws through terrain, scatter, edges, snow, printed things and building damage. The last hash covers the full stable composite. Look for varying live hashes with an identical final stable hash during idle time and a new stable hash after a real edit. Dirty bits 0 through 5 denote things, buildings, damage, terrain, snow and fog. A trigger can cover a neighbouring section. Take a fresh baseline after loading another map.

## Snapshot diagnostics in CSV v18

For a single raid, compare the approach and combat periods separately. Sum counters within each period before dividing. Use `snapshot_bytes / snapshot_frames` for the actual mean upload body size. Headers, rejected requests, old sequences and separate graphics or sound uploads are excluded. The v18 columns are appended to the existing export. Earlier rows have blank values in these columns.

Every accepted VAS1 frame contributes to `snapshot_raw_bytes`, the four `snapshot_*_rows` shared table counts and `snapshot_trail_points` in shared shot rows. Each shared row is one distinct representation in the frame. A single enemy or shot may have multiple representations due to visibility.

The mod samples at most one packed frame per second on the upload worker, including during planning. It sends only a version and numbers in `X-VA-Detail` with that frame. The relay accepts a breakdown only if its raw sizes add up to the decoded length. An invalid sample increments `snapshot_detail_invalid` and leaves gameplay unaffected. Older mods still work. Check `snapshot_detail_samples` before using any of the following interval totals.

- `snapshot_sample_views`, `snapshot_sample_raw_bytes` and `snapshot_sample_wire_bytes` count the views, original body bytes and actual uploaded body bytes for the sampled subset. Compare sample and overall mean body sizes to detect sampling bias.
- Each `snap_*_raw_bytes` field counts exact bytes within the sampled VAS1 bodies. Each `snap_*_gzip_bytes` field measures a group compressed on its own at the host's fastest gzip setting. Rank these by size per sample. They have separate compression dictionaries and framing, so adding them will give a different result from the actual upload.
- `plane` covers shared cell and landscape codes, `masks` covers the observer IDs and visibility masks, and `literal` covers unshared cell or landscape strings. Image and sound data travel separately.
- `contacts`, `pictures`, `shots` and `objects` cover the four shared tables. Their singular `*_refs` groups cover per-view index lists, including observer-relative target cells for objects.
- `effects` covers gas and fire. `pickups`, `abilities` (including casting), `sounds` and `combat` (turrets, bubbles and blasts) cover the other private lists. `manifest` covers retained graphics, sound IDs and forecasts. `other` covers framing, keys, the remaining pawn details and metadata.
- `snap_gas_cells` and `snap_fire_cells` count observations, including overlapping views. A cell with both contributes to each. `snap_unique_effect_cells` counts distinct affected coordinates per sample across viewers. `snap_pickups`, `snap_ability_targets`, `snap_sounds`, `snap_shot_refs` and `snap_trail_refs` also include repeated observations.
- `snap_probe_us / snapshot_detail_samples` gives the mean cost of the breakdown in microseconds on the network worker. Host encode timings include that work.

Allow two concurrent WebSockets for each assigned v4 viewer when sizing a proxy's per-address limit for local load testing, plus spare connections for the host, browser and reconnects. Check `v4_sessions`, `v4_retries` and `v4_fallbacks` alongside the proxy's /ws status codes.

## Combat snapshots and CSV v19

The relay advertises `X-VA-Combat: 1` alongside snapshot support. The mod first negotiates with an ordinary request. It can send VAS1 to older servers and falls back to VAS1 for inconsistent observations, unsupported ranges or a rejected VAS2 packet. The terrain and sprite paths are unchanged.

VAS2 keeps the VAS1 header, terrain plane and reference lists. Between the plane and lists are two little-endian uint32 lengths and the following blocks.

- The effect block starts with an acknowledged uint64 sequence (zero for a fresh grid) and a uint32 change count. Each sorted record contains x and z as two uint16 values, the four gas densities in a uint32 and fire size in a uint16. Zero gas and zero fire remove a cell. Each non-null view has a byte for null, empty or populated effects (0, 1 or 2). Only mode 2 has an additional bit per local scan cell, low bit first. The relay also checks visibility before projecting these cells.
- The trajectory block has a uint32 count of shared positions followed by float32 x and z and int64 time for each. Each shot row has a byte count (255 means null) and a path of uint16 indices with the high bit marking a segment start, plus signed int16 millisecond corrections. Source, incoming status and visible segments remain private to the observer's row.

The mod only uses accepted grids, prefers a fresh grid when the change list is as large, and refreshes within 64 sequence numbers. Each lobby retains up to 12 immutable grids scoped to the current game and raid. A missing grid returns HTTP 412. The next capture can send a fresh grid. Late replies and rejected snapshots never replace a newer baseline.

Gameplay WebSockets supporting view patches can request `effectDelta`. An `effectData` block carries a seed (0) or a change list (1), then sorted uint16 local cell, uint32 gas and uint16 fire triples as base64. Zero values clear the cell. Reconnects, assignment changes and periodic refreshes force fresh state. HTTP, previews and older clients receive conventional effect objects. No shared world grid or other observer's trajectory is sent to a browser.

The new CSV columns are interval totals. Check `combat_frames` against `snapshot_frames` to confirm negotiation. Divide `grid_observations` by `grid_cells` for overlap, and compare `grid_changes` with `grid_cells` to see how much changed (including deletions and full seeds). `grid_deltas` counts differential frames and `grid_resyncs` counts missing bases. Compare `trajectory_points` with `snapshot_trail_points` for shared path reuse. `grid_raw_bytes` and `trajectory_raw_bytes` measure binary blocks before gzip. `viewer_effect_seeds`, `viewer_effect_deltas` and `viewer_effect_raw_bytes` measure the private stream before base64 and socket compression. V18 sample categories still include the entire snapshot, with binary blocks counted in effects and shots.

Generate the C# fixtures with VA_WIRE_DIR as above, then use `go test -run TestCombat -bench BenchmarkCombatDecode .` from Relay. Run Tests/Effects.cjs with the path to RaidChecks.dll against the dev relay. For the guest load test, add --combat to --snapshots and --terrain-pack.

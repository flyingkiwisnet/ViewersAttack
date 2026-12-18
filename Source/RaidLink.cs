using System.Net.Http;
using System.Net.Http.Json;
using System.Diagnostics;
using RimWorld;
using Verse;
using Verse.AI.Group;

namespace ViewersAttack;

public sealed partial class RaidLink(Game game) : GameComponent
{
    private static readonly HttpClient Client = new(new HttpClientHandler { UseProxy = false, AllowAutoRedirect = false, UseCookies = false })
        { Timeout = TimeSpan.FromSeconds(1.5), MaxResponseContentBufferSize = 1 << 20 };
    // A worker keeps this object for its entire lifetime, including retries. A
    // server change cannot retarget queued frames or import the old relay's state.
    private sealed class Transport(string origin, string secret)
    {
        internal readonly RelayEndpoint Endpoint = new(origin, secret);
        internal readonly CancellationTokenSource Stop = new();
        internal readonly SnapshotFlow Snapshots = new();
        internal readonly TransferMonitor Traffic = new();
        internal int LostLink, Refreshing;
        internal long BackgroundAfter;
        internal FrameBase Baseline;
        internal volatile bool Pipeline, BinaryMedia, StateDelta, SupportsCompression, SeparateMedia, ParallelMedia;
    }

    private Transport transport = new(Integration.ActiveRelay, Integration.LobbySecret);
    private string Relay => transport.Endpoint.Origin;
    private bool Local => transport.Endpoint.Local;
    private bool linked = Integration.ActiveRelay == RelayIdentity.Loopback;
    private bool shouldCheck = true;
    private Task<(int Code,string Link)> check;
    private long checkAfter, checkUntil;
    private string match;
    private Task<(string Ticket,bool Setup)> pairing;
    private static string LobbyHint(string origin) => origin switch
    {
        null => "Choose a relay server in mod settings.",
        RelayIdentity.Loopback => "Start the local relay first.",
        _ => "Open your lobby to sign in with Twitch."
    };
    public string LobbyStatus { get; private set; } = LobbyHint(Integration.ActiveRelay);

    private bool copyHostLink;
    public void OpenLobby(bool copy = false)
    {
        if (Relay == null)
        {
            Messages.Message(LobbyStatus, MessageTypeDefOf.RejectInput, historical: false);
            return;
        }
        if (pairing != null || disconnecting != null) return;
        copyHostLink = copy;
        LobbyStatus = copy ? "Creating private host link…" : "Opening lobby…";
        pairing = Pair();
    }

    private async Task<(string Ticket,bool Setup)> Pair()
    {
        using var request = transport.Endpoint.Request("/pair");
        request.Headers.Add("X-VA-Setup","1");
        using var response = await Client.SendAsync(request, transport.Stop.Token).ConfigureAwait(false);
        response.EnsureSuccessStatusCode();
        return (await response.Content.ReadAsStringAsync().ConfigureAwait(false),
            response.Headers.Contains("X-VA-Setup"));
    }

    // A hosted game checks the link without sending a colony frame. Only
    // poll while the streamer is actively pairing, never on the game thread.
    private async Task<(int Code,string Link)> CheckAccess()
    {
        using var request = transport.Endpoint.Request("/pair");
        request.Headers.Add("X-VA-Probe","1");
        using var response = await Client.SendAsync(request, transport.Stop.Token).ConfigureAwait(false);
        string id = response.Headers.TryGetValues("X-VA-Link",out var values) ? values.FirstOrDefault() : null;
        return ((int)response.StatusCode, Guid.TryParseExact(id,"N",out _) ? id : null);
    }

    private bool HasAccess(long now)
    {
        if (Relay == null) return false;
        if (Local) return true;
        if (disconnecting != null)
        {
            PollDisconnect();
            return false;
        }
        if (Interlocked.Exchange(ref transport.LostLink,0)!=0 && linked)
        {
            ClearLink();
            linkID=null;
            shouldCheck=true;
            checkAfter=now+1000;
            LobbyStatus="Open the lobby again to reconnect.";
        }
        if (linked) return true;
        if (check?.IsCompleted==true)
        {
            var (code,id)=check.IsCompletedSuccessfully ? check.Result : (0,(string)null);
            _=check.Exception;
            check=null;
            if (code is 204 or 200)
            {
                linked=true;
                linkID=id;
                checkUntil=0;
                match=null;
                Status="Connecting to the lobby…";
                LobbyStatus="Share only the viewer link from the host console.";
                return true;
            }
            Status=code switch
            {
                202 => match!=null && now<checkUntil ? $"Waiting for Twitch · Match {match}" : "Open the lobby to connect Twitch.",
                403 => "Hosting unavailable. Try again later.",
                _ => "Cannot reach the relay. Check your connection."
            };
            shouldCheck=now<checkUntil || code==0;
            checkAfter=now+(code==0 ? 5000 : 1500);
        }
        if (shouldCheck && now>=checkAfter && check==null) check=CheckAccess();
        if (match!=null && now>=checkUntil)
        {
            match=null;
            LobbyStatus="Setup expired. Open the lobby again.";
        }
        return false;
    }

    private void CheckPairing()
    {
        if (pairing?.IsCompleted != true) return;
        var result = pairing;
        pairing = null;
        try
        {
            var (ticket,setup) = result.GetAwaiter().GetResult();
            if (!Guid.TryParseExact(ticket,"N",out _)) throw new FormatException();
            string url = Relay.Replace("http://127.0.0.1:","http://localhost:") + "/#pair=" + ticket;
            if (!linked)
            {
                shouldCheck=true;
                checkAfter=0;
                checkUntil=clock.ElapsedMilliseconds+310000;
            }
            if (setup)
            {
                match=ticket[..6].ToUpperInvariant();
                if (copyHostLink) UnityEngine.GUIUtility.systemCopyBuffer=url;
                else UnityEngine.Application.OpenURL(url);
                LobbyStatus=(copyHostLink ? "Private link copied. Open within 60s. " : "")+
                    $"Match {match} in your browser to connect Twitch.";
                Messages.Message(LobbyStatus,MessageTypeDefOf.TaskCompletion,historical:false);
                return;
            }
            if (copyHostLink)
            {
                UnityEngine.GUIUtility.systemCopyBuffer = url;
                LobbyStatus = "Private host link copied. Use once within 60 seconds. Do not share.";
                Messages.Message(LobbyStatus, MessageTypeDefOf.TaskCompletion, historical: false);
                return;
            }
            UnityEngine.Application.OpenURL(url);
            LobbyStatus = "Lobby opened. Share only the viewer link from the host page.";
        }
        catch (Exception)
        {
            LobbyStatus = Local ? "Start the local relay and try again." :
                "Could not open your lobby. Check your connection and try again.";
            if (copyHostLink) Messages.Message(LobbyStatus, MessageTypeDefOf.RejectInput, historical: false);
        }
    }

    private readonly Stopwatch clock = Stopwatch.StartNew();
    private readonly Dictionary<int, Orders> controls = new();
    // A transport reset can drop the ACK after the job has started.
    private readonly Dictionary<int, int> processed = new();
    private readonly List<Pawn> roster = new();
    private readonly RaidPictures pictures = new();
    private readonly RaidAudio audio = new();
    internal void Played(Verse.Sound.SampleOneShot sample, UnityEngine.AudioClip clip)
    {
        if (controls.Count != 0) audio.Played(sample, clip, controls.Values);
    }
    internal RaidPictures Pictures => pictures;
    private bool HasRaid => raid.Length != 0;
    private string raid = "";
    private string releaseReason;
    private bool attacking, cacheV2, preload;
    private static string MissionFor(Lord group) => group?.CurLordToil switch
    {
        LordToil_KidnapCover => Mission.Kidnapping,
        LordToil_StealCover => Mission.Looting,
        _ => Mission.Assault
    };
    private long nextSend, sentSequence, appliedSequence, lastSuccess;
    private long sampleTime;
    private int sampleTick;
    private int? ticksPerSecond;
    private readonly List<(long Seq, long Sent, Task<Reply> Task)> pending = new();
    private SnapshotProbe probe = new();
    private static string IdleStatus(string origin) => origin switch
    {
        null => "No relay selected.",
        RelayIdentity.Loopback => "Waiting for the local relay",
        _ => "Checking your lobby connection…"
    };
    public string Status { get; private set; } = IdleStatus(Integration.ActiveRelay);

    public void Launched(Projectile shot)
    {
        if (controls.Count == 0 || !shot.Spawned) return;
        foreach (var viewer in controls.Values) viewer.Launched(shot);
    }

    public void Exploded(Explosion explosion)
    {
        foreach (var viewer in controls.Values) viewer.Exploded(explosion);
    }

    private void Stop()
    {
        Finish();
        pending.Clear();
        Status = IdleStatus(Relay);
    }

    private void ReleaseControls()
    {
        foreach (var order in controls.Values) order.Release();
        controls.Clear();
        pictures.Clear();
        audio.Clear();
    }

    private void Finish(string reason = null)
    {
        if (reason != null)
            Log.Message($"[Viewers Attack!] {reason}");
        StopControl();
        probe = new();
        EndInvitation();
        deployment = null;
        CompleteReport(reason);
        releaseReason = reason;
        ReleaseControls();
        processed.Clear();
        origins.Clear();
        landing = null;
        previewIds.Clear();
        awaitingLandingReply = false;
        roster.Clear();
        raid = "";
        Volatile.Write(ref transport.Baseline, null);
        attacking = false;
        cacheV2 = preload = false;
    }

    private void Apply(Reply reply)
    {
        if (reply.Raid == raid)
        {
            overlayWaiting = reply.Waiting;
            overlayActive = reply.PreviewIds?.Length ?? reply.Leases.Length;
            overlayUpdated = clock.ElapsedMilliseconds;
        }
        if (!HasRaid && reply.Raid == "")
        {
            immediateMin = reply.ImmediateMin;
            queueSeen = clock.ElapsedMilliseconds;
        }
        if (!HasRaid || reply.Raid != raid) return;
        if (landing == null) awaitingLandingReply = false;
        else
        {
            previewIds.Clear();
            if (reply.PreviewIds != null) previewIds.UnionWith(reply.PreviewIds);
        }
        cacheV2 = reply.CacheV2 && transport.SeparateMedia;
        preload = cacheV2 && reply.Preload;
        foreach (var id in controls.Keys.ToArray())
            if (!reply.Leases.Any(l => l.Pawn == id)) { controls[id].Release(); controls.Remove(id); }
        foreach (var lease in reply.Leases)
        {
            var p = roster.FirstOrDefault(p => p.thingIDNumber == lease.Pawn);
            if (p == null) continue;
            if (!controls.TryGetValue(lease.Pawn, out var controller))
                controls[lease.Pawn] = controller = new Orders(p, processed.GetValueOrDefault(lease.Pawn));
            if (!participants.TryGetValue(lease.Pawn, out var entry))
                participants.Add(lease.Pawn, entry = new Participant(p, lease.Viewer));
            controller.Listen(lease.Sound);
            // Staging assignments supply a private scan only. AI keeps its current job.
            if (attacking && !Preparing(p))
            {
                ApplyOrder(lease, p, controller, entry);
            }
        }
        deployment = reply.Deploy;
        deploymentSeen = clock.ElapsedMilliseconds;
        if (inviting) ReadInvitation(reply);
    }

    private Raider Describe(Pawn pawn)
    {
        controls.TryGetValue(pawn.thingIDNumber, out var viewer);
        return new(pawn.thingIDNumber, pawn.LabelShort, pawn.health.summaryHealth.SummaryHealthPercent.ToString("P0"),
            viewer?.Survey(ticksPerSecond, MissionFor(pawn.GetLord())), processed.GetValueOrDefault(pawn.thingIDNumber),
            viewer?.Result ?? "", pawn.GetLord().loadID, Preparing(pawn), MissionFor(pawn.GetLord()));
    }

    public override void GameComponentTick()
    {
        if (landing != null) CheckLanding();
        if (controls.Count == 0) return;
        int tick = Find.TickManager.TicksGame;
        foreach (var control in controls.Values)
        {
            control.SampleShots();
            if (attacking)
            {
                control.MeasureStep(tick);
                control.CheckApproach(tick);
            }
        }
    }

    private void MeasureTickRate(long now)
    {
        bool paused = Find.TickManager.Paused;
        long elapsed = now - sampleTime;
        if (!paused && sampleTime != 0 && elapsed < 1000) return;
        int tick = Find.TickManager.TicksGame;
        ticksPerSecond = paused || sampleTime == 0 || elapsed > 2000 ? null
            : (int)Math.Round(1000d * (tick - sampleTick) / elapsed);
        sampleTime = paused ? 0 : now;
        sampleTick = tick;
    }

    private static readonly System.Text.Json.JsonSerializerOptions Wire = new(System.Text.Json.JsonSerializerDefaults.Web);
    private sealed record Batch(string Raid, List<RaidPictures.Pixels> Pixels, SoundUpload[] Sounds, Task<bool> Done);
    private readonly List<Batch> uploading = new();
    private int uploadFailures;
    private long slowUntil;
    private static readonly HttpClient MediaClient = new(new HttpClientHandler
        { UseProxy = false, AllowAutoRedirect = false, UseCookies = false, MaxConnectionsPerServer = 4 })
        { Timeout = TimeSpan.FromSeconds(4), MaxResponseContentBufferSize = 64 << 10 };

    private void DrainUploads(long now)
    {
        for (int i = uploading.Count - 1; i >= 0; i--)
        {
            var batch = uploading[i];
            if (!batch.Done.IsCompleted) continue;
            uploading.RemoveAt(i);
            if (batch.Raid != raid) continue;
            bool ok = batch.Done.IsCompletedSuccessfully && batch.Done.Result;
            pictures.Complete(batch.Pixels, ok);
            if (!ok)
            {
                audio.Failed(batch.Sounds);
                uploadFailures++;
                slowUntil = now + 3000;
            }
        }
    }
    private static async Task<bool> UploadMedia(Transport link, string sessionId, string raidId, List<RaidPictures.Pixels> pixels, SoundUpload[] sounds, long sequence, bool readyCheck)
    {
        bool full = false;
        bool binary = link.BinaryMedia && pixels.Count > 0;
        byte[] bytes = null;
        for (int attempt = 0; attempt < 3; attempt++)
        {
            long start = Stopwatch.GetTimestamp();
            try
            {
                link.Stop.Token.ThrowIfCancellationRequested();
                if (bytes == null)
                {
                    var uploads = pixels.Select(p => p.Compress(full, attempt==0 ? link.Traffic : null)).ToArray();
                    var payload = new { game = sessionId, raid = raidId, uploads, soundUploads = sounds };
                    bytes = binary ? RaidWire.Media(sessionId, raidId, uploads, sounds)
                        : System.Text.Json.JsonSerializer.SerializeToUtf8Bytes(payload, Wire);
                    if (uploads.Any(u => u.Preload))
                    {
                        // Share a bounded budget across predictive workers, charging only forecast bytes.
                        long rate = readyCheck ? 1600 : 600;
                        int predicted = uploads.Where(u=>u.Preload).Sum(u=>u.Compressed.Length);
                        long before, after;
                        do
                        {
                            before = Interlocked.Read(ref link.BackgroundAfter);
                            after = Math.Max(before, Environment.TickCount64) + (predicted + rate - 1)/rate;
                        } while (Interlocked.CompareExchange(ref link.BackgroundAfter, after, before) != before);
                    }
                }
                using var request = link.Endpoint.Request("/media");
                if (sequence > 0) request.Headers.Add("X-VA-Sequence", sequence.ToString(System.Globalization.CultureInfo.InvariantCulture));
                request.Content = new ByteArrayContent(bytes);
                request.Content.Headers.ContentType = new(binary ? "application/vnd.va.media" : "application/json");
                using var response = await MediaClient.SendAsync(request, link.Stop.Token).ConfigureAwait(false);
                int code = (int)response.StatusCode;
                link.Traffic.Attempt(sequence,attempt,code,start,bytes.Length,pixels.Count,sounds?.Length??0);
                if (response.IsSuccessStatusCode) return true;
                if (attempt==2 || code is not (429 or 425 or 412 or 503)) return false;
                if (code==412)
                {
                    if (full) return false;
                    full=true;
                    bytes=null;
                }
                else
                {
                    // Keep the lane occupied during backoff so a burst cannot spawn extra work.
                    int wait=(code==425?65:180)*(attempt+1)+System.Random.Shared.Next(75);
                    if(response.Headers.RetryAfter?.Delta is TimeSpan delay)
                    {
                        if(delay.TotalMilliseconds>1500) return false;
                        wait=Math.Max(wait,(int)delay.TotalMilliseconds);
                    }
                    await Task.Delay(wait, link.Stop.Token).ConfigureAwait(false);
                }
            }
            catch (Exception ex)
            {
                link.Traffic.Attempt(sequence,attempt,0,start,bytes?.Length??0,pixels.Count,sounds?.Length??0,ex);
                return false;
            }
        }
        return false;
    }
    private static async Task<Reply> Exchange(Transport link, Frame frame, List<RaidPictures.Pixels> pixels, long sequence, TaskCompletionSource<bool> media, bool concurrent, bool readyCheck, long capture, SnapshotFlow.Ticket ticket,
        SnapshotProbe comparison)
    {
        bool refresh = false;
        try
        {
            link.Stop.Token.ThrowIfCancellationRequested();
            var sounds = frame.SoundUploads;
            bool split = media != null;
            if (split) frame = frame with { SoundUploads = null };
            else if (pixels.Count > 0) frame = frame with { Uploads = pixels.Select(p => p.Compress()).ToArray() };
            // An explicit length lets the relay measure the complete upload, including images and sound.
            long encodeStart = Stopwatch.GetTimestamp();
            bool hasView = frame.Raid.Length != 0 && frame.Pawns.Any(p => p.View != null);
            bool pack = link.Snapshots.Enabled && hasView;
            var combat = pack ? comparison.Combat.Start(frame, sequence) : null;
            var bytes = pack ? SharedSnapshot.TryEncode(frame, combat) : null;
            if (bytes == null && combat != null)
            {
                combat = null;
                bytes = SharedSnapshot.TryEncode(frame);
            }
            bool packed = bytes != null;
            bytes ??= System.Text.Json.JsonSerializer.SerializeToUtf8Bytes(frame, Wire);
            // Preserve acknowledgements and control under extreme scan pressure.
            if (link.SupportsCompression && bytes.Length > 11 * 1024 * 1024)
            {
                var lean = frame.Pawns.Select(p => p.View == null ? p : p with
                {
                    View = p.View with { Objects = [], Effects = [], Shots = [],
                        Contacts = p.View.Contacts.Take(100).Select(c => c with { Look = null }).ToArray() }
                }).ToArray();
                bytes = System.Text.Json.JsonSerializer.SerializeToUtf8Bytes(frame with { Pawns = lean }, Wire);
                if (bytes.Length > 11 * 1024 * 1024)
                    bytes = System.Text.Json.JsonSerializer.SerializeToUtf8Bytes(frame with
                    { Pawns = lean.Select(p => p with { View = null }).ToArray() }, Wire);
            }
            FrameBase anchor = Volatile.Read(ref link.Baseline), candidate = null;
            string delta = null;
            if (!packed && link.StateDelta && frame.Raid.Length > 0 && bytes.Length is > 2048 and <= 4194304)
            {
                if (anchor == null || anchor.Raid != frame.Raid || sequence - anchor.Sequence >= 32)
                    refresh = Interlocked.CompareExchange(ref link.Refreshing, 1, 0) == 0;
                if (refresh) candidate = new FrameBase(frame.Raid, sequence, bytes);
                else if (anchor?.Raid == frame.Raid && sequence > anchor.Sequence)
                {
                    var patch = anchor.Diff(bytes);
                    if (patch.Length < bytes.Length * 0.85) { delta = anchor.Id; bytes = patch; }
                }
            }
            string detail = packed ? comparison.Detail.Sample(frame, bytes, Environment.TickCount64) : null;
            var compress = link.SupportsCompression && bytes.Length > 2048;
            if (compress)
            {
                using var buffer = new MemoryStream();
                using (var zip = new System.IO.Compression.GZipStream(buffer, System.IO.Compression.CompressionLevel.Fastest, true))
                    zip.Write(bytes);
                bytes = buffer.ToArray();
            }
            long encodeUs = (long)Stopwatch.GetElapsedTime(encodeStart).TotalMicroseconds;
            using var body = new SnapshotFlow.Body(bytes, ticket);
            if (compress) body.Headers.ContentEncoding.Add("gzip");
            body.Headers.ContentType = new(packed ? "application/vnd.va.snapshot" : "application/json");
            using var request = link.Endpoint.Request("/game");
            request.Headers.Add("X-VA-Sequence", sequence.ToString(System.Globalization.CultureInfo.InvariantCulture));
            if (candidate != null) request.Headers.Add("X-VA-Key", candidate.Id);
            if (delta != null) request.Headers.Add("X-VA-Delta", delta);
            request.Content = body;
            if (hasView) link.Snapshots.Stamp(request, capture, encodeUs, packed);
            if (packed) comparison.Stamp(request);
            if (detail != null) request.Headers.Add("X-VA-Detail", detail);
            long sentAt = Environment.TickCount64;
            var exchange = Client.SendAsync(request, link.Stop.Token);
            if (packed) _ = comparison.Sample(frame, sequence, bytes.Length);
            if (split && concurrent)
            {
                var completion = media;
                _ = Task.Run(async () => completion.TrySetResult(await UploadMedia(link, frame.Game, frame.Raid, pixels, sounds, sequence, readyCheck)));
                media = null;
            }
            using var response = await exchange.ConfigureAwait(false);
            long relayTime = 0;
            if (response.Headers.TryGetValues("X-VA-Now", out var times))
                long.TryParse(times.FirstOrDefault(), out relayTime);
            if (!link.Endpoint.Local && response.StatusCode==System.Net.HttpStatusCode.Forbidden) Interlocked.Exchange(ref link.LostLink,1);
            comparison.Combat.Observe(sequence, response.Headers.Contains("X-VA-Combat"),
                (int)response.StatusCode, combat);
            link.Snapshots.Observe(response.Headers.TryGetValues("X-VA-Snapshot", out var versions) && versions.Contains("1"),
                (int)response.StatusCode, packed && combat == null, sentAt, Environment.TickCount64, relayTime);
            if (!response.IsSuccessStatusCode) link.Traffic.Game(sequence,(int)response.StatusCode);
            if (delta != null && (int)response.StatusCode == 412)
                Interlocked.CompareExchange(ref link.Baseline, null, anchor);
            if (response.IsSuccessStatusCode)
            {
                link.BinaryMedia = response.Headers.Contains("X-VA-Binary");
                link.StateDelta = response.Headers.Contains("X-VA-State");
                if (candidate != null && response.StatusCode == System.Net.HttpStatusCode.OK && link.StateDelta)
                    Interlocked.CompareExchange(ref link.Baseline, candidate, anchor);
                link.Pipeline = response.Headers.Contains("X-VA-Pipeline");
                link.SupportsCompression = response.Headers.Contains("X-VA-Gzip");
                link.SeparateMedia = response.Headers.Contains("X-VA-Media");
                link.ParallelMedia = response.Headers.Contains("X-VA-Parallel");
                var reply = response.StatusCode == System.Net.HttpStatusCode.NoContent ? null :
                    await response.Content.ReadFromJsonAsync<Reply>().ConfigureAwait(false);
                if (media != null)
                {
                    var completion = media;
                    _ = Task.Run(async () => completion.TrySetResult(await UploadMedia(link, frame.Game, frame.Raid, pixels, sounds, 0, false)));
                    media = null;
                }
                return reply;
            }
        }
        catch (Exception e) when (e is OperationCanceledException or HttpRequestException or System.Text.Json.JsonException or IOException) { link.Traffic.Game(sequence,0,e); }
        finally { ticket?.Dispose(); if (refresh) Volatile.Write(ref link.Refreshing, 0); media?.TrySetResult(false); }
        return null;
    }

    public override void GameComponentUpdate()
    {
        if (game != Current.Game || Current.ProgramState != ProgramState.Playing)
        {
            if (HasRaid || landing != null || pending.Count != 0) Stop();
            return;
        }
        try
        {
            CheckOldLobby();
            CheckPairing();
            long now = clock.ElapsedMilliseconds;
            transport.Traffic.Drain();
            if (!HasAccess(now)) return;
            if (inviting) CheckInvitation(now);
            PumpControl(now);
            // Only the game thread consumes replies. A slow older request must never
            // restore a released lease or roll back an acknowledged order.
            if (now < nextSend && !pending.Any(p => p.Task.IsCompleted)) return;
            CheckRaid();
            bool failed = false;
            for (int i = pending.Count - 1; i >= 0; --i)
            {
                var item = pending[i];
                if (!item.Task.IsCompleted) continue;
                pending.RemoveAt(i);
                var response = item.Task.GetAwaiter().GetResult();
                if (item.Seq <= appliedSequence) continue;
                if (response == null || now - item.Sent > 2500) { failed = true; continue; }
                appliedSequence = item.Seq;
                lastSuccess = now;
                Apply(response);
                Status = !HasRaid ? "Connected · Waiting for an edge raid" :
                    landing != null ? $"Connected · Pods incoming · {landing.Pawns.Count} passengers" :
                    !attacking ? $"Connected · Staging · {controls.Count} assigned · {roster.Count} eligible" :
                    $"Connected · {Objective} · {controls.Count} viewer(s) in control";
            }
            if ((failed || controls.Count > 0) && (lastSuccess == 0 || now - lastSuccess > 2500))
            {
                Status = "Waiting for the relay";
                ReleaseControls();
                appliedSequence = sentSequence;
                nextSend = now + 500;
                return;
            }
            DrainUploads(now);
            bool splitMedia = transport.SeparateMedia;
            bool concurrent = transport.ParallelMedia && cacheV2 && splitMedia && transport.Pipeline;
            bool readyCheck = controls.Count == 0;
            if (now < nextSend) return;
            long captureAt = Environment.TickCount64;
            bool replaceable = transport.Pipeline && !readyCheck && attacking && !Find.TickManager.Paused &&
                landing == null && !inviting && transport.Snapshots.Enabled;
            if (transport.Snapshots.Defer(captureAt, pending.Count, replaceable) ||
                pending.Count >= (transport.Pipeline && !readyCheck ? 5 : concurrent && preload ? 2 : 1)) return;
            if (replaceable && nextSend > 0) transport.Snapshots.Captured(now - nextSend);
            var started = Stopwatch.GetTimestamp();
            MeasureTickRate(now);
            if (attacking && !Find.TickManager.Paused)
                foreach (var control in controls.Values) control.Update();
            var phase = !HasRaid ? "idle" : attacking ? "assault" : "staging";
            var passengers = landing?.Pawns.Select(IncomingPassenger).ToArray();
            var frame = new Frame(transport.Endpoint.Session, raid, phase, Find.TickManager.Paused, passengers ?? roster.Select(Describe).ToArray(), releaseReason,
                SampleMs: Environment.TickCount64, Report: !HasRaid ? report : Snapshot(null), Objective: Objective, Immediate: inviting,
                PodsIncoming: landing != null, PodsClosed: landing?.Immediate == true && !inviting,
                TerrainV4: cacheV2 && splitMedia, Adaptive: phase=="staging" && (landing == null || !landing.Immediate || inviting),
                Armed: phase=="staging" ? (landing?.Pawns ?? roster).Where(p=>p.equipment?.Primary!=null)
                    .Select(p=>p.thingIDNumber).ToArray() : null);
            var pixels = new List<RaidPictures.Pixels>();
            if (controls.Count > 0 || (HasRaid && (!attacking || awaitingLandingReply) && preload))
            {
                // Reserve at least one lane for visible work during speculation.
                int lanes = concurrent && now >= slowUntil && pending.Count < 4 ? 3 : 1;
                bool predict = preload && concurrent && lanes>1 && (phase=="staging" || phase=="assault");
                int forecasts = predict ? uploading.Count(b=>b.Pixels.Any(p=>p.Preload)) : 0;
                bool capture = uploading.Count < (predict ? Math.Min(4, lanes+forecasts) : lanes);
                bool background = predict && uploading.Count<4 && forecasts<(attacking ? 1 : 2) &&
                    Environment.TickCount64 >= Interlocked.Read(ref transport.BackgroundAfter);
                frame = pictures.Capture(frame, landing?.Map ?? roster[0].MapHeld, pixels, controls, capture,
                    cacheV2 && splitMedia, preload && splitMedia, background, landing?.Pawns);
                frame = audio.Capture(frame, controls, capture);
            }
            else
            {
                pictures.Clear();
                audio.Clear();
            }
            // Reserve a slot on the game thread before another scan can start.
            TaskCompletionSource<bool> media = null;
            if (splitMedia && (pixels.Count > 0 || frame.SoundUploads?.Length > 0))
            {
                media = new(TaskCreationOptions.RunContinuationsAsynchronously);
                uploading.Add(new(frame.Raid, pixels, frame.SoundUploads, media.Task));
            }
            frame = frame with { Performance = new(ticksPerSecond,
                Math.Round(Stopwatch.GetElapsedTime(started).TotalMilliseconds,2), pictures.Waiting, pixels.Count,
                pictures.Changes, uploading.Count, uploadFailures, transport.Traffic.Snapshot(pictures.QueueAge,pictures.RevisionAge), pictures.StableDraws) };
            long sequence = ++sentSequence;
            var comparison = probe;
            var ticket = replaceable ? transport.Snapshots.Start() : null;
            var connection = transport;
            pending.Add((sequence, now, Task.Run(() => Exchange(connection, frame, pixels, sequence, media, concurrent,
                readyCheck || frame.Immediate, captureAt, ticket, comparison))));
            nextSend = now + (!HasRaid ? 450 : controls.Count > 0 ? 75 : 150);
        }
        catch (Exception e)
        {
            nextSend = clock.ElapsedMilliseconds + 3000;
            Log.ErrorOnce("[Viewers Attack!] Returning raiders to AI and retrying the relay: " + e, 71320645);
            Stop();
        }
    }
}

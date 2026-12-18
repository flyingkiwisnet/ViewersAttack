using ViewersAttack;

const string host = "127.0.0.1:47831";
const string browser = "localhost:47831";
var builder = WebApplication.CreateBuilder(args);
builder.Logging.SetMinimumLevel(LogLevel.Warning);
builder.WebHost.UseUrls("http://" + host);
builder.WebHost.ConfigureKestrel(options => options.Limits.MaxRequestBodySize = 4 * 1024 * 1024);
var app = builder.Build();
var lobbies = new Lobbies(app.Environment.ContentRootPath);
var origin=(builder.Configuration["VA_PUBLIC_ORIGIN"]??"http://"+browser).TrimEnd('/');
bool local=origin=="http://"+browser;
if(!local)
    throw new InvalidOperationException("The C# comparison relay is localhost-only. Use the Go relay for hosting.");
bool dev = local && builder.Configuration["VA_DEV_MODE"]=="1";
string authority=new Uri(origin).Authority;
var twitch = new TwitchLogin(builder.Configuration["VA_TWITCH_CLIENT_ID"],null,origin,
    new HttpClient(new HttpClientHandler{AllowAutoRedirect=false}){Timeout=TimeSpan.FromSeconds(8)});
app.Use(async (c,next)=>{
    var req=c.Request;
    // ASP.NET endpoint routing ignores case and trailing slashes. Apply
    // the same canonical path to authorization and dispatch.
    var path=(req.Path.Value??"/").TrimEnd('/').ToLowerInvariant();
    req.Path=path.Length==0 ? "/" : path;
    bool game=req.Path=="/game"||req.Path=="/pair";
    if((req.Host.Value!=authority && !(local && req.Host.Value==host)) ||
        (game && req.Headers.ContainsKey("Origin")) ||
        (!game && req.Method=="POST" && req.Headers.Origin!=(local?"http://"+req.Host.Value:origin)))
    {
        c.Response.StatusCode=403;
        return;
    }
    c.Response.Headers.CacheControl="no-store";
    c.Response.Headers["Referrer-Policy"]="no-referrer";
    c.Response.Headers.ContentSecurityPolicy="default-src 'self'; frame-ancestors 'none'; base-uri 'none'";
    if(req.Path.StartsWithSegments("/auth") && req.Host.Value!=authority){
        c.Response.StatusCode=400;
        return;
    }
    if(req.Path.Value is "/game" or "/pair" or "/picture" or "/sound" or "/viewer" or "/host")
    {
        var lobby=game ? lobbies.Game(req.Headers["X-VA-Game"]) : lobbies.Find(req.Query["lobby"]);
        if(lobby==null){c.Response.StatusCode=404;return;}
        if(req.Path=="/host" && !lobby.Owns(c)){c.Response.StatusCode=403;return;}
        c.Items["lobby"]=lobby;
        if(!game && req.Path!="/host")
        {
            var account=dev && req.Query["test"]=="1" ? null : await twitch.Current(c);
            if(account==null&&!dev){c.Response.StatusCode=401;return;}
            c.Items["account"]=account;
        }
        await next();
        if(c.Response.StatusCode==200 && req.Method=="POST" && req.Path.Value is "/game" or "/picture" or "/sound" or "/viewer")
            lobby.Room.RecordTraffic(req.Path.Value,(game ? req.ContentLength : c.Response.ContentLength) ?? 0);
        return;
    }
    await next();
});
static Lobby Active(HttpContext c)=>(Lobby)c.Items["lobby"];
app.UseDefaultFiles();
app.UseStaticFiles();
app.MapPost("/pair",(HttpContext c)=>Results.Text(lobbies.Launch(Active(c))));
app.MapPost("/claim",(HttpContext c,Claim input)=>lobbies.Redeem(input.Ticket)?.Grant(c)??Results.Unauthorized());
app.MapPost("/dev-lobby",(HttpContext c)=>dev?lobbies.Demo().Grant(c):Results.NotFound());
app.MapGet("/info",async (HttpContext c)=>{
    var lobby=lobbies.Find(c.Request.Query["lobby"]);
    var user=dev && c.Request.Query["test"]=="1" ? null : await twitch.Current(c);
    return Results.Ok(new {origin,local,dev,twitch=twitch.Enabled,login=user?.Login,found=lobby!=null,owner=lobby?.Owns(c)==true});
});
app.MapGet("/auth/twitch",(HttpContext c)=>twitch.Begin(c,lobbies.Find(c.Request.Query["lobby"])));
app.MapGet("/auth/callback",(Func<HttpContext,Task<IResult>>)twitch.Finish);
app.MapPost("/auth/logout",(HttpContext c)=>{twitch.Logout(c);return Results.Ok();});
app.MapPost("/game",(HttpContext c,Frame frame)=>{
    var room=Active(c).Room;
    lock(room)return room.Exchange(frame);
});
app.MapPost("/host",(HttpContext c,HostInput input)=>{
    var room=Active(c).Room;
    lock(room)return room.Host(input);
});
app.MapPost("/picture",(HttpContext c,PictureRequest input)=>{
    var room=Active(c).Room;
    lock(room)return room.Matches(input.Key,(Account)c.Items["account"])?room.PictureFor(input):Results.NotFound();
});
app.MapPost("/sound",(HttpContext c,SoundRequest input)=>{
    var room=Active(c).Room;
    lock(room)return room.Matches(input.Key,(Account)c.Items["account"])?room.SoundFor(input):Results.NotFound();
});
app.MapPost("/viewer",(HttpContext c,ViewerInput input)=>{
    var room=Active(c).Room;
    var user=(Account)c.Items["account"];
    object data;
    lock(room)data=room.View(input,user);
    return Results.Bytes(System.Text.Json.JsonSerializer.SerializeToUtf8Bytes(data,System.Text.Json.JsonSerializerOptions.Web),"application/json");
});
Console.WriteLine("Viewers Attack!    "+origin+"/    "+(dev?"Development users enabled":"Twitch only"));
app.Run();

internal record HostInput(string Action, int Share, int Limit, bool AllowOne, int Seconds, string Participant = null, string Raid = null, int IdleSeconds = 90);
internal record ViewerInput(string Key, string Name, string Action, string Raid, int Number, int X, int Z, int Target, bool Sound = false, int? PingMs = null);

internal record Debrief(string Pawn, string LastStatus, int Orders, bool Assault, string Raid, int Id, string Outcome = null, string Ending = null);

internal class Volunteer(string name)
{
    public readonly string Id = Guid.NewGuid().ToString("N");
    public string Name = name;
    public string TwitchId;
    public string Identity => TwitchId==null ? "dev:"+Name : "twitch:"+TwitchId;
    public long Seen, Activity, Sent;
    public int? PingMs;
    public bool Away;
    public bool Queued, Sound;
    public string Decision = "";
    public int? Pawn;
    public Order Pending;
    public string Message = "Join the next available raid.";
    public int Sequence;
    public Debrief Summary;
}

internal partial class Room
{
    private readonly PictureCache pictures = new();
    private readonly SoundCache sounds = new();
    private readonly Dictionary<string, Volunteer> players = new();
    private readonly Dictionary<string,string> blocked = new(StringComparer.OrdinalIgnoreCase);
    private RaidReport lastReport;
    private string completed = "";
    private HostInput settings = new("", 25, 10, true, 20);
    private Frame frame = Idle;
    private static Frame Idle => new("", "", "idle", false, []);
    private long deadline;
    private long gameSeen;
    private Simulation demo;
    private long Now => clock();
    private bool Live => frame.Game != "" && demo == null;
    private bool Stalled => Live && Now - gameSeen > 2500;
    private int Slots => Math.Min(settings.Limit, Math.Max(
        settings.Share > 0 && settings.AllowOne && frame.Pawns.Length > 0 ? 1 : 0,
        frame.Pawns.Length * settings.Share / 100));
    private int Remaining => (int)Math.Max(0, deadline - Now);
    private bool Open => frame.Phase == "staging" && Remaining > 0 && Slots > 0;

    private void Cleanup()
    {
        CheckAttendance();
        if (Stalled)
        {
            // The game can stop updating when the streamer switches windows.
            // Keep the draw, but never replay commands from before the interruption.
            foreach (var player in players.Values) player.Pending = null;
            if (Now - gameSeen > (frame.Raid == "" ? 3500 : 30000))
                End("Game disconnected. Control released.");
        }
        if (demo != null)
        {
            demo.Advance(Now);
            Update(demo.Frame());
        }
    }

    private void Remove(string key)
    {
        if (players.Remove(key, out var player)) Release(player, "");
    }

    private void Release(Volunteer player, string message)
    {
        if (player.Pawn is int pawn)
        {
            demo?.Stop(pawn);
            if (player.Summary?.Outcome is "Planning" or "Assault")
                player.Summary = player.Summary with { Outcome = "Control released" };
        }
        player.Pawn = null;
        player.Pending = null;
        player.Message = message;
    }

    private void End(string message)
    {
        if (frame.Raid.Length > 0) completed = frame.Raid;
        foreach (var player in players.Values)
        {
            if (player.Pawn.HasValue || player.Decision == "ready") Release(player, message);
            player.Decision = "";
        }
        if (demo != null)
        {
            var results = players.Values.Where(p => p.Summary?.Raid == frame.Raid).Select(p =>
                new Outcome(p.Summary.Id,p.Name,p.Summary.Pawn,p.Summary.Outcome ?? "Control released",
                    p.Summary.LastStatus,p.Summary.Orders)).ToArray();
            lastReport = new(frame.Raid,message,results);
        }
        frame = Idle;
        pictures.Clear();
        sounds.Clear();
        deadline = 0;
        demo = null;
    }

    private void Draw()
    {
        // Consume the ready window once. Surviving assignments carry into the assault.
        deadline = 0;
        var ready = players.Values.Where(p => p.Decision == "ready" && p.Queued && !p.Away).ToArray();
        foreach (var absent in players.Values.Where(p => p.Away && p.Decision == "ready"))
        {
            absent.Decision = "";
            absent.Message = "Offline at the draw. Queued for the next raid.";
        }
        var attackers = frame.Pawns.ToArray();
        Random.Shared.Shuffle(ready);
        Random.Shared.Shuffle(attackers);
        for (int i = 0; i < ready.Length; i++)
        {
            var player = ready[i];
            player.Decision = "";
            if (i >= Slots)
            {
                player.Message = "Missed the draw. Queued for the next raid.";
                continue;
            }
            player.Pawn = attackers[i].Id;
            player.Activity = activeTime;
            player.Summary = new(attackers[i].Name, attackers[i].Status, 0, false, frame.Raid, attackers[i].Id);
            player.Queued = false;
            player.Message = "Assigned to " + attackers[i].Name;
        }
    }

    private void Update(Frame next)
    {
        if (next.Report is { } report && report.Raid == frame.Raid)
        {
            var rows = report.Outcomes.ToDictionary(row => row.Id);
            if (report.Reason != null) lastReport = report;
            foreach (var player in players.Values)
                if (player.Summary is { } summary && summary.Raid == report.Raid && rows.TryGetValue(summary.Id, out var result))
                    player.Summary = summary with { Outcome = result.Result + (result.Extraction == null ? "" : " · " + result.Extraction), Ending = report.Reason,
                        LastStatus = result.Health, Orders = result.Orders };
        }
        if (next.Raid != frame.Raid)
        {
            if (frame.Raid != "") End(next.ReleaseReason ?? "Viewer control ended for this group.");
            if (next.Phase == "staging" && completed != next.Raid)
                deadline = Now + settings.Seconds * 1000L;
        }
        frame = next;
        // Use the first fresh roster after expiry, or the early assault frame.
        if (deadline != 0 && (frame.Phase == "assault" || frame.Phase == "staging" && Remaining == 0))
            Draw();
        foreach (var player in players.Values.Where(p => p.Pawn.HasValue))
        {
            var pawn = frame.Pawns.FirstOrDefault(p => p.Id == player.Pawn);
            if (pawn == null)
            {
                if (demo != null) player.Summary = player.Summary with { Outcome = demo.Outcome(player.Pawn.Value) };
                Release(player, "Your raider is no longer available. Control released.");
            }
            else
            {
                bool processed = player.Pending != null && pawn.Ack >= player.Pending.Number;
                if (processed)
                {
                    orders.Enqueue((Now,Now-player.Sent));
                    if (orders.Count>512) orders.Dequeue();
                    player.Pending = null;
                }
                var summary = player.Summary;
                if (processed || summary.LastStatus != pawn.Status || (!summary.Assault && frame.Phase == "assault"))
                    player.Summary = summary with { LastStatus = pawn.Status, Assault = summary.Assault || frame.Phase == "assault",
                        Orders = summary.Orders + (processed && next.Report == null ? 1 : 0) };
            }
        }
    }

    public IResult Exchange(Frame next)
    {
        Cleanup();
        if (next.Game is not { Length: 32 } || next.Raid == null || next.Pawns == null ||
            next.Phase is not ("staging" or "assault" or "idle")) return Results.BadRequest();
        if (Live && frame.Game != next.Game) return Results.Conflict();
        if (demo != null) End("Game connected. Simulation ended.");
        gameSeen = Now;
        Update(next with { Uploads = null, Retain = null, SoundUploads = null, KeepSounds = null });
        sounds.Update(next);
        pictures.Update(next);
        var leases = players.Values.Where(p => p.Pawn.HasValue && !p.Away)
            .Select(p => new Lease(p.Pawn.Value, p.Name, p.Pending, p.Sound)).ToArray();
        return Results.Ok(new Reply(frame.Raid, leases));
    }

    public IResult SoundFor(SoundRequest input)
    {
        Cleanup();
        if (!Live || Stalled || frame.Paused || input.Raid != frame.Raid || input.Key == null ||
            !players.TryGetValue(input.Key, out var player) || !player.Sound || player.Pawn is not int id)
            return Results.NotFound();
        return sounds.Read(input.Id, frame.Pawns.FirstOrDefault(p => p.Id == id)?.View);
    }

    public IResult PictureFor(PictureRequest input)
    {
        Cleanup();
        if (!Live || Stalled || input.Raid != frame.Raid || input.Key == null ||
            !players.TryGetValue(input.Key, out var player) || player.Pawn is not int id)
            return Results.NotFound();
        return pictures.Read(input, frame.Pawns.FirstOrDefault(p => p.Id == id));
    }

    public object Host(HostInput input)
    {
        Cleanup();
        switch (input.Action)
        {
            case "release" when input.Raid == frame.Raid:
                var selected = players.Values.FirstOrDefault(p => p.Id == input.Participant);
                if (selected?.Pawn != null) Release(selected, "Host returned your raider to AI.");
                break;
            case "block":
                var member = players.Values.FirstOrDefault(p => p.Id == input.Participant);
                if (member == null) break;
                blocked[member.Identity]=member.Name;
                foreach (var p in players.Values.Where(p => blocked.ContainsKey(p.Identity)))
                {
                    p.Decision = "";
                    p.Queued = false;
                    Release(p, "Blocked by the host.");
                }
                break;
            case "unblock" when input.Participant != null:
                var identity=blocked.ContainsKey(input.Participant)?input.Participant:"dev:"+input.Participant;
                if (blocked.Remove(identity))
                    foreach (var p in players.Values.Where(p => StringComparer.OrdinalIgnoreCase.Equals(p.Identity, identity)))
                        p.Message = "Unblocked. You can join the next raid.";
                break;
            case "settings" when frame.Phase == "idle":
                Save(input);
                break;
            case "demo" when !Live && demo == null:
                demo = new Simulation();
                Update(demo.Frame());
                break;
            case "advance" when demo != null:
                demo.Attack = true;
                Update(demo.Frame());
                break;
            case "lootDemo" or "kidnapDemo" when demo is { Attack: true, Objective: Mission.Assault }:
                demo.Objective = input.Action == "lootDemo" ? Mission.Looting : Mission.Kidnapping;
                Update(demo.Frame());
                break;
            case "stop":
                if (demo != null) End("Simulation complete. Join again to replay.");
                else
                {
                    deadline = 0;
                    if (frame.Raid != "") completed = frame.Raid;
                    foreach (var player in players.Values)
                    {
                        player.Decision = "";
                        if (player.Pawn.HasValue) Release(player, "Host returned all raiders to AI.");
                    }
                }
                break;
        }
        return new { diagnostics=Diagnostics(), settingsError, live = Live, stalled = Stalled, demo = demo != null, frame.Objective, frame.Phase, frame.Paused, settings, slots = Slots, frame.Raid, lastReport, blocked = blocked.Select(pair=>new { id=pair.Key,name=pair.Value }).ToArray(),
            count = frame.Pawns.Length, remaining = Remaining, roster = players.Values.Select(p =>
                new { p.Id, p.Name, verified=p.TwitchId!=null, blocked=blocked.ContainsKey(p.Identity), p.Queued, p.Decision, p.Away,
                    pingMs=p.Away ? null : p.PingMs, delayed=!p.Away && Now-p.Seen>1500,
                    idleWarning=p.Pawn.HasValue && CanPlay && IdleLeft(p)<=15000, pawn = frame.Pawns.FirstOrDefault(a => a.Id == p.Pawn)?.Name }).ToArray() };
    }

    public bool Matches(string key,Account user)=>key!=null && players.TryGetValue(key,out var p) && p.TwitchId==user?.Id;

    public object View(ViewerInput input,Account user=null)
    {
        Cleanup();
        string key = input.Key;
        if (key!=null && !Matches(key,user)) return new { expired=true };
        Volunteer player=null;
        if (key == null || !players.TryGetValue(key, out player))
        {
            if (input.Action != "join") return new { expired = true };
            if(user!=null)
            {
                var prior=players.FirstOrDefault(kv=>kv.Value.TwitchId==user.Id);
                if(prior.Value is { Away:false })return new { duplicate=true };
                if(prior.Value!=null)
                {
                    // A new authenticated browser may resume an abandoned assignment.
                    // Rotate its viewer key so the old tab cannot take it back.
                    player=prior.Value;
                    players.Remove(prior.Key);
                    key=Guid.NewGuid().ToString("N");
                    players[key]=player;
                    player.Name=user.Login;
                }
            }
            if(key==null)
            {
                key = Guid.NewGuid().ToString("N");
                string name = new string((input.Name ?? "").Where(c => char.IsLetterOrDigit(c) || c == '-' || c == '_').Take(18).ToArray());
                player = new(user?.Login ?? (name.Length == 0 ? "Scout-" + key[..4] : name)){ TwitchId=user?.Id };
                players[key] = player;
            }
        }
        if (player.Away && player.Pawn.HasValue) player.Activity=activeTime;
        // Viewer-reported round trip is for display only. Use relay time for handover.
        player.PingMs = !player.Away && input.PingMs is >=0 and <=60000 ? input.PingMs : null;
        player.Away=false;
        player.Seen = Now;
        player.Sound = input.Sound;
        if (blocked.ContainsKey(player.Identity)) player.Message = "Blocked by the host.";
        else if (input.Action == "join" && player.Pawn == null && !player.Queued)
        {
            player.Summary = null;
            player.Queued = true;
            player.Message = "Standing by for the next raid.";
        }
        if (input.Action == "leave")
        {
            Remove(key);
            return new { expired = true };
        }
        if (input.Raid == frame.Raid)
        {
            if (input.Action is "ready" or "skip" && Open && player.Queued && player.Decision == "")
            {
                player.Decision = input.Action;
                player.Message = input.Action == "ready" ? "Confirmed. Waiting for the draw." : "Skipping this raid.";
            }
            if (input.Action == "release" && player.Pawn.HasValue) Release(player, "Control handed back to AI.");
            if (input.Action=="present" && player.Pawn.HasValue && CanPlay) player.Activity=activeTime;
            if (frame.Phase == "assault" && Mission.Allows(frame.Objective,input.Action) && input.Action is ("rescue" or "kidnap" or "steal" or "attack" or "melee" or "fire" or "ignite" or "shootObject" or "meleeObject" or "move" or "hold" or "withdraw") && player.Pawn.HasValue &&
                input.Number > player.Sequence && !Stalled && !frame.Paused && player.Pending == null)
            {
                player.Activity=activeTime;
                player.Sent=Now;
                player.Sequence = input.Number;
                player.Pending = new(input.Number, input.Action, input.X, input.Z, input.Target);
                if (demo != null)
                {
                    demo.Execute(player.Pawn.Value, player.Pending);
                    Update(demo.Frame());
                }
            }
        }
        var current = frame.Pawns.FirstOrDefault(p => p.Id == player.Pawn);
        return new { key, idleMs=CanPlay && player.Pawn.HasValue ? IdleLeft(player) : (int?)null, blocked = blocked.ContainsKey(player.Identity), player.Name, player.Message, player.Queued, player.Decision, player.Sequence,
            frame.Raid, frame.Phase, frame.Objective, frame.Paused, frame.SampleMs, live = Live, stalled = Stalled, slots = Slots, open = Open,
            remaining = Remaining, pending = player.Pending != null, summary = player.Pawn == null ? player.Summary : null, pawn = current };
    }
}

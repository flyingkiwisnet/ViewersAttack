using System.Text.Json;
using ViewersAttack;

internal partial class Room
{
    private readonly Func<long> clock;
    private readonly string config;
    private string settingsError;
    private long activeTime, lastCheck;
    private readonly Queue<(long At,long Ms)> orders = new();
    private readonly Traffic traffic = new();

    internal Room(string config = null, Func<long> clock = null)
    {
        this.clock = clock ?? (() => Environment.TickCount64);
        lastCheck = Now;
        this.config = config;
        if (config == null || !File.Exists(config)) return;
        try
        {
            settings = Normalize(JsonSerializer.Deserialize<HostInput>(File.ReadAllText(config),JsonSerializerOptions.Web)
                ?? throw new JsonException());
        }
        catch (Exception ex) when (ex is IOException or UnauthorizedAccessException or JsonException)
        {
            settingsError = "Could not read host settings. Using defaults until you apply settings.";
        }
    }

    private static HostInput Normalize(HostInput input) =>
        new("",Math.Clamp(input.Share,0,100),Math.Clamp(input.Limit,1,100),input.AllowOne,
            Math.Clamp(input.Seconds,5,60),IdleSeconds:Math.Clamp(input.IdleSeconds,30,600));

    private void Save(HostInput input)
    {
        settings = Normalize(input);
        settingsError = null;
        if (config == null) return;
        try
        {
            File.WriteAllText(config+".tmp",JsonSerializer.Serialize(settings,JsonSerializerOptions.Web));
            File.Move(config+".tmp",config,true);
        }
        catch (Exception ex) when (ex is IOException or UnauthorizedAccessException)
        {
            settingsError = "Settings applied in memory only. Could not write host-settings.json.";
        }
    }

    private bool CanPlay => frame.Phase == "assault" && !frame.Paused && !Stalled;
    private int IdleLeft(Volunteer p) => (int)Math.Max(0,settings.IdleSeconds*1000L-(activeTime-p.Activity));

    private void CheckAttendance()
    {
        long now = Now;
        // Only count running assault time, even if the last game frame arrived before a long stall.
        if (frame.Phase == "assault" && !frame.Paused)
            activeTime += Math.Max(0,(Live ? Math.Min(now,gameSeen+2500) : now)-lastCheck);
        lastCheck = now;
        List<string> expired = null;
        foreach (var (key,p) in players)
        {
            long gap = now-p.Seen;
            if (gap>4500 && !p.Away)
            {
                p.Away=true;
                p.Pending=null;
                if (p.Pawn is int id) demo?.Stop(id);
            }
            if (gap>20000)
            {
                if (p.Pawn.HasValue) Release(p,"Reconnect window expired. AI took over.");
                else if (p.Queued) p.Message="Reconnect window expired. Join the queue again.";
                p.Queued=false;
                p.Decision="";
                if (gap>60000) (expired ??= new()).Add(key);
            }
            else if (p.Pawn.HasValue && CanPlay && IdleLeft(p)==0)
                Release(p,"No activity. Your raider returned to AI.");
        }
        if (expired != null) foreach (var key in expired) Remove(key);
    }

    public void RecordTraffic(string path,long bytes)
    {
        lock(this) traffic.Add(Now,path,bytes);
    }

    private object Diagnostics()
    {
        long now = Now;
        while (orders.TryPeek(out var first) && first.At < now-60000) orders.Dequeue();
        var times=orders.Select(x=>x.Ms).Order().ToArray();
        return new {
            connected=players.Values.Count(p=>!p.Away),
            queued=players.Values.Count(p=>p.Queued&&!p.Away),
            controlling=players.Values.Count(p=>p.Pawn.HasValue&&!p.Away),
            reconnecting=players.Values.Count(p=>p.Pawn.HasValue&&p.Away),
            pending=players.Values.Count(p=>p.Pending!=null),
            frameAgeMs=Live ? now-gameSeen : (long?)null,
            game=Live&&!Stalled ? frame.Performance : null,
            ackCount=times.Length,
            ackP95=times.Length==0 ? (long?)null : times[(int)Math.Ceiling(.95*times.Length)-1],
            rates=traffic.Read(now)
        };
    }
}

// Five one-second buckets, including the current second. Count HTTP bodies only.
internal sealed class Traffic
{
    private sealed class Bucket(long second)
    {
        public readonly long Second=second;
        public long Up,Down,Art,Frames;
    }
    private readonly Bucket[] buckets=new Bucket[5];

    public void Add(long now,string path,long bytes)
    {
        long second=now/1000;
        var b=buckets[second%5];
        if (b?.Second!=second) b=buckets[second%5]=new(second);
        if (path=="/game"){ b.Up+=bytes; b.Frames++; }
        else
        {
            b.Down+=bytes;
            if (path=="/picture") b.Art+=bytes;
        }
    }
    public object Read(long now)
    {
        var recent=buckets.Where(b=>b!=null && now/1000-b.Second<5).ToArray();
        return new { upload=recent.Sum(b=>b.Up)/5d, download=recent.Sum(b=>b.Down)/5d,
            art=recent.Sum(b=>b.Art)/5d, frames=recent.Sum(b=>b.Frames)/5d };
    }
}

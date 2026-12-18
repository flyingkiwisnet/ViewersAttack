using System.Diagnostics;
using System.Text.Json;
using Microsoft.AspNetCore.Http;
using ViewersAttack;

if (args is ["--snapshot-codec"] or ["--combat-codec"])
{
    var detail = new SnapshotDetail();
    CombatSnapshot prior = null;
    while (Console.ReadLine() is string line)
    {
        // The sequential harness submits another frame only after HTTP 200.
        int split = args[0]=="--combat-codec" ? line.IndexOf(' ') : -1;
        var input = JsonSerializer.Deserialize<Frame>(line[(split+1)..], JsonSerializerOptions.Web);
        if (split>=0) prior=new CombatSnapshot(input.Raid,long.Parse(line[..split]),prior);
        var bytes = SharedSnapshot.TryEncode(input,prior) ?? throw new InvalidDataException("Cannot encode snapshot");
        var sample = detail.Sample(input, bytes, Environment.TickCount64);
        Console.WriteLine(Convert.ToBase64String(bytes) + (sample == null ? "" : " " + sample));
    }
    return;
}

RelayIdentityChecks.Run();
WireChecks.Run();
CombatChecks.Run();

// Exercises the real room and wire records in memory. No connection to the live relay.
static void Check(bool ok, string reason)
{
    if (!ok) throw new Exception(reason);
}
static JsonElement Json(object value) => JsonSerializer.SerializeToElement(value, JsonSerializerOptions.Web);
static int Size(object value) => JsonSerializer.SerializeToUtf8Bytes(value, JsonSerializerOptions.Web).Length;
static Reply Send(Room room, Frame frame) =>
    (Reply)((IValueHttpResult)room.Exchange(frame)).Value;

static void Trial(int share, int limit, int pawns, int expected, bool minimum = false, int viewers = 100)
{
    var room = new Room();
    room.Host(new("settings",share,limit,minimum,30));
    var keys = Enumerable.Range(0,viewers).Select(i =>
        Json(room.View(new(null,"Guest"+i,"join","",0,0,0,0))).GetProperty("key").GetString()).ToArray();
    var roster = Enumerable.Range(1,pawns).Select(i => new Raider(i,"Raider"+i,"100%")).ToArray();
    var frame = new Frame(new string('a',32),"trial","staging",false,roster);
    Send(room,frame);
    object View(string key,string action="poll") => room.View(new(key,null,action,frame.Raid,1,0,0,0,true));
    foreach (string key in keys) View(key,"ready");
    frame = frame with { Phase="assault" };
    var draw = Send(room,frame);
    Check(draw.Leases.Length==expected && draw.Leases.Select(l=>l.Pawn).Distinct().Count()==expected,"draw size");
    var scan = new Scan(30,30,new string('.',3721),[],Landscape:new string('g',3721));
    foreach (var lease in draw.Leases) roster[lease.Pawn-1]=roster[lease.Pawn-1] with { View=scan };
    var again = Send(room,frame);
    Check(draw.Leases.SequenceEqual(again.Leases),"redraw");
    var watch = Stopwatch.StartNew();
    var active = new List<string>();
    int bytes = 0;
    foreach (var key in keys)
    {
        var data = View(key);
        bytes += Size(data);
        if (Json(data).GetProperty("pawn").ValueKind!=JsonValueKind.Null) active.Add(key);
    }
    Check(active.Count==expected,"assignment count");
    Console.WriteLine($"{viewers} viewers, share {share}%, cap {limit}, assigned {active.Count}, frame {Size(frame)} B, poll sweep {bytes} B in {watch.ElapsedMilliseconds} ms");
    if (active.Count==0) return;
    string user=active[0];
    View(user,"hold");
    var pending=Send(room,frame).Leases.Single(l=>l.Order!=null);
    roster[pending.Pawn-1]=roster[pending.Pawn-1] with { Ack=1,Status="87%" };
    Send(room,frame);
    Send(room,frame);
    var result=Json(View(user,"release")).GetProperty("summary");
    Check(result.GetProperty("orders").GetInt32()==1 && result.GetProperty("lastStatus").GetString()=="87%","debrief");
    Check(Json(View(user,"join")).GetProperty("summary").ValueKind==JsonValueKind.Null,"stale debrief");
    Check(Send(room,frame).Leases.Length==expected-1,"mid-raid reassignment");
}

Trial(0,10,100,0,true);
Trial(25,10,3,0,viewers:4);
Trial(25,10,3,1,true,10);
Trial(100,10,8,4,viewers:4);
Trial(25,10,42,10);
foreach(int cap in new[]{10,30,31,100}) Trial(100,cap,100,Math.Min(cap,30));

var cache = new SoundCache();
var cue = new SoundCue(1,1,0,1,1,.1f,1,1);
var view = new Scan(1,1,"????.????",[],Sounds:[cue]);
cache.Update(new Frame("test","raid","assault",false,[new(1,"Test","100%",view)],
    SoundUploads:[new(1,[128,62,0,0,0,0])],KeepSounds:[1]));
Check(cache.Read(1,view) is IFileHttpResult,"muffled sound refused");
Check(cache.Read(1,view with { Sounds=[cue with { X=3 }] }) is not IFileHttpResult,"unredacted sound");
Check(cache.Read(1,view with { Sounds=[] }) is not IFileHttpResult,"stale cue");
Console.WriteLine("PASS");

var local = new Room();
string Join(string name) => Json(local.View(new(null,name,"join","",0,0,0,0))).GetProperty("key").GetString();
var first = Join("Finch");
var other = Join("Moss");
var raid = new Frame(new string('b',32),"moderation","staging",false,[new(1,"A","100%"),new(2,"B","100%")]);
object Host(string action,string id=null) => local.Host(new(action,100,10,true,20,id,raid.Raid));
Host("settings");
Send(local,raid);
JsonElement Poll(string key,string action="poll") => Json(local.View(new(key,null,action,raid.Raid,0,0,0,0)));
Poll(first,"ready"); Poll(other,"ready");
raid=raid with {Phase="assault"};
var members=Send(local,raid).Leases;
string Id(string name)=>Json(Host("poll")).GetProperty("roster").EnumerateArray().Single(p=>p.GetProperty("name").GetString()==name).GetProperty("id").GetString();
Host("release",Id("Finch"));
Check(Send(local,raid).Leases.Single().Viewer=="Moss","release wrong viewer");
Host("block",Id("Finch"));
Check(Poll(Join("FINCH")).GetProperty("blocked").GetBoolean(),"case insensitive block");
Host("unblock","Finch");
Check(Poll(first).GetProperty("blocked").GetBoolean()==false,"unblock");
var outcomes=members.Select(l=>new Outcome(l.Pawn,l.Viewer,"Test",l.Viewer=="Finch"?"Exited map":"Captured","75%",1,l.Viewer=="Finch"?"Rescued Reed":null)).ToArray();
Send(local,new Frame(raid.Game,"","idle",false,[],Report:new(raid.Raid,"Finished",outcomes)));
Check(Poll(first).GetProperty("summary").GetProperty("outcome").GetString()=="Exited map · Rescued Reed","early release report");
Check(Poll(other).GetProperty("summary").GetProperty("outcome").GetString()=="Captured","private report");
Check(Json(Host("poll")).GetProperty("lastReport").GetProperty("outcomes").GetArrayLength()==2,"host report");
Console.WriteLine("Moderation and reports PASS");

foreach (var (action,x,z,id,credit) in new[] {
    ("rescue",14,32,96,"Rescued Reed"), ("kidnap",19,31,97,"Kidnapped June"), ("steal",16,34,98,"Stole 43 × silver") })
{
    var sim = new Simulation { Attack = true, Objective = action switch {
        "steal" => Mission.Looting, "kidnap" => Mission.Kidnapping, _ => Mission.Assault } };
    var order = new Order(1,action,x,z,id);
    Raider Actor(int n) => sim.Frame().Pawns.Single(p=>p.Id==n);
    var scan = Actor(1).View;
    var option = scan.Pickups.Single(o=>o.Id==id);
    Check(option.Action==action && scan.Cells[option.Cell]!='?', "visible pickup");
    sim.Execute(1,order with { X=x+1 });
    Check(Actor(1).Result.Contains("unavailable"),"stale location");
    sim.Execute(1,order with { Action=action=="steal"?"rescue":"steal" });
    Check(Actor(1).Result.Contains("unavailable"),"forged action");
    sim.Execute(1,order);
    sim.Execute(2,order);
    Check(Actor(2).Result.Contains("reserved"),"duplicate pickup");
    sim.Execute(1,new(2,"hold",0,0,0));
    sim.Advance(Environment.TickCount64+60000);
    Check(sim.Outcome(1)==null && Actor(1).View.Pickups.Any(p=>p.Id==id),"interrupted pickup");
    sim.Execute(1,order with { Number=3 });
    for (var i=0; i<50 && Actor(1).View.Carrying==null; i++) sim.Advance(Environment.TickCount64+250*(i+1));
    Check(Actor(1).View.Carrying!=null && sim.Outcome(1)==null,"premature credit");
    Check(!Actor(2).View.Pickups.Any(p=>p.Id==id),"carried target still offered");
    sim.Advance(Environment.TickCount64+60000);
    Check(sim.Outcome(1)?.Contains(credit)==true,action+" extraction");
}
Console.WriteLine("Rescue, kidnapping and theft PASS");

foreach (var mission in new[]{ Mission.Assault, Mission.Kidnapping, Mission.Looting })
{
    var demo = new Simulation { Attack = true, Objective = mission };
    var options = demo.Frame().Pawns.First().View.Pickups.Select(p => p.Action).ToHashSet();
    var room = new Room();
    room.Host(new("settings",100,10,true,20));
    var key = Json(room.View(new(null,"Scout","join","",0,0,0,0))).GetProperty("key").GetString();
    var f = new Frame(new string('c',32),"mission","staging",false,[new(1,"Finn","100%")]);
    Send(room,f);
    room.View(new(key,null,"ready",f.Raid,0,0,0,0));
    f=f with { Phase="assault" };
    var pawn=Send(room,f).Leases.Single().Pawn;
    f=f with { Objective=mission };
    Check(Send(room,f).Leases.Single().Pawn==pawn,"mission reassignment");
    int n=0;
    foreach(var action in new[]{"rescue","steal","kidnap"})
    {
        bool allowed=action=="rescue" || action=="kidnap" && mission=="Kidnapping" || action=="steal" && mission=="Looting";
        Check(options.Contains(action)==allowed,"bad badge for "+mission);
        room.View(new(key,null,action,f.Raid,++n,0,0,0));
        var order=Send(room,f).Leases.Single().Order;
        Check(allowed ? order?.Action==action : order==null,mission+" gate "+action);
        f=f with { Pawns=[new(1,"Finn","100%",Ack:n)] };
        Send(room,f);
    }
}
Console.WriteLine("Mission changes, pickup visibility and order gates PASS");

// Exercise leases and inactivity without waiting for real deadlines.
long now=1000;
var testRoom=new Room(clock:()=>now);
testRoom.Host(new("settings",100,10,true,5,IdleSeconds:30));
var session=Json(testRoom.View(new(null,"Scout","join","",0,0,0,0))).GetProperty("key").GetString();
var live=new Frame(new string('d',32),"session","staging",false,[new(9,"Sam","100%")],
    Performance:new(60,2.75,7,2));
JsonElement Request(string action="poll",int number=0)=>Json(testRoom.View(new(session,null,action,live.Raid,number,0,0,0)));
JsonElement Stats()=>Json(testRoom.Host(new("poll",0,0,false,0))).GetProperty("diagnostics");
Send(testRoom,live);
Request("ready");
now+=2000;Send(testRoom,live);Request();
live=live with {Phase="assault"};
Check(Send(testRoom,live).Leases.Length==1,"initial lease");
Request("hold",1);
now+=4600;
Check(Send(testRoom,live).Leases.Length==0 && Stats().GetProperty("reconnecting").GetInt32()==1,"AI on lost connection");
Check(Request().GetProperty("pawn").GetProperty("id").GetInt32()==9,"resume same pawn");
Check(Send(testRoom,live).Leases.Single().Order==null,"replayed after reconnect");
Request("hold",1);
Check(Send(testRoom,live).Leases.Single().Order==null,"duplicate sequence");
Request("hold",2);
now+=95;
live=live with {Pawns=[new(9,"Sam","100%",Ack:2)]};
Send(testRoom,live);
Check(Stats().GetProperty("ackP95").GetInt64()==95,"ack latency");
Check(Stats().GetProperty("game").GetProperty("graphicsWaiting").GetInt32()==7,"game stats");
testRoom.RecordTraffic("/game",5000);
testRoom.RecordTraffic("/viewer",1500);
testRoom.RecordTraffic("/picture",1000);
var rates=Stats().GetProperty("rates");
Check(rates.GetProperty("upload").GetInt32()==1000 && rates.GetProperty("download").GetInt32()==500 && rates.GetProperty("art").GetInt32()==200,"payload rates");
void AdvanceSeconds(int count,bool paused)
{
    live=live with {Paused=paused};
    Send(testRoom,live);
    for(int i=0;i<count;i++){now+=1000;Send(testRoom,live);Request();}
}
AdvanceSeconds(40,true);
Check(Stats().GetProperty("rates").GetProperty("upload").GetInt32()==0,"old traffic still visible");
AdvanceSeconds(16,false);
Check(Request().GetProperty("idleMs").GetInt32() is >13000 and <=14000,"pause counted against player");
Request("present");
AdvanceSeconds(29,false);
Check(Send(testRoom,live).Leases.Length==1,"idle reset failed");
AdvanceSeconds(1,false);
Check(Send(testRoom,live).Leases.Length==0 && Request().GetProperty("pawn").ValueKind==JsonValueKind.Null,"idle release");
Request("join");
live=live with {Raid="second",Phase="staging"};
Send(testRoom,live);Request("ready");
live=live with {Phase="assault"};
Check(Send(testRoom,live).Leases.Length==1,"second raid");
for(int i=0;i<21;i++){now+=1000;Send(testRoom,live);}
Check(Request().GetProperty("pawn").ValueKind==JsonValueKind.Null && Send(testRoom,live).Leases.Length==0,"expired lease resumed");
var file=Path.GetTempFileName();
try
{
    var saved=new Room(file);
    saved.Host(new("settings",60,15,true,25,IdleSeconds:55));
    var loaded=Json(new Room(file).Host(new("poll",0,0,false,0))).GetProperty("settings");
    Check(loaded.GetProperty("idleSeconds").GetInt32()==55 && loaded.GetProperty("share").GetInt32()==60,"settings lost");
    File.WriteAllText(file,"bad");
    Check(Json(new Room(file).Host(new("poll",0,0,false,0))).GetProperty("settingsError").ValueKind==JsonValueKind.String,"corrupt settings");
}
finally{File.Delete(file);}
Console.WriteLine("Reconnect, inactivity, metrics and settings PASS");

var latencyRoom = new Room(clock:()=>now);
string Register(string name)=>Json(latencyRoom.View(new(null,name,"join","",0,0,0,0))).GetProperty("key").GetString();
var quick=Register("Quick");
var slow=Register("Slow");
void Ping(string key,int ms)=>latencyRoom.View(new(key,null,"poll","",0,0,0,0,PingMs:ms));
JsonElement Row(string name)=>Json(latencyRoom.Host(new("poll",0,0,false,0))).GetProperty("roster")
    .EnumerateArray().Single(row=>row.GetProperty("name").GetString()==name);
Check(Row("Quick").GetProperty("pingMs").ValueKind==JsonValueKind.Null,"unknown latency");
Ping(quick,12);Ping(slow,401);
Check(Row("Quick").GetProperty("pingMs").GetInt32()==12 && Row("Slow").GetProperty("pingMs").GetInt32()==401,"per-viewer latency");
now+=1600;Ping(quick,15);
Check(Row("Slow").GetProperty("delayed").GetBoolean()&&!Row("Quick").GetProperty("delayed").GetBoolean(),"late heartbeat");
now+=3000;
Check(Row("Slow").GetProperty("away").GetBoolean()&&Row("Slow").GetProperty("pingMs").ValueKind==JsonValueKind.Null,"offline latency");
Ping(slow,401);
Check(Row("Slow").GetProperty("pingMs").ValueKind==JsonValueKind.Null,"old sample after reconnect");
Ping(slow,33);
Check(Row("Slow").GetProperty("pingMs").GetInt32()==33,"fresh sample after reconnect");
Console.WriteLine("Roster latency PASS");
LobbyChecks.Run().GetAwaiter().GetResult();

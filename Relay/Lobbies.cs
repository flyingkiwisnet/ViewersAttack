using System.Collections.Concurrent;
using System.Security.Cryptography;
using System.Text;
using ViewersAttack;

internal record Claim(string Ticket);
internal record Account(string Id,string Login);

internal sealed class Lobby(string code,Room room)
{
    public readonly string Code=code;
    public readonly Room Room=room;
    private readonly string hostToken=Guid.NewGuid().ToString("N");
    private string HostCookie=>"va_host_"+Code;
    public bool Owns(HttpContext c)=>c.Request.Cookies[HostCookie]==hostToken;
    public IResult Grant(HttpContext c)
    {
        c.Response.Cookies.Append(HostCookie,hostToken,new CookieOptions {
            Secure=!c.Request.Host.Host.Equals("localhost",StringComparison.OrdinalIgnoreCase),HttpOnly=true,SameSite=SameSiteMode.Strict,MaxAge=TimeSpan.FromHours(12),Path="/"
        });
        return Results.Ok(new {code=Code});
    }
}

internal sealed class Lobbies(string root)
{
    private readonly ConcurrentDictionary<string,Lobby> rooms=new();
    private readonly ConcurrentDictionary<string,(Lobby Room,long Until)> tickets=new();

    public Lobby Find(string code)=>code is { Length:12 } ? rooms.GetValueOrDefault(code.ToUpperInvariant()) : null;
    internal Lobby Game(string secret)
    {
        if (!Guid.TryParseExact(secret,"N",out _)) return null;
        string hash=Convert.ToHexString(SHA256.HashData(Encoding.ASCII.GetBytes(secret)));
        string code=hash[..12];
        return rooms.GetOrAdd(code,_=>{
            var dir=Path.Combine(root,"lobbies");
            Directory.CreateDirectory(dir);
            var file=Path.Combine(dir,code+".json");
            var defaults=Path.Combine(root,"host-settings.json");
            if(!File.Exists(file)&&File.Exists(defaults)) File.Copy(defaults,file);
            return new Lobby(code,new Room(file));
        });
    }

    public Lobby Demo()
    {
        var code=Guid.NewGuid().ToString("N")[..12].ToUpperInvariant();
        var lobby=new Lobby(code,new Room());
        return rooms.TryAdd(code,lobby) ? lobby : Demo();
    }

    public string Launch(Lobby lobby)
    {
        long now=Environment.TickCount64;
        foreach(var item in tickets)
            if(item.Value.Until<=now) tickets.TryRemove(item.Key,out _);
        var ticket=Guid.NewGuid().ToString("N");
        tickets[ticket]=(lobby,now+60000);
        return ticket;
    }
    public Lobby Redeem(string ticket)=>ticket!=null && tickets.TryRemove(ticket,out var pair) &&
        pair.Until>Environment.TickCount64 ? pair.Room : null;
}

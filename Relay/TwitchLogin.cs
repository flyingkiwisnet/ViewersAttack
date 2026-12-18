using System.Collections.Concurrent;
using System.Net.Http.Headers;
using System.Security.Cryptography;
using System.Text;
using System.Text.Json;
using Microsoft.AspNetCore.WebUtilities;

internal sealed class TwitchLogin(string clientId,string secret,string origin,HttpClient http)
{
    private const string Provider="https://id.twitch.tv/oauth2/";
    private const string SessionCookie="va_twitch";
    private string Callback=>origin+"/auth/callback";
    private record Flow(string Lobby,string Verifier,string Browser,long Until);
    private record Session(Account Account,string Token,long Until,long Check)
    {
        public readonly SemaphoreSlim Gate=new(1);
    }
    private readonly ConcurrentDictionary<string,Flow> flows=new();
    private readonly ConcurrentDictionary<string,Session> sessions=new();
    public bool Enabled=>!string.IsNullOrWhiteSpace(clientId);
    private static string RandomKey()=>WebEncoders.Base64UrlEncode(RandomNumberGenerator.GetBytes(32));
    private static long Now=>Environment.TickCount64;
    private CookieOptions Cookie(int minutes)=>new(){
        Secure=origin.StartsWith("https://"),HttpOnly=true,SameSite=SameSiteMode.Lax,Path="/",MaxAge=TimeSpan.FromMinutes(minutes)
    };
    private static string Viewer(string code)=>"/?viewer&lobby="+code;
    public IResult Begin(HttpContext context,Lobby lobby)
    {
        if(!Enabled || lobby==null)return Results.NotFound();
        foreach(var (key,item) in flows)if(item.Until<=Now)flows.TryRemove(key,out _);
        foreach(var (key,item) in sessions)if(item.Until<=Now)sessions.TryRemove(key,out _);
        string state=RandomKey(), verifier=RandomKey(), browser=RandomKey();
        flows[state]=new(lobby.Code,verifier,browser,Now+300000);
        context.Response.Cookies.Append("va_flow_"+state,browser,Cookie(5));
        return Results.Redirect(QueryHelpers.AddQueryString(Provider+"authorize",new Dictionary<string,string>{
            ["response_type"]="code",["client_id"]=clientId,["redirect_uri"]=Callback,
            ["scope"]="openid",["state"]=state,["code_challenge_method"]="S256",
            ["code_challenge"]=WebEncoders.Base64UrlEncode(SHA256.HashData(Encoding.ASCII.GetBytes(verifier)))
        }));
    }

    private async Task<(Account User,long Until)> Validate(string token)
    {
        using var request=new HttpRequestMessage(HttpMethod.Get,Provider+"validate");
        request.Headers.Authorization=new AuthenticationHeaderValue("OAuth",token);
        using var response=await http.SendAsync(request);
        response.EnsureSuccessStatusCode();
        var info=await response.Content.ReadFromJsonAsync<JsonElement>();
        string id=info.GetProperty("user_id").GetString(), login=info.GetProperty("login").GetString();
        int ttl=info.GetProperty("expires_in").GetInt32();
        if(info.GetProperty("client_id").GetString()!=clientId||ttl<=0||
            string.IsNullOrWhiteSpace(id)||string.IsNullOrWhiteSpace(login)) throw new InvalidDataException();
        return (new(id,login),Now+Math.Min(ttl,28800)*1000L);
    }

    public async Task<IResult> Finish(HttpContext context)
    {
        var q=context.Request.Query;
        string state=q["state"].ToString();
        if(!flows.TryGetValue(state,out var flow)||flow.Until<=Now||
            context.Request.Cookies["va_flow_"+state]!=flow.Browser||!flows.TryRemove(state,out _))
            return Results.Redirect("/?loginFailed");
        context.Response.Cookies.Delete("va_flow_"+state,new CookieOptions{Path="/"});
        var back=Viewer(flow.Lobby);
        if(string.IsNullOrEmpty(q["code"]))return Results.Redirect(back+"&loginFailed");
        try
        {
            var fields=new Dictionary<string,string>{
                ["client_id"]=clientId,["redirect_uri"]=Callback,["grant_type"]="authorization_code",
                ["code"]=q["code"],["code_verifier"]=flow.Verifier
            };
            if(!string.IsNullOrEmpty(secret))fields["client_secret"]=secret;
            using var response=await http.PostAsync(Provider+"token",new FormUrlEncodedContent(fields));
            response.EnsureSuccessStatusCode();
            var token=(await response.Content.ReadFromJsonAsync<JsonElement>()).GetProperty("access_token").GetString();
            var (account,until)=await Validate(token);
            var key=RandomKey();
            Logout(context);
            sessions[key]=new(account,token,until,Now+3300000);
            context.Response.Cookies.Append(SessionCookie,key,Cookie(480));
            return Results.Redirect(back);
        }
        catch(Exception){return Results.Redirect(back+"&loginFailed");}
    }

    public async Task<Account> Current(HttpContext c)
    {
        var key=c.Request.Cookies[SessionCookie];
        if(key==null||!sessions.TryGetValue(key,out var session))return null;
        if(session.Until<=Now){sessions.TryRemove(key,out _);return null;}
        if(session.Check>Now)return session.Account;
        await session.Gate.WaitAsync();
        try
        {
            if(!sessions.TryGetValue(key,out var active))return null;
            if(active.Check>Now)return active.Account;
            var (account,until)=await Validate(active.Token);
            if(account.Id!=active.Account.Id)throw new InvalidDataException();
            var next=active with {Account=account,Until=Math.Min(until,active.Until),Check=Now+3300000};
            return sessions.TryUpdate(key,next,active)?account:null;
        }
        catch(Exception){sessions.TryRemove(key,out _);return null;}
        finally{session.Gate.Release();}
    }
    public void Logout(HttpContext c)
    {
        if(c.Request.Cookies[SessionCookie] is string key)sessions.TryRemove(key,out _);
        c.Response.Cookies.Delete(SessionCookie,new CookieOptions{Path="/"});
    }
}

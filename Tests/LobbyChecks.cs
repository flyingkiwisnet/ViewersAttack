using System.Net;
using System.Net.Http.Json;
using Microsoft.AspNetCore.Http;
using Microsoft.AspNetCore.WebUtilities;
using System.Security.Cryptography;
using System.Text;
using System.Text.Json;

internal static class LobbyChecks
{
    static void Check(bool ok,string reason){if(!ok)throw new Exception(reason);}
    static JsonElement Json(object o)=>JsonSerializer.SerializeToElement(o,JsonSerializerOptions.Web);
    private sealed class Provider : HttpMessageHandler
    {
        public string Challenge;
        public bool WrongClient;
        protected override async Task<HttpResponseMessage> SendAsync(HttpRequestMessage request,CancellationToken token)
        {
            if(request.RequestUri.AbsolutePath=="/oauth2/token")
            {
                var form=QueryHelpers.ParseQuery(await request.Content.ReadAsStringAsync(token));
                Check(!form.ContainsKey("client_secret") && form["code"]=="testcode","public code exchange");
                Check(Challenge==WebEncoders.Base64UrlEncode(SHA256.HashData(Encoding.ASCII.GetBytes(form["code_verifier"]))),"verifier");
                return new(HttpStatusCode.OK){Content=JsonContent.Create(new { access_token="fixture" })};
            }
            Check(request.RequestUri.AbsolutePath=="/oauth2/validate" && request.Headers.Authorization.Parameter=="fixture","validate");
            return new(HttpStatusCode.OK){Content=JsonContent.Create(new {
                client_id=WrongClient?"other":"client",user_id="234",login="real",expires_in=3600 })};
        }
    }

    public static async Task Run()
    {
        var provider=new Provider();
        var login=new TwitchLogin("client",null,"http://localhost:47831",new HttpClient(provider));
        var rooms=new Lobbies(Path.GetTempPath());
        var room=rooms.Demo();
        string ticket=rooms.Launch(room);
        Check(rooms.Redeem(ticket)==room && rooms.Redeem(ticket)==null,"one-time launch");
        var second=rooms.Demo();
        var context=new DefaultHttpContext();
        room.Grant(context);
        var host=new DefaultHttpContext();
        host.Request.Headers.Cookie=context.Response.Headers.SetCookie.First().Split(';')[0];
        Check(room.Owns(host)&&!second.Owns(host),"isolated host");
        foreach(bool wrong in new[]{false,true})
        {
            provider.WrongClient=wrong;
            var start=new DefaultHttpContext();
            var redirect=(Microsoft.AspNetCore.Http.HttpResults.RedirectHttpResult)login.Begin(start,room);
            var query=QueryHelpers.ParseQuery(new Uri(redirect.Url).Query);
            provider.Challenge=query["code_challenge"];
            var callback=new DefaultHttpContext();
            callback.Request.QueryString=new QueryString("?code=testcode&state="+query["state"]);
            var unbound= (Microsoft.AspNetCore.Http.HttpResults.RedirectHttpResult)await login.Finish(callback);
            Check(unbound.Url=="/?loginFailed","browser binding");
            callback.Request.Headers.Cookie=start.Response.Headers.SetCookie.First().Split(';')[0];
            var result=(Microsoft.AspNetCore.Http.HttpResults.RedirectHttpResult)await login.Finish(callback);
            Check(result.Url=="/?viewer&lobby="+room.Code+(wrong?"&loginFailed":""),"login result");
            if(wrong)continue;
            var browser=new DefaultHttpContext();
            browser.Request.Headers.Cookie=callback.Response.Headers.SetCookie.Last().Split(';')[0];
            var user=await login.Current(browser);
            Check(user?.Id=="234","account");
            var join=new ViewerInput(null,"forged","join","",0,0,0,0);
            var viewer=Json(room.Room.View(join,user));
            string key=viewer.GetProperty("key").GetString();
            Check(viewer.GetProperty("name").GetString()=="real"&&room.Room.Matches(key,user)&&
                !room.Room.Matches(key,null)&&!second.Room.Matches(key,user),"identity isolation");
            Check(Json(room.Room.View(join,user)).GetProperty("duplicate").GetBoolean(),"duplicate");
            var id=Json(room.Room.Host(new("poll",0,0,false,0))).GetProperty("roster")[0].GetProperty("id").GetString();
            room.Room.Host(new("block",0,0,false,0,id));
            room.Room.View(join with { Key=key,Action="leave" },user);
            Check(Json(room.Room.View(join,user with {Login="renamed"})).GetProperty("blocked").GetBoolean(),"stable moderation");
            login.Logout(browser);
            Check(await login.Current(browser)==null,"logout");
        }
        Console.WriteLine("Lobby pairing and Twitch fixture PASS");
    }
}

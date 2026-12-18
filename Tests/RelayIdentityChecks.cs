using ViewersAttack;
using System.Net;

internal static class RelayIdentityChecks
{
    internal static void Run()
    {
        var secret = Guid.NewGuid().ToString("N");
        var local = RelayIdentity.Address("http://localhost:47831/");
        var other = RelayIdentity.Address("https://example.org");
        var configured = RelayIdentity.Address(null);
        var key = RelayIdentity.Key(secret, local);
        if (RelayIdentity.Address("http://example.org") != null ||
            RelayIdentity.Address("https://example.org/unexpected") != null ||
            RelayIdentity.Address("https://user@localhost") != null ||
            RelayIdentity.Key(secret, null) != null ||
            configured != null && RelayIdentity.Key(secret, configured) != secret ||
            local != RelayIdentity.Loopback || other == null || key == secret ||
            !Guid.TryParseExact(key, "N", out _) || key != RelayIdentity.Key(secret, local) ||
            key == RelayIdentity.Key(secret, other) || secret == RelayIdentity.Key(secret, other))
            throw new Exception("Relay identity isolation failed");
        Console.WriteLine("Relay origin and key isolation PASS");
        if (RelayIdentity.Resolve("", null) != configured ||
            RelayIdentity.Resolve(other, null) != other ||
            RelayIdentity.Resolve(local, other) != other ||
            RelayIdentity.Resolve(other, "http://unsafe.example") != null ||
            RelayIdentity.Resolve("invalid", null) != null ||
            RelayIdentity.Custom("  HTTPS://EXAMPLE.ORG:443/ ") != other)
            throw new Exception("Saved server or launcher precedence failed");
        foreach (var invalid in new[] { "", " ", "https://", local, "https://host:0", "https://host:65536",
            "http://other.example", "https://host/../", "https://host?key=1", "https://host#ticket",
            "https://host\\else", "https://@host", "https://host\n.invalid" })
            if (RelayIdentity.Custom(invalid) != null) throw new Exception("Invalid custom address accepted");

        var prior = new RelayEndpoint(local, secret);
        var next = new RelayEndpoint(RelayIdentity.Custom("https://example.org:8443/"), secret);
        if (prior.ControlUri.AbsoluteUri != "ws://127.0.0.1:47831/ws?control=1" ||
            next.ControlUri.AbsoluteUri != "wss://example.org:8443/ws?control=1" ||
            prior.Session == next.Session || prior.Key == next.Key || next.Key == secret)
            throw new Exception("Control endpoint isolation failed");
        foreach (var endpoint in new[] { prior, next, prior })
        foreach (var path in new[] { "/pair", "/game", "/media" })
        {
            using var request = endpoint.Request(path);
            if (request.RequestUri.AbsoluteUri != endpoint.Origin + path ||
                request.Headers.GetValues("X-VA-Game").Single() != RelayIdentity.Key(secret, endpoint.Origin))
                throw new Exception("Cross-server credential mismatch");
        }
        CheckProbe(other, """{"origin":"https://example.org","local":false,"twitch":true,"hosting":true,"hostRestricted":true}""", "approved");
        CheckProbe(other, """{"origin":"https://example.org","local":false,"twitch":true,"hosting":true}""", "enabled");
        CheckProbe(other, """{"origin":"https://example.org","local":false,"twitch":false,"hosting":false}""", "disabled");
        CheckProbe(local, """{"origin":"http://localhost:47831","local":true,"twitch":false}""", "Local relay reachable");
        CheckProbe(other, """{"origin":"https://wrong.example","local":false,"twitch":true,"hosting":true}""", "matching");
        CheckProbe(other, "<html></html>", "matching");
        CheckProbe(other, "{}", "matching");
        CheckProbe(other, "", "HTTP 302", HttpStatusCode.Redirect);
        Console.WriteLine("Relay settings, isolated HTTP and WebSocket destinations, anonymous connection test PASS");
    }

    private static void CheckProbe(string origin, string json, string expected, HttpStatusCode status = HttpStatusCode.OK)
    {
        using var client = new HttpClient(new FakeRelay(origin, json, status));
        var result = RelayCheck.Test(origin, client).GetAwaiter().GetResult();
        if (!result.Contains(expected)) throw new Exception("Unexpected connection test result: " + result);
    }

    private sealed class FakeRelay(string origin, string json, HttpStatusCode status) : HttpMessageHandler
    {
        protected override Task<HttpResponseMessage> SendAsync(HttpRequestMessage request, CancellationToken cancellationToken)
        {
            if (request.Method != HttpMethod.Get || request.RequestUri.AbsoluteUri != origin + "/info" ||
                request.Content != null || request.Headers.Any())
                throw new Exception("Draft relay probe must be anonymous");
            return Task.FromResult(new HttpResponseMessage(status) { Content = new StringContent(json) });
        }
    }
}

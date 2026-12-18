using System.Net.Http;
using System.Security.Cryptography;
using System.Text;
using System.Text.Json;

namespace ViewersAttack;

// The public source build has no preset operator. A bad override must fail closed.
internal static partial class RelayIdentity
{
    internal const string Loopback = "http://127.0.0.1:47831";
    internal static string DefaultOrigin()
    {
        string origin = null;
        SetHostedDefault(ref origin);
        return origin;
    }

    static partial void SetHostedDefault(ref string origin);

    internal static string Resolve(string saved, string launchOverride) =>
        Address(string.IsNullOrEmpty(launchOverride) ? saved : launchOverride);

    internal static string Custom(string value)
    {
        value = value?.Trim().TrimEnd('/');
        if (string.IsNullOrEmpty(value) || value.Length > 300 ||
            !value.StartsWith("https://", StringComparison.OrdinalIgnoreCase) ||
            value.IndexOfAny(['/', '\\', '@', '?', '#', '%'], 8) >= 0 ||
            !Uri.TryCreate(value, UriKind.Absolute, out var uri) ||
            !uri.IsWellFormedOriginalString() || uri.Host.Length == 0 || uri.Port == 0)
            return null;
        return uri.GetLeftPart(UriPartial.Authority);
    }

    internal static string Address(string value)
    {
        if (string.IsNullOrEmpty(value)) return DefaultOrigin();
        value = value.Trim().TrimEnd('/');
        if (value == Loopback || value == "http://localhost:47831") return Loopback;
        return Custom(value);
    }

    internal static string Key(string secret, string origin)
    {
        if (origin == null) return null;
        // Preserve existing Workshop links. A local test server or another
        // operator must never receive the hosted installation credential.
        if (origin == DefaultOrigin()) return secret;
        byte[] hash = HMACSHA256.HashData(Convert.FromHexString(secret),
            Encoding.UTF8.GetBytes("ViewersAttack/relay/v1/" + origin));
        return Convert.ToHexStringLower(hash.AsSpan(0,16));
    }
}

// Capture credentials and destination together before dispatching background work.
internal sealed class RelayEndpoint(string origin, string secret)
{
    internal readonly string Origin = origin;
    internal readonly string Key = RelayIdentity.Key(secret, origin);
    internal readonly string Session = Guid.NewGuid().ToString("N");
    internal bool Local => Origin == RelayIdentity.Loopback;
    internal Uri ControlUri => new UriBuilder(Origin)
        { Scheme = Local ? "ws" : "wss", Path = "/ws", Query = "control=1" }.Uri;

    internal HttpRequestMessage Request(string path)
    {
        if (Origin == null) throw new InvalidOperationException("No relay selected.");
        var message = new HttpRequestMessage(HttpMethod.Post, Origin + path);
        message.Headers.Add("X-VA-Game", Key);
        return message;
    }
}

internal static class RelayCheck
{
    private static readonly HttpClient Client = new(new HttpClientHandler
        { AllowAutoRedirect = false, UseProxy = false, UseCookies = false })
        { Timeout = TimeSpan.FromSeconds(6), MaxResponseContentBufferSize = 16384 };

    // Testing a draft address must never send the installation key or initiate pairing.
    internal static async Task<string> Test(string origin, HttpClient client = null)
    {
        const string mismatch = "This address did not return matching Viewers Attack! relay information.";
        try
        {
            using var response = await (client ?? Client).GetAsync(origin + "/info").ConfigureAwait(false);
            if (!response.IsSuccessStatusCode) return $"Server returned HTTP {(int)response.StatusCode}. Check the address and proxy.";
            using var json = JsonDocument.Parse(await response.Content.ReadAsByteArrayAsync().ConfigureAwait(false));
            var root = json.RootElement;
            bool Flag(string key) => root.TryGetProperty(key, out var flag) && flag.ValueKind == JsonValueKind.True;
            bool HasFlag(string key) => root.TryGetProperty(key, out var flag) &&
                flag.ValueKind is JsonValueKind.True or JsonValueKind.False;
            if (root.ValueKind != JsonValueKind.Object || !root.TryGetProperty("origin", out var configured) ||
                configured.ValueKind != JsonValueKind.String || string.IsNullOrEmpty(configured.GetString()) ||
                RelayIdentity.Address(configured.GetString()) != origin ||
                !HasFlag("local") || Flag("local") != (origin == RelayIdentity.Loopback) ||
                !HasFlag("twitch")) return mismatch;
            if (Flag("local")) return "Local relay reachable.";
            if (!HasFlag("hosting")) return mismatch;
            if (!Flag("hosting") || !Flag("twitch")) return "Relay reachable. Twitch hosting is disabled.";
            return Flag("hostRestricted") ? "Relay reachable. Only approved Twitch accounts can host." :
                "Relay reachable. Twitch hosting is enabled.";
        }
        catch (JsonException) { return mismatch; }
        catch (OperationCanceledException) { return "Connection timed out. Check the server address."; }
        catch (HttpRequestException) { return "Cannot reach the relay. Check the address and certificate."; }
    }
}

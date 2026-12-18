using System.Security.Cryptography;
using System.Text;

namespace ViewersAttack;

// The public source build has no operator endpoint. The local launcher or
// a host sets VA_PUBLIC_ORIGIN explicitly. A bad override must fail closed.
internal static partial class RelayIdentity
{
    internal const string Loopback = "http://127.0.0.1:47831";
    private static string DefaultOrigin()
    {
        string origin = null;
        SetHostedDefault(ref origin);
        return origin;
    }

    static partial void SetHostedDefault(ref string origin);

    internal static string Address(string value)
    {
        if (string.IsNullOrEmpty(value)) return DefaultOrigin();
        value = value.TrimEnd('/');
        if (value == Loopback || value == "http://localhost:47831") return Loopback;
        if (Uri.TryCreate(value, UriKind.Absolute, out var uri) && uri.Scheme == "https" &&
            uri.GetLeftPart(UriPartial.Authority) == value && uri.UserInfo == "") return value;
        return null;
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

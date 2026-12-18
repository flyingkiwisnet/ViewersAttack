using ViewersAttack;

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
    }
}

using RimWorld;
using Verse;

namespace ViewersAttack;

public sealed partial class RaidLink
{
    // RimWorld may construct more than one set of components while loading.
    // Consume the one-shot flag only on the final game, never in a constructor.
    internal static bool TestNextSignup;
    internal static bool Hosted => Relay != null && !Local;
    internal bool SignupTest { get; private set; }
    private string gameKey = RelayIdentity.Key(Integration.LobbySecret, Relay);
    private string linkID;
    private Task<bool> disconnecting;
    internal bool CanDisconnect => linkID != null && disconnecting == null && pairing == null;

    public override void LoadedGame() => SelectIdentity();
    public override void StartedNewGame() => SelectIdentity();

    private void SelectIdentity()
    {
        if (!TestNextSignup || Local) return;
        TestNextSignup = false;
        SignupTest = true;
        gameKey = Guid.NewGuid().ToString("N");
        LobbyStatus = "Signup test. Disconnect before leaving this colony.";
    }

    internal void ConfirmDisconnect()
    {
        if (!CanDisconnect) return;
        string current = linkID;
        Find.WindowStack.Add(Dialog_MessageBox.CreateConfirmation(
            SignupTest
                ? "Close the test lobby and return all raiders to AI? Reload your colony to use your normal identity."
                : "Close the lobby for everyone and return all raiders to AI? Your Twitch sign-in stays active. Lobby settings are kept for 30 days without a game connection.",
            () =>
            {
                if (!CanDisconnect || current != linkID) return;
                // Release control on the game thread even if the relay goes offline.
                ClearLink();
                disconnecting = Disconnect(current);
                Status = "Disconnecting game…";
                LobbyStatus = "Waiting for the relay to confirm.";
            }, destructive: true, title: "Disconnect game?"));
    }

    private async Task<bool> Disconnect(string id)
    {
        using var request = Request("/pair");
        request.Headers.Add("X-VA-Disconnect", id);
        using var response = await Client.SendAsync(request).ConfigureAwait(false);
        return response.StatusCode == System.Net.HttpStatusCode.NoContent;
    }

    private void ClearLink()
    {
        linked = false;
        Stop();
        report = null;
        immediateMin = 0;
        overlayUpdated = -10000;
        match = null;
        shouldCheck = false;
        checkUntil = checkAfter = 0;
        nextSend = 0;
        Interlocked.Exchange(ref lostLink, 0);
    }

    private void PollDisconnect()
    {
        if (!disconnecting.IsCompleted) return;
        bool ok = disconnecting.IsCompletedSuccessfully && disconnecting.Result;
        _ = disconnecting.Exception;
        disconnecting = null;
        Status = "Game disconnected.";
        if (ok) linkID = null;
        LobbyStatus = ok ? (SignupTest ? "Test lobby closed. Reload your colony for normal signup." : "Lobby closed. Open it again to reconnect.") :
            "Game stopped sending. Relay did not confirm. Retry Disconnect game or check the host console.";
        Messages.Message(LobbyStatus, ok ? MessageTypeDefOf.TaskCompletion : MessageTypeDefOf.RejectInput, historical:false);
    }
}

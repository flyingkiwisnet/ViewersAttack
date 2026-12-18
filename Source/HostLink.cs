using RimWorld;
using Verse;

namespace ViewersAttack;

public sealed partial class RaidLink
{
    // RimWorld may construct more than one set of components while loading.
    // Consume the one-shot flag only on the final game, never in a constructor.
    internal static bool TestNextSignup;
    internal static bool Hosted => Integration.ActiveRelay != null && Integration.ActiveRelay != RelayIdentity.Loopback;
    internal bool SignupTest { get; private set; }
    private Task<bool> closingOldLobby;
    private string linkID;
    private Task<bool> disconnecting;
    internal bool CanDisconnect => linkID != null && disconnecting == null && pairing == null;

    public override void LoadedGame() => SelectIdentity();
    public override void StartedNewGame() => SelectIdentity();

    private void SelectIdentity()
    {
        if (!TestNextSignup || Local || Relay == null) return;
        TestNextSignup = false;
        SignupTest = true;
        transport = new(Relay, Guid.NewGuid().ToString("N"));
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
                disconnecting = Disconnect(transport.Endpoint, current);
                Status = "Disconnecting game…";
                LobbyStatus = "Waiting for the relay to confirm.";
            }, destructive: true, title: "Disconnect game?"));
    }

    private static async Task<bool> Disconnect(RelayEndpoint endpoint, string id)
    {
        using var request = endpoint.Request("/pair");
        request.Headers.Add("X-VA-Disconnect", id);
        using var response = await Client.SendAsync(request).ConfigureAwait(false);
        return response.StatusCode == System.Net.HttpStatusCode.NoContent;
    }

    internal void SwitchRelay(string origin)
    {
        var old = transport;
        var previousLink = linkID;
        ClearLink();
        old.Stop.Cancel();
        if (previousLink != null)
            closingOldLobby = disconnecting ?? Disconnect(old.Endpoint, previousLink);
        disconnecting = null;
        linkID = null;
        check = null;
        pairing = null;
        uploading.Clear();
        uploadFailures = 0;
        lastSuccess = slowUntil = retryControl = sentSequence = appliedSequence = 0;
        SignupTest = false;
        transport = new(origin, Integration.LobbySecret);
        linked = Local;
        shouldCheck = origin != null && !Local;
        Status = IdleStatus(origin);
        LobbyStatus = LobbyHint(origin);
    }

    private void CheckOldLobby()
    {
        if (closingOldLobby?.IsCompleted != true) return;
        bool closed = closingOldLobby.IsCompletedSuccessfully && closingOldLobby.Result;
        _ = closingOldLobby.Exception;
        closingOldLobby = null;
        if (!closed)
            Messages.Message("Relay changed. The previous server did not confirm disconnection. Check its host console.",
                MessageTypeDefOf.RejectInput, historical: false);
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
        Interlocked.Exchange(ref transport.LostLink, 0);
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

using UnityEngine;
using Verse;

namespace ViewersAttack;

public sealed partial class RaidLink
{
    private int immediateMin, readyViewers;
    private long queueSeen, invitationStarted, invitationReply, displayedDeadline;
    private bool inviting, ownsPause;
    private Deployment deployment;
    private long deploymentSeen;

    private bool CanInvite(int count) => immediateMin > 0 && count >= immediateMin &&
        clock.ElapsedMilliseconds - queueSeen < 2500;

    private void BeginInvitation()
    {
        immediateMin = readyViewers = 0;
        invitationStarted = invitationReply = clock.ElapsedMilliseconds;
        displayedDeadline = nextSend = 0;
        inviting = true;
        var ticks = Find.TickManager;
        // A raid letter may already have paused the game. Leave that pause alone.
        if (ticks.CurTimeSpeed != TimeSpeed.Paused)
        {
            ticks.Pause();
            ownsPause = ticks.CurTimeSpeed == TimeSpeed.Paused;
        }
        if (!ticks.Paused) Finish("Could not pause for immediate raid.");
    }

    private void CheckInvitation(long now)
    {
        if (now - invitationReply > 2500 || now - invitationStarted > 47000)
            Finish("Ready check timed out. AI is handling this raid.");
        else if (Find.TickManager.CurTimeSpeed != TimeSpeed.Paused && !Find.TickManager.ForcePaused)
            StartAssault();
    }

    private void ReadInvitation(Reply reply)
    {
        invitationReply = clock.ElapsedMilliseconds;
        readyViewers = reply.ReadyCount;
        int loading = reply.Deploy?.WaitMs ?? 0;
        displayedDeadline = invitationReply + Math.Max(loading, Math.Max(reply.ReadyMs, reply.BriefMs));
        if (reply.ReadyMs > 0 || loading > 0 ||
            reply.BriefMs > 0 && (controls.Count > 0 || landing != null)) return;
        if (landing != null && readyViewers > 0) EndInvitation();
        else if (controls.Count == 0) Finish("No viewers available. AI is handling this raid.");
        else StartAssault();
    }

    private void StartAssault()
    {
        // An assault frame also closes an unfinished draw on the relay.
        attacking = landing == null;
        EndInvitation();
        foreach (var order in controls.Values) order.Update();
    }

    private void EndInvitation()
    {
        if (!inviting) return;
        inviting = false;
        nextSend = 0;
        bool resume = ownsPause;
        ownsPause = false;
        if (resume && game == Current.Game && Find.TickManager.CurTimeSpeed == TimeSpeed.Paused)
            Find.TickManager.TogglePaused();
    }

    public override void GameComponentOnGUI()
    {
        if (game != Current.Game || Find.WindowStack.WindowsForcePause) return;
        if (Integration.ShowOverlay) DrawLobbyOverlay();
        if (!inviting) return;
        float x = (UI.screenWidth - 430f) / 2f;
        int seconds = (int)Math.Ceiling(Math.Max(0, displayedDeadline - clock.ElapsedMilliseconds) / 1000d);
        string status = displayedDeadline == 0 ? "Contacting lobby…" :
            deployment is { WaitMs: > 0 } ? $"Loading terrain · up to {seconds}s" :
            deployment != null || controls.Count > 0 ? $"Planning · {seconds}s" :
            $"{readyViewers} ready · {landing?.Pawns.Count ?? roster.Count} raiders · {seconds}s";
        float offset = deployment == null ? 0f : 32f;
        // Leave room for the name labels below the lowest portrait row.
        float y = 92f;
        var bar = Find.ColonistBar;
        foreach (var pos in bar.DrawLocs)
            y = Math.Max(y, pos.y + bar.Size.y + 32f);
        y = Math.Clamp(y, 0f, Math.Max(0f, UI.screenHeight - 110f - offset));
        Widgets.DrawWindowBackground(new Rect(x, y, 430, 98+offset));
        if (deployment is { } d)
            Widgets.Label(new Rect(x+12, y+36, 406, 30),
                $"Gear {d.Equipped}/{d.Assigned}   ·   Terrain {d.Terrain}%   ·   Loaded {d.Loaded}/{d.Assigned}");
        Widgets.Label(new Rect(x+12, y+8, 406, 26), "Viewers Attack!   " + status);
        if (Widgets.ButtonText(new Rect(x+12, y+42+offset, 196, 40), ownsPause ? "Start now" : "Close check"))
            StartAssault();
        else if (Widgets.ButtonText(new Rect(x+220, y+42+offset, 198, 40), "Skip viewer participation"))
            Finish("Host skipped this raid.");
    }
}

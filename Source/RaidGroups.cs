using RimWorld;
using Verse;
using Verse.AI.Group;

namespace ViewersAttack;

public sealed partial class RaidLink
{
    // A pawn cannot transfer viewer control to another incident by changing lords.
    private readonly Dictionary<int, Lord> origins = new();
    private sealed record Landing(Map Map, List<Pawn> Pawns, bool Immediate, int Deadline);
    private Landing landing;
    private bool awaitingLandingReply;
    private readonly HashSet<int> previewIds = new();

    private Raider IncomingPassenger(Pawn p)
    {
        int id = p.thingIDNumber;
        Scan preview = null;
        // Use the carrier's destination until the real pawn is available. Only
        // send a visibility mask, with no contacts, tactical metadata or audio.
        if (previewIds.Contains(id) && p.SpawnedParentOrMe is { } carrier && carrier.Map == landing.Map)
        {
            var origin = carrier.Position;
            var map = landing.Map;
            int radius = Integration.SightRadius, width = 2 * radius + 1;
            var mask = new char[width * width];
            int i = 0;
            for (int z = radius; z >= -radius; z--)
            for (int x = -radius; x <= radius; x++)
            {
                var cell = new IntVec3(origin.x + x, 0, origin.z + z);
                mask[i++] = x*x + z*z <= radius*radius && cell.InBounds(map)
                    && (GenSight.LineOfSight(origin, cell, map, skipFirstCell: true)
                        || WallSight.Exposed(origin, cell, map, radius) != null) ? '.' : '?';
            }
            preview = new Scan(origin.x, origin.z, new string(mask), [], Shots: []);
        }
        return new Raider(id, p.LabelShort, "Incoming", preview, Group: origins[id].loadID);
    }

    private void OpenRaid(bool immediate)
    {
        participants.Clear();
        report = null;
        releaseReason = null;
        raid = Guid.NewGuid().ToString("N");
        nextSend = 0;
        if (immediate) BeginInvitation();
    }

    private static bool Preparing(Pawn pawn) => pawn.GetLord()?.CurLordToil is LordToil_Stage;
    private string Objective
    {
        get
        {
            if (roster.Count == 0) return Mission.Assault;
            string first = MissionFor(roster[0].GetLord());
            return roster.Any(p => MissionFor(p.GetLord()) != first) ? "Mixed objectives" : first;
        }
    }

    internal void Observe(Map map, List<Pawn> pawns, bool immediate, bool pods, int openDelay)
    {
        if (!linked || HasRaid || landing != null) return;
        var candidates = pawns.Where(p => p.RaceProps.Humanlike && !p.Dead &&
            (p.Spawned || pods && p.ParentHolder is ActiveTransporterInfo)).ToList();
        if (candidates.Count == 0) return;
        foreach (var p in candidates) origins[p.thingIDNumber] = p.GetLord();
        landing = new(map, candidates, immediate, Find.TickManager.TicksGame + Math.Max(0, openDelay) + 1200);
        // Start the real-time clock even when the raid letter already paused the game.
        if (pods && candidates.Any(p => !p.Spawned))
        {
            if (immediate && !CanInvite(candidates.Count))
            {
                landing = null;
                origins.Clear();
                return;
            }
            OpenRaid(immediate);
        }
        if (landing != null) CheckLanding();
    }

    private void CheckLanding()
    {
        var batch = landing;
        int tick = Find.TickManager.TicksGame;
        bool waiting = batch.Pawns.Any(p => !p.Dead && !p.Spawned && p.ParentHolder is ActiveTransporterInfo);
        if (waiting && tick < batch.Deadline && Find.Maps.Contains(batch.Map))
        {
            // Allow staggered openings, but don't hold the whole raid for a stuck pod.
            if (batch.Pawns.Any(p => p.Spawned) && batch.Deadline > tick + 60)
                landing = batch with { Deadline = tick + 60 };
            return;
        }
        landing = null;
        previewIds.Clear();
        if (Find.Maps.Contains(batch.Map))
            foreach (var p in batch.Pawns)
            {
                var lord = origins[p.thingIDNumber];
                if (p.Map != batch.Map || p.GetLord() != lord || !Orders.Available(p) ||
                    !batch.Map.lordManager.lords.Contains(lord) || p.Faction != lord.faction) continue;
                if (batch.Immediate ? lord.CurLordToil is LordToil_AssaultColony : lord.CurLordToil is LordToil_Stage)
                    roster.Add(p);
            }
        if (HasRaid)
        {
            if (roster.Count == 0)
            {
                Finish("No eligible raiders landed.");
                return;
            }
            // Ignore replies to airborne frames. Keep the same draw and cache.
            appliedSequence = sentSequence;
            awaitingLandingReply = true;
            nextSend = 0;
            if (batch.Immediate) StartAssault();
            return;
        }
        if (roster.Count == 0 || batch.Immediate && !CanInvite(roster.Count))
        {
            origins.Clear();
            roster.Clear();
            return;
        }
        OpenRaid(batch.Immediate);
    }

    private void CheckRaid()
    {
        if (!HasRaid || landing != null) return;
        bool retreat = false;
        for (int i = roster.Count - 1; i >= 0; i--)
        {
            var p = roster[i];
            var lord = origins[p.thingIDNumber];
            var toil = lord.CurLordToil;
            bool active = toil is LordToil_AssaultColony or LordToil_StealCover or LordToil_KidnapCover;
            if ((active || toil is LordToil_Stage) && p.GetLord() == lord && p.Faction == lord.faction
                && (Orders.Available(p) || Orders.JumpFlight(p) != null)
                && p.MapHeld is { } map && Find.Maps.Contains(map) && map.lordManager.lords.Contains(lord))
            {
                // Close the shared draw once. Other groups may still be preparing.
                if (active && !inviting && !attacking)
                {
                    // A prepared raid already had planning time. Only stop the clock
                    // at the transition if the assigned viewers are still loading.
                    if (controls.Count > 0 && deployment != null &&
                        (!deployment.Ready || deployment.Assigned != controls.Count || clock.ElapsedMilliseconds-deploymentSeen>1500))
                    {
                        appliedSequence=sentSequence;
                        BeginInvitation();
                        if (!HasRaid) return;
                    }
                    else attacking = true;
                }
                continue;
            }
            retreat |= toil is LordToil_PanicFlee or LordToil_ExitMap;
            if (controls.Remove(p.thingIDNumber, out var previous)) previous.Release();
            origins.Remove(p.thingIDNumber);
            roster.RemoveAt(i);
        }
        if (roster.Count == 0) Finish(retreat ? "Raiders are retreating. AI is handling the withdrawal."
            : "No eligible raiders remain in this raid. Control released.");
    }
}

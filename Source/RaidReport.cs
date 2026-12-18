using HarmonyLib;
using RimWorld;
using Verse;

namespace ViewersAttack;

[HarmonyPatch(typeof(Pawn), nameof(Pawn.ExitMap))]
internal static class RaidExit
{
    static void Prefix(Pawn __instance, out Pickup __state) => __state = Orders.Cargo(__instance);

    static void Postfix(Pawn __instance, Pickup __state)
    {
        if (!__instance.Spawned) Current.Game?.GetComponent<RaidLink>()?.Exited(__instance, __state);
    }
}

public sealed partial class RaidLink
{
    private sealed class Participant(Pawn pawn, string viewer)
    {
        internal readonly Pawn Actor = pawn;
        internal readonly string Viewer = viewer, Name = pawn.LabelShort;
        internal int Orders;
        internal bool Exited;
        internal string Extraction;
    }
    private readonly Dictionary<int, Participant> participants = new();
    private RaidReport report;
    public string LastReport { get; private set; }

    internal void Exited(Pawn pawn, Pickup cargo)
    {
        bool assigned = participants.TryGetValue(pawn.thingIDNumber, out var entry);
        if (assigned)
        {
            entry.Exited = true;
            if (cargo != null) entry.Extraction = cargo.Delivered();
        }
        if (cargo?.Action == "rescue" && participants.TryGetValue(cargo.Id,out var passenger))
        {
            passenger.Exited = true;
            passenger.Extraction = "Rescued by " + (assigned ? entry.Name : pawn.LabelShort);
        }
    }

    private RaidReport Snapshot(string reason)
    {
        if (participants.Count == 0) return null;
        var rows = new List<Outcome>();
        foreach (var (id, entry) in participants)
        {
            var p = entry.Actor;
            string result = p.Dead ? "Died" : p.IsPrisonerOfColony ? "Captured" :
                entry.Exited ? "Exited map" : p.Downed ? "Downed" : Orders.JumpFlight(p) != null ? "Jumping" : !p.Spawned ? "Off map" :
                p.InMentalState ? "Mental break" : !controls.ContainsKey(id) ? "AI control" :
                reason != null ? "On map at handoff" : attacking && !Preparing(p) ? "Assault" : "Planning";
            string health = p.Dead ? "0%" : p.health.summaryHealth.SummaryHealthPercent.ToString("P0");
            rows.Add(new(id,entry.Viewer,entry.Name,result,health,entry.Orders,entry.Extraction));
        }
        return new(raid,reason,rows.ToArray());
    }

    private void CompleteReport(string reason)
    {
        if (participants.Count == 0) return;
        report = Snapshot(reason ?? "Viewer session stopped.");
        participants.Clear();
        var rows = report.Outcomes;
        string totals = string.Join(" · ",rows.GroupBy(r=>r.Result).Select(g=>$"{g.Key} {g.Count()}"));
        LastReport = report.Reason + "\n\n" + totals + "\n\n" +
            string.Join("\n",rows.Select(r=>$"{r.Viewer} — {r.Pawn} · {r.Result} · {r.Health} · Orders {r.Orders}" + (r.Extraction == null ? "" : " · " + r.Extraction)));
        if (Current.Game == game && Current.ProgramState == ProgramState.Playing)
            Messages.Message("Viewers Attack! " + totals + ". Report in Mod Settings.", MessageTypeDefOf.NeutralEvent, false);
    }
}

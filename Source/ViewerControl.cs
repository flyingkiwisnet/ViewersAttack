using System.Reflection;
using HarmonyLib;
using RimWorld;
using Verse;
using Verse.AI;
using Verse.AI.Group;

namespace ViewersAttack;

public sealed partial class RaidLink
{
    internal static Orders Manual(Pawn pawn)
    {
        var link = Current.Game?.GetComponent<RaidLink>();
        // Duty changes can run before the next relay update. Use the live toil.
        if (pawn == null || link == null || !link.controls.TryGetValue(pawn.thingIDNumber, out var control)
            || control.Released || link.inviting || !link.origins.TryGetValue(pawn.thingIDNumber, out var group)
            || group.CurLordToil is not (LordToil_AssaultColony or LordToil_KidnapCover or LordToil_StealCover)
            || pawn.Faction != group.faction || !Orders.Available(pawn) || pawn.GetLord() != group
            || pawn.HasAttachment(ThingDefOf.Fire)) return null;
        return control;
    }
}

// Take the idle slot synchronously, before the normal think tree can pick a
// target. Leave the game's periodic emergency checks and forced jobs intact.
[HarmonyPatch(typeof(Pawn_JobTracker), "TryFindAndStartJob")]
internal static class ViewerIdle
{
    static bool Prefix(Pawn ___pawn)
    {
        if (RaidLink.Manual(___pawn) is not { } control) return true;
        if (___pawn.CurJob == null) control.AwaitOrders();
        return false;
    }
}

[HarmonyPatch(typeof(Pawn_JobTracker), nameof(Pawn_JobTracker.CheckForJobOverride))]
internal static class ViewerOverride
{
    static bool Prefix(Pawn ___pawn) => RaidLink.Manual(___pawn) == null;
}

// Even ordinary Wait can automatically melee an adjacent pawn on its first tick.
[HarmonyPatch(typeof(JobDriver_Wait), "CheckForAutoAttack")]
internal static class ViewerWait
{
    static bool Prefix(JobDriver_Wait __instance) => RaidLink.Manual(__instance.pawn) == null;
}

// Preserve duty updates for mission reporting and eventual AI handoff. Only
// filter the forced interrupts issued by the kidnap/steal duty selectors.
[HarmonyPatch]
internal static class ViewerMission
{
    static IEnumerable<MethodBase> TargetMethods()
    {
        yield return AccessTools.DeclaredMethod(typeof(LordToil_DoOpportunisticTaskOrCover), "UpdateAllDuties");
        yield return AccessTools.DeclaredMethod(typeof(LordToil_DoOpportunisticTaskOrCover), "LordToilTick");
    }

    static IEnumerable<CodeInstruction> Transpiler(IEnumerable<CodeInstruction> instructions) =>
        instructions.MethodReplacer(AccessTools.Method(typeof(Pawn_JobTracker), nameof(Pawn_JobTracker.EndCurrentJob)),
            AccessTools.Method(typeof(ViewerMission), nameof(InterruptAI)));

    private static void InterruptAI(Pawn_JobTracker jobs, JobCondition condition, bool startNewJob, bool canReturnToPool)
    {
        if (RaidLink.Manual(jobs.curDriver?.pawn)?.OwnsJob == true) return;
        jobs.EndCurrentJob(condition, startNewJob, canReturnToPool);
    }
}

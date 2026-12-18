using HarmonyLib;
using RimWorld;
using Verse;

namespace ViewersAttack;

internal sealed partial class Orders
{
    internal static PawnFlyer JumpFlight(Pawn p) =>
        !p.Spawned && !p.Dead && p.ParentHolder is PawnFlyer { Spawned: true } flyer && flyer.FlyingPawn == p
            ? flyer : null;

    // A flyer carries the original pawn. Only its position is live. The viewer
    // can still see remembered terrain, without gaining vision over obstacles.
    private Scan InFlight(PawnFlyer flyer)
    {
        var pos = flyer.DrawPos;
        int width = Radius * 2 + 1;
        return new Scan(flyer.Position.x, flyer.Position.z, new string('?', width * width), [],
            (Direction)pawn.Rotation.AsInt, Equipped: Equipped(pawn), Look: Look(pawn),
            Draw: new Position(pos.x - .5f, pos.z - .5f), Shots: [], Airborne: true);
    }

    private static readonly System.Reflection.MethodInfo SpewCells =
        AccessTools.DeclaredMethod(typeof(CompAbilityEffect_FireSpew), "AffectedCells");

    private CastProgress Warmup()
    {
        if (!OwnsJob || pawn.stances.curStance is not Stance_Warmup warm ||
            warm.verb == null || warm.verb != assigned.verbToUse || warm.ticksLeft <= 0) return null;
        var ability = (warm.verb as Verb_CastAbility)?.Ability;
        string key = ability?.def.defName;
        if (warm.verb is Verb_Jump jump) key = "jump-" + jump.EquipmentSource?.thingIDNumber;
        if (key == null || !skillIcons.ContainsKey(key)) return null;
        var target = warm.focusTarg;
        int elapsed = Math.Max(0, Find.TickManager.TicksGame - warm.startedTick);
        int[] cells = [];
        try
        {
            if (target.IsValid && (target.Pawn == null || target.Pawn.Spawned && !target.Pawn.IsPsychologicallyInvisible())
                && Visible(target.Cell))
            {
                IEnumerable<IntVec3> projected = new[] { target.Cell };
                if (key == "FireSpew" && SpewCells != null &&
                    ability.EffectComps.OfType<CompAbilityEffect_FireSpew>().FirstOrDefault() is { } effect)
                    projected = (IEnumerable<IntVec3>)SpewCells.Invoke(effect, new object[] { target });
                else if (key == "FireBurst")
                    projected = DamageDefOf.Flame.Worker.ExplosionCellsToHit(pawn.Position, pawn.Map, warm.verb.EffectiveRange);
                cells = projected.Where(Visible).Select(c => (Radius + pawn.Position.z - c.z) * (2 * Radius + 1)
                    + Radius + c.x - pawn.Position.x).Distinct().ToArray();
            }
        }
        catch (Exception ex)
        {
            Log.WarningOnce("[Viewers Attack!] Cast preview unavailable. " + ex, 71320692);
        }
        return new(key, ability?.def.LabelCap.ToString() ?? "Jump pack", warm.ticksLeft, elapsed + warm.ticksLeft, cells);
    }
}

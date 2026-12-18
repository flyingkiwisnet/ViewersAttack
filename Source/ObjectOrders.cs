using RimWorld;
using Verse;
using Verse.AI;

namespace ViewersAttack;

internal sealed partial class Orders
{
    private static readonly TargetingParameters meleeTargets = TargetingParameters.ForAttackAny();

    // Use the game's attack gizmo filters. Never offer a pawn through the object path.
    // Check reach, range and readiness only for an actual order, not for every map cell.
    private MapTarget ObjectAt(Thing thing, int index)
    {
        if (thing is Pawn || !thing.Spawned || !thing.def.selectable || !thing.def.destroyable ||
            thing.def.category is not (ThingCategory.Building or ThingCategory.Item or ThingCategory.Plant) ||
            (thing.Faction != null && thing.Faction == pawn.Faction)) return null;
        var info = new TargetInfo(thing);
        bool melee = meleeTargets.CanTarget(info);
        var verb = pawn.equipment?.PrimaryEq?.PrimaryVerb;
        bool ranged = verb != null && !verb.verbProps.IsMeleeAttack && verb.targetParams.CanTarget(info, verb);
        bool ignite = CanIgnite(thing);
        if (!ranged && !melee && !ignite) return null;
        return new(thing.thingIDNumber, index, thing.LabelShort, thing.HitPoints,
            thing.def.useHitPoints ? thing.MaxHitPoints : 0, ranged, melee, ignite);
    }

    // Skip the AI's random choice between melee and arson. Pathfinding is
    // deferred until the order, never run for every building in each scan.
    private bool CanIgnite(Thing thing)
    {
        if (thing is Plant crop)
        {
            if (!crop.sown || crop.def.plant.IsTree ||
                (!crop.Position.Roofed(crop.Map) && crop.Map.weatherManager.RainRate > 0.25f)) return false;
        }
        else if (thing is not Building b || b is Building_Door ||
                 !TrashUtility.ShouldTrashBuilding(b) || !pawn.HostileTo(b)) return false;
        return thing.FlammableNow && !thing.IsBurning() && pawn.HostileTo(Faction.OfPlayer) &&
            !pawn.WorkTagIsDisabled(WorkTags.Violent) && pawn.natives?.IgniteVerb is { } verb &&
            verb.IsStillUsableBy(pawn) && FireUtility.GetEffectiveVacuumForFire(thing.Position, thing.Map) <= 0f;
    }

    private static char StructureArt(Building building)
    {
        if (building is Building_Door door) return door.Open ? 'o' : 'D';
        if (building.def.building?.isNaturalRock == true) return 'R';
        return building.Stuff == ThingDefOf.WoodLog ? 'W' : '#';
    }

    private Building VisibleStructure(IntVec3 cell)
    {
        if (WallSight.Exposed(pawn.Position, cell, pawn.Map, Radius) is { } wall) return wall;
        // Preserve diagonal touch and weapon leaning for doors at corners.
        if (pawn.Position.DistanceToSquared(cell) != 2 || !cell.InBounds(pawn.Map) ||
            cell.GetDoor(pawn.Map) is not { } door) return null;
        if (pawn.CanReachImmediate(door, PathEndMode.Touch)) return door;
        var verb = pawn.equipment?.PrimaryEq?.PrimaryVerb;
        return verb != null && !verb.verbProps.IsMeleeAttack && verb.CanHitTarget(door) ? door : null;
    }

    private string AttackObject(Order order)
    {
        var cell = new IntVec3(order.X, 0, order.Z);
        if (!cell.InBounds(pawn.Map)) return "Choose a visible object";
        // Recheck the same structure-only exception used by the scan.
        Thing thing = Visible(cell)
            ? cell.GetThingList(pawn.Map).FirstOrDefault(t => t.thingIDNumber == order.Target)
            : VisibleStructure(cell);
        if (thing == null || thing.thingIDNumber != order.Target || ObjectAt(thing, 0) is not { } target)
            return "Object no longer available";
        if (order.Action == "ignite")
        {
            if (!target.Ignite) return "Cannot set fire to that target";
            if (!pawn.CanReach(thing, PathEndMode.Touch, Danger.Some)) return "Target unreachable";
            if (thing is Plant crop && !TrashUtility.ShouldTrashPlant(pawn, crop))
                return "Crop cannot be ignited here";
            var job = JobMaker.MakeJob(JobDefOf.Ignite, thing);
            job.ensureReachable = true;
            return Start(job, "Setting fire to " + thing.LabelShort);
        }
        bool melee = order.Action == "meleeObject";
        if (melee ? !target.Melee : !target.Ranged) return "Attack unavailable";
        return AttackThing(thing, melee);
    }

    private sealed record Approach(Thing Target, Verb Verb, int Retries)
    {
        public IntVec3 LastTarget { get; init; }
        public int RecheckAt { get; init; }
    }
    private Approach approach;

    private string AttackThing(Thing target, bool melee)
    {
        if (pawn.WorkTagIsDisabled(WorkTags.Violent)) return "Cannot attack";
        if (melee)
        {
            if (pawn.meleeVerbs.TryGetMeleeVerb(target) == null) return "Melee unavailable";
            if (!pawn.CanReach(target, PathEndMode.Touch, Danger.Deadly)) return "Target unreachable";
            return Start(JobMaker.MakeJob(JobDefOf.AttackMelee, target), "Melee attacking " + target.LabelShort);
        }
        var verb = pawn.equipment?.PrimaryEq?.PrimaryVerb;
        if (verb == null || verb.verbProps.IsMeleeAttack || !verb.Available() ||
            !verb.targetParams.CanTarget(new TargetInfo(target), verb) || !verb.ValidateTarget(target, false))
            return "Ranged attack unavailable";
        return Aim(new Approach(target, verb, 3));
    }

    private string Aim(Approach order)
    {
        var (target, verb, retries) = order;
        if (verb.CanHitTarget(target))
        {
            var attack = JobMaker.MakeJob(JobDefOf.AttackStatic, target);
            attack.verbToUse = verb;
            attack.endIfCantShootTargetFromCurPos = true;
            attack.endIfCantShootInMelee = true;
            string firing = Start(attack, "Firing at " + target.LabelShort);
            // Static fire ends when a shot becomes impossible. Retain only the
            // viewer's chosen pawn across that job boundary, never a ground shot.
            if (target is Pawn && OwnsJob && assigned == attack)
                approach = order with { LastTarget = target.Position, Retries = 3 };
            return firing;
        }

        // AttackStatic cannot walk. Use RimWorld's reachable casting positions
        // and stop early if a shot becomes possible along the route.
        var request = new CastPositionRequest
        {
            caster = pawn, target = target, verb = verb,
            maxRangeFromTarget = verb.EffectiveRange + Math.Max(target.def.size.x, target.def.size.z) - 1,
            validator = c => c != pawn.Position && c.Standable(pawn.Map)
        };
        if (retries == 0 || !CastPositionFinder.TryFindCastPosition(request, out var spot))
            return "No reachable firing position";
        var move = JobMaker.MakeJob(JobDefOf.Goto, spot);
        string result = Start(move, "Moving into range of " + target.LabelShort, true);
        if (OwnsJob && assigned == move)
            approach = order with { Retries = retries - 1, LastTarget = target.Position,
                RecheckAt = Find.TickManager.TicksGame + 30 };
        return result;
    }

    private bool StillVisible(Pawn other) =>
        other.Spawned && other.Map == pawn.Map && !other.Dead && !other.Downed &&
        other.Faction != pawn.Faction && pawn.HostileTo(other) && !other.IsPsychologicallyInvisible() &&
        Visible(other.Position);

    private bool CanContinueRanged(Verb verb) =>
        pawn.equipment?.PrimaryEq?.PrimaryVerb == verb && verb.Available() &&
        !pawn.WorkTagIsDisabled(WorkTags.Violent);

    private void StopApproach(string reason)
    {
        approach = null;
        Hold(idle: pawn.CurJob == null);
        Result = reason;
    }

    internal void CheckApproach(int tick)
    {
        if (approach == null) return;
        if (!OwnsJob || RaidLink.Manual(pawn) != this) { approach = null; return; }
        // Do not use the last known cell to continue a chase through fog.
        if (approach.Target is Pawn other && !StillVisible(other))
        {
            StopApproach("Target lost · Holding position");
            return;
        }
        if ((tick + pawn.thingIDNumber) % 5 == 0) ContinueApproach(jobEnded: false);
    }

    private void ContinueApproach(bool jobEnded)
    {
        var order = approach;
        var target = order.Target;
        if (jobEnded && target is Pawn other && !StillVisible(other))
        {
            StopApproach("Target lost · Holding position");
            return;
        }
        if (!target.Spawned || target.Map != pawn.Map || target.Faction == pawn.Faction ||
            !CanContinueRanged(order.Verb))
        {
            StopApproach("Target or ranged attack unavailable");
            return;
        }

        bool canHit = order.Verb.CanHitTarget(target);
        bool moved = target is Pawn && target.Position != order.LastTarget;
        if (!holdAfterMove)
        {
            // Let the native attack finish its warmup, burst and cooldown.
            // A job ending with a valid shot was interrupted for another reason.
            if (!jobEnded && (canHit || pawn.stances.FullBodyBusy)) return;
            if (jobEnded && canHit) { StopApproach("Attack ended"); return; }
        }
        else if (!jobEnded && !canHit)
        {
            // Keep a useful route. Limit expensive position searches when a
            // moving pawn repeatedly crosses the edge of the current range.
            if (!moved || Find.TickManager.TicksGame < order.RecheckAt ||
                order.Verb.CanHitTargetFrom(destination, target)) return;
        }
        else if (jobEnded && pawn.Position != destination)
        {
            StopApproach("Approach interrupted");
            return;
        }

        if (!order.Verb.ValidateTarget(target, false))
        {
            StopApproach("Target unavailable");
            return;
        }
        var previousJob = pawn.CurJob;
        approach = null;
        Result = Aim(moved ? order with { Retries = 3 } : order);
        if (approach == null && (pawn.CurJob == null || pawn.CurJob == previousJob && OwnsJob))
            StopApproach(Result);
    }
}

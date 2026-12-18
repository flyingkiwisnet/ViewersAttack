using RimWorld;
using Verse;
using Verse.AI;

namespace ViewersAttack;

internal sealed partial class Orders
{
    private static string PawnAction(Pawn actor, Pawn other)
    {
        if (other.Dead || other.IsPrisoner || !other.RaceProps.Humanlike) return null;
        if (other.Faction == actor.Faction) return "rescue";
        return other.IsColonist && other.Faction == Faction.OfPlayer && other.Faction.HostileTo(actor.Faction) ? "kidnap" : null;
    }

    // Capture the actual carried stack before ExitMap splits off the passenger or destroys the loot.
    internal static Pickup Cargo(Pawn actor)
    {
        var thing = actor.carryTracker?.CarriedThing;
        if (thing is Pawn p)
            return PawnAction(actor,p) is string action ? new(p.thingIDNumber,-1,action,p.LabelShort,1) : null;
        return thing?.def.category == ThingCategory.Item && thing.def.stealable && thing is not Corpse
            ? new(thing.thingIDNumber,-1,"steal",thing.LabelNoCount,thing.stackCount) : null;
    }

    private Pickup PickupAt(Thing thing, int index, float capacity)
    {
        if (thing is Pawn p)
            return p != pawn && p.Downed && !p.IsPsychologicallyInvisible() && PawnAction(pawn,p) is string action
                ? new(p.thingIDNumber,index,action,p.LabelShort,1) : null;
        var def = thing.def;
        if (def.category != ThingCategory.Item || !def.EverHaulable || !def.stealable ||
            thing is Corpse || thing.IsBurning() || def.VolumePerUnit <= 0) return null;
        int count = Math.Min(thing.stackCount, (int)(capacity / def.VolumePerUnit));
        return count > 0 ? new(thing.thingIDNumber,index,"steal",thing.LabelNoCount,count) : null;
    }

    private string CarryOut(Order order)
    {
        var cell = new IntVec3(order.X,0,order.Z);
        if (!cell.InBounds(pawn.Map) || !Visible(cell)) return "Choose a visible target";
        if (!pawn.health.capacities.CapableOf(PawnCapacityDefOf.Manipulation)) return "Unable to carry";
        if (pawn.carryTracker.CarriedThing != null) return "Already carrying something";
        var target = cell.GetThingList(pawn.Map).FirstOrDefault(t => t.thingIDNumber == order.Target && t.Position == cell);
        if (target == null || PickupAt(target,0,pawn.GetStatValue(StatDefOf.CarryingCapacity)) is not { } option ||
            option.Action != order.Action) return "Target no longer available";
        if (!pawn.CanReserveAndReach(target,PathEndMode.ClosestTouch,Danger.Deadly))
            return "Target reserved or unreachable";
        if (!RCellFinder.TryFindBestExitSpot(pawn,out var exit)) return "No exit available";
        // RimWorld's Kidnap driver handles friendly rescues too.
        var job = JobMaker.MakeJob(target is Pawn ? JobDefOf.Kidnap : JobDefOf.Steal,target,exit);
        job.count = option.Count;
        var verb = option.Action switch { "rescue" => "Rescuing ", "kidnap" => "Kidnapping ", _ => "Stealing " };
        return Start(job,verb + option.Label() + " · then leaving map");
    }
}

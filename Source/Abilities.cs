using RimWorld;
using UnityEngine;
using Verse;
using Verse.AI;
using Verse.AI.Group;

namespace ViewersAttack;

internal sealed partial class Orders
{
    // Expose only reviewed local casts. A command never names an arbitrary def or job.
    private sealed record CastOption(Skill Info, Texture2D Texture, Ability Ability = null, CompApparelReloadable Pack = null, Verb_Jump Jump = null);
    private readonly Dictionary<string, Texture2D> skillIcons = new();
    internal Texture2D SkillIcon(string key) => skillIcons.GetValueOrDefault(key);

    private Skill[] Skills()
    {
        skillIcons.Clear();
        try
        {
            var options = Options().ToArray();
            if (options.Length == 0) return null;
            foreach (var option in options) skillIcons[option.Info.Key] = option.Texture;
            return options.Select(o => o.Info).ToArray();
        }
        catch (Exception ex)
        {
            Log.WarningOnce("[Viewers Attack!] Cannot read abilities. " + ex, 71320655);
            return null;
        }
    }

    private IEnumerable<CastOption> Options()
    {
        if (pawn.apparel != null)
        foreach (var gear in pawn.apparel.WornApparel)
        {
            if (gear.GetComp<CompApparelReloadable>() is not { } pack || pack.Wearer != pawn ||
                !pack.AllVerbs.Any(v => v is Verb_SmokePop or Verb_Jump)) continue;
            string reason = pack.CanBeUsed(out var why) ? null : why ?? "Pack unavailable";
            if (pack.AllVerbs.OfType<Verb_Jump>().FirstOrDefault() is { } jump)
            {
                yield return new(new Skill("jump-" + gear.thingIDNumber, "Jump pack", gear.def.description,
                    "jump", jump.EffectiveRange, 0, jump.verbProps.warmupTime, 0, 0, pack.RemainingCharges,
                    pack.MaxCharges, reason), gear.def.uiIcon, Pack: pack, Jump: jump);
                continue;
            }
            yield return new(new Skill("smoke-" + gear.thingIDNumber, "Pop smoke", gear.def.description,
                "self", 0, gear.GetStatValue(StatDefOf.PackRadius), 0, 0, 0, pack.RemainingCharges,
                pack.MaxCharges, reason), gear.def.uiIcon, Pack: pack);
        }
        if (pawn.abilities == null) yield break;
        foreach (var a in pawn.abilities.AllAbilitiesForReading)
        {
            var def = a.def;
            string mode = def.defName switch
            {
                "Longjump" when a.verb is Verb_CastAbilityJump => "jump",
                "AnimalWarcall" => "animal",
                "FireSpew" => "ground",
                "FireBurst" => "self",
                "Coagulate" => "ally",
                "PiercingSpine" => "enemy",
                _ => null
            };
            if (mode == null || a.pawn != pawn || def.targetWorldCell || !a.GizmosVisible()
                || a.verb is not Verb_CastAbility || a.verb.DestinationSelector != null
                || !string.IsNullOrEmpty(def.confirmationDialogText)) continue;
            float cost = a.EffectComps.OfType<CompAbilityEffect_HemogenCost>().FirstOrDefault()?.Props.hemogenCost ?? 0;
            yield return new(new Skill(def.defName, def.LabelCap, def.description, mode,
                Math.Max(0, a.verb.EffectiveRange), mode == "self" ? a.verb.EffectiveRange : 0,
                a.verb.verbProps.warmupTime, cost, a.CooldownTicksRemaining, a.RemainingCharges,
                a.maxCharges, Blocked(a), Targets: mode == "animal" ? WarcallTargets(a) : null), def.uiIcon, a);
        }
    }

    // Enemy raiders do not use the colonist draft toggle. Keep component, resource,
    // cooldown, group and queue restrictions without the undrafted UI restriction.
    private string Blocked(Ability a)
    {
        if (a.OnCooldown && (!a.def.cooldownPerCharge || a.RemainingCharges == 0)) return "Cooling down";
        if (a.UsesCharges && a.RemainingCharges <= 0) return "No charges";
        if (a.comps != null)
            foreach (var comp in a.comps)
                if (comp.GizmoDisabled(out var reason)) return reason ?? "Unavailable";
        var can = a.CanCast;
        if (!can) return can.Reason ?? "Cannot cast";
        if (pawn.GetLord() is { } lord && !lord.AbilityAllowed(a)) return "Unavailable during this mission";
        if (a.def.casterMustBeCapableOfViolence && pawn.WorkTagIsDisabled(WorkTags.Violent)) return "Incapable of violence";
        if (pawn.Deathresting || pawn.DevelopmentalStage.Baby() || !a.CanQueueCast) return "Busy";
        return null;
    }

    private int[] WarcallTargets(Ability ability) => pawn.Map.mapPawns.AllPawnsSpawned
        .Where(p => p.IsAnimal && !p.Dead && !p.Downed && !p.IsPsychologicallyInvisible()
            && Visible(p.Position) && ability.verb.verbProps.targetParams.CanTarget(p, ability.verb)
            && ability.CanApplyOn((LocalTargetInfo)p) && ability.verb.ValidateTarget(p, false))
        .Select(p => p.thingIDNumber).ToArray();

    private string Cast(Order order)
    {
        if (RaidLink.Manual(pawn) != this) return "Control unavailable";
        var option = Options().FirstOrDefault(o => o.Info.Key == order.Ability);
        if (option == null) return "Ability unavailable";
        var skill = option.Info;
        if (skill.Disabled != null) return skill.Disabled;
        LocalTargetInfo target = pawn;
        if (skill.Mode == "self")
        {
            if (order.Target != 0) return "Self cast only";
            if (option.Pack != null)
            {
                Verb_SmokePop.Pop(option.Pack);
                return "Smoke released";
            }
        }
        else if (skill.Mode == "jump")
        {
            var cell = new IntVec3(order.X, 0, order.Z);
            Verb verb = option.Jump ?? option.Ability.verb;
            // The vanilla UI validator reads Event.current.shift. Relay jobs replace
            // the current order, never queue, and check the pack charges above.
            if (order.Target != 0 || cell == pawn.Position || !Visible(cell) ||
                !JumpUtility.ValidJumpTarget(pawn, pawn.Map, cell) || !verb.CanHitTarget(cell) ||
                cell.GetThingList(pawn.Map).OfType<Pawn>().Any(p => !p.IsPsychologicallyInvisible()))
                return "Choose a clear landing cell in range";
            if (option.Ability is { } jumpAbility && !jumpAbility.CanApplyOn(cell)) return "Cannot jump there";
            var job = JobMaker.MakeJob(JobDefOf.CastJump, cell);
            job.verbToUse = verb;
            job.ability = option.Ability;
            return Start(job, "Jumping");
        }
        else if (skill.Mode == "ground")
        {
            var cell = new IntVec3(order.X, 0, order.Z);
            if (order.Target != 0 || cell == pawn.Position || !Visible(cell)) return "Choose visible ground";
            if (cell.GetThingList(pawn.Map).OfType<Pawn>().Any(p => p.Faction == pawn.Faction && !p.IsPsychologicallyInvisible()))
                return "Choose ground clear of allies";
            target = cell;
        }
        else
        {
            var other = pawn.Map.mapPawns.AllPawnsSpawned.FirstOrDefault(p => p.thingIDNumber == order.Target);
            if (other == null || other == pawn || other.Dead || other.IsPsychologicallyInvisible() || !Visible(other.Position))
                return "Target no longer visible";
            if (skill.Mode == "animal")
            {
                if (!skill.Targets.Contains(other.thingIDNumber)) return "Choose an eligible animal";
            }
            else if (skill.Mode == "ally" ? other.Faction != pawn.Faction : other.Downed || other.Faction == pawn.Faction || !pawn.HostileTo(other))
                return "Invalid target";
            if (skill.Mode == "ally" && !pawn.CanReach(other, PathEndMode.Touch, pawn.NormalMaxDanger()))
                return "Cannot reach ally";
            target = other;
        }
        var a = option.Ability;
        if (skill.Mode != "self" && !a.verb.verbProps.targetParams.CanTarget(target.ToTargetInfo(pawn.Map), a.verb))
            return "Invalid target";
        if (!a.CanApplyOn(target) || !a.verb.ValidateTarget(target, false)) return "Invalid target or out of range";
        return Start(a.GetJob(target, LocalTargetInfo.Invalid), "Casting " + skill.Name);
    }
}

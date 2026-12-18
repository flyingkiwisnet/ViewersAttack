using RimWorld;
using Verse;
using Verse.AI;
using Verse.AI.Group;

namespace ViewersAttack;

internal sealed partial class Orders(Pawn pawn, int priorAck)
{
    private static int Radius => Integration.SightRadius;
    public int Ack { get; private set; } = priorAck;
    public string Result { get; private set; } = "Awaiting orders";
    private Job assigned;
    private int jobId;
    private bool holdAfterMove;
    private IntVec3 destination;
    private IntVec3 lastCell;
    private int moveStarted;
    private float distance;
    private float? routeSpeed;
    private string pace;
    private long fireUntil, hitUntil;
    private int lastHarmTick = pawn.mindState.lastRangedHarmTick;

    public static bool Available(Pawn p) => p.Spawned && !p.Dead && !p.Downed && !p.InMentalState
        && !p.IsPrisoner && p.RaceProps.Humanlike && p.HostileTo(Faction.OfPlayer);

    private bool Visible(IntVec3 cell) => pawn.Position.DistanceToSquared(cell) <= Radius * Radius && cell.InBounds(pawn.Map)
        && GenSight.LineOfSight(pawn.Position, cell, pawn.Map, skipFirstCell: true);

    // Use the same continuous path progress as the game's pawn renderer. Keep integer
    // cells for line of sight and validation. Never disclose a contact's next hidden cell.
    private Position DrawPosition(Pawn p)
    {
        var here = p.Position;
        var path = p.pather;
        if (path == null || !path.Moving || here.DistanceToSquared(path.nextCell) > 2 ||
            (p != pawn && !Visible(path.nextCell))) return new(here.x, here.z);
        float t = Math.Clamp(path.MovePercentage, 0f, 1f);
        if (!float.IsFinite(t)) return new(here.x, here.z);
        return new(here.x + t * (path.nextCell.x - here.x), here.z + t * (path.nextCell.z - here.z));
    }

    private static string Kind(Pawn p)
    {
        if (p.IsAnimal) return p.IsColonyAnimal ? "Colony animal" : "Animal";
        if (p.RaceProps.IsMechanoid) return p.IsColonyMech ? "Colony mech" : "Mech";
        if (p.IsColonist) return "Colonist";
        return p.RaceProps.Humanlike ? "Humanlike" : "Creature";
    }

    private static string Equipped(Pawn p) => p.equipment?.Primary?.LabelShort
        ?? (p.RaceProps.Humanlike ? "Unarmed" : null);

    private static string Tint(UnityEngine.Color colour)
    {
        static int Byte(float v) => (int)(Math.Clamp(v, 0f, 1f) * 255f);
        return $"#{Byte(colour.r):X2}{Byte(colour.g):X2}{Byte(colour.b):X2}";
    }

    private static Appearance Look(Pawn p)
    {
        if (!p.RaceProps.Humanlike || p.story == null) return null;
        Apparel jacket = null, hat = null;
        if (p.apparel != null)
            foreach (var piece in p.apparel.WornApparel)
            {
                var layer = piece.def.apparel.LastLayer;
                if (layer == ApparelLayerDefOf.Overhead) hat = piece;
                else if (jacket == null || layer.drawOrder > jacket.def.apparel.LastLayer.drawOrder) jacket = piece;
            }
        return new(Tint(p.story.SkinColor), Tint(p.story.HairColor), p.story.hairDef?.defName,
            jacket == null ? null : Tint(jacket.DrawColor), hat == null ? null : Tint(hat.DrawColor),
            p.style?.beardDef?.defName);
    }

    // One visual category per visible cell. Keep pathing and targeting in the original grid.
    private static readonly Dictionary<TerrainDef, char> surfaces = new();
    private static char Surface(TerrainDef def)
    {
        if (surfaces.TryGetValue(def, out var cached)) return cached;
        string name = def.defName.ToLowerInvariant();
        return surfaces[def] = def.IsWater || def.IsRiver ? 'w' :
            name.Contains("wood") || name.Contains("bridge") ? 'p' :
            name.Contains("sand") ? 's' : name.Contains("gravel") ? 'v' :
            name.Contains("mud") || name.Contains("marsh") ? 'm' :
            def.IsFloor ? 'f' : def.IsSoil ? 'g' : 'd';
    }

    // Sample actual steps on the game clock, independently of relay and browser timing.
    public void MeasureStep(int tick)
    {
        if (!holdAfterMove || assigned == null || !pawn.Spawned || (!OwnsJob && pawn.Position != destination) || tick <= moveStarted) return;
        var cell = pawn.Position;
        if (cell == lastCell) return;
        int dx = Math.Abs(cell.x - lastCell.x), dz = Math.Abs(cell.z - lastCell.z);
        lastCell = cell;
        if (dx > 1 || dz > 1) return;
        distance += dx + dz == 2 ? MathF.Sqrt(2f) : 1f;
        routeSpeed = distance * GenTicks.TicksPerRealSecond / (tick - moveStarted);
    }

    public Scan Survey(int? ticksPerSecond, string objective)
    {
        if (JumpFlight(pawn) is { } flyer) return InFlight(flyer);
        var centre = pawn.Position;
        int width = Radius * 2 + 1;
        var cells = new System.Text.StringBuilder(width * width);
        var landscape = new System.Text.StringBuilder(width * width);
        var contacts = new List<Contact>();
        var effects = new List<CellEffect>();
        var objects = new List<MapTarget>();
        var pickups = new List<Pickup>();
        var capacity = pawn.GetStatValue(StatDefOf.CarryingCapacity);
        var turrets = new List<Emplacement>();
        var bubbles = new List<Bubble>();
        long now = Environment.TickCount64;
        int bearings = 0;
        foreach (var colonist in pawn.Map.mapPawns.FreeColonistsSpawned)
        {
            if (!colonist.IsColonist || colonist.Dead || colonist.Downed || colonist.IsPsychologicallyInvisible()
                || Visible(colonist.Position)) continue;
            bearings |= Scan.Bearing(colonist.Position.x - centre.x, colonist.Position.z - centre.z);
        }
        for (int z = Radius; z >= -Radius; z--)
        for (int x = -Radius; x <= Radius; x++)
        {
            var cell = centre + new IntVec3(x, 0, z);
            if (!Visible(cell))
            {
                var structure = VisibleStructure(cell);
                char tile = structure == null ? '?' : structure is Building_Door ? 'D' : '#';
                cells.Append(tile);
                landscape.Append(structure == null ? '?' : StructureArt(structure));
                if (structure != null && ObjectAt(structure, cells.Length - 1) is { } option) objects.Add(option);
                continue;
            }
            char art = Surface(cell.GetTerrain(pawn.Map));
            char terrain = !cell.Walkable(pawn.Map) ? '#' : cell.OnEdge(pawn.Map) ? 'E' : '.';
            uint gas = pawn.Map.gasGrid.GetDirect(cell);
            int fire = 0;
            foreach (var thing in cell.GetThingList(pawn.Map))
            {
                if (thing.Position == cell && (thing is Pawn || objective == Mission.Looting) &&
                    PickupAt(thing, cells.Length, capacity) is { } option && Mission.Allows(objective, option.Action))
                    pickups.Add(option);
                if (ObjectAt(thing, cells.Length) is { } obj) objects.Add(obj);
                // Multi-cell buildings occur in every occupied cell. Only use a visible anchor.
                if (thing.Position == cell && thing is ThingWithComps owner && owner is not Plant &&
                    (owner is not Pawn wearer || wearer == pawn || !wearer.Dead && !wearer.IsPsychologicallyInvisible()))
                {
                    if (owner is Building_Turret turret) turrets.Add(DescribeTurret(turret, now));
                    if (owner.GetComp<CompProjectileInterceptor>() is { Active: true } field && field.Props.radius > 0)
                        bubbles.Add(new(cell.x, cell.z, field.Props.radius, owner is Pawn ? owner.thingIDNumber : null));
                }
                if (thing is Fire flame) fire = Math.Max(fire, Math.Max(1, (int)(flame.fireSize * 100)));
                if (thing is Pawn other && other != pawn && !other.Dead && !other.IsPsychologicallyInvisible())
                {
                    string side = other.Downed ? "down" : pawn.HostileTo(other) ? "enemy" :
                        other.Faction == pawn.Faction ? "ally" : "neutral";
                    contacts.Add(new(other.thingIDNumber, cell.x, cell.z, side, other.LabelShort,
                        (Direction)other.Rotation.AsInt, Kind(other), Equipped(other),
                        other.IsAnimal || other.RaceProps.IsMechanoid ? other.def.label : null, Look(other), DrawPosition(other), Condition(other)));
                }
                if (thing is Plant plant)
                {
                    if (plant.def.plant.IsTree)
                    {
                        if (terrain == '.') terrain = 'T';
                        art = plant.def.defName.Contains("Pine") ? 'P' : 'T';
                    }
                    else if (plant.def.plant.Sowable) art = 'c';
                    else if (plant.def.defName.Contains("Bush")) art = 'b';
                }
                if (thing is Building_Door door)
                {
                    terrain = 'D';
                    art = door.Open ? 'o' : 'D';
                }
                else if (thing is Building building)
                {
                    if (building.def.building?.isNaturalRock == true || building.def.fillPercent >= 1f)
                        art = StructureArt(building);
                    else if (building is Building_Bed) art = 'B';
                    else if (building.def.fillPercent > 0.2f) art = 'a';
                }
            }
            if (gas != 0 || fire != 0) effects.Add(new(cells.Length, gas, fire));
            cells.Append(terrain);
            landscape.Append(art);
        }
        var movement = new Movement(pawn.GetStatValue(StatDefOf.MoveSpeed), pace, routeSpeed, ticksPerSecond);
        if (lastHarmTick != pawn.mindState.lastRangedHarmTick)
        {
            lastHarmTick = pawn.mindState.lastRangedHarmTick;
            hitUntil = now + 2000;
        }
        var shots = RecentShots(now);
        int? visibleSource = shots.LastOrDefault(s => s.Incoming && s.Source.HasValue && now - s.Fired < 2000)?.Source;
        return new(centre.x, centre.z, cells.ToString(), contacts.ToArray(), (Direction)pawn.Rotation.AsInt,
            movement, Equipped(pawn), now < fireUntil, now < hitUntil, visibleSource, landscape.ToString(), Look(pawn),
            Draw: DrawPosition(pawn), Shots: shots, CanTargetGround: GroundVerb != null,
            Effects: effects.ToArray(), Bearings: bearings, Vitals: Condition(pawn),
            Bubbles: bubbles.ToArray(), Turrets: turrets.ToArray(), Blasts: RecentBlasts(now), Objects: objects.ToArray(),
            Pickups: pickups.ToArray(), Carrying: Cargo(pawn)?.Label(), Abilities: Skills(), Casting: Warmup(),
            RangedWeapon: pawn.equipment?.Primary?.def.IsRangedWeapon == true);
    }

    public void Accept(Order order, bool paused, string objective)
    {
        if (order == null || order.Number <= Ack) return;
        Ack = order.Number;
        Result = !pawn.Spawned ? "Wait for landing" : paused ? "Paused. Repeat when play resumes." :
            !Mission.Allows(objective, order.Action) ? "Order unavailable during this mission" : Execute(order);
    }

    private string Execute(Order order)
    {
        if (!pawn.jobs.IsCurrentJobPlayerInterruptible()) return "Busy. Try again shortly.";
        switch (order.Action)
        {
            case "rescue":
            case "kidnap":
            case "steal":
                return CarryOut(order);
            case "cast":
                return Cast(order);
            case "hold":
                return Hold();
            case "withdraw":
                if (!RCellFinder.TryFindBestExitSpot(pawn, out var exit, canBash: false)) return "No exit available";
                var leave = JobMaker.MakeJob(JobDefOf.Goto, exit);
                leave.exitMapOnArrival = true;
                return Start(leave, "Withdrawing");
            case "move":
                var cell = new IntVec3(order.X, 0, order.Z);
                if (approach == null && OwnsJob && holdAfterMove && destination == cell) return "Moving";
                if (!Visible(cell) || !cell.Walkable(pawn.Map) ||
                    !pawn.CanReach(cell, PathEndMode.OnCell, Danger.Deadly)) return "Destination unavailable";
                if (cell == pawn.Position) return Hold();
                return Start(JobMaker.MakeJob(JobDefOf.Goto, cell), "Moving", true);
            case "fire":
                return AttackGround(new IntVec3(order.X, 0, order.Z));
            case "ignite":
            case "shootObject":
            case "meleeObject":
                return AttackObject(order);
            case "melee":
            case "attack":
                var target = pawn.Map.mapPawns.AllPawnsSpawned.FirstOrDefault(p => p.thingIDNumber == order.Target);
                if (target == null || target.Downed || target.Dead || !pawn.HostileTo(target)
                    || target.Faction == pawn.Faction || target.IsPsychologicallyInvisible()
                    || !Visible(target.Position)) return "Choose a visible hostile pawn";
                return AttackThing(target, order.Action == "melee" || pawn.equipment?.Primary?.def.IsRangedWeapon != true);
            default:
                return "Unknown order";
        }
    }

    private Verb GroundVerb
    {
        get
        {
            if (pawn.equipment?.Primary?.def.IsRangedWeapon != true) return null;
            var verb = pawn.equipment.PrimaryEq?.PrimaryVerb;
            return verb?.targetParams?.canTargetLocations == true ? verb : null;
        }
    }

    private string AttackGround(IntVec3 cell)
    {
        var verb = GroundVerb;
        if (verb == null) return "Equipped item cannot target ground";
        if (!cell.InBounds(pawn.Map) || !Visible(cell) || cell == pawn.Position ||
            cell.GetThingList(pawn.Map).Any(t => t is Pawn p && !p.Dead && !p.IsPsychologicallyInvisible()))
            return "Choose visible ground without a pawn";
        if (!verb.Available()) return "Not ready to fire";
        if (!verb.targetParams.CanTarget(new TargetInfo(cell, pawn.Map), verb) ||
            !verb.ValidateTarget(new LocalTargetInfo(cell), false) || !verb.CanHitTarget(cell))
            return "Out of range or blocked";

        var job = JobMaker.MakeJob(JobDefOf.AttackStatic, cell);
        job.verbToUse = verb;
        job.maxNumStaticAttacks = 1;
        job.endIfCantShootTargetFromCurPos = true;
        job.endIfCantShootInMelee = true;
        return Start(job, $"Firing at {cell.x} / {cell.z}");
    }

    private string Hold(bool idle = false)
    {
        var wait = JobMaker.MakeJob(JobDefOf.Wait, pawn.Position);
        wait.expiryInterval = 1800;
        return Start(wait, "Holding position", cancelBusyStances: !idle);
    }

    private string Start(Job job, string label, bool hold = false, bool cancelBusyStances = true)
    {
        approach = null;
        job.playerForced = true;
        pawn.jobs.StartJob(job, JobCondition.InterruptForced, cancelBusyStances: cancelBusyStances, tag: JobTag.Misc);
        if (pawn.CurJob != job) return "Order interrupted";
        assigned = job;
        jobId = job.loadID;
        holdAfterMove = hold;
        if (hold)
        {
            destination = job.targetA.Cell;
            lastCell = pawn.Position;
            moveStarted = Find.TickManager.TicksGame;
            distance = 0;
            routeSpeed = null;
            pace = job.locomotionUrgency.ToString();
        }
        return label;
    }

    internal bool OwnsJob => assigned != null && pawn.CurJob == assigned && assigned.loadID == jobId;

    internal bool Released { get; private set; }

    internal void AwaitOrders()
    {
        if (holdAfterMove) MeasureStep(Find.TickManager.TicksGame);
        if (approach != null)
        {
            ContinueApproach(jobEnded: true);
            return;
        }
        Result = Hold(idle: true);
    }

    public void Update()
    {
        // Claim a lease that arrived during an existing AI job. Once claimed, let
        // emergency jobs finish. The job tracker handles the return to idle.
        if (assigned == null && RaidLink.Manual(pawn) == this && pawn.jobs.IsCurrentJobPlayerInterruptible())
            Result = Hold();
    }

    public void Release()
    {
        // EndCurrentJob can synchronously select a new job before dictionary removal.
        approach = null;
        Released = true;
        if (pawn.Spawned && !pawn.Dead && OwnsJob)
            pawn.jobs.EndCurrentJob(JobCondition.InterruptForced);
        assigned = null;
    }
}

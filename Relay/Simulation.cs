using ViewersAttack;

// Deterministic terrain for testing the browser and relay without a running colony.
internal class Simulation
{
    private const int StepMs = 250;
    private const int Radius = Scan.DefaultRadius;
    private sealed class Actor(int id, string name, int x, int z)
    {
        public int Id = id, X = x, Z = z, Ack;
        public Direction Facing = Direction.East;
        public void Face(int x, int z)
        {
            int dx = x - X, dz = z - Z;
            if (dx == 0 && dz == 0) return;
            Facing = Math.Abs(dx) >= Math.Abs(dz)
                ? (dx > 0 ? Direction.East : Direction.West)
                : (dz > 0 ? Direction.North : Direction.South);
        }
        public string Name = name, Result = "Awaiting orders";
        public bool Gone, Withdrawing;
        public Pickup Fetch, Cargo;
        public long NextStep;
        public (int X, int Z, string Cells, string Landscape) TerrainCache;
        public readonly Queue<(int X, int Z)> Path = new();
    }
    private readonly Actor[] crew = new[] { "Finch", "Moss", "Pip", "Lux", "Echo", "Ivy", "Oak", "Kip" }
        .Select((name, i) => new Actor(i + 1, name, 15 + i % 2 * 2, 29 + i / 2 * 2)).ToArray();
    private readonly string id = Guid.NewGuid().ToString("N");
    private readonly List<Contact> defenders = [
        new(90, 21, 32, "enemy", "Sage", Direction.West, "Colonist", "Bolt-action rifle", Vitals: new(68, true, true, false)),
        new(91, 25, 36, "enemy", "Tess", Direction.South, "Colonist", "Unarmed"),
        new(92, 18, 54, "enemy", "Ash", Direction.South, "Colonist", "Short bow"),
        new(93, 20, 37, "enemy", "Biscuit", Direction.East, "Colony animal", Species: "husky", Vitals: new(86, true, false, false))
    ];
    private readonly Dictionary<(int X, int Z), long> smoke = new();
    private readonly Dictionary<int,(Pickup Item,int X,int Z)> pickups = new()
    {
        [96] = (new(96,0,"rescue","Reed",1),14,32),
        [97] = (new(97,0,"kidnap","June",1),19,31),
        [98] = (new(98,0,"steal","silver",43),16,34)
    };
    public bool Attack;
    public string Objective = Mission.Assault;

    public string Outcome(int id)
    {
        var a = crew.Single(p => p.Id == id);
        if (!a.Gone) return null;
        return "Exited map (simulation)" + (a.Cargo == null ? "" : " · " + a.Cargo.Delivered());
    }

    private readonly Dictionary<int, int> durability = new();
    private static int ObjectId(int x, int z) => (x, z) == (21, 35) ? 95 : 1000 + z * 71 + x;
    private int Hp(int id) => durability.GetValueOrDefault(id, 100);

    private char Terrain(int x, int z)
    {
        if (x is < 0 or > 70 || z is < 0 or > 64) return '?';
        if (x is 0 or 70 || z is 0 or 64) return 'E';
        if (Hp(ObjectId(x,z)) == 0) return '.';
        if (x == 23 && z is >= 27 and <= 39 && z != 32 || z == 27 && x is > 23 and <= 31) return '#';
        if (x == 23 && z == 32) return 'D';
        if (z == 32 || x is >= 14 and <= 21 && z is >= 28 and <= 37) return '.';
        return (x * 31 + z * 17) % 23 == 0 || (x,z) is (13,34) or (19,38) or (12,30) or (21,28) ? 'T' : '.';
    }

    private static char Landscape(int x, int z, char cell)
    {
        if (cell is '?' or '#') return cell;
        if (cell == 'D') return 'o';
        if (cell == 'T') return (x+z)%3 == 0 ? 'P' : 'T';
        if (x is >= 24 and <= 31 && z is >= 28 and <= 39) return 'p';
        if (x is >= 19 and <= 21 && z is >= 34 and <= 36) return 'c';
        if (x is >= 11 and <= 12 && z is >= 31 and <= 33) return 'p';
        if (x == 11 || x == 10 && z % 6 < 3) return 'w';
        if (x == 12 && z % 6 >= 3) return 's';
        if (z == 32 || z == 31 && x%5 == 1) return x>=19 ? 'f' : 'd';
        if ((x*17 + z*31)%29 == 0) return 'b';
        return 'g';
    }

    private bool Visible(Actor a, int x, int z)
    {
        int dx = x - a.X, dz = z - a.Z, steps = Math.Max(Math.Abs(dx), Math.Abs(dz));
        if (dx * dx + dz * dz > Radius * Radius) return false;
        for (int i = 1; i < steps; i++)
            if (Terrain(a.X + (int)Math.Round((double)dx * i / steps),
                        a.Z + (int)Math.Round((double)dz * i / steps)) == '#') return false;
        return true;
    }

    private static Position At(Actor actor)
    {
        if (!actor.Path.TryPeek(out var next)) return new(actor.X, actor.Z);
        float t = Math.Clamp(1f - (actor.NextStep - Environment.TickCount64) / (float)StepMs, 0f, 1f);
        return new(actor.X + (next.X - actor.X) * t, actor.Z + (next.Z - actor.Z) * t);
    }

    private static Vitals Status(Actor p) => new(100, false, false, p.Id == 1);

    private Raider Describe(Actor a)
    {
        // Only the demo terrain is immutable. Contacts still update on every frame.
        if (a.TerrainCache.Cells == null || a.TerrainCache.X != a.X || a.TerrainCache.Z != a.Z)
        {
            var cells = new System.Text.StringBuilder((Radius * 2 + 1) * (Radius * 2 + 1));
            var landscape = new System.Text.StringBuilder(cells.Capacity);
            for (int z = a.Z + Radius; z >= a.Z - Radius; z--)
            for (int x = a.X - Radius; x <= a.X + Radius; x++)
            {
                char cell = Terrain(x,z) != '?' && Visible(a, x, z) ? Terrain(x, z) : '?';
                cells.Append(cell);
                landscape.Append(Landscape(x,z,cell));
            }
            a.TerrainCache = (a.X, a.Z, cells.ToString(), landscape.ToString());
        }
        var objects = new List<MapTarget>();
        void Object(int x, int z)
        {
            int key = ObjectId(x,z);
            if (Hp(key) == 0 || !Visible(a,x,z)) return;
            var index = (Radius + a.Z - z) * (2 * Radius + 1) + Radius + x - a.X;
            objects.Add(new(key, index, key == 95 ? "Demo turret" : Terrain(x,z) == 'D' ? "Door" : "Wall",
                Hp(key), 100, true, true));
        }
        for(int z = 27; z <= 39; z++) Object(23,z);
        for(int x = 24; x <= 31; x++) Object(x,27);
        Object(21,35);
        var visible = pickups.Values.Where(t => Visible(a,t.X,t.Z)).ToArray();
        var options = visible.Where(t => Mission.Allows(Objective,t.Item.Action)).Select(t => t.Item with {
            Cell = (Radius+a.Z-t.Z)*(2*Radius+1)+Radius+t.X-a.X }).ToArray();
        var downed = visible.Where(t => t.Item.Action != "steal").Select(t =>
            new Contact(t.Item.Id,t.X,t.Z,"down",t.Item.Name,Direction.East,
                t.Item.Action == "rescue" ? "Raider" : "Colonist",Vitals:new(32,true,true,false)));
        var contacts = crew.Where(p => !p.Gone && p != a).Select(p => new Contact(p.Id, p.X, p.Z, "ally", p.Name,
                p.Facing, "Raider", "Smoke grenades", Draw: At(p), Vitals: Status(p)))
            .Concat(downed).Concat(defenders).Where(p => Visible(a, p.X, p.Z)).ToArray();
        // Exercise the alert without dealing damage in the browser simulation.
        long now = Environment.TickCount64, fired = now - now % 8000;
        bool incoming = Attack && now - fired < 2000 && contacts.Any(p => p.Id == 90);
        Shot[] shots = [];
        if (incoming)
        {
            var trail = Enumerable.Range(0, 13).Select(i => new TrailPoint(21 + (a.X - 21) * i / 12f,
                32 + (a.Z - 32) * i / 12f, fired + i * 30, i == 0)).ToArray();
            shots = [new(1, fired, true, 90, "Sage", new(21, 32), trail)];
        }
        int bearings = 0;
        foreach (var p in defenders)
            if (p.Kind == "Colonist" && !Visible(a, p.X, p.Z)) bearings |= Scan.Bearing(p.X - a.X, p.Z - a.Z);
        var effects = new List<CellEffect>();
        void Effect(int x, int z, uint gas, int fire = 0)
        {
            if (Visible(a, x, z) && Terrain(x, z) != '?')
                effects.Add(new((Radius + a.Z - z) * (2 * Radius + 1) + Radius + x - a.X, gas, fire));
        }
        Effect(20, 30, 0, 125);
        for (int i = -2; i <= 2; i++)
        for (int j = -2; j <= 2; j++)
        {
            int d = i*i + j*j;
            if (d > 5) continue;
            uint density = (uint)(230 - 32 * d);
            Effect(13 + i, 36 + j, density);
            Effect(19 + i, 34 + j, density << 8);
            foreach (var (cell, until) in smoke)
                if (until > now) Effect(cell.X + i, cell.Z + j, (uint)(density * Math.Min(until - now, 2000) / 2000));
        }
        // Repeating examples use the same monotonic clock for everyone in the raid.
        long age = now % 4000;
        string activity = !Attack || age < 1000 ? "Idle" : age < 2500 ? "Tracking" : age < 3100 ? "Firing" : "Offline";
        Emplacement[] turrets = Hp(95) > 0 && Visible(a, 21, 35)
            ? [new(95, 21, 35, "Demo turret", activity, activity == "Idle" ? 270 : 231)] : [];
        Bubble[] bubbles = Visible(a, 21, 32) ? [new(21, 32, 3.5f)] : [];
        Blast[] blasts = Attack && age is >= 2700 and < 3800 && Visible(a, 14, 29)
            ? [new(14, 29, 2.4f, now - age + 2700, now % 8000 < 4000)] : [];
        return new(a.Id, a.Name, "100%", new(a.X, a.Z, a.TerrainCache.Cells, contacts, a.Facing,
            Equipped: "Smoke grenades", UnderFire: incoming, SourceId: incoming ? 90 : null,
            Landscape: a.TerrainCache.Landscape, Draw: At(a), Shots: shots,
            CanTargetGround: true, RangedWeapon: true, Effects: effects.ToArray(), Bearings: bearings,
            Vitals: Status(a), Turrets: turrets, Bubbles: bubbles, Blasts: blasts, Objects: objects.ToArray(),
            Pickups: options, Carrying: a.Cargo?.Label()), a.Ack, a.Result);
    }

    public Frame Frame() => new("demo", id, Attack ? "assault" : "staging", false,
        crew.Where(p => !p.Gone).Select(Describe).ToArray(), SampleMs: Environment.TickCount64, Objective: Objective);

    private bool Free(int x, int z) => Terrain(x, z) is '.' or 'T' or 'E' or 'D'
        && !crew.Any(p => !p.Gone && p.X == x && p.Z == z)
        && !defenders.Any(p => p.X == x && p.Z == z);

    // A breadth-first search also finds the closest reachable exit for withdrawal.
    private bool Walk(Actor a, Order order)
    {
        bool exit = order.Action == "withdraw";
        a.Result = exit ? "No exit available" : "Destination unavailable";
        if (!exit && (Terrain(order.X, order.Z) == '?' || !Visible(a, order.X, order.Z))) return false;
        var start = (a.X, a.Z);
        var previous = new Dictionary<(int, int), (int, int)> { [start] = start };
        var frontier = new Queue<(int X, int Z)>();
        frontier.Enqueue(start);
        while (frontier.TryDequeue(out var cell))
        {
            if (exit ? Terrain(cell.X, cell.Z) == 'E' : cell == (order.X, order.Z))
            {
                var path = new Stack<(int, int)>();
                for (var step = cell; step != start; step = previous[step]) path.Push(step);
                a.Path.Clear();
                foreach (var step in path) a.Path.Enqueue(step);
                if (a.Path.TryPeek(out var first)) a.Face(first.X, first.Z);
                a.Withdrawing = exit;
                a.NextStep = Environment.TickCount64 + StepMs;
                a.Result = exit ? "Withdrawing" : path.Count == 0 ? "Holding position" : $"Moving to {cell.X} / {cell.Z}";
                if (exit && path.Count == 0) a.Gone = true;
                return true;
            }
            void Visit(int x, int z)
            {
                if (Free(x, z) && previous.TryAdd((x, z), cell)) frontier.Enqueue((x, z));
            }
            Visit(cell.X - 1, cell.Z);
            Visit(cell.X + 1, cell.Z);
            Visit(cell.X, cell.Z - 1);
            Visit(cell.X, cell.Z + 1);
        }
        return false;
    }

    private void Collect(Actor a)
    {
        a.Cargo = a.Fetch;
        a.Fetch = null;
        pickups.Remove(a.Cargo.Id);
        if (!Walk(a,new(a.Ack,"withdraw",0,0,0))) Stop(a.Id);
    }

    public void Stop(int pawn)
    {
        var a = crew.Single(p => p.Id == pawn);
        if (a.Gone) return;
        a.Path.Clear();
        a.Fetch = null;
        a.Withdrawing = false;
        if (a.Cargo == null) return;
        pickups[a.Cargo.Id] = (a.Cargo,a.X,a.Z);
        a.Cargo = null;
    }

    public void Advance(long now)
    {
        foreach (var cell in smoke.Where(pair => pair.Value <= now).Select(pair => pair.Key).ToArray()) smoke.Remove(cell);
        // Process due steps in time order, independent of the number of viewers polling.
        while (crew.Where(p => p.Path.Count > 0 && p.NextStep <= now).MinBy(p => p.NextStep) is { } a)
        {
            var next = a.Path.Dequeue();
            if (!Free(next.X, next.Z))
            {
                Stop(a.Id);
                a.Result = "Path blocked · Holding position";
                continue;
            }
            a.Face(next.X, next.Z);
            (a.X, a.Z) = next;
            a.NextStep += StepMs;
            if (a.Path.Count > 0) continue;
            if (a.Fetch != null) { Collect(a); continue; }
            a.Gone = a.Withdrawing;
            a.Result = "Moved · Holding position";
        }
    }

    public void Execute(int pawn, Order order)
    {
        var a = crew.Single(p => p.Id == pawn);
        a.Ack = order.Number;
        if (a.Gone) return;
        if (order.Action is "rescue" or "kidnap" or "steal")
        {
            if (!Attack || !Mission.Allows(Objective,order.Action) || !pickups.TryGetValue(order.Target,out var t) || t.Item.Action != order.Action ||
                (order.X,order.Z) != (t.X,t.Z) || !Visible(a,t.X,t.Z) ||
                crew.Any(p => p != a && p.Fetch?.Id == order.Target) || a.Cargo != null)
            {
                a.Result = "Target reserved or unavailable";
                return;
            }
            if (!Walk(a,order)) return;
            a.Fetch = t.Item;
            a.Result = "Collecting " + a.Fetch.Label() + " · then leaving map";
            if (a.Path.Count == 0) Collect(a);
            return;
        }
        if (a.Fetch != null || a.Cargo != null) Stop(a.Id);
        switch (order.Action)
        {
            case "move":
            case "withdraw":
                Walk(a, order);
                break;
            case "fire":
                if (Terrain(order.X, order.Z) == '?' || !Visible(a, order.X, order.Z)
                    || crew.Any(p => !p.Gone && p.X == order.X && p.Z == order.Z)
                    || defenders.Any(p => p.X == order.X && p.Z == order.Z))
                {
                    a.Result = "Choose visible ground without a pawn";
                    break;
                }
                a.Path.Clear();
                a.Face(order.X, order.Z);
                smoke[(order.X, order.Z)] = Environment.TickCount64 + 8000;
                a.Result = $"Simulated smoke at {order.X} / {order.Z}";
                break;
            case "shootObject":
            case "meleeObject":
                // Instant simulated hits exercise shared damage, destruction and sight changes.
                var tile = Terrain(order.X, order.Z);
                int key = ObjectId(order.X, order.Z);
                if (tile == '?' || key != order.Target || Hp(key) <= 0 ||
                    (tile is not ('#' or 'D') && key != 95) || !Visible(a, order.X, order.Z))
                {
                    a.Result = "Object no longer available";
                    break;
                }
                a.Path.Clear();
                a.Face(order.X, order.Z);
                durability[key] = Math.Max(0, Hp(key) - 35);
                foreach (var other in crew) other.TerrainCache = default;
                a.Result = Hp(key) == 0 ? "Simulated object destroyed" :
                    order.Action == "meleeObject" ? "Simulated melee hit" : "Simulated ranged hit";
                break;
            case "melee":
            case "attack":
                var target = defenders.Find(d => d.Id == order.Target && Visible(a, d.X, d.Z));
                if (target != null)
                {
                    a.Path.Clear();
                    a.Face(target.X, target.Z);
                    defenders.Remove(target);
                }
                a.Result = target == null ? "Choose a visible hostile pawn" : "Simulated hit · " + target.Name;
                break;
            case "hold": a.Path.Clear(); a.Result = "Holding position"; break;
        }
    }
}

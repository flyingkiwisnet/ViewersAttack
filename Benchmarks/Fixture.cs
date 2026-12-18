using ViewersAttack;

// Synthetic snapshots, no saves or player data. Simulate observer-local filtering,
// not RimWorld physics. Stable world coordinates let overlapping views share records.
static class Fixture
{
    const int Width = 61, Radius = Width / 2;
    public static Frame Make(string scene, int tick)
    {
        bool split = scene == "spread", combat = scene != "approach";
        int count = scene == "small" ? 5 : 25;
        long time = 123456700L + tick * 75;
        var actors = Enumerable.Range(0, count + 12).Select(i =>
        {
            int group = split ? i % 5 : 0;
            bool ally = i < count;
            float x = 70 + group * 80 + (ally ? (i % 6) * 2 + tick * .27f : 20 + (i % 5) * 2);
            float z = 100 + (i * 7 % 17) + MathF.Sin((i + tick) * .08f) * 3;
            return new Contact(112300 + i, (int)x, (int)z, ally ? "ally" : "enemy", "Pawn " + i,
                (Direction)((i + tick / 12) % 4), "human", i % 3 == 0 ? "Bolt-action rifle" : "Autopistol", null,
                new("#bd8765", "#332215", "Shaved", "#685d56", "Steel helmet", null), new(x, z),
                new(100 - (combat && i % 3 == 0 ? tick / 3 : 0), combat && i % 3 == 0, false, false));
        }).ToArray();
        Raider Observe(int seat)
        {
            var me = actors[seat];
            int left = me.X - Radius, top = me.Z + Radius;
            var cells = new char[Width * Width];
            var art = new char[cells.Length];
            var objects = new List<MapTarget>();
            var effects = new List<CellEffect>();
            var pictures = new List<Picture>();
            var sections = new HashSet<(int x, int z)>();
            for (int i = 0; i < cells.Length; i++)
            {
                int dx = i % Width - Radius, dz = Radius - i / Width;
                int x = dx + me.X, z = dz + me.Z;
                if (dx * dx + dz * dz > Radius * Radius || (dx > 15 && dz > (seat % 7) - 4))
                {
                    cells[i] = art[i] = '?';
                    continue;
                }
                sections.Add((x / 17 * 17, z / 17 * 17));
                int id = x * 500 + z;
                uint seed = (uint)id * 2654435761u;
                seed ^= seed >> 16;
                cells[i] = '.';
                art[i] = seed % 13 == 0 ? 'b' : 's';
                bool wall = x % 80 == 19 && z % 5 != 0;
                if (wall || seed % (combat ? 13 : 29) == 0)
                {
                    cells[i] = wall ? '#' : 'T';
                    art[i] = wall ? '#' : 'P';
                    // Identical thing IDs can have different action flags between viewers.
                    objects.Add(new(500000 + id, i, wall ? "Granite wall" : "Pine tree",
                        wall ? 450 - tick / 5 : 85, wall ? 450 : 85, seat % 4 != 0, true));
                }
                if (combat && x % 80 is >= 10 and < 15 && z is >= 108 and <= 112)
                    effects.Add(new(i, (uint)(125 + tick), 0));
            }
            bool Visible(float x, float z)
            {
                int col = (int)x - left, row = top - (int)z;
                return (uint)col < Width && (uint)row < Width && cells[row * Width + col] != '?';
            }
            var contacts = actors.Where(a => a.Id != me.Id && Visible(a.X, a.Z))
                .OrderByDescending(a => a.Z).ThenBy(a => a.X).ToArray();
            foreach (var (x, z) in sections)
                pictures.Add(new(1000000 + x * 1000 + z + (combat && x % 3 == 0 ? tick / 8 * 1000000 : 0), x, z));
            foreach (var a in contacts.Append(me))
            {
                for (int face = 0; face < 4; face++)
                    if (a.Id == me.Id || face == (int)a.Facing)
                        pictures.Add(new(a.Id * 5 + face, face, 0, a.Id));
                pictures.Add(new(a.Id * 5 + 4, 0, 0, a.Id, true));
            }
            var shots = new List<Shot>();
            if (combat)
            {
                for (int age = 0; age < 9; age++)
                {
                    int shot = tick + 20 - age;
                    var shooter = actors[count + shot % 12];
                    bool known = Visible(shooter.X, shooter.Z);
                    var trail = new List<TrailPoint>();
                    bool start = true;
                    for (int j = Math.Max(0, age * 4 - 28); j < Math.Min(24, age * 4 + 3); j++)
                    {
                        float x = shooter.X - j * .84f, z = shooter.Z + j * .125f;
                        if (!Visible(x, z)) { start = true; continue; }
                        trail.Add(new(x, z, time - age * 75 + (j - 2) * 16, start));
                        start = false;
                    }
                    bool incoming = shot % count == seat;
                    if (incoming || trail.Count > 0)
                        shots.Add(new(905000 + shot, time - age * 75, incoming,
                            known ? shooter.Id : null, known ? shooter.Name : null,
                            known ? new(shooter.X, shooter.Z) : null, trail.ToArray()));
                }
            }
            var view = new Scan(me.X, me.Z, new(cells), contacts, me.Facing, new(4.5f, "Jog", 4.2f, 60),
                me.Equipped, shots.Any(s => s.Incoming), Landscape: new(art), Look: me.Look, Pictures: pictures.ToArray(),
                Draw: me.Draw, Shots: shots.ToArray(), Effects: effects.ToArray(), Vitals: me.Vitals, Objects: objects.ToArray(),
                Bubbles: [], Turrets: [], Blasts: [], Pickups: [], Abilities: [], RangedWeapon: true,
                Sounds: combat ? [new(112 + tick, 42, time, me.X, me.Z, .65f, 1, seat % 3)] : []);
            return new(me.Id, me.Name, "Healthy", view, tick / 8, "Moving");
        }
        var pawns = Enumerable.Range(0, count).Select(Observe).ToArray();
        return new(new string('a', 32), scene, "assault", false, pawns,
            Retain: pawns.SelectMany(p => p.View.Pictures).Select(p => p.Id).Distinct().ToArray(), SampleMs: time);
    }
}

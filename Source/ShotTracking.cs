using RimWorld;
using Verse;
using Verse.AI;

namespace ViewersAttack;

internal sealed partial class Orders
{
    // Sample on game ticks so even a projectile that disappears between HTTP exchanges
    // leaves a short visible trail. Never transmit future destinations.
    private sealed class Flight(Projectile projectile, Thing source, bool incoming)
    {
        public readonly Projectile Projectile = projectile;
        public readonly Thing Source = source;
        public readonly bool Incoming = incoming;
        public readonly long Fired = Environment.TickCount64;
        public readonly List<TrailPoint> Points = new();
        public bool Break = true;
        public bool Done;
    }

    private readonly List<Flight> flights = new();

    // Resolve a visible flight on the game thread even if it ended between scans.
    internal Projectile ProjectileFor(int id) =>
        flights.FirstOrDefault(f => f.Projectile.thingIDNumber == id)?.Projectile;

    private bool Seen(Thing source) => source != null && source.Spawned && source.Map == pawn.Map &&
        (source is not Pawn shooter || !shooter.IsPsychologicallyInvisible()) && Visible(source.Position);

    public void Launched(Projectile shot)
    {
        if (!pawn.Spawned || shot.Map != pawn.Map) return;
        bool incoming = shot.intendedTarget.Thing == pawn;
        if (incoming) fireUntil = Environment.TickCount64 + 2000;
        if (flights.Count >= 64)
        {
            int oldest = flights.FindIndex(f => !f.Incoming);
            if (oldest < 0 && !incoming) return;
            flights.RemoveAt(Math.Max(0, oldest));
        }
        var flight = new Flight(shot, Seen(shot.Launcher) ? shot.Launcher : null, incoming);
        flights.Add(flight);
        Sample(flight, flight.Fired);
    }

    private void Sample(Flight flight, long now)
    {
        var shot = flight.Projectile;
        flight.Done = !shot.Spawned || now - flight.Fired > 10000;
        // The final map cell is retained on normal despawn. Custom projectiles can
        // require a live map to compute ExactPosition, so don't call it after despawn.
        var v = flight.Done ? shot.Position.ToVector3Shifted() : shot.ExactPosition;
        if (!v.ToIntVec3().InBounds(pawn.Map) || !Visible(v.ToIntVec3()))
        {
            flight.Break = true;
            return;
        }
        var points = flight.Points;
        float x = v.x - 0.5f, z = v.z - 0.5f;
        if (points.Count > 0 && points[^1].X == x && points[^1].Z == z) return;
        if (points.Count >= 48) points.RemoveAt(0);
        points.Add(new(x, z, now, flight.Break));
        flight.Break = false;
    }

    public void SampleShots()
    {
        if (flights.Count == 0 || !pawn.Spawned) return;
        long now = Environment.TickCount64;
        foreach (var f in flights)
            if (!f.Done) Sample(f, now);
    }

    private Shot[] RecentShots(long now)
    {
        if (flights.Count == 0) return [];
        var result = new List<Shot>();
        for (int i = flights.Count - 1; i >= 0; i--)
        {
            var f = flights[i];
            f.Points.RemoveAll(p => now - p.Ms > 650);
            bool alert = f.Incoming && now - f.Fired < 2000;
            if (f.Done && !alert && f.Points.Count == 0) { flights.RemoveAt(i); continue; }
            var source = Seen(f.Source) ? f.Source : null;
            var trail = new List<TrailPoint>();
            bool gap = true;
            foreach (var p in f.Points)
            {
                var cell = new IntVec3((int)MathF.Floor(p.X + .5f), 0, (int)MathF.Floor(p.Z + .5f));
                if (!Visible(cell)) { gap = true; continue; }
                trail.Add(gap ? p with { Start = true } : p);
                gap = false;
            }
            if (!alert && trail.Count == 0) continue;
            result.Add(new(f.Projectile.thingIDNumber, f.Fired, f.Incoming, source?.thingIDNumber,
                source?.LabelShort, source == null ? null : new Position(source.Position.x, source.Position.z),
                trail.ToArray()));
        }
        result.Reverse();
        return result.ToArray();
    }
}

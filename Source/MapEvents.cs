using RimWorld;
using Verse;

namespace ViewersAttack;

internal sealed partial class Orders
{
    // Retain a short, bounded history per assignment. Require sight at the event
    // and at transmission, just as for the observed parts of projectile trails.
    private readonly List<Blast> blasts = new();

    public void Exploded(Explosion explosion)
    {
        if (!pawn.Spawned || !Seen(explosion) || !float.IsFinite(explosion.radius)) return;
        var cell = explosion.Position;
        if (blasts.Count >= 24) blasts.RemoveAt(0);
        blasts.Add(new(cell.x, cell.z, explosion.radius, Environment.TickCount64, explosion.damType == DamageDefOf.EMP));
    }

    private Blast[] RecentBlasts(long now)
    {
        if (blasts.Count == 0) return [];
        blasts.RemoveAll(b => now - b.Started > 1100 || !Visible(new IntVec3(b.X, 0, b.Z)));
        return blasts.ToArray();
    }

    private static Vitals Condition(Pawn p)
    {
        static bool Shielded(ThingWithComps t) => t.GetComp<CompShield>()?.ShieldState == ShieldState.Active;
        var set = p.health.hediffSet;
        int health = (int)MathF.Round(Math.Clamp(p.health.summaryHealth.SummaryHealthPercent, 0, 1) * 100);
        bool wounded = set.hediffs.Any(h => h is Hediff_Injury && !h.IsPermanent());
        bool shield = Shielded(p) || p.apparel?.WornApparel.Any(Shielded) == true;
        return new(health, wounded, set.BleedRateTotal > 0, shield);
    }

    private Emplacement DescribeTurret(Building_Turret turret, long now)
    {
        var gun = turret as Building_TurretGun;
        bool firing = turret.AttackVerb?.state == VerbState.Bursting ||
            flights.Any(f => f.Source == turret && now - f.Fired < 400);
        string state = gun?.Active == false ? "Offline" : firing ? "Firing" :
            turret.CurrentTarget.IsValid ? "Tracking" : "Idle";
        return new(turret.thingIDNumber, turret.Position.x, turret.Position.z, turret.LabelShort, state,
            gun?.Top?.CurRotation ?? turret.Rotation.AsAngle);
    }
}

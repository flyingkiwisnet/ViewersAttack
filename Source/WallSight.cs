using RimWorld;
using Verse;

namespace ViewersAttack;

internal static class WallSight
{
    // A centre ray clips the previous wall on a long facade. Check the open
    // space against either face towards the observer, never the far side.
    // Only the structure is exposed. Do not use this for occupants or shots.
    internal static Building Exposed(IntVec3 origin, IntVec3 cell, Map map, int radius)
    {
        if (origin.DistanceToSquared(cell) > radius * radius || !cell.InBounds(map)) return null;
        var wall = cell.GetEdifice(map);
        if (wall == null || !(wall is Building_Door || wall.def.IsWall || wall.def.building?.isNaturalRock == true))
            return null;

        bool Clear(IntVec3 near) => near.CanBeSeenOverFast(map) &&
            GenSight.LineOfSight(origin, near, map, skipFirstCell: true);

        int dx = Math.Sign(origin.x - cell.x), dz = Math.Sign(origin.z - cell.z);
        if (dx != 0 && Clear(new IntVec3(cell.x + dx, 0, cell.z))) return wall;
        if (dz != 0 && Clear(new IntVec3(cell.x, 0, cell.z + dz))) return wall;
        return null;
    }
}

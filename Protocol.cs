namespace ViewersAttack;

// Only plain data crosses the boundary between the game thread and local relay.
// Clockwise from map north, matching RimWorld's Rot4.AsInt. Older builds omit facing.
public enum Direction { North = 0, East = 1, South = 2, West = 3 }
public record Movement(float Stat, string Pace, float? RouteSpeed, int? TicksPerSecond);
public record Appearance(string Skin, string Hair, string Style, string Clothing, string Hat, string Beard);
public record Position(float X, float Z);
public record TrailPoint(float X, float Z, long Ms, bool Start);
public record Shot(int Id, long Fired, bool Incoming, int? Source, string Name, Position Origin, TrailPoint[] Trail,
    int? Sprite = null);
// Sparse indices in Scan.Cells. Gas packs four 8-bit densities, low byte first.
public record CellEffect(int Cell, uint Gas, int Fire);
public record Vitals(int Health, bool Wounded, bool Bleeding, bool Shield);
public record Bubble(int X, int Z, float Radius, int? Pawn = null);
public record Emplacement(int Id, int X, int Z, string Name, string State, float Angle);
public record Blast(int X, int Z, float Radius, long Started, bool Emp);
// Cell is a visible index in Scan.Cells, including each visible tile of a large building.
public record Pickup(int Id, int Cell, string Action, string Name, int Count)
{
    public string Label() => Count > 1 ? $"{Count} × {Name}" : Name;
    public string Delivered() => (Action switch { "rescue" => "Rescued ", "kidnap" => "Kidnapped ", _ => "Stole " }) + Label();
}
public record MapTarget(int Id, int Cell, string Name, int Hp, int MaxHp, bool Ranged, bool Melee, bool Ignite = false);
public record SoundCue(int Event, int Clip, long Started, int X, int Z, float Gain, float Pitch, int? MuffledPan = null);
// Transient mono PCM16 with a four-byte little-endian sample rate prefix.
public record SoundUpload(int Id, byte[] Audio)
{
    public const int Limit = 64, MaxBytes = 192004;
}
public record Skill(string Key, string Name, string Description, string Mode, float Range, float Radius,
    float Warmup, float Hemogen, int Ticks, int Charges, int MaxCharges, string Disabled, int Icon = 0,
    int[] Targets = null);
// Visible affected cells use the same north-first indices as the terrain scan.
public record CastProgress(string Key, string Name, int Left, int Total, int[] Cells);
public record Scan(int X, int Z, string Cells, Contact[] Contacts, Direction? Facing = null, Movement Movement = null,
    string Equipped = null, bool UnderFire = false, bool RangedHit = false, int? SourceId = null,
    string Landscape = null, Appearance Look = null, Picture[] Pictures = null,
    Position Draw = null, Shot[] Shots = null, bool CanTargetGround = false, CellEffect[] Effects = null,
    int Bearings = 0, Vitals Vitals = null, Bubble[] Bubbles = null, Emplacement[] Turrets = null, Blast[] Blasts = null,
    MapTarget[] Objects = null, SoundCue[] Sounds = null, Pickup[] Pickups = null, string Carrying = null, Skill[] Abilities = null,
    CastProgress Casting = null, bool Airborne = false, bool RangedWeapon = false)
{
    public const int DefaultRadius = 30;

    // One bit per 22.5 degree sector clockwise from north. Never send hidden pawn positions.
    public static int Bearing(int dx, int dz) => dx == 0 && dz == 0 ? 0 :
        1 << ((int)Math.Floor(Math.Atan2(dx, dz) * 8 / Math.PI + .5) & 15);
}
public record Contact(int Id, int X, int Z, string Side, string Name, Direction? Facing = null,
    string Kind = null, string Equipped = null, string Species = null, Appearance Look = null, Position Draw = null,
    Vitals Vitals = null);
public record Raider(int Id, string Name, string Status, Scan View = null, int Ack = 0, string Result = "",
    int Group = 0, bool Preparing = false, string Objective = null);
public record Outcome(int Id, string Viewer, string Pawn, string Result, string Health, int Orders, string Extraction = null);
public record RaidReport(string Raid, string Reason, Outcome[] Outcomes);
// Mission changes keep the same assault, assignments and order sequence.
public static class Mission
{
    public const string Assault = "Assault", Looting = "Looting", Kidnapping = "Kidnapping";
    public static bool Allows(string mission, string action) => action switch
    {
        "steal" => mission == Looting,
        "kidnap" => mission == Kidnapping,
        _ => true
    };
}
public record TransferStats(long Media429, long Media409, long Media412, long Media425, long MediaTimeout, long MediaOther, long Retries, long Recovered, long GameErrors, long Game429, long MediaMs, long MediaP95, long QueueMs, long RevisionMs, long Compared, long Pixels, long ChangedCells, long Minor, long NoBase,
    long FromThings, long FromBuildings, long FromBuildingsDamage, long FromTerrain, long FromSnow, long FromFogOfWar);
public record GamePerformance(int? TicksPerSecond, double PrepareMs, int? GraphicsWaiting, int GraphicsSent, GraphicsChanges Changes = null, int MediaInFlight = 0, int MediaFailures = 0, TransferStats Traffic = null, int StableDraws = 0);
public record GraphicsChanges(int Things, int Buildings, int Damage, int Terrain, int Snow, int Fog,
    int SectionsInvalidated, int FacingsInvalidated, int SectionsUnchanged, int SpritesUnchanged,
    int SectionsUpdated, int SpritesUpdated);
public record Frame(string Game, string Raid, string Phase, bool Paused, Raider[] Pawns, string ReleaseReason = null,
    Upload[] Uploads = null, int[] Retain = null, long SampleMs = 0, SoundUpload[] SoundUploads = null, int[] KeepSounds = null, RaidReport Report = null, string Objective = Mission.Assault, GamePerformance Performance = null, bool Immediate = false, bool PodsIncoming = false, bool PodsClosed = false,
    bool Adaptive = false, int[] Armed = null, Picture[] Ahead = null, bool TerrainV4 = false);

// A revision is unique within the raid. Map origins are south-west, pixel rows north first.
public record Picture(int Id, int X, int Z, int? Pawn = null, bool Equipment = false, float ProjectileSpan = 0, bool Icon = false)
{
    public const int Cells = 17, Scale = 24, Portrait = 128;
    public const int ProjectileSize = 64;
    public int Width => Icon || ProjectileSpan > 0 ? ProjectileSize : Pawn.HasValue ? Portrait : Cells * Scale;
}
public record Upload(int Id, byte[] Compressed, int Width = 0, int Parent = 0, bool Preload = false, int FullBytes = 0);
public record Order(int Number, string Action, int X, int Z, int Target, string Ability = null);
public record Lease(int Pawn, string Viewer, Order Order, bool Sound = false);
public record Deployment(int Assigned, int Equipped, int Terrain, int Loaded, bool Ready, int WaitMs, bool TimedOut);
public record Reply(string Raid, Lease[] Leases, bool CacheV2 = false, bool Preload = false,
    int ImmediateMin = 0, int ReadyCount = 0, int ReadyMs = 0, int BriefMs = 0, int[] PreviewIds = null, Deployment Deploy = null, int? Waiting = null);

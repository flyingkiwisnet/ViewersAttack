using System.IO.Compression;
using HarmonyLib;
using RimWorld;
using UnityEngine;
using Verse;

namespace ViewersAttack;

// Only the game thread touches the engine. Limit GPU readbacks per scan even in large raids.
internal sealed class RaidPictures
{
    internal record Pixels(int Id, byte[] Data, bool Preload = false, int Parent = 0, byte[] Previous = null, ulong Causes = 0)
    {
        private static byte[] Pack(byte[] bytes)
        {
            using var buffer = new MemoryStream();
            using (var zip = new ZLibStream(buffer, CompressionLevel.Fastest, true)) zip.Write(bytes);
            return buffer.ToArray();
        }
        // Compression stays off the game thread. XOR is lossless for every RGBA channel.
        public Upload Compress(bool fullOnly = false, TransferMonitor monitor = null)
        {
            int width = (int)Math.Sqrt(Data.Length / 4);
            var full = Pack(Data);
            if(width==408 && Previous==null) monitor?.FirstSection();
            if (!fullOnly && Previous != null && Data.Length == Previous.Length)
            {
                var xor = new byte[Data.Length];
                for (int i = 0; i < Data.Length; i++) xor[i] = (byte)(Data[i] ^ Previous[i]);
                if(width==408) monitor?.Observe(xor,Causes);
                var patch = Pack(xor);
                if (patch.Length < full.Length)
                    return new(Id, patch, width, Parent, Preload, full.Length);
            }
            return new(Id, full, width, 0, Preload, full.Length);
        }
    }

    private readonly record struct Key(int X, int Z, int? Pawn = null, int? Item = null);
    private readonly Dictionary<Key, Picture> ready = new();
    private readonly Dictionary<Key, ulong> causes = new();
    private readonly Dictionary<Key, long> retry = new();
    private readonly Dictionary<ThingDef, Picture> projectiles = new();
    private readonly Dictionary<Key, (Picture Pic, byte[] Data)> previous = new();
    private readonly Dictionary<Key, long> lastVisible = new();
    private readonly Dictionary<Key, int> inTransit = new();
    private readonly HashSet<int> publishing = new();
    private readonly Dictionary<Key, (Picture Pic, byte[] Data)> pendingTerrain = new();
    private readonly Dictionary<Key, long> neededSince = new();
    private readonly Dictionary<Key, long> renderedAt = new();
    private Map map;
    private readonly Dictionary<Material, Material> still = new();
    internal int StableDraws { get; private set; }
    private bool captureFallback;
    // Some shaders keep _SwayHead as a uniform outside the properties block.
    // The installed WindManager registers those materials too.
    private static readonly System.Reflection.FieldInfo WindMaterials =
        AccessTools.Field(typeof(WindManager), "plantMaterials");
    private readonly HashSet<Material> wind = new();
    private int registered;
    private void RefreshWindMaterials()
    {
        if (WindMaterials?.GetValue(null) is not List<Material> materials) return;
        if (registered > materials.Count) { wind.Clear(); registered = 0; }
        while (registered < materials.Count) wind.Add(materials[registered++]);
    }
    // Never set a shader parameter on a game-owned material. Keep the same atlas,
    // tint, growth and damage, freezing only wind displacement in our camera.
    private Material CaptureMaterial(Material original)
    {
        if (captureFallback) return original;
        try
        {
            int sway = ShaderPropertyIDs.SwayHead;
            if (!wind.Contains(original) && !original.HasProperty(sway)) return original;
            if (!still.TryGetValue(original, out var local))
                still.Add(original, local = new Material(original));
            else local.CopyPropertiesFromMaterial(original);
            local.SetFloat(sway, 0f);
            StableDraws++;
            return local;
        }
        catch (Exception ex)
        {
            captureFallback = true;
            Log.WarningOnce("[Viewers Attack!] Static plant capture unavailable. " + ex.Message, 71320682);
            return original;
        }
    }
    private int revision;
    private readonly Dictionary<Texture2D, Picture> icons = new();
    private int things, buildings, damage, terrain, snow, fog, sectionsDirty, facingsDirty;
    private int sameSections, sameSprites, updatedSections, updatedSprites;
    internal GraphicsChanges Changes => new(things, buildings, damage, terrain, snow, fog,
        sectionsDirty, facingsDirty, sameSections, sameSprites, updatedSections, updatedSprites);
    internal long QueueAge, RevisionAge;
    internal int? Waiting { get; private set; }
    private const int Size = Picture.Cells;

    public void Clear()
    {
        foreach (var copy in still.Values) UnityEngine.Object.Destroy(copy);
        still.Clear(); wind.Clear(); registered = 0;
        probeSection = null; probeFlags = 0; probeAt = 0;
        map = null;
        Waiting = null;
        QueueAge = RevisionAge = 0;
        ready.Clear();
        causes.Clear();
        renderedAt.Clear();
        previous.Clear(); lastVisible.Clear(); pendingTerrain.Clear(); neededSince.Clear(); inTransit.Clear(); publishing.Clear();
        projectiles.Clear();
        icons.Clear();
        retry.Clear();
    }

    // Called on the game thread. Completion order is independent of capture order.
    // A failed batch must not invalidate unrelated sections or a later raid.
    internal void Complete(List<Pixels> batch, bool success)
    {
        foreach (var pixel in batch)
        {
            if (!publishing.Remove(pixel.Id)) continue;
            foreach (var k in inTransit.Where(p => p.Value == pixel.Id).Select(p => p.Key).ToArray())
            {
                inTransit.Remove(k);
                bool hadBase = pendingTerrain.Remove(k, out var prior);
                if (success) { neededSince.Remove(k); continue; }
                if (ready.GetValueOrDefault(k)?.Id == pixel.Id) ready.Remove(k);
                if (previous.GetValueOrDefault(k).Pic?.Id == pixel.Id)
                {
                    previous.Remove(k);
                    if (hadBase) previous[k] = prior;
                }
            }
            if (!success)
                foreach (var texture in icons.Where(p => p.Value?.Id == pixel.Id).Select(p => p.Key).ToArray())
                    icons.Remove(texture);
            if (!success)
                foreach (var def in projectiles.Where(p => p.Value?.Id == pixel.Id).Select(p => p.Key).ToArray())
                    projectiles.Remove(def);
        }
    }

    internal void Changed(MapDrawer drawer, IntVec3 cell, ulong flags)
    {
        if (map?.mapDrawer != drawer || (flags & ((ulong)MapMeshFlagDefOf.Things |
            MapMeshFlagDefOf.Buildings | MapMeshFlagDefOf.BuildingsDamage | MapMeshFlagDefOf.Terrain |
            MapMeshFlagDefOf.Snow | MapMeshFlagDefOf.FogOfWar)) == 0) return;
        // Count flags only when an existing section actually needed invalidation.
        int before = sectionsDirty;
        // Resolve RimWorld defs on the game thread before dispatching compression.
        ulong mask=0;
        if ((flags & (ulong)MapMeshFlagDefOf.Things)!=0) mask|=1UL<<0;
        if ((flags & (ulong)MapMeshFlagDefOf.Buildings)!=0) mask|=1UL<<1;
        if ((flags & (ulong)MapMeshFlagDefOf.BuildingsDamage)!=0) mask|=1UL<<2;
        if ((flags & (ulong)MapMeshFlagDefOf.Terrain)!=0) mask|=1UL<<3;
        if ((flags & (ulong)MapMeshFlagDefOf.Snow)!=0) mask|=1UL<<4;
        if ((flags & (ulong)MapMeshFlagDefOf.FogOfWar)!=0) mask|=1UL<<5;
        // A canopy, footprint or connected wall may cross a seam. Duplicate dirties coalesce.
        for (int z = Math.Max(0, cell.z - 4) / Size; z <= (cell.z + 4) / Size; z++)
        for (int x = Math.Max(0, cell.x - 4) / Size; x <= (cell.x + 4) / Size; x++)
        {
            var k = new Key(x * Size, z * Size);
            if (probeEnabled && probeSection == k) probeFlags |= mask;
            if (previous.ContainsKey(k)) causes[k]=causes.GetValueOrDefault(k)|mask;
            if (!ready.Remove(k)) continue;
            sectionsDirty++;
            // Merge rapid damage/mesh events without delaying the first render
            // or sliding the deadline forward every time another change arrives.
            if (previous.ContainsKey(k) && renderedAt.TryGetValue(k, out var last))
                retry[k] = last + 350;
        }
        if (before == sectionsDirty) return;
        if ((flags & (ulong)MapMeshFlagDefOf.Things) != 0) things++;
        if ((flags & (ulong)MapMeshFlagDefOf.Buildings) != 0) buildings++;
        if ((flags & (ulong)MapMeshFlagDefOf.BuildingsDamage) != 0) damage++;
        if ((flags & (ulong)MapMeshFlagDefOf.Terrain) != 0) terrain++;
        if ((flags & (ulong)MapMeshFlagDefOf.Snow) != 0) snow++;
        if ((flags & (ulong)MapMeshFlagDefOf.FogOfWar) != 0) fog++;
    }

    internal void Changed(Pawn pawn)
    {
        if (map == null || pawn == null) return;
        for (int i = 0; i < 4; i++) if (ready.Remove(new(i, 0, pawn.thingIDNumber))) facingsDirty++;
    }

    public Frame Capture(Frame frame, Map current, List<Pixels> uploads, IReadOnlyDictionary<int, Orders> controls, bool capture, bool cacheV2, bool preload, bool background, List<Pawn> incoming)
    {
        try
        {
            if (map != current) { Clear(); map = current; }
            var wanted = new Dictionary<Key, int>();
            var ahead = new List<Key>();
            var permitted = new Dictionary<int, HashSet<Key>>();
            var visible = new HashSet<int>();
            var pawns = current.mapPawns.AllPawnsSpawned.ToDictionary(p => p.thingIDNumber);
            if (incoming != null)
                foreach (var p in incoming) pawns[p.thingIDNumber] = p;
            foreach (var raider in frame.Pawns)
            {
                if (raider.View is not Scan scan) continue;
                var keys = permitted[raider.Id] = new();
                void Want(Key key, int distance)
                {
                    if (keys.Add(key) && (!wanted.TryGetValue(key, out int d) || distance < d))
                        wanted[key] = distance;
                    if (key.Pawn is int id) visible.Add(id);
                }
                void WantPawn(int id, Direction? direction, int distance)
                {
                    Want(new((int)direction, 0, id), distance);
                    if (pawns.GetValueOrDefault(id)?.equipment?.Primary is Thing item)
                        Want(new(0, 0, id, item.thingIDNumber), distance + 1);
                }
                // Only the assigned viewer gets all four directions. Put the current
                // and front images first in the manifest, then gear and turns.
                Want(new((int)(scan.Facing ?? Direction.South), 0, raider.Id), -5);
                Want(new(Rot4.South.AsInt, 0, raider.Id), -4);
                if (pawns.GetValueOrDefault(raider.Id)?.equipment?.Primary is Thing held)
                    Want(new(0, 0, raider.Id, held.thingIDNumber), -3);
                for (int facing = 0; facing < 4; facing++)
                {
                    var turn = new Key(facing, 0, raider.Id);
                    // First captures precede terrain. Rechecking an already cached
                    // off-angle portrait after SetDirty can wait for visible work.
                    Want(turn, previous.ContainsKey(turn) ? 900 : -2);
                }
                foreach (var c in scan.Contacts)
                    WantPawn(c.Id, c.Facing, Math.Abs(scan.X - c.X) + Math.Abs(scan.Z - c.Z));

                int width = (int)Math.Sqrt(scan.Cells.Length);
                for (int i = 0; i < scan.Cells.Length; i++)
                {
                    if (scan.Cells[i] == '?') continue;
                    int x = (scan.X + i % width - width / 2) / Size * Size;
                    int z = (scan.Z + width / 2 - i / width) / Size * Size;
                    Want(new(x, z), Math.Abs(scan.X - x - Size / 2) + Math.Abs(scan.Z - z - Size / 2));
                }
            }
            // A missing section should not sit behind a stream of dirty re-renders.
            // Age refreshes too, so an ongoing chase cannot starve changed terrain.
            long scanTime = Environment.TickCount64;
            foreach (var k in neededSince.Keys.ToArray())
                if ((ready.ContainsKey(k) && !inTransit.ContainsKey(k)) || !wanted.ContainsKey(k)) neededSince.Remove(k);
            foreach (var k in wanted.Keys.ToArray())
            {
                if (k.Pawn.HasValue || ready.ContainsKey(k)) continue;
                neededSince.TryAdd(k, scanTime);
                int age = (int)Math.Min(500, (scanTime - neededSince[k]) / 25);
                wanted[k] += (previous.ContainsKey(k) ? 70 : 0) - age;
            }
            foreach (var k in wanted.Keys)
                if (!k.Pawn.HasValue) lastVisible[k] = scanTime;
            // Only Want() above adds to permitted. Predictions never enter the visible manifest.
            const int speculative = 1000;
            bool urgent = wanted.Keys.Any(k => !k.Pawn.HasValue &&
                !ready.ContainsKey(k) && !inTransit.ContainsKey(k) && retry.GetValueOrDefault(k) <= scanTime);
            void Predict(Key k, int rank)
            {
                if (!wanted.TryGetValue(k, out int old) || rank < old) wanted[k] = rank;
            }
            if (cacheV2 && frame.Phase == "assault")
            {
                // Give the current corridor priority over unused historical bases.
                foreach (var k in previous.Keys.Where(k => !k.Pawn.HasValue)
                    .OrderByDescending(k => lastVisible.GetValueOrDefault(k)))
                    Predict(k, speculative + 600);
            }
            if (preload && (frame.Phase == "staging" || frame.Phase == "assault" && permitted.Count>0))
            {
                var paths = new Approach(current.Size.x,current.Size.z);
                var targets = current.mapPawns.FreeColonistsSpawned
                    .Where(c => !c.Dead && !c.Downed && !c.IsPsychologicallyInvisible())
                    .Select(c=>(c.Position.x,c.Position.z));
                var focus=Approach.Focus(targets,(current.Center.x,current.Center.z));
                foreach (var a in frame.Pawns)
                {
                    if (!pawns.TryGetValue(a.Id, out var p)) continue;
                    // Before the draw, warm likely entry points. After it, spend
                    // the available bandwidth on actual seats and reserved pods.
                    if (permitted.Count>0 && !permitted.ContainsKey(a.Id)) continue;
                    var carrier = incoming==null ? p : p.SpawnedParentOrMe;
                    if (carrier==null || carrier.Map!=current) continue;
                    var origin=carrier.Position;
                    paths.Add(origin.x,origin.z,focus.X,focus.Z,Integration.SightRadius);
                    Predict(new(origin.x/Size*Size,origin.z/Size*Size),speculative);
                    if(incoming!=null || frame.Phase=="assault")continue;
                    Predict(new(p.Rotation.AsInt, 0, a.Id), speculative);
                    if (p.equipment?.Primary is Thing gear)
                        Predict(new(0, 0, a.Id, gear.thingIDNumber), speculative + 2);
                    for (int facing = 0; facing < 4; facing++)
                        Predict(new(facing, 0, a.Id), speculative + 5 + facing);
                }
                int forecastCount=0;
                foreach(var section in paths.Sections().OrderBy(s=>s.Rank))
                {
                    var key=new Key(section.X,section.Z);
                    if(!wanted.TryGetValue(key,out var priority)||priority>=speculative)
                    {
                        if(forecastCount>=40)continue;
                        forecastCount++;
                    }
                    ahead.Add(key);
                    Predict(key,speculative+section.Rank);
                }
            }
            // A contact moving through cover may leave and return several times.
            // Hold recent sprites privately. Never re-render a hidden invalidation.
            if (cacheV2)
            {
                long now = Environment.TickCount64;
                foreach (var k in wanted.Keys)
                    if (k.Pawn.HasValue && wanted[k] < speculative) lastVisible[k] = now;
                foreach (var k in lastVisible.Keys.ToArray())
                    if (k.Pawn.HasValue && (now - lastVisible[k] > 15000 || !ready.ContainsKey(k) && !wanted.ContainsKey(k)))
                        lastVisible.Remove(k);
                foreach (var k in lastVisible.OrderByDescending(pair => pair.Value).Select(pair => pair.Key)
                    .Where(k => k.Pawn.HasValue && ready.ContainsKey(k) && !wanted.ContainsKey(k)).Take(96))
                    Predict(k, speculative + 100);
            }
            // Reserve room for changing visible sections and every combat sprite.
            int terrainBudget = Integration.TerrainCache, pawnBudget = 384;
            foreach (var pair in wanted.OrderBy(k => k.Value).ToArray())
            {
                int left = pair.Key.Pawn.HasValue ? pawnBudget-- : terrainBudget--;
                if (left <= 0 && pair.Value >= speculative) wanted.Remove(pair.Key);
            }
            foreach (var k in previous.Keys.ToArray())
                if (!inTransit.ContainsKey(k) && !wanted.ContainsKey(k) && !(k.Pawn is int id && k.Item == null && visible.Contains(id))) previous.Remove(k);
            foreach (var k in ready.Keys.ToArray())
                if (!wanted.ContainsKey(k) && !(k.Pawn is int id && k.Item == null && visible.Contains(id))) ready.Remove(k);
            foreach (var k in renderedAt.Keys.ToArray())
                if (!wanted.ContainsKey(k) && !inTransit.ContainsKey(k))
                {
                    renderedAt.Remove(k);
                    causes.Remove(k);
                    lastVisible.Remove(k);
                    retry.Remove(k);
                }
            int sections = capture || background ? 1 : 0, portraits = capture ? 2 : 0;
            foreach (var k in wanted.OrderBy(p => p.Value).Select(p => p.Key))
            {
                bool warm = wanted[k] >= speculative;
                if (!warm && !capture) continue;
                if (warm && (frame.Phase == "assault" && (k.Pawn.HasValue || !ahead.Contains(k)) || !preload || !background || urgent ||
                    k.Pawn.HasValue && (!capture || permitted.Count>0))) continue;
                if (ready.ContainsKey(k) || inTransit.ContainsKey(k) || retry.GetValueOrDefault(k) > Environment.TickCount64) continue;
                if (k.Pawn.HasValue ? portraits-- <= 0 : sections-- <= 0) continue;
                try
                {
                    byte[] rgba;
                    if (k.Pawn is int id)
                    {
                        if (!pawns.TryGetValue(id, out var pawn)) continue;
                        if (k.Item.HasValue) rgba = RenderEquipment(pawn.equipment.Primary);
                        else
                        {
                            var target = PortraitsCache.Get(pawn, new Vector2(Picture.Portrait, Picture.Portrait),
                                new Rot4((byte)k.X), supersample: false, compensateForUIScale: false);
                            rgba = Read(target, Picture.Portrait);
                        }
                    }
                    else
                    {
                        int drawsBefore = StableDraws;
                        rgba = RenderSection(k.X, k.Z);
                        if (probeEnabled && StableDraws != drawsBefore) probeSection ??= k;
                        renderedAt[k] = scanTime;
                    }
                    var old = previous.GetValueOrDefault(k);
                    causes.Remove(k,out var flags);
                    if (cacheV2 && old.Data != null && rgba.AsSpan().SequenceEqual(old.Data))
                    {
                        if (k.Pawn.HasValue) sameSprites++; else sameSections++;
                        ready[k] = old.Pic;
                        retry.Remove(k);
                        continue;
                    }
                    ready[k] = new(++revision, k.X, k.Z, k.Pawn, k.Item.HasValue);
                    if (k.Pawn.HasValue) updatedSprites++; else updatedSections++;
                    // Keep the last pixels for visible facings too. PortraitsCache.SetDirty
                    // can be raised without any change to the rendered image.
                    if (cacheV2 && (!k.Pawn.HasValue || old.Pic != null || previous.Count < 456))
                    {
                        if (!k.Pawn.HasValue && old.Pic != null)
                            pendingTerrain[k] = old;
                        previous[k] = (ready[k], rgba);
                    }
                    if (cacheV2) { publishing.Add(revision); inTransit[k] = revision; }
                    uploads.Add(new(revision, rgba, warm, old.Pic?.Id ?? 0, k.Pawn.HasValue ? null : old.Data, flags));
                    retry.Remove(k);
                }
                catch (Exception ex)
                {
                    retry[k] = Environment.TickCount64 + 10000;
                    Log.WarningOnce("[Viewers Attack!] Using illustrated " + (k.Pawn.HasValue ? "pawn" : "terrain") +
                        " while rendering retries. " + ex, k.Pawn.HasValue ? 71320646 : 71320647);
                }
            }
            if (probeEnabled) ProbeTerrain();
            int newSprites = 0;
            foreach (var (id, keys) in permitted)
            {
                int index = Array.FindIndex(frame.Pawns, p => p.Id == id);
                var pawn = frame.Pawns[index];
                var images = new List<Picture>();
                if (pawn.View.Abilities is { } skills)
                for (int j = 0; j < skills.Length; j++)
                {
                    var texture = controls[id].SkillIcon(skills[j].Key);
                    if (texture == null || texture == BaseContent.BadTex) continue;
                    if (!icons.TryGetValue(texture, out var icon))
                    {
                        if (!capture || newSprites >= 2) continue;
                        newSprites++;
                        icons[texture] = icon = RenderIcon(texture, uploads);
                        if (cacheV2 && icon != null) publishing.Add(icon.Id);
                    }
                    if (icon == null || publishing.Contains(icon.Id)) continue;
                    skills[j] = skills[j] with { Icon = icon.Id };
                    if (!images.Contains(icon)) images.Add(icon);
                }
                var shots = pawn.View.Shots;
                for (int i = 0; i < shots.Length; i++)
                {
                    var shot = shots[i];
                    if (shot.Trail.Length == 0) continue;
                    var projectile = controls[id].ProjectileFor(shot.Id);
                    if (projectile == null) continue;
                    if (!projectiles.TryGetValue(projectile.def, out var sprite))
                    {
                        if (!capture || newSprites >= 2 || projectiles.Count >= 64) continue;
                        newSprites++;
                        sprite = RenderProjectile(projectile, uploads);
                        projectiles[projectile.def] = sprite;
                        if (cacheV2 && sprite != null) publishing.Add(sprite.Id);
                    }
                    if (sprite == null || publishing.Contains(sprite.Id)) continue;
                    shots[i] = shot with { Sprite = sprite.Id };
                    if (!images.Contains(sprite)) images.Add(sprite);
                }
                // Never advertise pending revisions to a high-latency client.
                foreach (var k in keys)
                {
                    if (ready.TryGetValue(k, out var pic) && !publishing.Contains(pic.Id))
                        images.Add(pic);
                    // While rechecking a section, keep its previous revision in the
                    // manifest. The relay still filters individual cells by current sight.
                    else if (!k.Pawn.HasValue && cacheV2)
                    {
                        if (pendingTerrain.TryGetValue(k, out var pending)) images.Add(pending.Pic);
                        else if (previous.TryGetValue(k, out var prior) && !publishing.Contains(prior.Pic.Id))
                            images.Add(prior.Pic);
                    }
                }
                frame.Pawns[index] = pawn with { View = pawn.View with { Pictures = images.ToArray() } };
            }
            QueueAge = RevisionAge = 0;
            foreach(var (k,since) in neededSince)
            {
                long ms = Math.Max(0,scanTime-since);
                QueueAge = Math.Max(QueueAge,ms);
                if(pendingTerrain.ContainsKey(k) || !inTransit.ContainsKey(k) && previous.ContainsKey(k))
                    RevisionAge = Math.Max(RevisionAge,ms);
            }
            Waiting = wanted.Count(p => p.Value < speculative && !ready.ContainsKey(p.Key));
            // Ahead belongs only to the game-to-relay frame, never the viewer scan.
            var forecast = ahead.Select(k=>ready.GetValueOrDefault(k))
                .Where(pic=>pic!=null && !publishing.Contains(pic.Id)).Take(64).ToArray();
            return frame with { Ahead=forecast.Length==0?null:forecast, Retain = ready.Values.Concat(projectiles.Values).Concat(icons.Values)
                .Where(p => p != null).Select(p => p.Id).Concat(previous.Values.Select(v => v.Pic.Id)).Concat(publishing)
                .Concat(pendingTerrain.Values.Select(v => v.Pic.Id)).Distinct().ToArray() };
        }
        catch (Exception ex)
        {
            Clear();
            uploads.Clear();
            Log.WarningOnce("[Viewers Attack!] Graphics unavailable. " + ex, 71320648);
            return frame;
        }
    }

    // Only static map layers. The streamer's pending draw commands, colonist UI and
    // dynamic pawns must never appear in the shared background.
    private static readonly Type[] Layers = [typeof(SectionLayer_Terrain), typeof(SectionLayer_TerrainScatter),
        typeof(SectionLayer_TerrainEdges), typeof(SectionLayer_Snow), typeof(SectionLayer_ThingsGeneral),
        typeof(SectionLayer_BuildingsDamage)];

    private void DrawSections(int x, int z, bool stable = true, int layers = int.MaxValue)
    {
        RefreshWindMaterials();
        for (int j = Math.Max(0, z - Size); j <= z + Size && j < map.Size.z; j += Size)
        for (int i = Math.Max(0, x - Size); i <= x + Size && i < map.Size.x; i += Size)
        {
            var section = map.mapDrawer.SectionAt(new IntVec3(i, 0, j));
            section.TryUpdate(section.CellRect);
            for (int n = 0; n < Layers.Length && n < layers; n++)
            {
                var layer = section.GetLayer(Layers[n]);
                if (layer == null || !layer.Visible) continue;
                // Off-screen sections may have deferred regeneration after TryUpdate.
                if (layer.Dirty) section.RegenerateSingleLayer(layer);
                foreach (var mesh in layer.subMeshes)
                    if (mesh.finalized && !mesh.disabled && (stable ? CaptureMaterial(mesh.material) : mesh.material).SetPass(0))
                        Graphics.DrawMeshNow(mesh.mesh, Matrix4x4.identity);
            }
        }
    }

    // Optional local diagnostic only. Extra readbacks can affect frame time.
    // Compare the same location, tick and camera without publishing test pixels.
    private readonly bool probeEnabled = Environment.GetEnvironmentVariable("VA_TERRAIN_PROBE") == "1";
    private Key? probeSection;
    private long probeAt;
    private ulong probeFlags;

    private void ProbeTerrain()
    {
        if (probeSection is not Key k || Environment.TickCount64 < probeAt) return;
        probeAt = Environment.TickCount64 + 3000;
        try
        {
            // Prefixes retain depth, shadows and an opaque terrain underlay.
            string Sample(bool stable, int count)
            {
                var pixels = Render(Size * Picture.Scale, k.X + Size / 2f, k.Z + Size / 2f,
                    Size / 2f, () => DrawSections(k.X, k.Z, stable, count));
                return Convert.ToHexString(System.Security.Cryptography.SHA256.HashData(pixels), 0, 8);
            }
            var tick = Find.TickManager.TicksGame;
            var live = Sample(false, Layers.Length);
            var layers = new string[Layers.Length];
            for (int n = 0; n < layers.Length; n++) layers[n] = Sample(true, n + 1);
            Log.Message($"[Viewers Attack!] Terrain probe section={k.X},{k.Z} tick={tick} paused={Find.TickManager.Paused} dirty={probeFlags:X} live={live} stable={string.Join("/", layers)}");
            probeFlags = 0;
        }
        catch (Exception ex)
        {
            probeAt = long.MaxValue;
            Log.WarningOnce("[Viewers Attack!] Terrain probe disabled. " + ex.Message, 71320683);
        }
    }

    private byte[] RenderSection(int x, int z) =>
        Render(Size * Picture.Scale, x + Size / 2f, z + Size / 2f, Size / 2f, () => DrawSections(x, z));

    // Use the same north-facing plane, material and world dimensions as Projectile.DrawAt.
    // Rotation comes from visible samples in the browser, never from a future destination.
    private Picture RenderIcon(Texture2D texture, List<Pixels> uploads)
    {
        var previous = RenderTexture.active;
        RenderTexture target = null;
        try
        {
            const int width = Picture.ProjectileSize;
            target = RenderTexture.GetTemporary(width, width, 0, RenderTextureFormat.ARGB32);
            Graphics.Blit(texture, target);
            var pixels = Read(target, width);
            uploads.Add(new(++revision, pixels));
            return new Picture(revision, 0, 0, Icon: true);
        }
        catch (Exception ex)
        {
            Log.WarningOnce("[Viewers Attack!] Ability icon unavailable. " + ex, 71320656);
            return null;
        }
        finally
        {
            RenderTexture.active = previous;
            if (target != null) RenderTexture.ReleaseTemporary(target);
        }
    }

    private Picture RenderProjectile(Projectile shot, List<Pixels> uploads)
    {
        try
        {
            if (shot.def.projectile.useGraphicClass || shot.def.graphicData == null) return null;
            var size = shot.def.graphicData.drawSize;
            float span = Math.Max(size.x, size.y);
            if (!float.IsFinite(span) || span <= 0) return null;
            var material = shot.DrawMat;
            var mesh = MeshPool.GridPlane(size);
            var rgba = Render(Picture.ProjectileSize, 0, 0, span / 2f, () =>
            {
                if (material.SetPass(0)) Graphics.DrawMeshNow(mesh, Matrix4x4.identity);
            });
            uploads.Add(new(++revision, rgba));
            return new Picture(revision, 0, 0, ProjectileSpan: span);
        }
        catch (Exception ex)
        {
            Log.WarningOnce("[Viewers Attack!] Using small projectile marker. " + ex, 71320649);
            return null;
        }
    }

    // Render a held-item layer once. Its screen rotation is independent of the portrait facing.
    private static byte[] RenderEquipment(Thing item)
    {
        var graphic = item.Graphic;
        var material = graphic.MatSingleFor(item);
        var scale = new Vector3(graphic.drawSize.x, 1f, graphic.drawSize.y);
        var rotation = Quaternion.AngleAxis(item.def.equippedAngleOffset, Vector3.up);
        return Render(Picture.Portrait, 0, 0, 0.72f * Math.Max(scale.x, scale.z), () =>
        {
            if (material.SetPass(0))
                Graphics.DrawMeshNow(MeshPool.plane10, Matrix4x4.TRS(Vector3.zero, rotation, scale));
        });
    }

    private static byte[] Render(int width, float x, float z, float halfHeight, Action draw)
    {
        var go = new GameObject("Viewers Attack capture");
        RenderTexture target = null;
        Camera camera = null;
        void Draw(Camera active)
        {
            if (active == camera) draw();
        }
        try
        {
            camera = go.AddComponent<Camera>();
            camera.enabled = false;
            camera.cullingMask = 0;
            camera.orthographic = true;
            camera.orthographicSize = halfHeight;
            camera.aspect = 1;
            camera.transform.position = new Vector3(x, 50f, z);
            camera.transform.rotation = Quaternion.Euler(90, 0, 0);
            camera.clearFlags = CameraClearFlags.SolidColor;
            camera.backgroundColor = Color.clear;
            target = RenderTexture.GetTemporary(width, width, 24, RenderTextureFormat.ARGB32);
            camera.targetTexture = target;
            Camera.onPostRender += Draw;
            camera.Render();
            return Read(target, width);
        }
        finally
        {
            Camera.onPostRender -= Draw;
            if (camera != null) camera.targetTexture = null;
            if (target != null) RenderTexture.ReleaseTemporary(target);
            UnityEngine.Object.Destroy(go);
        }
    }

    private static byte[] Read(RenderTexture source, int width)
    {
        var previous = RenderTexture.active;
        var copy = new Texture2D(width, width, TextureFormat.RGBA32, false);
        try
        {
            RenderTexture.active = source;
            copy.ReadPixels(new Rect(0, 0, width, width), 0, 0, false);
            var pixels = copy.GetPixels32();
            var result = new byte[width * width * 4];
            int opaque = 0;
            for (int row = 0; row < width; row++)
            for (int col = 0; col < width; col++)
            {
                var p = pixels[(width - row - 1) * width + col];
                int n = (row * width + col) * 4;
                result[n] = p.r; result[n+1] = p.g; result[n+2] = p.b; result[n+3] = p.a;
                if (p.a > 0) opaque++;
            }
            if (opaque < 4) throw new InvalidOperationException("Empty camera readback");
            return result;
        }
        finally
        {
            RenderTexture.active = previous;
            UnityEngine.Object.Destroy(copy);
        }
    }
}

[HarmonyPatch(typeof(MapDrawer), nameof(MapDrawer.MapMeshDirty),
    new Type[] { typeof(IntVec3), typeof(ulong), typeof(bool), typeof(bool) })]
internal static class MapChange
{
    static void Postfix(MapDrawer __instance, IntVec3 __0, ulong __1) =>
        Current.Game?.GetComponent<RaidLink>()?.Pictures.Changed(__instance, __0, __1);
}

[HarmonyPatch(typeof(PortraitsCache), nameof(PortraitsCache.SetDirty))]
internal static class PawnChange
{
    static void Postfix(Pawn __0) => Current.Game?.GetComponent<RaidLink>()?.Pictures.Changed(__0);
}

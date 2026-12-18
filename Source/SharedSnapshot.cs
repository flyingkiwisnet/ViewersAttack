using System.Text.Json;

namespace ViewersAttack;

// VAS1 is an independent host-to-relay snapshot. All inputs are already filtered
// by Survey. No Unity objects or world reads are needed on the network worker.
internal static class SharedSnapshot
{
    private sealed class Table<T>(IEqualityComparer<T> comparer = null)
    {
        private readonly Dictionary<T, ushort> indices = new(comparer);
        public readonly List<T> Rows = [];
        public void Write(BinaryWriter writer, T[] items)
        {
            WriteCount(writer, items?.Length);
            if (items == null) return;
            foreach (var item in items)
            {
                if (!indices.TryGetValue(item, out ushort index))
                {
                    if (Rows.Count >= ushort.MaxValue) throw new InvalidDataException();
                    index = (ushort)Rows.Count;
                    Rows.Add(item);
                    indices.Add(item, index);
                }
                writer.Write(index);
            }
        }
    }

    private static void WriteCount(BinaryWriter writer, int? count)
    {
        if (count >= ushort.MaxValue) throw new InvalidDataException();
        writer.Write(count.HasValue ? (ushort)count.Value : ushort.MaxValue);
    }

    // One projectile may have different visible segments, incoming status or
    // source identity for each viewer. Never use the projectile ID alone.
    private sealed class SameShot : IEqualityComparer<Shot>
    {
        public int GetHashCode(Shot shot) => shot.Id;
        public bool Equals(Shot a, Shot b) => a.Id == b.Id && a.Fired == b.Fired &&
            a.Incoming == b.Incoming && a.Source == b.Source && a.Name == b.Name &&
            a.Origin == b.Origin && a.Sprite == b.Sprite &&
            (a.Trail == b.Trail || a.Trail != null && b.Trail != null && a.Trail.AsSpan().SequenceEqual(b.Trail));
    }

    private sealed class Terrain
    {
        private readonly int left, top, width, height;
        private readonly byte[] cells, landscape;

        internal static int Side(Scan v)
        {
            int n = (int)Math.Sqrt(v.Cells?.Length ?? 0);
            if (n is < 1 or > 255 || (n & 1) == 0 || n*n != v.Cells.Length)
                throw new InvalidDataException();
            return n;
        }

        public Terrain(Scan[] views)
        {
            checked
            {
                left = views.Min(v => v.X - Side(v)/2);
                top = views.Max(v => v.Z + Side(v)/2);
                width = views.Max(v => v.X + Side(v)/2) - left + 1;
                height = top - views.Min(v => v.Z - Side(v)/2) + 1;
            }
            if (width > 1024 || height > 1024) throw new InvalidDataException();
            cells = new byte[width * height];
            landscape = new byte[cells.Length];
        }

        public Scan Add(Scan view, BinaryWriter writer)
        {
            // Raw cells for pod previews, jumps, and conflicting observations.
            int n = Side(view);
            if (view.Landscape?.Length != view.Cells.Length)
            {
                writer.Write((byte)0);
                return view;
            }
            int start = (top - view.Z - n/2)*width + (view.X - n/2 - left);
            var mask = new byte[(n*n+7)/8];
            for (int i = 0; i < n*n; i++)
            {
                char cell = view.Cells[i], art = view.Landscape[i];
                if (cell == '?' && art == '?') continue;
                int pos = start + i/n*width + i%n;
                if (cell == '?' || cell is < '!' or > '~' || art is < '!' or > '~' ||
                    cells[pos] != 0 && (cells[pos] != cell || landscape[pos] != art))
                {
                    writer.Write((byte)0);
                    return view;
                }
                cells[pos] = (byte)cell;
                landscape[pos] = (byte)art;
                mask[i/8] |= (byte)(1 << (i%8));
            }
            writer.Write((byte)n);
            writer.Write(mask);
            return view with { Cells = null, Landscape = null };
        }

        public void Write(BinaryWriter writer)
        {
            writer.Write(left);
            writer.Write(top);
            writer.Write((ushort)width);
            writer.Write((ushort)height);
            writer.Write(cells);
            writer.Write(landscape);
        }
    }

    public static byte[] TryEncode(Frame frame, CombatSnapshot combat = null)
    {
        if (frame.Raid.Length == 0 || frame.Uploads?.Length > 0 || frame.SoundUploads?.Length > 0)
            return null;
        try
        {
            var views = frame.Pawns.Where(p => p.View != null).Select(p => p.View).ToArray();
            if (views.Length is 0 or > 256) return null;
            var terrain = new Terrain(views);
            var contacts = new Table<Contact>();
            var pictures = new Table<Picture>();
            var shots = new Table<Shot>(new SameShot());
            var objects = new Table<MapTarget>();
            using var refs = new MemoryStream();
            using var lists = new BinaryWriter(refs);
            var pawns = (Raider[])frame.Pawns.Clone();
            for (int i=0; i<pawns.Length; i++)
            {
                var p = pawns[i];
                if (p.View is not Scan view) continue;
                lists.Write(p.Id);
                var thin = terrain.Add(view, lists);
                contacts.Write(lists, view.Contacts);
                pictures.Write(lists, view.Pictures);
                shots.Write(lists, view.Shots);
                // Keep action flags in the shared key. Cells are observer-relative,
                // including several distinct positions for a multi-cell building.
                objects.Write(lists, view.Objects == null ? null :
                    Array.ConvertAll(view.Objects, obj => obj with {Cell = 0}));
                if (view.Objects != null)
                    foreach (var obj in view.Objects) lists.Write(checked((ushort)obj.Cell));
                pawns[i] = p with { View = thin with {Contacts=null, Pictures=null, Shots=null, Objects=null,
                    Effects=combat == null ? thin.Effects : null} };
            }
            var envelope = new { frame = frame with {Pawns=pawns}, contacts=contacts.Rows,
                pictures=pictures.Rows, shots=combat == null ? shots.Rows : shots.Rows.ConvertAll(s => s with { Trail=null }), objects=objects.Rows };
            using var stream = new MemoryStream();
            using var output = new BinaryWriter(stream);
            output.Write(combat == null ? "VAS1"u8 : "VAS2"u8);
            output.Write(0);
            JsonSerializer.Serialize(stream,envelope,JsonSerializerOptions.Web);
            int header = checked((int)stream.Position - 8);
            terrain.Write(output);
            combat?.Write(output,views,shots.Rows);
            output.Write(refs.GetBuffer(),0,(int)refs.Length);
            if (stream.Length > 11 * 1024 * 1024) return null;
            stream.Position = 4;
            output.Write(header);
            return stream.ToArray();
        }
        catch (Exception e) when (e is InvalidDataException or OverflowException)
        {
            return null;
        }
    }
}

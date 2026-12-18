using System.Text.Json;
using ViewersAttack;

// Test only. No cache across snapshots and no access to anything outside the
// authorised views. Different variants of one thing must never be merged by ID.
static class Shared
{
    sealed class Table<T>(IEqualityComparer<T> comparer = null)
    {
        readonly Dictionary<T, int> keys = new(comparer);
        public readonly List<T> Values = [];
        public int Add(T value)
        {
            if (keys.TryGetValue(value, out int index)) return index;
            index = Values.Count;
            Values.Add(value);
            keys.Add(value, index);
            return index;
        }
    }

    sealed class ShotComparer : IEqualityComparer<Shot>
    {
        public int GetHashCode(Shot s) => s.Id;
        public bool Equals(Shot a, Shot b) => a.Id == b.Id && a.Fired == b.Fired &&
            a.Incoming == b.Incoming && a.Source == b.Source && a.Name == b.Name &&
            a.Origin == b.Origin && a.Sprite == b.Sprite && a.Trail.AsSpan().SequenceEqual(b.Trail);
    }

    public static byte[] Encode(Frame input, bool binary, bool tileMasks)
    {
        var tiles = tileMasks ? new TileSet(input) : null;
        var contacts = new Table<Contact>();
        var images = new Table<Picture>();
        var shots = new Table<Shot>(new ShotComparer());
        var objects = new Table<MapTarget>();
        var refs = new List<int[]>();
        var pawns = new Raider[input.Pawns.Length];
        for (int i = 0; i < pawns.Length; i++)
        {
            var p = input.Pawns[i];
            var v = p.View;
            // Synthetic fixtures always have these four arrays, even if empty.
            refs.Add(Array.ConvertAll(v.Contacts, contacts.Add));
            refs.Add(Array.ConvertAll(v.Pictures, images.Add));
            refs.Add(Array.ConvertAll(v.Shots, shots.Add));
            // Multi-tile targets can be seen at several scan-local cells.
            var local = new int[v.Objects.Length * 2];
            for (int j = 0; j < v.Objects.Length; j++)
            {
                var obj = v.Objects[j];
                local[2 * j] = objects.Add(obj with { Cell = 0 });
                local[2 * j + 1] = obj.Cell;
            }
            refs.Add(local);
            pawns[i] = p with { View = (tiles?.Add(v) ?? v) with { Contacts = null, Pictures = null, Shots = null, Objects = null } };
        }
        var envelope = new
        {
            frame = input with { Pawns = pawns },
            contacts = contacts.Values,
            pictures = images.Values,
            shots = shots.Values,
            objects = objects.Values,
            refs = binary ? null : refs
        };
        if (!binary) return JsonSerializer.SerializeToUtf8Bytes(envelope, JsonSerializerOptions.Web);
        using var stream = new MemoryStream();
        using var writer = new BinaryWriter(stream);
        writer.Write(0);
        JsonSerializer.Serialize(stream, envelope, JsonSerializerOptions.Web);
        int size = checked((int)stream.Position - 4);
        tiles?.Write(writer);
        foreach (var list in refs)
        {
            writer.Write(checked((ushort)list.Length));
            foreach (int value in list) writer.Write(checked((ushort)value));
        }
        stream.Position = 0;
        writer.Write(size);
        return stream.ToArray();
    }
}

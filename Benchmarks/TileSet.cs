using ViewersAttack;

// Per-frame, internal to the relay. Unknown cells are never populated from
// the simulation. Reconstruct each individual mask before any viewer sees data.
sealed class TileSet
{
    readonly int left, top, width, height, side;
    readonly byte[] terrain, landscape;
    readonly MemoryStream masks = new();

    public TileSet(Frame input)
    {
        var views = input.Pawns.Select(p => p.View).ToArray();
        side = (int)Math.Sqrt(views[0].Cells.Length);
        left = views.Min(v => v.X);
        top = views.Max(v => v.Z);
        width = views.Max(v => v.X) - left + side;
        height = top - views.Min(v => v.Z) + side;
        if (width > 1024 || height > 1024 || side > 255) throw new InvalidDataException();
        terrain = new byte[width * height];
        landscape = new byte[terrain.Length];
    }

    public Scan Add(Scan v)
    {
        if (v.Cells.Length != side * side || v.Landscape.Length != side * side) throw new InvalidDataException();
        var mask = new byte[(v.Cells.Length + 7) / 8];
        int start = v.X - left + (top - v.Z) * width;
        using var writer = new BinaryWriter(masks, System.Text.Encoding.UTF8, leaveOpen: true);
        for (int i = 0; i < v.Cells.Length; i++)
        {
            int pos = start + i / side * width + i % side;
            char cell = v.Cells[i], art = v.Landscape[i];
            if (cell == '?' && art == '?') continue;
            // Never overwrite an observer's different version of the same tile.
            if (cell == '?' || cell > 127 || art > 127 ||
                terrain[pos] != 0 && (terrain[pos] != cell || landscape[pos] != art))
            {
                writer.Write(-1);
                return v;
            }
            mask[i / 8] |= (byte)(1 << (i % 8));
            terrain[pos] = (byte)cell;
            landscape[pos] = (byte)art;
        }
        writer.Write(start);
        writer.Write(mask);
        return v with { Cells = null, Landscape = null };
    }

    public void Write(BinaryWriter output)
    {
        output.Write((ushort)width);
        output.Write((ushort)height);
        output.Write((byte)side);
        output.Write(terrain);
        output.Write(landscape);
        output.Write(masks.GetBuffer(), 0, (int)masks.Length);
    }
}

namespace ViewersAttack;

// An acknowledgment is a promise that the relay installed this exact grid.
// Never diff against a merely sent frame. Each raid owns a separate history.
internal sealed class CombatFlow
{
    private CombatSnapshot accepted;
    private long observed;
    private bool enabled, rejected;

    public CombatSnapshot Start(Frame frame, long sequence)
    {
        lock (this)
            return enabled && !rejected ? new CombatSnapshot(frame.Raid, sequence, accepted) : null;
    }

    public void Observe(long sequence, bool advertised, int status, CombatSnapshot sent)
    {
        lock (this)
        {
            if (sequence <= observed) return;
            observed = sequence;
            if (sent != null && status == 412) { accepted = null; return; }
            if (sent != null && status is 400 or 413 or 415 or 422) rejected = true;
            if (status != 200) return;
            enabled = advertised;
            accepted = advertised ? sent : null;
        }
    }
}

internal sealed class CombatSnapshot(string raid, long sequence, CombatSnapshot previous)
{
    private readonly string scope = raid;
    private readonly long id = sequence;
    // Only keep one immutable grid, never a linked chain of prior frames.
    private readonly Dictionary<uint, ulong> grid = new();
    private long checkpoint = sequence;
    private CombatSnapshot anchor = previous;

    private static uint Position(Scan v, int n, int cell)
    {
        int x = v.X + cell % n - n/2, z = v.Z + n/2 - cell / n;
        if ((uint)x > ushort.MaxValue || (uint)z > ushort.MaxValue) throw new InvalidDataException();
        return (uint)(z << 16 | x);
    }

    // The masks are explicit: seeing a diagonal door does not necessarily
    // grant permission to see its gas or fire. Null, empty and hidden differ.
    private void WriteEffects(BinaryWriter writer, Scan[] views)
    {
        using var masks = new MemoryStream();
        foreach (var v in views)
        {
            if (v.Effects == null) { masks.WriteByte(0); continue; }
            if (v.Effects.Length == 0) { masks.WriteByte(1); continue; }
            int n = (int)Math.Sqrt(v.Cells.Length), last = -1;
            var bits = new byte[(v.Cells.Length + 7)/8];
            foreach (var e in v.Effects)
            {
                if (e.Cell <= last || e.Cell >= v.Cells.Length || v.Cells[e.Cell] == '?' ||
                    (uint)e.Fire > ushort.MaxValue || e.Gas == 0 && e.Fire == 0) throw new InvalidDataException();
                last = e.Cell;
                uint key = Position(v,n,e.Cell);
                ulong value = e.Gas | ((ulong)e.Fire << 32);
                if (!grid.TryAdd(key,value) && grid[key] != value) throw new InvalidDataException();
                bits[last/8] |= (byte)(1 << (last%8));
            }
            masks.WriteByte(2);
            masks.Write(bits);
        }
        if (grid.Count > 65535) throw new InvalidDataException();
        var basis = anchor;
        anchor = null;
        var changes = new List<uint>();
        if (basis != null && basis.scope == scope && id > basis.id && id - basis.checkpoint < 64 && id - basis.id <= 10)
        {
            foreach (var (key,value) in grid)
                if (basis.grid.GetValueOrDefault(key) != value) changes.Add(key);
            foreach (var key in basis.grid.Keys)
                if (!grid.ContainsKey(key)) changes.Add(key);
        }
        else basis = null;
        if (basis == null || changes.Count >= grid.Count)
        {
            changes.Clear();
            changes.AddRange(grid.Keys);
            writer.Write(0L);
        }
        else
        {
            checkpoint = basis.checkpoint;
            writer.Write(basis.id);
        }
        changes.Sort();
        writer.Write(changes.Count);
        foreach (uint key in changes)
        {
            ulong value = grid.GetValueOrDefault(key);
            writer.Write(key);
            writer.Write((uint)value);
            writer.Write((ushort)(value >> 32));
        }
        writer.Write(masks.GetBuffer(),0,(int)masks.Length);
    }

    // Shared positions, with an exact per-observer index sequence, gap flags
    // and millisecond corrections. Hidden origins and names stay on the row.
    private static void WriteTrails(BinaryWriter writer, List<Shot> variants)
    {
        var points = new Dictionary<(int, float, float), (int Index, long Time)>();
        using var paths = new MemoryStream();
        using var refs = new BinaryWriter(paths);
        long countAt = writer.BaseStream.Position;
        writer.Write(0);
        foreach (var shot in variants)
        {
            if (shot.Trail == null) { refs.Write(byte.MaxValue); continue; }
            if (shot.Trail.Length > 48) throw new InvalidDataException();
            refs.Write((byte)shot.Trail.Length);
            foreach (var p in shot.Trail)
            {
                var key = (shot.Id,p.X,p.Z);
                if (!points.TryGetValue(key, out var entry))
                {
                    if (points.Count >= 32768) throw new InvalidDataException();
                    entry = (points.Count,p.Ms);
                    points.Add(key,entry);
                    writer.Write(p.X);
                    writer.Write(p.Z);
                    writer.Write(p.Ms);
                }
                refs.Write((ushort)(entry.Index | (p.Start ? 32768 : 0)));
                refs.Write(checked((short)(p.Ms - entry.Time)));
            }
        }
        long end = writer.BaseStream.Position;
        writer.BaseStream.Position = countAt;
        writer.Write(points.Count);
        writer.BaseStream.Position = end;
        writer.Write(paths.GetBuffer(),0,(int)paths.Length);
    }

    public void Write(BinaryWriter writer, Scan[] views, List<Shot> variants)
    {
        var stream = writer.BaseStream;
        long start = stream.Position;
        writer.Write(0);
        writer.Write(0);
        WriteEffects(writer,views);
        long middle = stream.Position;
        WriteTrails(writer,variants);
        long end = stream.Position;
        stream.Position = start;
        writer.Write(checked((int)(middle-start-8)));
        writer.Write(checked((int)(end-middle)));
        stream.Position = end;
    }
}

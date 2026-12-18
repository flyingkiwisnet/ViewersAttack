using System.Buffers.Binary;
using System.Text.Json;

namespace ViewersAttack;

internal static class RaidWire
{
    // Tiny JSON manifest, then length-delimited compressed pixel buffers in order.
    internal static byte[] Media(string game, string raid, Upload[] uploads, SoundUpload[] sounds)
    {
        byte[] header = JsonSerializer.SerializeToUtf8Bytes(new {
            game, raid, soundUploads = sounds,
            uploads = uploads.Select(u => new {u.Id,u.Width,u.Parent,u.Preload,u.FullBytes})
        });
        using var stream = new MemoryStream();
        using var writer = new BinaryWriter(stream);
        writer.Write("VAM1"u8);
        writer.Write(header.Length);
        writer.Write(header);
        foreach (var upload in uploads)
        {
            writer.Write(upload.Compressed.Length);
            writer.Write(upload.Compressed);
        }
        return stream.ToArray();
    }
}

// An immutable index shared by concurrent requests. Match byte strings, not
// JSON semantics: a copied range must be identical, including order and nulls.
internal sealed class FrameBase
{
    public readonly string Id = Guid.NewGuid().ToString("N");
    public readonly string Raid;
    public readonly long Sequence;
    private readonly byte[] data;
    private readonly int[] offsets;
    private int Slot(ReadOnlySpan<byte> s) =>
        (int)((BinaryPrimitives.ReadUInt64LittleEndian(s) * 11400714819323198485UL >> 44) & (uint)(offsets.Length - 1));

    internal FrameBase(string raid, long sequence, byte[] bytes)
    {
        Raid = raid;
        Sequence = sequence;
        data = bytes;
        int length = 1024;
        while (length < bytes.Length/4) length *= 2;
        offsets = new int[length];
        for (int i = 0; i <= bytes.Length-8; i += 16)
            offsets[Slot(bytes.AsSpan(i))] = i+1;
    }

    internal byte[] Diff(byte[] current)
    {
        using var stream = new MemoryStream();
        using var writer = new BinaryWriter(stream);
        writer.Write(current.Length);
        int start = 0;
        for (int i = 0; i <= current.Length-16;)
        {
            int j = offsets[Slot(current.AsSpan(i))]-1;
            if (j < 0 || j > data.Length-16 || !data.AsSpan(j,16).SequenceEqual(current.AsSpan(i,16)))
            { i++; continue; }
            int left = i, from = j;
            while (left > start && from > 0 && current[left-1] == data[from-1]) { left--; from--; }
            int n = 16, limit = Math.Min(current.Length-i, data.Length-j);
            while (n <= limit-16 && data.AsSpan(j+n,16).SequenceEqual(current.AsSpan(i+n,16))) n+=16;
            while (n < limit && current[i+n] == data[j+n]) n++;
            if (left > start) { writer.Write(left-start); writer.Write(current, start, left-start); }
            i += n;
            writer.Write(left-i); // negative length copies from the base
            writer.Write(from);
            start = i;
        }
        if (start < current.Length)
        {
            writer.Write(current.Length-start);
            writer.Write(current,start,current.Length-start);
        }
        return stream.ToArray();
    }
}

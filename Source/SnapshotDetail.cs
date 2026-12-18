using System.Buffers.Binary;
using System.Diagnostics;
using System.Globalization;
using System.IO.Compression;
using System.Text.Json;

namespace ViewersAttack;

// X-VA-Detail v1. Sample the bytes the network worker already encoded, before
// whole-frame compression. Never serialize the views again or touch Unity here.
internal sealed class SnapshotDetail
{
    private long next;
    private enum Part { Plane, Masks, Contacts, Pictures, Shots, Objects, Effects, Pickups,
        Abilities, Sounds, Combat, Literal, Manifest, ContactRefs, PictureRefs, ShotRefs, ObjectRefs, Other }

    internal string Sample(Frame frame, byte[] raw, long now)
    {
        long due = Interlocked.Read(ref next);
        if (now < due || Interlocked.CompareExchange(ref next, now + 1000, due) != due) return null;
        try
        {
            return Measure(frame, raw);
        }
        catch (Exception)
        {
            // A failed diagnostic must never cost a game update.
            return null;
        }
    }

    private static Part Classify(ref Utf8JsonReader reader)
    {
        switch (reader.CurrentDepth)
        {
            case 1: // shared tables
                if (reader.ValueTextEquals("contacts"u8)) return Part.Contacts;
                if (reader.ValueTextEquals("pictures"u8)) return Part.Pictures;
                if (reader.ValueTextEquals("shots"u8)) return Part.Shots;
                if (reader.ValueTextEquals("objects"u8)) return Part.Objects;
                break;
            case 2: // frame
                if (reader.ValueTextEquals("ahead"u8) || reader.ValueTextEquals("retain"u8) ||
                    reader.ValueTextEquals("keepSounds"u8)) return Part.Manifest;
                break;
            case 5: // frame.pawns[].view
                if (reader.ValueTextEquals("effects"u8)) return Part.Effects;
                if (reader.ValueTextEquals("pickups"u8)) return Part.Pickups;
                if (reader.ValueTextEquals("abilities"u8) || reader.ValueTextEquals("casting"u8)) return Part.Abilities;
                if (reader.ValueTextEquals("sounds"u8)) return Part.Sounds;
                if (reader.ValueTextEquals("blasts"u8) || reader.ValueTextEquals("bubbles"u8) ||
                    reader.ValueTextEquals("turrets"u8)) return Part.Combat;
                if (reader.ValueTextEquals("cells"u8) || reader.ValueTextEquals("landscape"u8)) return Part.Literal;
                break;
        }
        return Part.Other;
    }

    private static string Measure(Frame frame, byte[] raw)
    {
        long start = Stopwatch.GetTimestamp();
        int header = BinaryPrimitives.ReadInt32LittleEndian(raw.AsSpan(4));
        int plane = 8 + header;
        int width = BinaryPrimitives.ReadUInt16LittleEndian(raw.AsSpan(plane + 8));
        int height = BinaryPrimitives.ReadUInt16LittleEndian(raw.AsSpan(plane + 10));
        int refs = checked(plane + 12 + width * height * 2);
        var parts = new List<ArraySegment<byte>>[(int)Part.Other + 1];
        void Add(Part part, int from, int to)
        {
            if (to > from) (parts[(int)part] ??= []).Add(new(raw, from, to - from));
        }
        Add(Part.Plane, plane, refs);
        if (raw[3] == '2')
        {
            int effects = BinaryPrimitives.ReadInt32LittleEndian(raw.AsSpan(refs));
            int trailBytes = BinaryPrimitives.ReadInt32LittleEndian(raw.AsSpan(refs + 4));
            Add(Part.Effects,refs,refs+8+effects);
            refs += 8+effects;
            Add(Part.Shots,refs,refs+trailBytes);
            refs += trailBytes;
        }
        // VAS1 stores the pawn ID and visibility mask followed by four
        // counted index lists. Object indices have a second list of positions.
        void Indices(Part part, int stride = 2)
        {
            int n = BinaryPrimitives.ReadUInt16LittleEndian(raw.AsSpan(refs));
            int end = refs + 2 + (n == ushort.MaxValue ? 0 : n * stride);
            Add(part, refs, end);
            refs = end;
        }
        while (refs < raw.Length)
        {
            int side = raw[refs + 4];
            int end = refs + 5 + (side * side + 7) / 8;
            Add(Part.Masks, refs, end);
            refs = end;
            Indices(Part.ContactRefs);
            Indices(Part.PictureRefs);
            Indices(Part.ShotRefs);
            Indices(Part.ObjectRefs, 4);
        }
        int cursor = 0;
        var reader = new Utf8JsonReader(raw.AsSpan(8, header));
        while (reader.Read())
        {
            if (reader.TokenType != JsonTokenType.PropertyName) continue;
            Part part = Classify(ref reader);
            if (part == Part.Other) continue;
            reader.Read();
            if (reader.TokenType == JsonTokenType.Null) continue;
            int offset = 8 + (int)reader.TokenStartIndex;
            reader.Skip();
            Add(Part.Other, cursor, offset);
            cursor = 8 + (int)reader.BytesConsumed;
            Add(part, offset, cursor);
        }
        Add(Part.Other, cursor, plane);

        // Independent streams give a size estimate per group. The raw byte
        // counts partition VAS1 exactly, including framing and punctuation.
        var fields = new List<long> { 1 };
        using var buffer = new MemoryStream();
        foreach (var segments in parts)
        {
            int count = 0;
            buffer.SetLength(0);
            if (segments != null)
            {
                using var gzip = new GZipStream(buffer, CompressionLevel.Fastest, true);
                foreach (var segment in segments)
                {
                    count += segment.Count;
                    gzip.Write(segment.AsSpan());
                }
            }
            fields.Add(count);
            fields.Add(buffer.Length);
        }

        int gas = 0, fire = 0, pickups = 0, targets = 0, sounds = 0, shots = 0, trails = 0;
        var cells = new HashSet<(int X, int Z)>();
        foreach (var pawn in frame.Pawns)
        {
            if (pawn.View is not Scan v) continue;
            if (v.Effects is { Length: > 0 })
            {
                int n = (int)Math.Sqrt(v.Cells.Length);
                foreach (var e in v.Effects)
                {
                    if (e.Gas != 0) gas++;
                    if (e.Fire > 0) fire++;
                    cells.Add((v.X - n/2 + e.Cell % n, v.Z + n/2 - e.Cell / n));
                }
            }
            pickups += v.Pickups?.Length ?? 0;
            sounds += v.Sounds?.Length ?? 0;
            if (v.Abilities != null)
                foreach (var skill in v.Abilities) targets += skill.Targets?.Length ?? 0;
            if (v.Shots != null)
                foreach (var shot in v.Shots) { shots++; trails += shot.Trail?.Length ?? 0; }
        }
        fields.AddRange([gas, fire, cells.Count, pickups, targets, sounds, shots, trails,
            (long)Stopwatch.GetElapsedTime(start).TotalMicroseconds]);
        return string.Join(",", fields.Select(n => n.ToString(CultureInfo.InvariantCulture)));
    }
}

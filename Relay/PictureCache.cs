using System.IO.Compression;
using ViewersAttack;

internal record PictureRequest(string Key, string Raid, int Id, int[] Cells);

internal class PictureCache
{
    private readonly Dictionary<int, byte[]> images = new();
    public void Clear() => images.Clear();

    public void Update(Frame frame)
    {
        if (frame.Retain == null) { Clear(); return; }
        var keep = frame.Retain.ToHashSet();
        foreach (int id in images.Keys.Where(id => !keep.Contains(id)).ToArray()) images.Remove(id);
        if (frame.Uploads == null) return;
        foreach (var upload in frame.Uploads)
        {
            var picture = frame.Pawns.SelectMany(p => p.View?.Pictures ?? []).FirstOrDefault(p => p.Id == upload.Id);
            if (picture == null || !keep.Contains(upload.Id) || upload.Compressed == null) continue;
            try
            {
                using var stream = new ZLibStream(new MemoryStream(upload.Compressed), CompressionMode.Decompress);
                var pixels = new byte[picture.Width * picture.Width * 4];
                stream.ReadExactly(pixels);
                if (stream.ReadByte() == -1) images[upload.Id] = pixels;
            }
            catch (Exception e) when (e is IOException or InvalidDataException)
            {
                // A bad picture must never break the order exchange.
            }
        }
    }

    public IResult Read(PictureRequest request, Raider raider)
    {
        var scan = raider?.View;
        var image = scan?.Pictures?.FirstOrDefault(p => p.Id == request.Id);
        if (image == null || !images.TryGetValue(request.Id, out var pixels)) return Results.NotFound();
        if (image.ProjectileSpan > 0)
        {
            if (scan.Shots?.Any(s => s.Sprite == image.Id && s.Trail.Length > 0) != true) return Results.NotFound();
            return Results.Bytes(pixels, "application/octet-stream");
        }
        if (image.Pawn is int pawn)
        {
            if (pawn != raider.Id && !scan.Contacts.Any(c => c.Id == pawn)) return Results.NotFound();
            return Results.Bytes(pixels, "application/octet-stream");
        }

        // Return only missing cells still in sight. Each record is a little-endian
        // 16-bit cell index followed by a square of north-first RGBA pixels.
        const int size = Picture.Cells, scale = Picture.Scale, stride = scale * 4;
        if (request.Cells == null || request.Cells.Length > size * size) return Results.BadRequest();
        int width = (int)Math.Sqrt(scan.Cells.Length);
        using var output = new MemoryStream();
        foreach (int index in request.Cells.Distinct())
        {
            if (index < 0 || index >= size * size) continue;
            int x = index % size, y = index / size;
            int col = image.X + x - scan.X + width / 2;
            int row = scan.Z - (image.Z + size - 1 - y) + width / 2;
            if (col < 0 || col >= width || row < 0 || row >= width || scan.Cells[row * width + col] == '?') continue;
            output.WriteByte((byte)index);
            output.WriteByte((byte)(index >> 8));
            for (int line = 0; line < scale; line++)
                output.Write(pixels, ((y * scale + line) * size + x) * stride, stride);
        }
        return Results.Bytes(output.ToArray(), "application/octet-stream");
    }
}

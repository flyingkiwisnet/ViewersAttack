using ViewersAttack;

internal record SoundRequest(string Key, string Raid, int Id);

internal sealed class SoundCache
{
    private readonly Dictionary<int, byte[]> buffers = new();

    public void Clear() => buffers.Clear();

    public void Update(Frame frame)
    {
        if (frame.KeepSounds is not { Length: > 0 and <= SoundUpload.Limit }) { Clear(); return; }
        var keep = frame.KeepSounds.ToHashSet();
        foreach (int id in buffers.Keys.Where(id => !keep.Contains(id)).ToArray()) buffers.Remove(id);
        if (frame.SoundUploads == null) return;
        foreach (var item in frame.SoundUploads)
        {
            if (!keep.Contains(item.Id) || item.Audio is not { Length: > 4 and <= SoundUpload.MaxBytes } ||
                !frame.Pawns.Any(p => Allows(p.View, item.Id))) continue;
            buffers.TryAdd(item.Id, item.Audio);
        }
    }

    // A cached ID alone never grants access. Check the current listener's sight grid.
    private static bool Allows(Scan view, int id)
    {
        if (view?.Sounds == null) return false;
        int width = (int)Math.Sqrt(view.Cells.Length);
        foreach (var cue in view.Sounds)
        {
            if (cue.Clip != id) continue;
            if (cue.MuffledPan.HasValue)
            {
                if (cue.MuffledPan is >= -1 and <= 1 && cue.X == view.X && cue.Z == view.Z) return true;
                continue;
            }
            int col = cue.X - view.X + width / 2, row = view.Z - cue.Z + width / 2;
            if ((uint)col < width && (uint)row < width && view.Cells[row * width + col] != '?') return true;
        }
        return false;
    }

    public IResult Read(int id, Scan view) =>
        Allows(view, id) && buffers.TryGetValue(id, out var audio)
            ? Results.Bytes(audio, "application/octet-stream") : Results.NotFound();
}

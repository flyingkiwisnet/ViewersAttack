using System.IO.Compression;
using System.Net.Http;
using System.Text.Json;

namespace ViewersAttack;

// Compare a sample of real, unpaused scans with the previous steady-state
// encoder. The extra representation never leaves the process. Keep one
// immutable baseline per raid, and never queue a second comparison worker.
internal sealed class SnapshotProbe
{
    private sealed record Totals(long Count, long Legacy, long Packed);
    private volatile Totals totals = new(0, 0, 0);
    private FrameBase anchor;
    public readonly CombatFlow Combat = new();
    public readonly SnapshotDetail Detail = new();
    private long next;
    private int busy;

    public void Stamp(HttpRequestMessage request)
    {
        var t = totals;
        if (t.Count != 0)
            request.Headers.Add("X-VA-Compare", FormattableString.Invariant($"{t.Count},{t.Legacy},{t.Packed}"));
    }

    public Task Sample(Frame frame, long sequence, int packedBytes)
    {
        if (frame.Paused || frame.Phase != "assault" || sequence < Interlocked.Read(ref next) ||
            Interlocked.CompareExchange(ref busy, 1, 0) != 0)
            return Task.CompletedTask;
        return Task.Run(() =>
        {
            try
            {
                if (sequence < next) return;
                var raw = JsonSerializer.SerializeToUtf8Bytes(frame, JsonSerializerOptions.Web);
                if (anchor == null || sequence - anchor.Sequence >= 32)
                {
                    if (raw.Length is > 2048 and <= 4194304)
                    {
                        anchor = new FrameBase(frame.Raid, sequence, raw);
                        Interlocked.Exchange(ref next, sequence + 8);
                        return;
                    }
                    anchor = null;
                }
                else if (raw.Length is > 2048 and <= 4194304)
                {
                    var patch = anchor.Diff(raw);
                    if (patch.Length < raw.Length * .85) raw = patch;
                }
                long length = raw.Length;
                if (length > 2048)
                {
                    using var buffer = new MemoryStream();
                    using (var zip = new GZipStream(buffer, CompressionLevel.Fastest, true)) zip.Write(raw);
                    length = buffer.Length;
                }
                var t = totals;
                totals = new(t.Count + 1, t.Legacy + length, t.Packed + packedBytes);
                Interlocked.Exchange(ref next, anchor == null ? sequence + 16 :
                    anchor.Sequence + (sequence - anchor.Sequence < 24 ? 24 : 32));
            }
            finally { Volatile.Write(ref busy, 0); }
        });
    }
}

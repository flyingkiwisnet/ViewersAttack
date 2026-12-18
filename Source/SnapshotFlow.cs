using System.Globalization;
using System.Net;
using System.Net.Http;

namespace ViewersAttack;

// Keep only the demand for a fresh capture, never a FIFO of unsent scans.
// The game thread owns scheduling. Network workers only report timing/pressure.
internal sealed class SnapshotFlow
{
    private readonly object gate = new();
    private long offset, calibrated, pressureUntil;
    private int bestRtt = int.MaxValue;
    private long skipped, deferred = -1;
    private int writing;
    private volatile bool supported, rejected;
    internal bool Enabled => supported && !rejected;

    public void Observe(bool advertised, int status, bool packed, long sent, long received, long relayTime)
    {
        if (packed && status is 400 or 413 or 415 or 422) rejected = true;
        if (status is not (200 or 204)) return;
        supported = advertised;
        if (!advertised || relayTime <= 0 || received < sent || received-sent > 2500) return;
        int rtt = (int)(received-sent);
        lock (gate)
        {
            // Calibrate independent monotonic clocks using the lowest RTT.
            long estimate = relayTime - sent - rtt/2;
            if (rtt < bestRtt || received-calibrated > 60000 || Math.Abs(estimate-offset) > 3000)
            {
                bestRtt = rtt;
                offset = estimate;
                calibrated = received;
            }
            if (status == 204 || rtt > bestRtt + 150)
                pressureUntil = received + 1000;
        }
    }

    public bool Defer(long now, int pending, bool replaceable)
    {
        if (!Enabled || !replaceable)
        {
            deferred = -1;
            return false;
        }
        int window = 5;
        lock (gate)
        {
            if (now < pressureUntil && bestRtt < 1500)
                window = Math.Clamp((bestRtt+74)/75 + 1, 2, 5);
        }
        if (pending < 5 && (pending < window && Volatile.Read(ref writing) == 0 ||
            deferred >= 0 && now-deferred >= 150))
        {
            deferred = -1;
            return false;
        }
        if (deferred < 0) deferred = now;
        return true;
    }

    public void Captured(long lateMs)
    {
        if (lateMs >= 75) Interlocked.Add(ref skipped, lateMs/75);
    }

    public void Stamp(HttpRequestMessage request, long capture, long encodeUs, bool packed)
    {
        if (!supported) return;
        void Add(string name, long value) => request.Headers.Add(name, value.ToString(CultureInfo.InvariantCulture));
        lock (gate)
        {
            if (calibrated > 0) Add("X-VA-Captured", capture + offset);
        }
        Add("X-VA-Encode-Us", encodeUs);
        Add("X-VA-Skipped", Interlocked.Read(ref skipped));
        if (!packed) Add("X-VA-Fallback", 1);
    }

    public Ticket Start() => new(this);

    internal sealed class Ticket : IDisposable
    {
        private SnapshotFlow owner;
        public Ticket(SnapshotFlow flow)
        {
            owner = flow;
            Interlocked.Increment(ref flow.writing);
        }
        public void Dispose()
        {
            var flow = Interlocked.Exchange(ref owner, null);
            if (flow != null) Interlocked.Decrement(ref flow.writing);
        }
    }

    // Release the sender when the body has been copied, without waiting a full
    // NZ-US round trip. Exchange also disposes the ticket on every failure path.
    internal sealed class Body(byte[] bytes, Ticket ticket) : HttpContent
    {
        protected override bool TryComputeLength(out long length)
        {
            length = bytes.Length;
            return true;
        }
        protected override Task SerializeToStreamAsync(Stream stream, TransportContext context) =>
            SerializeToStreamAsync(stream, context, CancellationToken.None);
        protected override async Task SerializeToStreamAsync(Stream stream, TransportContext context,
            CancellationToken cancellationToken)
        {
            await stream.WriteAsync(bytes.AsMemory(), cancellationToken).ConfigureAwait(false);
            ticket?.Dispose();
        }
    }
}

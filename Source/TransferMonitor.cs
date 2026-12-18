using System.Collections.Concurrent;
using System.Diagnostics;

namespace ViewersAttack;

// Workers never call Unity logging APIs. Drain the bounded queue on the game thread.
internal sealed class TransferMonitor
{
    private readonly ConcurrentQueue<string> warnings = new();
    private readonly object gate = new();
    private readonly Queue<int> durations = new();
    private int limited, conflict, missing, early, timeouts, other, retries, recovered, gameErrors, gameLimited;
    private readonly long[] byLayer = new long[6];
    private long compared, pixels, cells, minor, noBase;

    internal void Observe(byte[] xor, ulong flags)
    {
        Span<bool> touched = stackalloc bool[289];
        touched.Clear();
        int changed = 0, count = 0;
        var words = System.Runtime.InteropServices.MemoryMarshal.Cast<byte,uint>(xor);
        for (int i=0; i<words.Length; i++)
        {
            if (words[i]==0) continue;
            changed++;
            int cell = i/408/24*17 + i%408/24;
            if (!touched[cell]) { touched[cell]=true; count++; }
        }
        lock (gate)
        {
            compared++; pixels+=changed; cells+=count;
            // Dirty flags may overlap. They indicate a trigger, not the source of every pixel.
            for (int i=0;i<byLayer.Length;i++)
                if ((flags & (1UL<<i))!=0) byLayer[i]+=changed;
            if (changed>0 && changed*100<408*408) minor++;
        }
    }
    internal void FirstSection() { lock(gate) noBase++; }

    internal void Attempt(long sequence, int attempt, int status, long start, int bytes, int images, int sounds, Exception exception=null)
    {
        int ms = (int)Stopwatch.GetElapsedTime(start).TotalMilliseconds;
        lock (gate)
        {
            if (durations.Count>=128) durations.Dequeue();
            durations.Enqueue(ms);
            if (attempt>0) retries++;
            if (status>=200 && status<300) { if(attempt>0) recovered++; return; }
            switch(status)
            {
                case 429: limited++; break;
                case 409: conflict++; break;
                case 412: missing++; break;
                case 425: early++; break;
                default: if(exception is OperationCanceledException) timeouts++; else other++; break;
            }
        }
        Warn($"media sequence={sequence} attempt={attempt+1} result={exception?.GetType().Name ?? status.ToString()} elapsed={ms}ms bytes={bytes} images={images} sounds={sounds}");
    }

    internal void Game(long sequence,int status,Exception exception=null)
    {
        lock(gate){gameErrors++; if(status==429) gameLimited++;}
        Warn($"game sequence={sequence} result={exception?.GetType().Name ?? status.ToString()}");
    }
    private void Warn(string message)
    {
        if(warnings.Count<32) warnings.Enqueue("[Viewers Attack!] "+message);
    }
    public void Drain()
    {
        for(int i=0;i<4 && warnings.TryDequeue(out var text);i++) Verse.Log.Warning(text);
    }
    internal TransferStats Snapshot(long queueAge,long revisionAge)
    {
        lock(gate)
        {
            var a=durations.ToArray();
            Array.Sort(a);
            return new(limited,conflict,missing,early,timeouts,other,retries,recovered,gameErrors,gameLimited,
                a.Length==0?0:(int)Math.Round(a.Average()),a.Length==0?0:a[(a.Length*95-1)/100],
                queueAge,revisionAge,compared,pixels,cells,minor,noBase,
                byLayer[0],byLayer[1],byLayer[2],byLayer[3],byLayer[4],byLayer[5]);
        }
    }
}

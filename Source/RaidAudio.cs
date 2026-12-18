using System.Buffers.Binary;
using HarmonyLib;
using UnityEngine;
using Verse;
using Verse.Sound;
using RimWorld;

namespace ViewersAttack;

// Observe the chosen variation once. Do not select another grain or touch the game's mixer.
[HarmonyPatch(typeof(SampleOneShot), nameof(SampleOneShot.TryMakeAndPlay))]
internal static class PlayedMapSample
{
    static void Postfix(SampleOneShot __result, AudioClip clip)
    {
        if (__result == null || !UnityData.IsInMainThread || Current.ProgramState != ProgramState.Playing) return;
        try
        {
            Current.Game?.GetComponent<RaidLink>()?.Played(__result, clip);
        }
        catch (Exception e) { Log.WarningOnce("[Viewers Attack!] Skipped a map sound: " + e.Message, 71320654); }
    }
}

internal sealed partial class Orders
{
    private bool listening;
    private readonly List<(AudioClip Clip, SoundCue Cue)> heard = new();

    public void Listen(bool enabled)
    {
        listening = enabled;
        if (!enabled) heard.Clear();
    }

    private bool Audible(SoundCue cue)
    {
        var cell = new IntVec3(cue.X, 0, cue.Z);
        int distance = Radius + Integration.ExtraHearing;
        return pawn.Position.DistanceToSquared(cell) <= distance * distance &&
            (Integration.ExtraHearing > 0 || Visible(cell));
    }

    public void Hear(Map map, AudioClip clip, SoundCue cue)
    {
        if (!listening || !pawn.Spawned || pawn.Map != map || !Audible(cue)) return;
        // Never resolve a previously hidden source to a precise position later.
        if (!Visible(new IntVec3(cue.X, 0, cue.Z))) cue = cue with { MuffledPan = 0 };
        if (heard.Count >= 24) heard.RemoveAt(0);
        heard.Add((clip, cue));
    }

    public SoundCue[] RecentAudio(long now, bool paused, Func<AudioClip, int> resolve)
    {
        if (!listening) return null;
        if (paused || !pawn.Spawned) heard.Clear();
        heard.RemoveAll(p => now - p.Cue.Started > 700 || !Audible(p.Cue));
        if (heard.Count == 0) return [];
        var result = new List<SoundCue>();
        foreach (var (clip, cue) in heard)
        {
            int id = resolve(clip);
            if (id <= 0) continue;
            var cell = new IntVec3(cue.X, 0, cue.Z);
            if (cue.MuffledPan == null && Visible(cell))
                result.Add(cue with { Clip = id });
            else if (Integration.ExtraHearing > 0)
            {
                // Only three stereo positions and three distance bands leave the game.
                int dx = cell.x - pawn.Position.x, dz = cell.z - pawn.Position.z;
                int pan = Math.Abs(dx) * 2 <= Math.Abs(dz) ? 0 : Math.Sign(dx);
                int d2 = dx * dx + dz * dz;
                float gain = d2 > Radius * Radius ? .14f : d2 > 100 ? .22f : .42f;
                result.Add(cue with { Clip = id, X = pawn.Position.x, Z = pawn.Position.z,
                    Gain = cue.Gain * gain, MuffledPan = pan });
            }
        }
        return result.ToArray();
    }
}

internal sealed class RaidAudio
{
    private readonly Dictionary<AudioClip, (int Id, long Used)> known = new();
    private int nextClip, nextEvent;
    public void Clear() => known.Clear();

    public void Failed(SoundUpload[] batch)
    {
        if (batch == null || batch.Length == 0) return;
        foreach (var clip in known.Where(p => batch.Any(a => a.Id == p.Value.Id)).Select(p => p.Key).ToArray())
            known.Remove(clip);
    }

    public void Played(SampleOneShot sample, AudioClip clip, IEnumerable<Orders> controls)
    {
        var info = sample.Info;
        if (clip == null || info.IsOnCamera || info.forcedPlayOnCamera || info.testPlay ||
            sample.subDef.onCamera || sample.IsAmbient || !info.Maker.IsValid ||
            info.Maker.ThingDestroyed || info.Maker.Map is not Map map ||
            info.Maker.Thing is Pawn p && p.IsPsychologicallyInvisible()) return;
        var cell = info.Maker.Cell;
        if (!cell.InBounds(map)) return;
        float gain = sample.resolvedVolume * info.volumeFactor, pitch = sample.resolvedPitch * info.pitchFactor;
        if (!float.IsFinite(gain) || gain <= 0 || !float.IsFinite(pitch) || pitch <= 0) return;
        var cue = new SoundCue(++nextEvent, 0, Environment.TickCount64, cell.x, cell.z,
            Math.Min(1f, gain), Math.Clamp(pitch, .25f, 3f));
        foreach (var viewer in controls) viewer.Hear(map, clip, cue);
    }

    public Frame Capture(Frame frame, Dictionary<int, Orders> controls, bool capture)
    {
        var uploads = new List<SoundUpload>();
        long now = frame.SampleMs;
        int attempts = 0;
        int Resolve(AudioClip clip)
        {
            if (known.TryGetValue(clip, out var entry))
            {
                known[clip] = (entry.Id, now);
                return entry.Id;
            }
            // Bound readback per exchange. Pending events are retried on the next scan.
            if (!capture || attempts >= 2) return 0;
            attempts++;
            if (known.Count >= SoundUpload.Limit) known.Remove(known.MinBy(p => p.Value.Used).Key);
            int id = 0;
            try
            {
                if (Render(clip) is { } bytes)
                {
                    id = ++nextClip;
                    uploads.Add(new(id, bytes));
                }
            }
            catch (Exception e) { Log.WarningOnce("[Viewers Attack!] Audio unavailable: " + e.Message, 71320655); }
            known[clip] = (id, now);
            return id;
        }
        for (int i = 0; i < frame.Pawns.Length; i++)
        {
            var p = frame.Pawns[i];
            if (p.View == null || !controls.TryGetValue(p.Id, out var listener)) continue;
            var cues = listener.RecentAudio(now, frame.Paused, Resolve);
            if (cues != null) frame.Pawns[i] = p with { View = p.View with { Sounds = cues } };
        }
        return frame with { SoundUploads = uploads.ToArray(),
            KeepSounds = known.Values.Where(v => v.Id > 0).Select(v => v.Id).ToArray() };
    }

    // Render a short mono playback buffer at <= 24 kHz for positional audio in the browser.
    private static byte[] Render(AudioClip clip)
    {
        int rate = clip.frequency, frames = clip.samples, channels = clip.channels;
        if (rate is < 8000 or > 96000 || channels is < 1 or > 2 || frames <= 0 || frames > rate * 4) return null;
        int step = (rate + 23999) / 24000, count = frames / step;
        if (count == 0) return null;
        var samples = new float[frames * channels];
        if (!clip.GetData(samples, 0)) return null;
        var bytes = new byte[4 + count * 2];
        BinaryPrimitives.WriteInt32LittleEndian(bytes, rate / step);
        int stride = step * channels;
        for (int i = 0; i < count; i++)
        {
            float sum = 0;
            for (int j = 0; j < stride; j++) sum += samples[i * stride + j];
            short value = (short)(Math.Clamp(sum / stride, -1f, 1f) * short.MaxValue);
            BinaryPrimitives.WriteInt16LittleEndian(bytes.AsSpan(4 + i * 2), value);
        }
        return bytes;
    }
}

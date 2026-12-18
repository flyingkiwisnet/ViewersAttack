using System.Diagnostics;
using System.IO.Compression;
using System.Security.Cryptography;
using System.Text.Json;
using ViewersAttack;

string root = args.Length == 0 ? "Benchmarks/bin/fixtures" : args[0];
Directory.CreateDirectory(root);
const int samples = 64;
var subset = args.Skip(1).ToHashSet();
WritePrivacyFixture();
if (subset.SetEquals(["privacy"])) return;
string[] methods = ["current", "full", "shared", "packed", "shared-full", "packed-full", "tiles", "tiles-full"];
Console.WriteLine("scenario   method         raw KiB   wire KiB   host ms   alloc KiB   deltas");
foreach (string scene in new[] { "small", "spread", "approach", "combat" })
{
    if (subset.Count != 0 && !subset.Contains(scene)) continue;
    var frames = Enumerable.Range(0, samples).Select(i => Fixture.Make(scene, i)).ToArray();
    byte[][] hashes = frames.Select(f =>
    {
        using var hash = IncrementalHash.CreateHash(HashAlgorithmName.SHA256);
        foreach (var p in f.Pawns)
            hash.AppendData(JsonSerializer.SerializeToUtf8Bytes(p.View, JsonSerializerOptions.Web));
        return hash.GetHashAndReset();
    }).ToArray();
    var results = methods.ToDictionary(m => m, m => new List<Result>());
    // Rotate order. No frame generation, hashing or file I/O inside the timed region.
    for (int pass = 0; pass < 3; pass++)
        foreach (var method in methods.Skip(pass * 2).Concat(methods.Take(pass * 2)))
        {
            bool tiles = method.StartsWith("tiles");
            bool packed = tiles || method.StartsWith("packed");
            bool share = packed || method.StartsWith("shared");
            bool delta = !method.EndsWith("full");
            FrameBase anchor = null;
            int total = 0, raw = 0, diffs = 0;
            long ticks = 0, allocated = 0;
            using var file = pass == 0 ? new BinaryWriter(File.Create(Path.Combine(root, scene + "_" + method + ".bin"))) : null;
            for (int i = -4; i < samples; i++)
            {
                int index = Math.Max(0, i);
                if (i == 0) anchor = null;
                var f = frames[index];
                long alloc = GC.GetAllocatedBytesForCurrentThread(), start = Stopwatch.GetTimestamp();
                var bytes = share ? Shared.Encode(f, packed, tiles) : JsonSerializer.SerializeToUtf8Bytes(f, JsonSerializerOptions.Web);
                int original = bytes.Length, key = -1;
                // Match RaidLink.Exchange with successful anchor ACKs before their next use.
                if (delta && bytes.Length is > 2048 and <= 4194304)
                {
                    if (anchor == null || i - anchor.Sequence >= 32)
                    {
                        anchor = new FrameBase(scene, i, bytes);
                        key = 0;
                    }
                    else
                    {
                        var patch = anchor.Diff(bytes);
                        if (patch.Length < bytes.Length * .85)
                        {
                            key = (int)anchor.Sequence + 1;
                            bytes = patch;
                        }
                    }
                }
                if (bytes.Length > 2048)
                {
                    using var ms = new MemoryStream();
                    using (var gzip = new GZipStream(ms, CompressionLevel.Fastest, true)) gzip.Write(bytes);
                    bytes = ms.ToArray();
                }
                long elapsed = Stopwatch.GetTimestamp() - start;
                if (i < 0) continue;
                ticks += elapsed;
                allocated += GC.GetAllocatedBytesForCurrentThread() - alloc;
                total += bytes.Length;
                raw += original;
                if (key > 0) diffs++;
                if (file != null)
                {
                    file.Write(key);
                    file.Write(bytes.Length);
                    file.Write(hashes[i]);
                    file.Write(bytes);
                }
            }
            results[method].Add(new(raw, total, ticks, allocated, diffs));
        }
    foreach (var (method, runs) in results)
    {
        var r = runs.OrderBy(x => x.Ticks).ElementAt(1);
        Console.WriteLine(FormattableString.Invariant(
            $"{scene,-10} {method,-13} {r.Raw / 1024.0 / samples,8:F1} {r.Total / 1024.0 / samples,10:F2} {r.Ticks * 1000.0 / Stopwatch.Frequency / samples,9:F2} {r.Allocated / 1024.0 / samples,11:F0} {r.Diffs,8}"));
    }
}
void WritePrivacyFixture()
{
    var door = new MapTarget(200, 4, "Door", 100, 100, true, true);
    var gunner = new Contact(700, 11, 11, "enemy", "Hidden shooter");
    var shot = new Shot(800, 1100, true, 700, gunner.Name, new(11, 11), [new(11, 11, 1100, true), new(10, 10, 1150, false)]);
    var one = new Scan(10, 10, "....D....", [gunner], Landscape: "ssssossss", Pictures: [new(1, 0, 0)],
        Shots: [shot], Objects: [door, door with { Cell = 5 }]);
    var two = one with
    {
        Cells = "??..D....",
        Landscape = "??ssDssss",
        Contacts = [],
        Shots = [shot with { Incoming = false, Source = null, Name = null, Origin = null, Trail = [shot.Trail[1] with { Start = true }] }],
        Objects = [door with { Ranged = false }]
    };
    var three = new Scan(10, 10, "?????????", [], Landscape: "?????????", Pictures: [], Shots: [], Objects: []);
    var frame = new Frame(new string('a', 32), "privacy", "assault", false,
        [new(1, "one", "OK", one), new(2, "two", "OK", two), new(3, "three", "OK", three)]);
    File.WriteAllBytes(Path.Combine(root, "private.json"), JsonSerializer.SerializeToUtf8Bytes(frame, JsonSerializerOptions.Web));
    File.WriteAllBytes(Path.Combine(root, "private.bin"), Shared.Encode(frame, true, true));
}

record Result(int Raw, int Total, long Ticks, long Allocated, int Diffs);

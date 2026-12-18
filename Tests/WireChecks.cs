using System.IO.Compression;
using System.Text.Json;
using ViewersAttack;

static class WireChecks
{
    static byte[] Zip(byte[] data)
    {
        using var buffer = new MemoryStream();
        using (var s = new GZipStream(buffer, CompressionLevel.Fastest,true)) s.Write(data);
        return buffer.ToArray();
    }

    public static void Run()
    {
        SnapshotChecks.Run();
        var focus=Approach.Focus([(1,1),(120,120),(123,127),(135,130)],(80,80));
        if(focus.X<100 || focus.Z<100)throw new Exception("isolated scout beat colony");
        var path=new Approach(160,160);
        path.Add(1,1,150,1,30);
        int before=path.Sections().Single(s=>s.X==68&&s.Z==0).Rank;
        path.Add(1,2,150,1,30);
        if(path.Sections().Single(s=>s.X==68&&s.Z==0).Rank>=before)throw new Exception("shared corridor");
        path.Add(159,159,159,159,30);
        path.Add(159,159,0,0,30);
        if(path.Sections().Any(s=>s.X<0||s.Z<0||s.X>=160||s.Z>=160)||!path.Sections().Any(s=>s.X==85&&s.Z==85))
            throw new Exception("approach bounds");
        Console.WriteLine("Predicted corridors and shared priority PASS");
        const string raid = "wire";
        string game = new string('a',32);
        var rng = new Random(1234);
        var pawns = Enumerable.Range(1,15).Select(i => new Raider(i,"Scout " + i,"OK",
            new Scan(100+i,100,new string(Enumerable.Range(0,3721).Select(_=>".T?#"[rng.Next(4)]).ToArray()),[],
                Pictures: [new Picture(1,85,85)]))).ToArray();
        byte[] Snapshot(int sample) => JsonSerializer.SerializeToUtf8Bytes(
            new Frame(game,raid,"assault",false,pawns, Retain:[1], SampleMs:sample),JsonSerializerOptions.Web);
        var original=Snapshot(1);
        var anchor=new FrameBase(raid,1,original);
        for (int i=0;i<pawns.Length;i++)
        {
            var v=pawns[i].View;
            pawns[i]=pawns[i] with {View=v with {X=v.X+1, Cells=v.Cells.Substring(1)+"?"},Result="Moving"};
        }
        var next=Snapshot(2);
        var delta=anchor.Diff(next);
        void Verify(byte[] frame)
        {
            using var reader=new BinaryReader(new MemoryStream(anchor.Diff(frame)));
            if (reader.ReadInt32()!=frame.Length) throw new Exception("delta size");
            int pos=0;
            while(pos<frame.Length)
            {
                int length=reader.ReadInt32();
                var part=length<0 ? original.AsSpan(reader.ReadInt32(),-length) : reader.ReadBytes(length).AsSpan();
                if(part.IsEmpty||!part.SequenceEqual(frame.AsSpan(pos,part.Length)))throw new Exception("delta mismatch");
                pos+=part.Length;
            }
        }
        Verify(next);
        for(int i=1;i<100;i++){
            var data=new byte[i*71];rng.NextBytes(data);Verify(data);
        }
        Console.WriteLine($"15 synthetic scans, gzip full {Zip(next).Length} B, gzip delta {Zip(delta).Length} B");
        if(Environment.GetEnvironmentVariable("VA_WIRE_DIR") is not string dir)return;
        var pixels=new byte[408*408*4];rng.NextBytes(pixels);
        using var ms=new MemoryStream();
        using(var z=new ZLibStream(ms,CompressionLevel.Fastest,true))z.Write(pixels);
        var uploads=new[]{new Upload(1,ms.ToArray(),408)};
        var binary=RaidWire.Media(game,raid,uploads,null);
        Console.WriteLine($"Synthetic terrain JSON {JsonSerializer.SerializeToUtf8Bytes(new {game,raid,uploads}).Length} B, binary {binary.Length} B");
        Directory.CreateDirectory(dir);
        foreach(var (name,bytes) in new[]{("base",original),("delta",delta),("next",next),("media",binary),("pixels",pixels)})
            File.WriteAllBytes(Path.Combine(dir,name),bytes);
    }
}

using System.IO.Compression;
using System.Text.Json;
using ViewersAttack;

internal static class SnapshotChecks
{
    public static void Run()
    {
        void Check(bool ok, string reason) { if (!ok) throw new Exception(reason); }
        var flow = new SnapshotFlow();
        Check(!flow.Enabled, "unnegotiated snapshot");
        flow.Observe(true, 200, false, 1000, 1200, 600);
        Check(flow.Enabled, "snapshot negotiation");
        using (var ticket = flow.Start())
        {
            Check(flow.Defer(1200,1,true), "producer was not bounded");
            Check(!flow.Defer(1201,1,false), "transition blocked");
            using var body = new SnapshotFlow.Body([1,2,3],ticket);
            using var stream = new MemoryStream();
            body.CopyToAsync(stream).GetAwaiter().GetResult();
            Check(stream.Length==3 && body.Headers.ContentLength==3 && !flow.Defer(1202,1,true), "body gate held for whole RTT");
        }
        flow.Observe(true,204,true,1200,1400,800);
        Check(flow.Defer(1400,4,true) && !flow.Defer(1550,4,true), "pressure gate");
        Check(flow.Defer(1700,5,true) && flow.Defer(2000,5,true), "pipeline overflow");
        flow.Captured(153);
        using var req = new HttpRequestMessage();
        flow.Stamp(req,2000,2500,true);
        Check(req.Headers.GetValues("X-VA-Captured").Single()=="1500" &&
            req.Headers.GetValues("X-VA-Skipped").Single()=="2","clock and coalescing");
        flow.Observe(false,415,true,2100,2200,0);
        flow.Observe(true,200,false,2050,2300,1800);
        Check(!flow.Enabled, "late response undid snapshot fallback");

        var shot = new Shot(321,900,true,123,"Hidden shooter",new(0,0),[new(0,0,900,true)]);
        var door = new MapTarget(200,4,"Porte 雪",80,100,true,true);
        var a = new Scan(0,0,"....D....",[new(123,0,0,"enemy","Hidden shooter")],Landscape:"ggggogggg",
            Pictures:[new(1,0,0)],Shots:[shot],Objects:[door,door with {Cell=5}]);
        var b = a with {Contacts=[],Cells="??..D....",Landscape="??ggDgggg",Pictures=[],
            Objects=[door with {Ranged=false}],Shots=[shot with {Incoming=false,Source=null,Origin=null,Name=null,Trail=[]}]};
        var special = new Frame(new string('a',32),"edge","assault",false,[
            new(1,"Alpha","OK",a),new(2,"Bravo","OK",b),
            new(3,"Charlie","OK",new Scan(0,0,"?",[],Shots:[],Airborne:true)),
            new(4,"Delta","OK"),new(5,"Echo","OK",new Scan(0,0,new string('?',25),[],Landscape:new string('?',25)))],SampleMs:333);
        Check(SharedSnapshot.TryEncode(special with { Pawns=[special.Pawns[0],new(8,"Far","OK",a with{X=2000})] })==null,"oversize plane");
        Check(SharedSnapshot.TryEncode(special with { Pawns=[new(1,"A","OK",a with{Cells=".."} )] })==null,"non-square mask");
        var busy = a with { Effects=[new(4, 1, 0),new(5, 0, 9)], Pickups=[new(2, 5, "steal", "雪", 1)],
            Abilities=[new("a","a","a","a",1,1,1,1,1,1,1,"",Targets:[1,2,3])],
            Sounds=[new(2,1,0,0,0,1,1)], Blasts=[new(0,0,4,1,false)] };
        var pair = special with { Pawns=[new(1,"A","OK",busy),new(2,"B","OK",busy with { X=1 })], Retain=[1] };
        var sampler = new SnapshotDetail();
        var raw = SharedSnapshot.TryEncode(pair);
        var numbers = sampler.Sample(pair,raw,1).Split(',').Select(int.Parse).ToArray();
        Check(numbers.Length==46 && numbers[0]==1 &&
            Enumerable.Range(0,18).Sum(i => numbers[1+i*2])==raw.Length, "detail accounting");
        Check(numbers[37..45].SequenceEqual(new[]{2,2,3,2,6,2,2,2}), "detail repetition counts");
        // The second door is offset by one cell, forcing one literal 3x3 view.
        Check(numbers[3]==12 && numbers[23]==22 && numbers[27]==8 && numbers[29]==8 && numbers[31]==8 && numbers[33]==20,
            "visibility and shared table references");
        Check(numbers[13]==2*JsonSerializer.SerializeToUtf8Bytes(busy.Effects,JsonSerializerOptions.Web).Length &&
            numbers[15]==2*JsonSerializer.SerializeToUtf8Bytes(busy.Pickups,JsonSerializerOptions.Web).Length &&
            numbers[9]==JsonSerializer.SerializeToUtf8Bytes(busy.Shots,JsonSerializerOptions.Web).Length,
            "shared and private byte counts");
        Check(sampler.Sample(pair,raw,1000)==null && sampler.Sample(pair,raw,1001)!=null &&
            sampler.Sample(pair,[],2001)==null, "sample cadence and failure isolation");
        var dir=Environment.GetEnvironmentVariable("VA_WIRE_DIR");
        if (dir!=null) Directory.CreateDirectory(dir);
        void Save(string name,Frame input)
        {
            var expected = JsonSerializer.SerializeToUtf8Bytes(input,JsonSerializerOptions.Web);
            var bytes = SharedSnapshot.TryEncode(input);
            Check(bytes!=null && expected.AsSpan().SequenceEqual(JsonSerializer.SerializeToUtf8Bytes(input,JsonSerializerOptions.Web)),"mutated views");
            using var stream=new MemoryStream();
            using(var gzip=new GZipStream(stream,CompressionLevel.Fastest,true)) gzip.Write(bytes);
            if(dir!=null)
            {
                var detail = new SnapshotDetail().Sample(input,bytes,1);
                Check(detail!=null && detail.Length<512, "missing detail "+name);
                File.WriteAllText(Path.Combine(dir,name+".detail"),detail);
                File.WriteAllBytes(Path.Combine(dir,name+".json"),expected);
                File.WriteAllBytes(Path.Combine(dir,name+".vas"),stream.ToArray());
            }
            Console.WriteLine($"{name}: {input.Pawns.Length} pawns, {stream.Length} compressed bytes");
        }
        var probe=new SnapshotProbe();
        foreach (int seq in new[]{1,2,9,10,25,33,41})
            probe.Sample(special,seq,123).GetAwaiter().GetResult();
        probe.Stamp(req);
        var comparison=req.Headers.GetValues("X-VA-Compare").Single().Split(',');
        Check(comparison[0]=="3" && int.Parse(comparison[1])>0 && comparison[2]=="369","steady-state sample");
        Save("mixed",special);
        Save("preview",special with {Phase="staging",PodsIncoming=true,Pawns=[new(7,"Pod","Incoming",new Scan(0,0,"....?....",[],Shots:[]))]});
        foreach(string scene in new[]{"combat","approach","spread","small"}) Save(scene,Fixture.Make(scene,17));
        Console.WriteLine("Snapshot fallback, scheduling and clock PASS");
    }
}

using System.IO.Compression;
using System.Text.Json;
using ViewersAttack;

internal static class CombatChecks
{
    static void Require(bool condition) {if(!condition) throw new Exception("Combat snapshot mismatch");}

    // Overlapping 61x61 views, 1,296 affected tiles, distinct local indices
    // and differently clipped trails from one projectile.
    static Frame Make(int step)
    {
        var pawns = new List<Raider>();
        for (int i=0;i<30;i++)
        {
            int x=100+i%6,z=100+i/6;
            var effects=new List<CellEffect>();
            var cells=new string('.',61*61).ToCharArray();
            for(int row=0;row<36;row++)
            for(int col=0;col<36;col++)
            {
                int id=row*36+col;
                int cell=(z+30-118+row)*61+82+col-x+30;
                if (id==0 && i%2==0) {cells[cell]='?'; continue;}
                if (id==1 && i==1) {cells[cell]='D';continue;}
                if (id==2 && step>0) continue;
                effects.Add(new(cell,unchecked((uint)(id+1)*2654435761u)+(id%41==0?(uint)step:0),id==5?125:0));
            }
            var trail=Enumerable.Range(i%4,24-i%4).Where(j=>i%3!=0||j!=8)
                .Select(j=>new TrailPoint(96+j/8f,100.25f,10000+j*12+i%3,j==i%4||i%3==0&&j==9)).ToArray();
            var shot=new Shot(43,9987,i==0,i==1?123:null,i==1?"Hidden shooter":null,
                i==1?new Position(100,100):null,trail,89);
            pawns.Add(new(i+1,"Test","OK",new Scan(x,z,new string(cells),[],Landscape:new string(cells),
                Effects:effects.ToArray(),Shots:[shot])));
        }
        return new(new string('a',32),"grid","assault",false,pawns.ToArray(),SampleMs:100+step);
    }

    public static void Run()
    {
        var dir=Environment.GetEnvironmentVariable("VA_WIRE_DIR");
        static byte[] Zip(byte[] b)
        {
            using var s=new MemoryStream();
            using(var z=new GZipStream(s,CompressionLevel.Fastest,true)) z.Write(b);
            return s.ToArray();
        }
        void Save(string name, Frame f, CombatSnapshot packet)
        {
            var raw=SharedSnapshot.TryEncode(f,packet);
            Require(raw!=null && raw[3]=='2');
            var size=Zip(raw);
            var sample=new SnapshotDetail().Sample(f,raw,1);
            Require(sample!=null && sample.Split(',').Select(int.Parse).Skip(1).Take(36).Where((v,i)=>i%2==0).Sum()==raw.Length);
            if(dir!=null)
            {
                File.WriteAllBytes(Path.Combine(dir,name+".vas"),size);
                if (name=="cloud") File.WriteAllBytes(Path.Combine(dir,"cloud.v1"),SharedSnapshot.TryEncode(f));
                File.WriteAllText(Path.Combine(dir,name+".detail"),sample);
                File.WriteAllBytes(Path.Combine(dir,name+".json"),JsonSerializer.SerializeToUtf8Bytes(f,JsonSerializerOptions.Web));
            }
            Console.WriteLine($"{name} gzip VAS1 {Zip(SharedSnapshot.TryEncode(f)).Length} B, VAS2 {size.Length} B");
        }
        var flow=new CombatFlow();
        var f=Make(0);
        Require(flow.Start(f,1)==null);
        flow.Observe(1,true,200,null);
        var first=flow.Start(f,2);
        Save("cloud",f,first);
        flow.Observe(2,true,200,first);
        var update=Make(1);
        var second=flow.Start(update,3);
        Save("cloudDelta",update,second);
        // A skipped request must not displace the acknowledged anchor.
        flow.Observe(3,true,204,second);
        Save("cloudSkip",Make(2),flow.Start(update,4));
        flow.Observe(4,true,412,null);
        flow.Observe(5,true,412,second);
        flow.Observe(3,true,200,second);
        Save("cloudReset",update,flow.Start(update,6));
        flow.Observe(6,true,400,second);
        Require(flow.Start(update,7)==null);
        foreach (var scene in new[]{"combat","spread","approach"})
        {
            var frame=Fixture.Make(scene,17);
            Save(scene+"2",frame,new CombatSnapshot(frame.Raid,2,null));
        }
    }
}

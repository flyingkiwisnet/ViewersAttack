namespace ViewersAttack;

// Internal cache scores only. No estimated route or target enters a viewer scan.
internal sealed class Approach(int width, int height)
{
    private const int Size = 17;
    private readonly Dictionary<(int X,int Z),(int Cost,int Votes)> scores = new();
    private readonly Dictionary<(int X,int Z),int> route = new();

    // Aim at the most populated neighbourhood rather than an isolated scout.
    public static (int X,int Z) Focus(IEnumerable<(int X,int Z)> pawns, (int X,int Z) fallback)
    {
        var occupied=pawns.GroupBy(p=>(p.X/Size,p.Z/Size))
            .ToDictionary(g=>g.Key,g=>g.Count());
        int best=0;
        var aim=fallback;
        foreach(var (x,z) in occupied.Keys)
        {
            int count=0;
            for(int i=-1;i<=1;i++)
            for(int j=-1;j<=1;j++) count+=occupied.GetValueOrDefault((x+i,z+j));
            if(count<=best)continue;
            best=count;
            aim=(x*Size+Size/2,z*Size+Size/2);
        }
        return aim;
    }

    public void Add(int x, int z, int aimX, int aimZ, int sight)
    {
        route.Clear();
        int dx=aimX-x, dz=aimZ-z;
        int distance=Math.Max(Math.Abs(dx),Math.Abs(dz));
        int reach=distance;
        // Sample at half-section intervals. Adjacent strips cover diagonal
        // movement and detours around obstacles without doing any pathfinding.
        for(int step=0;;step=Math.Min(step+Size/2,reach))
        {
            int cx=(x+dx*step/Math.Max(1,distance))/Size;
            int cz=(z+dz*step/Math.Max(1,distance))/Size;
            for(int j=-1;j<=1;j++)
            for(int i=-1;i<=1;i++)
            {
                int sx=(cx+i)*Size, sz=(cz+j)*Size;
                if(sx<0||sz<0||sx>=width||sz>=height)continue;
                int cost=step+12*(i*i+j*j);
                var key=(sx,sz);
                if(!route.TryGetValue(key,out var old)||cost<old)route[key]=cost;
            }
            if(step==reach)break;
        }
        foreach(var (key,cost) in route)
        {
            if(scores.TryGetValue(key,out var hit))scores[key]=(Math.Min(hit.Cost,cost),hit.Votes+1);
            else scores[key]=(cost,1);
        }
    }

    public IEnumerable<(int X,int Z,int Rank)> Sections()
    {
        foreach(var (pos,score) in scores)
            yield return (pos.X,pos.Z,24+score.Cost-Math.Min(20,2*(score.Votes-1)));
    }
}

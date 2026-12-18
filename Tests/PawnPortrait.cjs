// Run from the project root with Node, Playwright and Chrome.
const {chromium}=require("playwright");
const path=require("node:path");
(async()=>{
    const browser=await chromium.launch({channel:"chrome",headless:true});
    try{
        const page=await browser.newPage();
        for(const name of ["lobby","game-art"])
            await page.addScriptTag({path:path.resolve(__dirname,"../Relay/wwwroot/"+name+".js")});
        await page.evaluate(async()=>{
            const pending=new Map();
            window.fetch=(_,options)=>new Promise(resolve=>pending.set(JSON.parse(options.body).id,resolve));
            const view={x:0,z:0,cells:".",contacts:[],facing:2};
            const data={raid:"one",pawn:{id:8,view}};
            const image=(id,x)=>({id,x,pawn:8,width:128});
            const update=(pictures,enabled=true)=>{
                view.pictures=pictures;
                GameArt.update(data,"key",enabled);
            };
            async function finish(id){
                pending.get(id)({ok:true,headers:new Headers(),arrayBuffer:async()=>new Uint8Array(128*128*4).fill(id).buffer});
                pending.delete(id);
                await new Promise(r=>setTimeout(r,0));
            }
            function check(face,pawn,step){
                if((GameArt.portrait()??null)!==face||(GameArt.pawn(8)??null)!==pawn)throw Error(step);
            }
            // A visible colonist can disappear from the picture list during a redraw.
            const colonist={id:71,side:"enemy",facing:1};
            const initial={...image(21,1),pawn:71},replacement={...image(22,3),pawn:71};
            view.contacts=[colonist];
            update([initial]);await finish(21);update([initial]);
            const old=GameArt.pawn(71);
            if(!old)throw Error("missing initial colonist");
            colonist.facing=3;
            update([]);update(undefined);
            if(GameArt.pawn(71)!==old)throw Error("lost colonist during missing manifest");
            update([replacement]);
            if(GameArt.pawn(71)!==old)throw Error("lost colonist during delayed replacement");
            await finish(22);update([replacement]);
            const changed=GameArt.pawn(71);
            if(!changed||changed===old)throw Error("colonist did not refresh");
            view.contacts=[];update([]);
            if(GameArt.pawn(71))throw Error("hidden colonist still visible");
            view.contacts=[colonist,{id:72,side:"enemy"}];update([]);
            if(GameArt.pawn(71)!==changed||GameArt.pawn(72))throw Error("wrong returning colonist");
            update([],false);
            if(GameArt.pawn(71))throw Error("disabled native graphics");
            data.raid="another";update([]);
            if(GameArt.pawn(71))throw Error("colonist survived raid change");
            view.contacts=[];
            const first=image(1,2),east=image(2,1),second=image(3,2);
            update([first]);await finish(1);update([first]);
            const south=GameArt.portrait();
            if(!south)throw Error("initial portrait");
            view.facing=1;
            update([]);check(south,south,"dirty scan");
            update([east,second]);check(south,south,"pending replacements");
            await finish(2);update([east,second]);
            const right=GameArt.pawn(8);
            if(!right||right===south)throw Error("east facing");
            check(south,right,"independent facings");
            view.facing=2;update([]);check(south,south,"cached turn");
            await finish(3);update([second]);
            const fresh=GameArt.portrait();
            if(!fresh||fresh===south)throw Error("replacement");
            update([],false);check(null,null,"disabled");
            update([]);check(fresh,fresh,"re-enabled");
            update([image(4,2)]);
            data.pawn.id=9;update([]);await finish(4);update([]);
            check(null,null,"late reply after reassignment");
            if(GameArt.pawn(9))throw Error("wrong pawn");
            data.raid="two";data.pawn.id=8;update([]);check(null,null,"new raid");
            const all=[0,1,2,3].map(x=>image(10+x,x));
            update(all);
            for(const p of all)await finish(p.id);
            update(all);
            const front=GameArt.portrait(),seen=new Set();
            for(const facing of [0,1,2,3]){
                view.facing=facing;
                update([]);
                if(!GameArt.pawn(8)||GameArt.portrait()!==front)throw Error("lost preloaded facing");
                seen.add(GameArt.pawn(8));
            }
            if(!front||seen.size!==4||pending.size)throw Error("expected four cached turns");
        });
        console.log("Portrait continuity, replacement, facing, toggle and assignment isolation passed");
    }finally{await browser.close()}
})().catch(e=>{console.error(e);process.exitCode=1});

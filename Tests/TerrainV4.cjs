// Requires the dev relay at localhost:47986, Playwright and Chrome.
const {chromium}=require("playwright");
const assert=require("node:assert/strict");
const {createHash,randomBytes}=require("node:crypto");
const {deflateSync,inflateSync}=require("node:zlib");
const origin="http://localhost:47986";
const key=randomBytes(16).toString("hex");
const lobby=createHash("sha256").update(key).digest("hex").slice(0,12);
const images=[{id:1,x:0,z:17,width:408},{id:2,x:17,z:17,width:408}];
const pawns=Array.from({length:8},(_,i)=>({id:i+1,name:"Raider"+i,status:"100%"}));
const game={game:key,terrainV4:true,phase:"staging",raid:"test",pawns,retain:[1,2]};
async function send(){
    const response=await fetch(origin+"/game",{method:"POST",headers:{"X-VA-Game":key,"Content-Type":"application/json"},body:JSON.stringify({...game,sampleMs:Date.now()})});
    assert.equal(response.status,200);
}
(async()=>{
    const browser=await chromium.launch({channel:"chrome",headless:true});
    let timer;
    try{
        await send();
        timer=setInterval(()=>send().catch(console.error),100);
        const requests=[0,0],errors=[];
        const pages=await Promise.all([0,1].map(async i=>{
            const p=await browser.newPage();
            p.setDefaultTimeout(6000);
            p.on("pageerror",e=>errors.push(e.message));
            p.on("request",r=>{if(r.url().includes("/picture?"))requests[i]++});
            await p.addInitScript(drop=>{
                window.framesSeen=0;window.opens=0;window.patchSeen=false;
                window.terrainPackets=[];
                const original=WebSocket.prototype.send;
                WebSocket.prototype.send=function(data){
                    if(this.protocol==="va.terrain.v4"){
                        window.terrainSocket=this;
                        if(data.includes('"seq"')){
                            const response=JSON.parse(data);
                            if(!response.ok) window.repairSeen=true;
                            return setTimeout(()=>{if(this.readyState===1)original.call(this,data)},250);
                        }
                    }
                    original.call(this,data);
                };
                const Native=window.WebSocket;
                window.WebSocket=class extends Native {
                    constructor(...args){
                        super(...args);
                        if(args[1]!=="va.terrain.v4")this.addEventListener("message",ev=>{
                            if(typeof ev.data==="string"&&JSON.parse(ev.data).viewPatch)window.patchSeen=true;
                        });
                        if(args[1]==="va.terrain.v4")this.addEventListener("open",()=>{window.opens++});
                        if(args[1]==="va.terrain.v4")this.addEventListener("message",ev=>{
                            const h=new DataView(ev.data);
                            if(h.getUint32(4,true)){window.spritePackets=(window.spritePackets||0)+1;return}
                            const id=h.getUint32(9,true),base=h.getUint32(14,true);
                            window.framesSeen++;
                            window.terrainPackets.push([id,base]);
                            if(drop&&id===3&&base===1)h.setUint32(14,9999,true);
                        });
                    }
                };
            },i===1);
            await p.goto(origin+"/?viewer&test=1&lobby="+lobby);
            await p.fill("#name","Pack"+i);
            await p.click("#signup button");
            await p.locator("#role",{hasText:"· WS"}).waitFor();
            await p.click("#ready");
            await p.waitForFunction(()=>state.decision==="ready");
            return p;
        }));
        clearInterval(timer);
        const view={x:17,z:25,facing:2,cells:".".repeat(35*35),contacts:[],pictures:images};
        for(const p of pawns)p.view=view;
        game.uploads=images.map(p=>{
            const rgba=Buffer.alloc(408*408*4);
            for(let i=0;i<408*408;i++){
                const g=(i%408+Math.floor(i/408)*7+p.id*71)&255;
                rgba.set([(g+61)&255,g,(g-23)&255,255],i*4);
            }
            return {id:p.id,width:408,compressed:deflateSync(rgba).toString("base64")};
        });
        const revised=inflateSync(Buffer.from(game.uploads[0].compressed,"base64"));
        game.phase="assault";
        await send();
        delete game.uploads;
        timer=setInterval(()=>send().catch(console.error),100);
        await Promise.all(pages.map(p=>p.waitForFunction(()=>{
            if(!window.framesSeen||!state?.precache)return false;
            const ctx=document.createElement("canvas").getContext("2d");
            for(let x=0;x<34;x++)for(let z=17;z<34;z++)
                if(GameArt.paint(ctx,0,0,x,z)!==true)return false;
            return true;
        })));
        assert.deepEqual(errors,[]);
        for(const p of pages){
            await p.waitForTimeout(300);
            const coverage=await p.evaluate(()=>{
                if(!state.terrainV4||terrainSocket.protocol!=="va.terrain.v4")throw Error("legacy socket");
                const ctx=document.createElement("canvas").getContext("2d");
                ctx.imageSmoothingEnabled=false;
                for(let x=0;x<34;x++)for(let z=17;z<34;z++){
                    GameArt.paint(ctx,0,0,x,z);
                    const [r,g,b,a]=ctx.getImageData(0,0,1,1).data;
                    const green=(x%17*24+(33-z)*24*7+(x<17?71:142))&255;
                    if(r!==((green+61)&255)||g!==green||b!==((green-23)&255)||a!==255)
                        throw Error("wrong RGBA at "+[x,z,r,g,b,a,green]);
                }
                return GameArt.coverage();
            });
            assert.deepEqual(coverage,{visible:1225,blank:647,unpublished:647});
        }
        assert.equal(requests[0],0);
        assert.equal(requests[1],0);
        clearInterval(timer);
        revised[0]=44;
        view.equipped="Te ahi 🔥";
        images[0]={...images[0],id:3};
        game.retain=[2,3];
        game.uploads=[{id:3,width:408,compressed:deflateSync(revised).toString("base64")}];
        await send();delete game.uploads;
        timer=setInterval(()=>send().catch(console.error),100);
        await pages[0].waitForFunction(()=>{
            const ctx=document.createElement("canvas").getContext("2d");
            ctx.imageSmoothingEnabled=false;
            return GameArt.paint(ctx,0,0,0,33)&&ctx.getImageData(0,0,1,1).data[0]===44;
        });
        await pages[1].waitForFunction(()=>window.repairSeen && terrainPackets.some(([id,base])=>id===3&&base===0));
        // Revision 4 must paint correctly even if the browser missed revision 3.
        clearInterval(timer);
        revised[0]=45;
        images[0]={...images[0],id:4};
        game.retain=[2,4];
        game.uploads=[{id:4,width:408,compressed:deflateSync(revised).toString("base64")}];
        await send();delete game.uploads;
        timer=setInterval(()=>send().catch(console.error),100);
        for(const page of pages)await page.waitForFunction(()=>{
            const ctx=document.createElement("canvas").getContext("2d");
            ctx.imageSmoothingEnabled=false;
            return GameArt.paint(ctx,0,0,0,33)&&ctx.getImageData(0,0,1,1).data[0]===45;
        });
        await pages[0].waitForTimeout(800);
        assert.deepEqual(requests,[0,0]);
        for(const page of pages){
            const packets=await page.evaluate(()=>terrainPackets);
            assert(packets.some(([id,base])=>id===3&&base===1));
            assert(packets.some(([id,base])=>id===4&&base===3));
            await page.evaluate(()=>{for(let i=0;i<3;i++)document.querySelector("#zoomOut").click();});
            await page.waitForTimeout(250);
            assert.deepEqual(await page.evaluate(()=>terrainPackets),packets);
        }
        for(const page of pages)await page.waitForFunction(()=>window.patchSeen&&state.pawn.view.equipped==="Te ahi 🔥");
        // Leave a section behind. Keep applying host patches long enough to
        // evict the old raw pixels. Return with a single lossless update.
        clearInterval(timer);
        const oldInfo=images.shift();
        const sprite={id:90,width:128,pawn:700,x:1,z:0};
        const other={id:700,name:"Scout",x:18,z:25,side:"enemy",kind:"Colonist"};
        view.contacts=[other];images.push(sprite);
        game.retain=[4,2,90];
        game.uploads=[{id:90,width:128,compressed:deflateSync(Buffer.alloc(128*128*4,255)).toString("base64")}];
        await send();delete game.uploads;
        timer=setInterval(()=>send().catch(console.error),100);
        for(const page of pages)await page.waitForFunction(()=>GameArt.pawn(700)&&window.spritePackets===1);
        clearInterval(timer);
        images.pop();view.contacts=[];
        for(let id=5;id<=34;id++){
            await pages[0].waitForTimeout(125);
            game.retain=[2,90,id-1,id];
            await send();
            const diff=Buffer.alloc(revised.length);
            diff[0]=revised[0]^(id+40);revised[0]=id+40;
            const result=await fetch(origin+"/media",{method:"POST",headers:{"X-VA-Game":key,"Content-Type":"application/json"},
                body:JSON.stringify({game:key,raid:game.raid,uploads:[{id,parent:id-1,width:408,compressed:deflateSync(diff).toString("base64")}]})});
            assert.equal(result.status,200);
            if(id===12)await pages[0].waitForFunction(()=>!GameArt.pawn(700));
        }
        game.retain=[2,90,34];images.unshift({...oldInfo,id:34});images.push(sprite);view.contacts=[other];
        await send();timer=setInterval(()=>send().catch(console.error),100);
        for(const page of pages){
            await page.waitForFunction(()=>{
                const ctx=document.createElement("canvas").getContext("2d");
                ctx.imageSmoothingEnabled=false;
                return GameArt.pawn(700)&&GameArt.paint(ctx,0,0,0,33)&&ctx.getImageData(0,0,1,1).data[0]===74;
            });
            assert.equal(await page.evaluate(()=>spritePackets),1);
            assert(await page.evaluate(()=>terrainPackets.some(([id,base])=>id===34&&base===4)));
        }
        assert.deepEqual(requests,[0,0]);
        // A dropped graphics connection retries twice. Exhausting retries
        // switches back to v3 without dropping the primary connection.
        await pages[1].evaluate(()=>{window.gameSocket=socket;terrainSocket.close()});
        for (let attempt=2;attempt<=3;attempt++){
            await pages[1].waitForFunction(n=>opens>=n&&terrainSocket.readyState===1&&terrainPackets.filter(([id])=>id===34).length>=n,attempt);
            assert(await pages[1].evaluate(()=>socket===gameSocket&&state.terrainV4));
            await pages[1].evaluate(()=>terrainSocket.close());
        }
        await pages[1].waitForFunction(()=>!state.terrainV4 && socket.readyState===1);
        assert.deepEqual(errors,[]);
        console.log("PASS v4 pixels, delayed ACK, wrong base repair, zoom, 30-revision patch, sprite reuse, two reconnects, fallback",requests);
    }finally{clearInterval(timer);await browser.close()}
})().catch(e=>{console.error(e);process.exitCode=1});

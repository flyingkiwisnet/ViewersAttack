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
const game={game:key,phase:"staging",raid:"test",pawns,retain:[1,2]};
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
                const original=WebSocket.prototype.send;
                WebSocket.prototype.send=function(data){
                    if(typeof data==="string"&&data.includes("packAck")){
                        setTimeout(()=>{if(this.readyState===1)original.call(this,data)},210);
                    }else original.call(this,data);
                };
                window.addEventListener("DOMContentLoaded",()=>{
                    const receive=GameArt.receive;
                    window.framesSeen=0;
                    GameArt.receive=(buf,compressed,v3)=>{
                        if(!compressed)throw Error("expected compressed graphics");
                        if(drop&&new DataView(buf).getUint32(4,true)===3){window.droppedRevision=true;return new DataView(buf).getUint32(0,true);}
                        if(++window.framesSeen===1&&drop)return new DataView(buf).getUint32(0,true);
                        return receive(buf,compressed,v3);
                    };
                });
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
                if(socket.protocol!=="va.pack.v3")throw Error("legacy socket");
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
        assert.equal(requests[1],1);
        clearInterval(timer);
        revised[0]=44;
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
        await pages[1].waitForFunction(()=>window.droppedRevision);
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
        // A full WebSocket frame can repair the gap without a second HTTP request.
        assert([1,2].includes(requests[1]), "unexpected recovery request count");
        assert.equal(requests[0],0);
        assert.deepEqual(errors,[]);
        console.log("Two assigned viewers, 578 cells each, 210 ms ACK delay. HTTP recovery requests",requests);
    }finally{clearInterval(timer);await browser.close()}
})().catch(e=>{console.error(e);process.exitCode=1});

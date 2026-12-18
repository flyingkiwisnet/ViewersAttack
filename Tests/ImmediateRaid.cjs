// Run against a local dev relay. Simulate only the game side of the protocol.
const {chromium}=require("playwright");
const assert=require("node:assert/strict");
const crypto=require("node:crypto");
(async()=>{
 const origin=process.env.VA_TEST_ORIGIN||"http://localhost:47986";
 assert.match(origin,/^http:\/\/localhost:\d+$/);
 const secret=crypto.randomBytes(16).toString("hex");
 const code=crypto.createHash("sha256").update(secret).digest("hex").slice(0,12);
 const game={game:crypto.randomBytes(16).toString("hex"),raid:"",phase:"idle",pawns:[]};
 async function frame(){
    game.sampleMs=Date.now();
    const response=await fetch(origin+"/game",{method:"POST",headers:{"Content-Type":"application/json","X-VA-Game":secret},body:JSON.stringify(game)});
    assert.equal(response.status,200);
    return response.json();
 }
 const browser=await chromium.launch({channel:"chrome",headless:true});
 try {
    const p=await browser.newPage();
    p.setDefaultTimeout(4500);
    p.on("pageerror",e=>console.error(e));
    assert.equal((await frame()).immediateMin,0);
    await p.goto(origin+"/?viewer&test=1&lobby="+code);
    await p.fill("#name","Swift");
    await p.click("#signup button");
    await p.waitForFunction(()=>state?.queued);
    assert.equal((await frame()).immediateMin,1);
    Object.assign(game,{phase:"staging",raid:"test",paused:true,adaptive:true,immediate:true,podsIncoming:process.argv.includes("--pods"),
        pawns:[1,2,3,4].map(id=>({id,name:"Raider"+id,status:"Healthy"}))});
    assert.equal((await frame()).readyMs,15000);
    await p.waitForSelector("#ready");
    assert.match(await p.textContent("#countdown"),/Game paused/);
    await p.click("#ready");
    await p.waitForFunction(()=>state.decision==="ready");
    if(process.argv.includes("--pods")){
        assert.equal(await p.evaluate(()=>state.podsIncoming),true);
        const pending=await frame();
        assert.equal(pending.readyMs,0);
        assert(pending.deploy.waitMs>0);
        assert.equal(pending.preload,true);
        assert.equal(pending.leases.length,0);
        const id=pending.previewIds[0];
        await p.waitForFunction(()=>el("message").textContent.includes("reserved"));
        assert.equal(await p.evaluate(()=>state.preview.id),id);
        const {deflateSync}=require("node:zlib");
        const upload=(id,width)=>({id,width,compressed:deflateSync(Buffer.alloc(width*width*4,255)).toString("base64")});
        game.pawns[id-1].view={x:8,z:8,cells:".........",contacts:[],pictures:[
            {id:101,x:0,z:0,width:408},{id:102,x:2,z:0,width:128,pawn:id}]};
        game.retain=[101,102];
        game.uploads=[upload(101,408),upload(102,128)];
        await frame();
        delete game.uploads;
        await p.waitForFunction(()=>GameArt.coverage()?.blank===0);
        await frame();
        await p.waitForFunction(()=>!!GameArt.portrait());
        await planning();
        assert.equal(await p.isVisible("#playing"),false);
        assert.equal(await p.evaluate(()=>!!state.pawn),false);
        Object.assign(game,{paused:false,immediate:false,podsClosed:true});
        assert.equal((await frame()).leases.length,0);
        Object.assign(game,{podsIncoming:false,podsClosed:false,phase:"assault"});
        assert.equal((await frame()).leases[0].pawn,id);
        await p.waitForSelector("#playing");
        assert.equal(await p.evaluate(()=>GameArt.coverage().blank),0);
        console.log("Edge pods: confirmed during pause, preload, assignment on opening PASS");
        return;
    }
    async function planning(){
        const start=Date.now();
        for(;;){
            const x=await frame();
            assert(Date.now()-start<4500,"client didn't report a loaded map");
            if(x.briefMs>0){
                assert(x.deploy.ready&&x.deploy.loaded===1&&x.deploy.equipped===1&&x.deploy.terrain===100&&!x.deploy.timedOut);
                break;
            }
            await p.waitForTimeout(120);
        }
    }
    const draw=await frame();
    assert.equal(draw.leases.length,1);
    const id=draw.leases[0].pawn;
    assert(draw.deploy.waitMs>0);
    const {deflateSync}=require("node:zlib");
    const upload=(id,width)=>({id,width,compressed:deflateSync(Buffer.alloc(width*width*4,255)).toString("base64")});
    game.pawns[id-1].view={x:8,z:8,cells:".".repeat(17*17),contacts:[],pictures:[
        {id:101,x:0,z:0,width:408},{id:102,x:2,z:0,width:128,pawn:id}]};
    game.retain=[101,102,103];
    game.ahead=[{id:103,x:17,z:0,width:408}];
    game.uploads=[upload(101,408),upload(102,128),{...upload(103,408),preload:true}];
    await p.evaluate(()=>{
        window.sectionsReceived=0;window.reveals=[];
        const orig=GameArt.receive;
        GameArt.receive=(buf,...args)=>{
            const h=new DataView(buf);
            if(h.getUint32(4,true)===0){
                if(h.getUint8(8)===3)window.sectionsReceived++;
                else if(h.getUint8(8)===5)window.patchFrom=h.getUint32(13,true);
                else for(let i=13;i<buf.byteLength;i+=2)window.reveals.push(h.getUint16(i,true));
            }
            return orig(buf,...args);
        };
    });
    await frame();delete game.uploads;
    await planning();
    await p.waitForSelector("#briefing");
    await p.waitForFunction(()=>state.briefMs>0&&state.deploy?.ready);
    assert.match(await p.textContent("#briefing"),/Immediate raid/);
    assert.equal(await p.isDisabled("#move"),true);
    for(let i=0;i<5;i++){await p.waitForTimeout(1000);assert.equal((await frame()).leases[0].pawn,id)}
    const end=await frame();assert.equal(end.briefMs,0);assert.equal(end.deploy.buffered,1);assert.equal(end.deploy.waitMs,0);
    assert(await p.evaluate(()=>window.sectionsReceived>0&&window.reveals.length===0&&!state.pawn.view.pictures.some(p=>p.id===103)));
    let http=0;
    p.on("request",r=>{if(r.url().includes("/picture?"))http++});
    game.pawns[id-1].view.x=9;
    game.pawns[id-1].view.pictures.push(game.ahead[0]);
    game.retain.push(104);
    game.ahead=[{id:104,x:0,z:17,width:408}];
    game.uploads=[{...upload(104,408),preload:true}];
    Object.assign(game,{phase:"assault",paused:false,immediate:false});
    assert((await frame()).preload);
    delete game.uploads;
    await p.waitForFunction(()=>!el("move").disabled);
    await p.waitForFunction(()=>state.pawn.view.x===9&&GameArt.coverage().blank===0);
    assert(await p.evaluate(()=>window.reveals.length===0&&GameArt.paint(document.createElement("canvas").getContext("2d"),0,0,18,0)==="pending"));
    assert.equal(http,0);
    await p.waitForFunction(()=>window.sectionsReceived===2);
    assert(await p.evaluate(()=>!state.pawn.view.pictures.some(p=>p.id===104)));
    // Let the client's install receipt reach the relay before changing a hidden section.
    await p.waitForTimeout(1150);
    const modified=Buffer.alloc(408*408*4,255);
    modified[384*408*4]=73;
    game.retain=[101,102,103,105];
    game.ahead=[{id:105,x:0,z:17,width:408}];
    game.uploads=[{id:105,width:408,compressed:deflateSync(modified).toString("base64")}];
    await frame();delete game.uploads;
    await p.waitForFunction(()=>window.patchFrom===104);
    await p.waitForFunction(()=>GameArt.receipt(state.pawn.id).installed.includes(105));
    game.pawns[id-1].view.x=8;
    game.pawns[id-1].view.z=9;
    game.pawns[id-1].view.pictures.push(game.ahead[0]);
    delete game.ahead;
    await frame();
    await p.waitForFunction(()=>state.pawn.view.z===9&&GameArt.coverage().blank===0);
    assert(await p.evaluate(()=>window.reveals.length===0));
    await p.waitForFunction(()=>{
        const ctx=document.createElement("canvas").getContext("2d");
        ctx.imageSmoothingEnabled=false;
        return GameArt.paint(ctx,0,0,0,17)===true&&ctx.getImageData(0,0,1,1).data[0]===73;
    });
    assert.equal(http,0);
    console.log("Staging and assault sections, only visible cells revealed without HTTP PASS");
    await p.click("#hold");
    await p.waitForFunction(()=>state.pending);
    assert.equal((await frame()).leases[0].order.action,"hold");
    console.log("Immediate raid: paused ready, early draw, briefing, same pawn, assault order PASS");
 }finally{await browser.close()}
})().catch(e=>{console.error(e);process.exitCode=1});

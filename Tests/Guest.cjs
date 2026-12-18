// Run against a local relay with VA_TEST_GUESTS=1 and VA_DEV_MODE=0. Simulate only the game side of the protocol.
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
    await p.goto(origin+"/?viewer&lobby="+code);
    await p.waitForSelector("#guest");
    assert.equal(await p.isVisible("#twitch"),true);
    assert.equal(await p.isVisible("#signup"),false);
    await p.click("#guest");
    await p.fill("#name","Swift");
    await p.click("#signup button");
    await p.waitForFunction(()=>state?.queued&&state.name==="Guest-Swift"&&socket?.readyState===1);
    await p.reload();
    await p.waitForFunction(()=>state?.queued&&state.name==="Guest-Swift"&&socket?.readyState===1);
    Object.assign(game,{phase:"staging",raid:"test",paused:true,immediate:true,
        pawns:[1,2,3,4].map(id=>({id,name:"Raider"+id,status:"Healthy"}))});
    await frame();
    await p.click("#ready");
    await p.waitForFunction(()=>state.decision==="ready");
    assert.equal((await frame()).leases[0].viewer,"Guest-Swift");
    console.log("Guest sign-in, reload, WS ready check and assignment PASS");
 }finally{await browser.close()}
})().catch(e=>{console.error(e);process.exitCode=1});

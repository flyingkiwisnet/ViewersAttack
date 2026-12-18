// Run with the local dev relay, Chrome, and the path to RaidChecks.dll.
const {chromium}=require("playwright");
const assert=require("node:assert/strict");
const {createHash,randomBytes}=require("node:crypto");
const {spawn}=require("node:child_process");
const {createInterface}=require("node:readline");
const {gzipSync}=require("node:zlib");
const {setTimeout:delay}=require("node:timers/promises");
const origin="http://localhost:47986";
const secret=randomBytes(16).toString("hex");
const lobby=createHash("sha256").update(secret).digest("hex").slice(0,12);
const pawns=Array.from({length:8},(_,i)=>({id:i+1,name:"Test"+i,status:"OK"}));
const game={game:secret,raid:"effects",phase:"staging",pawns};
const codec=spawn("dotnet",[process.argv[2],"--combat-codec"],{stdio:["pipe","pipe","inherit"]});
const lines=createInterface({input:codec.stdout})[Symbol.asyncIterator]();
let seq=0;
async function update(packed=false){
    game.sampleMs=Date.now();
    const h={"X-VA-Game":secret,"Content-Type":"application/json","X-VA-Sequence":String(++seq)};
    let body=JSON.stringify(game);
    if(packed){
        codec.stdin.write(seq+" "+body+"\n");
        const packet=await lines.next();
        assert(!packet.done);
        body=gzipSync(Buffer.from(packet.value.split(" ")[0],"base64"));
        h["Content-Type"]="application/vnd.va.snapshot";
        h["Content-Encoding"]="gzip";
    }
    const response=await fetch(origin+"/game",{method:"POST",headers:h,body});
    assert.equal(response.status,200);
    assert.equal(response.headers.get("X-VA-Combat"),"1");
}
(async()=>{
    const browser=await chromium.launch({channel:"chrome",headless:true});
    const errors=[];
    let timer;
    try{
        await update();
        timer=setInterval(()=>update().catch(e=>errors.push(e.message)),200);
        const p=await browser.newPage();
        p.setDefaultTimeout(5500);
        p.on("pageerror",err=>errors.push(err.message));
        await p.addInitScript(()=>{
            window.fxModes=[];
            window.WebSocket=class extends WebSocket{
                constructor(...args){
                    super(...args);
                    this.addEventListener("message",e=>{
                        if(typeof e.data==="string"){
                            const d=JSON.parse(e.data);
                            if(d.effectData)window.fxModes.push(atob(d.effectData).charCodeAt(0));
                        }
                    });
                }
            };
        });
        await p.goto(origin+"/?viewer&test=1&lobby="+lobby);
        await p.fill("#name","Observer");
        await p.click("#signup button");
        await p.locator("#role",{hasText:"· WS"}).waitFor();
        await p.click("#ready");
        await p.waitForFunction(()=>state.decision==="ready");
        clearInterval(timer);
        await delay(80);
        game.phase="assault";
        const effects=[{cell:1,gas:4294967295,fire:0},{cell:2,gas:1,fire:12},{cell:7,gas:4,fire:0},{cell:8,gas:2,fire:3}];
        const shots=[{id:42,fired:123,incoming:true,source:null,name:null,origin:null,sprite:null,
            trail:[{x:10,z:10,ms:124,start:true},{x:10.5,z:10,ms:129,start:false}]}];
        for(const pawn of pawns)pawn.view={x:10,z:10,cells:".".repeat(289),landscape:"s".repeat(289),contacts:[],shots,effects};
        async function check(){
            for(let tries=0;tries<16;tries++){
                await update(true);
                await delay(90);
                const ok=await p.evaluate(({shots,effects})=>{
                    const v=state?.pawn?.view;
                    return v?.effects?.length===effects.length&&effects.every((e,i)=>Object.keys(e).every(k=>v.effects[i][k]===e[k]))&&
                        v.shots[0].trail[1].x===shots[0].trail[1].x&&v.shots[0].trail[1].ms===129;
                },{shots,effects});
                if(ok)return;
            }
            throw Error("Effects not restored "+JSON.stringify(errors));
        }
        await check();
        effects[0].gas=4000000000;
        effects.splice(1,1);
        await check();
        effects.length=0;
        await check();
        const modes=await p.evaluate(()=>window.fxModes);
        assert(modes.includes(0)&&modes.includes(1),JSON.stringify(modes));
        assert.deepEqual(errors,[]);
        console.log("PASS browser combat seed, high gas bits, trails, changes and removals");
    }finally{clearInterval(timer);await browser.close()}
})().catch(e=>{console.error(e);process.exitCode=1}).finally(()=>codec.stdin.end());

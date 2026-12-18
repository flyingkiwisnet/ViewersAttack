// Isolated local relay with VA_TEST_GUESTS=1. Emulate RimWorld, never a live lobby.
const {spawn}=require("node:child_process");
const crypto=require("node:crypto");
const assert=require("node:assert/strict");
const {deflateSync,gzipSync}=require("node:zlib");
const {setTimeout:delay}=require("node:timers/promises");
const origin="http://localhost:47986";
const n=Number(process.argv[3]||8),requested=Number(process.argv[4]||n),slots=Math.min(n,requested,30);
const timed=process.argv.includes("--timed");
const secret=crypto.randomBytes(16).toString("hex");
const code=crypto.createHash("sha256").update(secret).digest("hex").slice(0,12);
const suffix="?lobby="+code;
let cookie="",child,codec,encoded;
let sequence=0,relayOffset,packedFrames=0;
const combat=process.argv.includes("--combat");
const codecArg=process.argv.indexOf("--snapshots");
if(codecArg!==-1){
 const dll=process.argv[codecArg+1];
 assert(dll,"--snapshots requires the path to RaidChecks.dll");
 codec=spawn("dotnet",[dll,combat?"--combat-codec":"--snapshot-codec"],{stdio:["pipe","pipe","inherit"]});
 encoded=require("node:readline").createInterface({input:codec.stdout})[Symbol.asyncIterator]();
}
async function post(path,object){
 const headers={"Content-Type":"application/json"};
 if(path==="/game"||path==="/pair")headers["X-VA-Game"]=secret;
 else {headers.Origin=origin;headers.Cookie=cookie}
 let body=JSON.stringify(object);
 if(codec&&path==="/game"){
  headers["X-VA-Sequence"]=String(++sequence);
  if(!object.uploads&&object.pawns.some(p=>p.view)){
   const start=performance.now();
   codec.stdin.write((combat?sequence+" ":"")+body+"\n");
   const packet=await encoded.next();
   assert(!packet.done,"snapshot encoder stopped");
   const [payload,detail]=packet.value.split(" ");
   if(detail)headers["X-VA-Detail"]=detail;
   body=gzipSync(Buffer.from(payload,"base64"));
   headers["Content-Type"]="application/vnd.va.snapshot";
   headers["Content-Encoding"]="gzip";
   headers["X-VA-Encode-Us"]=String(Math.round((performance.now()-start)*1000));
   headers["X-VA-Captured"]=String(Math.round(start+relayOffset));
   packedFrames++;
  }
 }
 const r=await fetch(origin+path,{method:"POST",headers,body});
 if(codec&&path==="/game"){
  assert.equal(r.headers.get("X-VA-Snapshot"),"1");
  relayOffset=Number(r.headers.get("X-VA-Now"))-performance.now();
 }
 assert.equal(r.status,200,path);
 if(path==="/pair")return r.text();
 if(path==="/claim")cookie=r.headers.get("set-cookie").split(";")[0];
 return r.json()
}
(async()=>{
 const ticket=await post("/pair",{});
 await post("/claim",{ticket});
 const game={terrainV4:true,game:crypto.randomBytes(16).toString("hex"),raid:"",phase:"idle",pawns:[]};
 async function frame(){
  game.sampleMs=Date.now();
  if(combat&&game.phase==="assault"){
    for(const p of game.pawns){
      const v=p.view;
      v.effects=Array.from({length:100},(_,cell)=>({cell,gas:cell===33?sequence:3000000000+cell,fire:cell===5?3:0}));
      v.shots=[{id:1234,fired:1,incoming:p.id===1,trail:[{x:8,z:8,ms:game.sampleMs+p.id,start:true}]}];
    }
  }
  return post("/game",game)
 }
 await frame();
 const host=q=>post("/host"+suffix,q);
 await host({action:"settings",share:100,limit:requested,idleSeconds:60,seconds:15});
 child=spawn(process.argv[2],["-lobby",origin+"/?viewer&lobby="+code,"-viewers",String(n),"-timeout","50s","-withdraw-after",timed?"6s":"3m"]);
 let output="";
 child.stdout.on("data",d=>{output+=d;process.stdout.write(d)});
 child.stderr.pipe(process.stderr);
 const exited=new Promise(resolve=>child.on("exit",resolve));
 const until=Date.now()+42000;
 while((await host({})).roster.length<n){
  assert(Date.now()<until && child.exitCode===null,"join timeout");await frame();await delay(150);
 }
 Object.assign(game,{raid:"trial",phase:"staging",adaptive:true,immediate:true,paused:true,
  pawns:Array.from({length:n},(_,i)=>({id:i+1,name:"Raider"+i,status:"Healthy",ack:0}))});
 let draw;
 do{draw=await frame();await delay(100);assert(Date.now()<until,"ready timeout")}while(draw.readyMs>0);
 assert.equal(draw.leases.length,slots);
 game.retain=[501,503];game.ahead=[{id:503,x:17,z:0,width:408}];
 game.uploads=[{id:501,width:408,compressed:deflateSync(Buffer.alloc(408*408*4,155)).toString("base64")}];
 game.uploads.push({id:503,width:408,preload:true,compressed:deflateSync(Buffer.alloc(408*408*4,49)).toString("base64")});
 for(const p of game.pawns)p.view={x:8,z:8,cells:".".repeat(289),landscape:"s".repeat(289),contacts:[],pictures:[{id:501,x:0,z:0,width:408}],bearings:1};
 await frame();delete game.uploads;
 assert(draw.deploy.waitMs>0);
 for(let i=0;i<game.pawns.length;i+=8){
  game.uploads=game.pawns.slice(i,i+8).map(p=>{
   const id=600+p.id;
   p.view.pictures.push({id,x:2,z:0,width:128,pawn:p.id});
   game.retain.push(id);
   return {id,width:128,compressed:deflateSync(Buffer.alloc(128*128*4,255)).toString("base64")};
  });
  await frame();delete game.uploads;await delay(90);
 }
 if(process.argv.includes("--terrain-pack")){
  // Complete a sixteen-section starter with textured shared terrain.
  let seed=123;
  for(let i=0;i<14;i++){
    const raw=Buffer.alloc(408*408*4);
    for(let off=0;off<raw.length;off+=4){
     seed=(Math.imul(seed,1664525)+1013904223)>>>0;
     const g=70+(seed>>>27);
     raw[off]=g-(seed&3);raw[off+1]=g;raw[off+2]=g-((seed>>>16)&3);raw[off+3]=255;
    }
    const id=700+i;
    game.retain.push(id);
    game.ahead.push({id,x:(i%5)*17,z:(1+Math.floor(i/5))*17,width:408});
    game.uploads=[{id,width:408,compressed:deflateSync(raw).toString("base64")}];
    await frame();delete game.uploads;await delay(55);
  }
 }
 let deployment;
 do{
  await delay(150);deployment=await frame();
  assert(deployment.leases.every(l=>!l.order));
  assert(!deployment.deploy.timedOut&&Date.now()<until,"adaptive pause failed");
 }while(deployment.deploy.waitMs||deployment.briefMs);
 console.log("Adaptive deployment",deployment.deploy);
 assert(deployment.deploy.ready); if(process.argv.includes("--terrain-pack"))assert.equal(deployment.deploy.buffered,slots);
 game.phase="assault";game.paused=false;game.immediate=false;
 const changed=Buffer.alloc(408*408*4,155);
 changed[12]=123;
 game.retain=[502,503];
 for(const p of game.pawns){p.view.x=9;p.view.pictures=[p.view.pictures[0],game.ahead[0]]}
 game.retain.push(504);
 game.ahead=[{id:504,x:0,z:17,width:408}];
 game.uploads=[{id:502,width:408,compressed:deflateSync(changed).toString("base64")}];
 game.uploads.push({id:504,width:408,preload:true,compressed:deflateSync(Buffer.alloc(408*408*4,87)).toString("base64")});
 for(const p of game.pawns)p.view.pictures[0].id=502;
 await frame();delete game.uploads;
 const moved=new Set(),attacked=new Set();
 while(attacked.size<slots){
  assert(Date.now()<until,"orders timeout");
  for(const l of (await frame()).leases){
   const o=l.order;if(!o)continue;
   const p=game.pawns[l.pawn-1];
   p.ack=o.number;
   if(o.action==="move"){
    moved.add(p.id);p.view.contacts=[{id:777,side:"ally",x:9,z:8},{id:888,side:"enemy",kind:"Colonist",x:10,z:8}];
   }else{
    assert.equal(o.action,"attack");assert.equal(o.target,888);
    attacked.add(p.id);p.result="Firing at colonist";
   }
  }
  await delay(90)
 }
 assert.equal(moved.size,slots);
 for(const p of game.pawns){p.view.x=8;p.view.z=9;p.view.pictures.push(game.ahead[0])}
 delete game.ahead;
 await frame();await delay(350);
 if(!timed)child.stdin.write("\n");
 const leaving=new Set();
 while(leaving.size<slots){
  assert(Date.now()<until,"withdraw timeout");
  for(const l of (await frame()).leases){
   if(!l.order)continue;
   assert.equal(l.order.action,"withdraw");
   const p=game.pawns[l.pawn-1];
   p.ack=l.order.number;p.result="Withdrawing";leaving.add(p.id);
  }
  await delay(100);
 }
 for(let i=0;i<60;i++){
  assert((await frame()).leases.every(l=>!l.order),"exit job interrupted");
  await delay(100);
 }
 Object.assign(game,{phase:"idle",raid:"",pawns:[],retain:[]});await frame();
 assert.equal(await exited,0);
 assert.equal((await host({})).roster.length,0);
 assert(output.includes("acknowledged "+3*slots+" |"));
 assert(Number(output.match(/\((\d+) packets\)/g).at(-1).slice(1).split(" ")[0])>=slots);
 if(codec){assert(packedFrames>60);console.log("Independent snapshots",packedFrames)}
 console.log("PASS",n,"viewers",slots,"assignments, paused staging, movement, enemy selection, withdrawal and cleanup");
})().catch(e=>{console.error(e);child?.kill();process.exitCode=1}).finally(()=>codec?.stdin.end());

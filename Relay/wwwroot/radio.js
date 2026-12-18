const el = id => document.getElementById(id);
const viewer = new URLSearchParams(location.search).has("viewer");
const show = (id, visible) => el(id).hidden = !visible;
const label = (id, value) => el(id).textContent = value;
let key, state, inFlight, initialized = false, selected = "";
let hostsDirty = false;
show(viewer ? "viewer" : "host", false);
show("soundControls",viewer);
show("role",viewer);
document.title = (viewer ? "Raider" : "Host") + " · Viewers Attack!";

function poster() {
    const ctx = el("sky").getContext("2d");
    for (let i=1; i<100; i++) {
        ctx.fillStyle = i%2 ? "#bbcfba" : "#71938b";
        ctx.fillRect((i*293)%530, (i*i*313)%176, i%3 ? 1 : 2, 1.5);
    }
    ctx.translate(398,67);
    ctx.rotate(.14);
    const light = ctx.createLinearGradient(0,14,0,100);
    light.addColorStop(0,"#baffb499"); light.addColorStop(1,"#74ffaa00");
    ctx.fillStyle=light;
    ctx.beginPath();ctx.moveTo(-28,8);ctx.lineTo(29,8);ctx.lineTo(83,109);ctx.lineTo(-70,109);ctx.fill();
    function oval(x,y,w,h,color) {
        ctx.fillStyle=color;ctx.beginPath();ctx.ellipse(x,y,w,h,0,0,Math.PI*2);ctx.fill();
    }
    oval(0,4,76,19,"#051a20");oval(0,0,81,16,"#f07848");oval(0,-4,77,14,"#ffdb88");
    oval(0,-13,43,24,"#327f79");oval(-4,-16,39,21,"#74c6b0");
    oval(-17,-24,13,5,"#cdf1cc");
    for(let x=-60;x<=60;x+=20) oval(x,12-x*x*.0019,5,3,"#fff1ac");
}
poster();

function diagnostics(data){
    const d=data.diagnostics;
    if(!d)return;
    const rate=n=>n>=1e6?(n/1e6).toFixed(2)+" MB/s":n>=1000?(n/1000).toFixed(1)+" kB/s":Math.round(n)+" B/s";
    label("fresh",data.demo?"Simulation":d.frameAgeMs==null?"No game feed":
        (data.stalled?"Stalled · ":"Last update · ")+d.frameAgeMs+" ms ago");
    label("audience",d.connected+" connected · "+d.queued+" queued · "+d.controlling+
        " assigned · "+d.reconnecting+" reconnecting");
    label("ticks",data.paused?"Paused":d.game?.ticksPerSecond==null?"—":d.game.ticksPerSecond+" ticks/s");
    label("prep",d.game?d.game.prepareMs.toFixed(2)+" ms":"—");
    label("backlog",d.game?.graphicsWaiting??"—");
    label("mediaFlights",d.game?.mediaInFlight==null?"—":d.game.mediaInFlight+" · "+d.game.mediaFailures+" failed");
    label("upload",rate(d.rates.upload));
    label("download",rate(d.rates.download));
    label("graphics",rate(d.rates.art));
    label("updates",d.rates.frames.toFixed(1)+"/s");
    label("latency",d.ackCount?d.ackP95+" ms":"—");
    label("samples",d.ackCount?d.ackCount+" acknowledged in the last minute":"No recent acknowledgements");
    label("outstanding",d.pending);
    const c=d.cache;
    const mb=n=>(n/1e6).toFixed(2)+" MB";
    label("imageCache",c?d.cacheImages+" · "+mb(d.cacheBytes):"—");
    label("compression",c?.CompressionHits!=null?c.CompressionHits+" reused · "+c.CompressionMisses+" encoded · "+mb(c.PredictorSaved)+" saved by filter":"—");
    label("cacheRequests",c?c.Hits+" hits · "+c.Misses+" misses":"—");
    label("preloads",c?c.Used+" / "+c.Preloads+" · "+mb(c.PreloadBytes):"—");
    label("patches",c?c.Deltas+" · "+mb(c.Saved)+" saved · "+c.Fallbacks+" retries":"—");
    label("reused",c?c.ReusedCells:"—");
    const changes=d.game?.changes;
    label("dirtyMap",changes?changes.sectionsInvalidated+" · "+changes.sectionsUnchanged+" identical":"—");
    label("dirtyPawn",changes?changes.facingsInvalidated+" · "+changes.spritesUnchanged+" identical":"—");
}
const meters=new Map();
function refreshLatency(roster){
    for(const {id,pingMs:ms,away,delayed} of roster){
        const meter=meters.get(id);
        if(!meter)continue;
        const level=away?"offline":delayed?"late":ms==null?"unknown":ms>=300?"high":ms>=150?"fair":"good";
        const text=away?"Offline":delayed?"No reply":ms==null?"— ms":ms+" ms";
        if(meter.dataset.level!==level)meter.dataset.level=level;
        if(meter.textContent!==text)meter.textContent=text;
        meter.title=away?"Offline for over 4.5 seconds":delayed?"No viewer update for over 1.5 seconds":
            ms==null?"Waiting for a latency sample":"Smoothed browser to relay round trip";
    }
}
function hostView(data) {
    diagnostics(data);
    if(data.settingsError)label("saveStatus",data.settingsError);
    if (!initialized || !hostsDirty) {
        for (const field of ["limit","share","seconds","idleSeconds"]) el(field).value=data.settings[field];
        el("one").checked=data.settings.allowOne;
        label("percent",data.settings.share+"%");
        initialized=true;
    }
    el("settings").disabled=data.phase!=="idle";
    show("demo",!data.demo && !data.live);
    show("advance",data.demo && data.phase==="staging");
    for(const id of ["lootDemo","kidnapDemo"])show(id,data.demo&&data.phase==="assault"&&data.objective==="Assault");
    show("stop",data.phase!=="idle");
    label("stop",data.demo?"End simulation":"Return all to AI");
    const planning=data.phase==="staging"&&data.roster.some(p=>p.pawn);
    label("phase",!data.live&&!data.demo?"RimWorld disconnected":data.phase==="idle"?"Awaiting a suitable raid":
        data.deploy?.waitMs?deploymentStatus(data):
        data.podsIncoming&&data.briefMs?"Planning · "+Math.ceil(data.briefMs/1000)+"s":
        data.podsIncoming&&!data.remaining?"Waiting for pods to open":
        planning&&data.immediate?"Planning · "+Math.ceil(data.briefMs/1000)+"s":planning?"Planning · Raiders assigned":
        data.phase==="assault"?(data.objective||"Assault")+" underway":!data.slots?"No viewer slots":
        data.remaining>0?"Ready check · "+Math.ceil(data.remaining/1000)+"s":"Ready check closed");
    label("count",data.phase==="idle"?data.roster.filter(p=>p.queued).length+" queued":data.count+" raiders · "+data.slots+" slots");
    label("instructions",data.stalled?"Waiting for RimWorld. Switch back to the game or enable Run in background in Options → General.":
        data.podsIncoming&&data.slots?(data.remaining?"Viewers can confirm during descent. Assignments wait for the pods to open.":
            data.paused?"Ready check closed. Unpause RimWorld to let the pods land.":"Waiting for pods to open before assigning raiders."):
        planning?(data.demo?"Viewers can inspect their raiders. Select Begin assault to unlock orders.":
            "Viewers can inspect their raiders. Orders unlock when RimWorld starts the assault."):
        data.phase==="staging"&&!data.slots?"No ready check for this raid. Increase viewer share or allow one in small raids before the next raid.":
        data.live&&data.phase==="idle"?"Viewers must queue before an immediate raid to trigger the pause.":
        data.live?"Connected to RimWorld. Waiting for the game to advance the raid.":
        data.demo?(data.phase==="staging"?"Confirm in each viewer tab. Wait for the draw to preview the map, or begin the assault early.":
            data.objective==="Assault"?"Choose a mission to unlock its orders for all raiders.":"End the simulation and start another raid to try the other mission."):
        "Load a colony with Viewers Attack! enabled. It connects automatically. Wait for RIMWORLD CONNECTED before starting a new raid.");
    show("hostReport",!!data.lastReport);
    if(data.lastReport)label("reportText",data.lastReport.reason+"\n"+
        data.lastReport.outcomes.map(o=>o.viewer+" — "+o.pawn+" · "+o.result+" · "+o.health+" · Orders "+o.orders+(o.extraction?" · "+o.extraction:"")).join("\n"));
    // A ping change must not replace a moderation button under the host's pointer.
    const roster=el("roster"), version=JSON.stringify([data.raid,
        data.roster.map(({pingMs,delayed,away,...row})=>row),data.blocked]);
    if(roster.dataset.version===version)return refreshLatency(data.roster);
    meters.clear();
    roster.dataset.version=version;
    roster.replaceChildren();
    function action(text,command,participant){
        const button=document.createElement("button");
        button.textContent=text;
        button.onclick=()=>send(command,{participant,raid:data.raid});
        return button;
    }
    for(const player of data.roster){
        const row=document.createElement("div");
        row.className="row";
        const info=document.createElement("span");
        info.textContent=(player.pawn || player.decision || (player.queued?"queued":"finished"))+
            (player.idleWarning?" · Idle":"");
        if(player.blocked)continue;
        const meter=document.createElement("output");
        meter.className="ping";
        meter.setAttribute("aria-label",player.name+" connection");
        meter.setAttribute("aria-live","off");
        meters.set(player.id,meter);
        row.append(player.name+(player.verified?" · Twitch":" · Test"),info,meter);
        if(player.pawn)row.append(action("Return to AI","release",player.id));
        row.append(action("Block","block",player.id));
        roster.append(row);
    }
    refreshLatency(data.roster);
    for(const {name,id} of data.blocked){
        const row=document.createElement("div");
        row.className="row";
        row.append(name+" · blocked",action("Unblock","unblock",id));
        roster.append(row);
    }
}

// Interpolate only between confirmed positions. Never predict movement into fog.
let scene, animation;
const terrain=document.createElement("canvas");
// The scan is a square centred on the pawn. Zoom crops it locally, never extending sight.
let zoom=0, illustrated=true, renderedWidth;
function setMapMode(value){
    illustrated=value;
    closeMenu();
    el("colony").setAttribute("aria-pressed",String(value));
    el("tactical").setAttribute("aria-pressed",String(!value));
    show("keyMap",!value);show("keyColony",value);
    if(scene)mapView(practiceState??state);
}
el("nativeArt").onchange=()=>{if(scene)mapView(practiceState??state)};
el("colony").onclick=()=>setMapMode(true);
el("tactical").onclick=()=>setMapMode(false);
function changeZoom(delta){
    if(!scene)return;
    closeMenu();
    zoom+=delta;
    mapView(practiceState??state);
}
el("zoomOut").onclick=()=>changeZoom(-1);
el("zoomIn").onclick=()=>changeZoom(1);
// Keep a short timeline in the mod's monotonic clock. Repeated polls of the same
// scan neither restart a step nor shorten it to the browser's polling interval.
function track(previous, target, ms) {
    const point={x:target.draw?.x??target.x,z:target.draw?.z??target.z,ms};
    const last=previous?.samples.at(-1);
    if(!last||ms-last.ms>500||ms<last.ms||Math.hypot(point.x-last.x,point.z-last.z)>4)
        return {samples:[point],position:point,moving:false};
    if(ms>last.ms)previous.samples.push(point);
    return previous;
}
function interpolate(t,time){
    const samples=t.samples;
    while(samples.length>1&&samples[1].ms<=time)samples.shift();
    const [a,b]=samples;
    t.moving=!!b&&(a.x!==b.x||a.z!==b.z);
    if(!t.moving){t.position=a;return}
    const fraction=Math.max(0,(time-a.ms)/(b.ms-a.ms));
    t.position={x:a.x+(b.x-a.x)*fraction,z:a.z+(b.z-a.z)*fraction};
}
// A late packet must not consume an entire step in one paint. Slow down as
// the buffer empties, then catch up gently without drawing past the latest sample.
function playback(now) {
    const clock=scene.clock;
    const elapsed=Math.max(0,now-clock.last);
    clock.last=Math.max(now,clock.last);
    if(scene.freeze||elapsed>500)return clock.time=scene.ms;
    const ideal=now-scene.offset-scene.delay;
    const remaining=scene.ms-clock.time;
    const rate=Math.min(1.22,Math.max(.8,1+(ideal-clock.time-elapsed)/550));
    clock.time+=Math.min(Math.max(0,remaining),Math.min(elapsed,45)*Math.min(rate,Math.max(.48,remaining/70)));
    return clock.time;
}
// A private visual history per assignment. Orders and effects use the unmodified scan.
function rememberTerrain(view,width,memory){
    const cells=view.cells.split(""),landscape=(view.landscape??view.cells).split("");
    const r=(width-1)/2;
    for(let i=0;i<cells.length;i++){
        const key=(view.z+r-Math.floor(i/width))*65536+view.x+i%width-r;
        if(cells[i]!=="?")memory.set(key,cells[i]+landscape[i]);
        else if(memory.has(key))[cells[i],landscape[i]]=memory.get(key);
    }
    return {x:view.x,z:view.z,cells:cells.join(""),landscape:landscape.join(""),sight:view.cells};
}
function mapView(data) {
    const {id,view}=data.pawn;
    const old=scene?.raid===data.raid && scene.id===id ? scene : null;
    const now=performance.now();
    const ms=data.sampleMs||now;
    const reset=!old||data.stalled||data.paused||old.freeze||ms-old.ms>500||ms<old.ms;
    const offset=reset?now-ms:Math.min(old.offset,now-ms);
    const delay=data.live?145:165;
    const clock=reset?{time:ms-delay,last:now}:old.clock;
    const contacts=new Map();
    for(const p of view.contacts)contacts.set(p.id,track(reset?null:old.contacts.get(p.id),p,ms));
    const width=Math.sqrt(view.cells.length);
    const radius=(width-1)/2;
    const levels=[radius,...[20,14,9,6,4].filter(r=>r<radius)];
    zoom=old?Math.max(0,Math.min(zoom,levels.length-1)):illustrated?Math.max(0,levels.indexOf(9)):0;
    const span=levels[zoom]*2+1;
    el("zoomOut").disabled=zoom===0;
    el("zoomIn").disabled=zoom===levels.length-1;
    label("range",levels[zoom]+" / "+radius+" cells");
    show("artPanel",illustrated&&data.live);
    const enabled=illustrated&&data.live&&el("nativeArt").checked;
    GameArt.setViewport(levels[zoom]);
    const art=GameArt.update(data,key,enabled);
    label("artStatus",!enabled?"Illustrated":view.pictures==null?"Dim terrain · No game feed":
        art.sections||art.pawns?`${art.sections} sections · ${art.pawns} pawns`:"Dim terrain · Waiting for graphics");
    const memory=old?.memory??new Map();
    const changed=!old||old.view.cells!==view.cells||old.view.landscape!==view.landscape||old.view.x!==view.x||old.view.z!==view.z;
    const backdrop=changed?rememberTerrain(view,width,memory):old.backdrop;
    const field=data.localField;
    const baseChanged=field?old?.field!==field||old.illustrated!==illustrated:
        changed||old.artVersion!==art.version||old.span!==span||old.illustrated!==illustrated;
    if(field){
        // Paint the small practice map once, then scroll the cached canvas.
        if(baseChanged){
            if(illustrated&&practiceArt){paintPractice(terrain,field);renderedWidth=width}
            else if(illustrated)renderedWidth=Colony.paint(terrain,field,width,width);
            else {drawTerrain(field,width,width);renderedWidth=width}
        }
    }else if(illustrated){
        if(baseChanged)renderedWidth=Colony.paint(terrain,backdrop,width,span);
    }else if(baseChanged){
        drawTerrain(backdrop,width,span);
        renderedWidth=width;
    }
    const self={id,name:data.pawn.name,side:"you",facing:view.facing,look:view.look,equipped:view.equipped,vitals:view.vitals};
    const portrait=field&&practiceArt?practiceArt.sprites[2]:GameArt.portrait();
    if(!old||old.portrait!==portrait||JSON.stringify(old.self.look)!==JSON.stringify(self.look))
        Colony.portrait(el("portrait"),self,portrait);
    scene={raid:data.raid,field,id,view,memory,backdrop,width,span,self,illustrated,artVersion:art.version,portrait,contacts,
        camera:track(reset?null:old.camera,view,ms),ms,offset,delay,clock,
        sources:data.stalled?new Map():Combat.sources(view),stalled:data.stalled,freeze:data.stalled||data.paused};
    MapOverlays.update(scene);
    Battle.update(scene);
    if(old?.view.canTargetGround!==view.canTargetGround)selectOrder(selected);
    cancelAnimationFrame(animation);
    drawMap(now);
}

function drawTerrain(view,width,span) {
    const unit=Math.min(30,Math.ceil(630/span));
    if(terrain.width!==unit*width)terrain.width=terrain.height=unit*width;
    const ctx=terrain.getContext("2d");
    ctx.setTransform(unit/30,0,0,unit/30,0,0);
    const tiles={"?":"#08181a",".":"#22483f","#":"#829c87","E":"#576a36","D":"#a3875d","T":"#1a3a34"};
    for(let i=0;i<view.cells.length;i++){
        const cell=view.cells[i], x=i%width*30, y=Math.floor(i/width)*30;
        ctx.fillStyle=tiles[cell];
        ctx.fillRect(x,y,30,30);
        ctx.fillStyle="#091d2060";ctx.fillRect(x,y,1,30);ctx.fillRect(x,y,30,1);
        if (cell==="#"){
            ctx.fillStyle="#40564b";
            for(let j=4;j<27;j+=6)ctx.fillRect(x+j,y+3,2,24);
        }
        if(cell==="T"){
            ctx.fillStyle="#417e57";ctx.beginPath();ctx.arc(x+15,y+15,10,0,Math.PI*2);ctx.fill();
        }
        if(view.sight[i]==="?"&&cell!=="?"){ctx.fillStyle="#07121999";ctx.fillRect(x,y,30,30)}
        if(cell==="?"){ctx.fillStyle="#1b3635";ctx.fillRect(x+14,y+14,2,2)}
    }
}

const directions=["North","East","South","West"];
function drawFacing(ctx,x,y,facing) {
    if(!directions[facing])return;
    ctx.save();
    ctx.translate(x,y);
    ctx.rotate(facing*Math.PI/2);
    ctx.fillStyle="#08181a";
    ctx.beginPath();
    ctx.moveTo(0,-7);
    ctx.lineTo(5.5,4.5);
    ctx.lineTo(0,2);
    ctx.lineTo(-5.5,4.5);
    ctx.closePath();
    ctx.fill();
    ctx.restore();
}

function drawMap(now) {
    const {view,contacts,camera}=scene;
    const time=scene.field?now:playback(now);
    let moving=false;
    if(scene.field){
        scene.ms=now;
        camera.position=practice.position;
        camera.moving=practice.moving;
        scene.self.facing=practice.position.facing;
    }else for(const t of [camera,...contacts.values()]){
        interpolate(t,time);
        if(t.moving||t.samples.length>2)moving=true;
    }
    const cues=scene.stalled?new Map():Combat.cues(scene,time);
    const ctx=el("map").getContext("2d");
    ctx.setTransform(2,0,0,2,0,0);
    ctx.fillStyle="#08181a";ctx.fillRect(0,0,630,630);
    const tile=630/scene.span, size=renderedWidth*tile;
    const origin=scene.field??view;
    ctx.drawImage(terrain,315-size/2+(origin.x-camera.position.x)*tile,
        315-size/2+(camera.position.z-origin.z)*tile,size,size);
    MapOverlays.draw(ctx,scene,tile);
    if(scene.field)practice.drawRoute(ctx,tile);
    Abilities.draw(ctx,tile);
    const effects=Battle.draw(ctx,scene,time,tile);
    if(selected==="attack"||hoverId!=null||menuTarget?.objects?.length){
        ctx.save();
        for(const obj of view.objects??[]){
            const focus=obj.id===hoverId||menuTarget?.objects?.some(o=>o.id===obj.id);
            if(!focus&&selected!=="attack")continue;
            const x=315+(view.x-camera.position.x+obj.cell%scene.width-scene.width/2)*tile;
            const y=315+(camera.position.z-view.z+Math.floor(obj.cell/scene.width)-scene.width/2)*tile;
            ctx.strokeStyle=focus?"#fff4a4":"#ffc24bc9";ctx.lineWidth=focus?2.5:1.2;
            ctx.strokeRect(x+1,y+1,tile-2,tile-2);
            if(obj.maxHp>0&&obj.hp<obj.maxHp){
                ctx.fillStyle="#241313";ctx.fillRect(x+1,y+tile-6,tile-2,5);
                ctx.fillStyle="#ffd677";ctx.fillRect(x+2,y+tile-5,(tile-4)*obj.hp/obj.maxHp,3);
            }
        }
        ctx.restore();
    }
    const source=!view.shots && view.underFire && contacts.get(view.sourceId)?.position;
    if(source){
        ctx.save();
        ctx.strokeStyle="#ff9b79";ctx.lineWidth=2;ctx.setLineDash([4,6]);
        ctx.beginPath();ctx.moveTo(315+(source.x-camera.position.x)*tile,315+(camera.position.z-source.z)*tile);
        ctx.lineTo(315,315);ctx.stroke();ctx.restore();
    }
    for(const p of [...view.contacts,scene.self]){
        const track=p.side==="you"?camera:contacts.get(p.id);
        const pos=track.position;
        ctx.save();
        ctx.translate(315+(pos.x-camera.position.x)*tile,315+(camera.position.z-pos.z)*tile);
        Battle.shield(ctx,p,tile,illustrated);
        if(illustrated){
            track.badge=Colony.draw(ctx,scene.field?{...p,practiceArt}:p,tile,now,track.moving,view.underFire||view.rangedHit,
                scene.sources.has(p.id)||p.id===view.sourceId,p.id===hoverId,cues.get(p.id),view.underFire);
            Battle.injury(ctx,p,tile,true);
            ctx.restore();
            continue;
        }
        const scale=Math.min(1,Math.max(.55,tile/23));
        ctx.save();ctx.scale(scale,scale);
        ctx.fillStyle=({ally:"#8af5ce",enemy:"#ff7966",you:"#ffce68"})[p.side]||"#a9b3ac";
        ctx.beginPath();
        if(isAnimal(p))ctx.rect(-9,-9,18,18);
        else if(p.side==="enemy"){ctx.moveTo(0,-13);ctx.lineTo(13,0);ctx.lineTo(0,13);ctx.lineTo(-13,0)}
        else ctx.arc(0,0,9.5,0,Math.PI*2);
        ctx.fill();
        drawFacing(ctx,0,0,p.facing);
        if(p.id!=null && p.id===view.sourceId){
            ctx.beginPath();ctx.strokeStyle="#fff1c5";ctx.lineWidth=2;ctx.arc(0,0,16,0,Math.PI*2);ctx.stroke();
        }
        if(p.side==="you"){
            ctx.beginPath();ctx.strokeStyle="#ffc25b";ctx.lineWidth=2;ctx.arc(0,0,13,0,Math.PI*2);ctx.stroke();
            if(view.underFire||view.rangedHit){
                ctx.beginPath();ctx.strokeStyle="#ff795f";ctx.lineWidth=3;ctx.arc(0,0,19,0,Math.PI*2);ctx.stroke();
            }
        }
        ctx.restore();
        Battle.injury(ctx,p,tile,false);
        ctx.restore();
    }
    // Badges follow current sight only. Never bake pickups into terrain memory.
    ctx.save();
    const d=Math.max(4,Math.min(10,tile*.32));
    ctx.font="bold "+(d*1.7)+"px sans-serif";ctx.textAlign="center";ctx.textBaseline="middle";
    for(const p of view.pickups??[]){
        const x=315+(view.x-camera.position.x+p.cell%scene.width-scene.width/2+.78)*tile;
        const y=315+(camera.position.z-view.z+Math.floor(p.cell/scene.width)-scene.width/2+.77)*tile;
        ctx.fillStyle="#0d191f";ctx.beginPath();ctx.arc(x,y,d,0,Math.PI*2);ctx.fill();
        ctx.fillStyle=p.action==="steal"?"#ffce60":p.action==="rescue"?"#71ffbb":"#ff9280";
        ctx.fillText(p.action==="steal"?"◆":p.action==="rescue"?"+":"K",x,y+.5);
    }
    ctx.restore();
    const flying=!scene.stalled&&Combat.draw(ctx,scene,time,tile);
    Abilities.progress(ctx,tile);
    if(!scene.field&&!scene.freeze&&(moving||flying||effects))animation=requestAnimationFrame(drawMap);
}

const sides={ally:"Ally",enemy:"Hostile",down:"Downed",neutral:"Neutral"};
const isAnimal=p=>p.kind==="Animal"||p.kind==="Colony animal";
const describeContact=p=>[p.kind,p.species,p.equipped,Battle.condition(p.vitals,true)].filter(Boolean).join(" · ");
const durability=o=>o.maxHp>0?o.hp+" / "+o.maxHp+" HP":"";
const describeObject=(o,view)=>[view.turrets?.find(t=>t.id===o.id)?.state,durability(o),
    [o.ranged&&"Ranged",o.melee&&"Melee",o.ignite&&"Set fire"].filter(Boolean).join(" / ")].filter(Boolean).join(" · ");
let hoverId;
function inspectContacts(){
    if(!scene)return;
    const {view}=scene;
    const id=menuTarget?.contact?.id??menuTarget?.turret?.id??menuTarget?.objects?.[0]?.id??hoverId??view.sourceId;
    const obj=id!=null&&view.objects?.find(o=>o.id===id);
    if(obj){
        show("intel",true);
        el("intel").dataset.side="object";
        label("contactName",obj.name);
        label("contactInfo",describeObject(obj,view));
        return;
    }
    const turret=view.turrets?.find(t=>t.id===id);
    if(turret){
        show("intel",true);
        el("intel").dataset.side="turret";
        label("contactName",turret.name);
        label("contactInfo","Turret · "+turret.state);
        return;
    }
    let contact=view.contacts.find(p=>p.id===id);
    if(!contact){
        let nearest=Infinity;
        for(const p of view.contacts){
            const dist=(view.x-p.x)**2+(view.z-p.z)**2;
            if(p.side==="enemy"&&dist<nearest){nearest=dist;contact=p}
        }
    }
    show("intel",!!contact);
    if(!contact)return;
    el("intel").dataset.side=contact.side;
    label("contactName",contact.name+" · "+sides[contact.side]);
    label("contactInfo",describeContact(contact));
}

const directives={
    Looting:"◆ Steal loot and escape",
    Kidnapping:"K · Carry off a downed colonist"
};
let lastMission="",dispatchTimer;
function updateMission(data){
    const active=data.pawn?.view&&data.phase==="assault";
    const objective=data.objective||"Assault";
    const key=active?[data.raid,data.pawn.id,objective].join("/"): "";
    if(key===lastMission)return;
    lastMission=key;
    clearTimeout(dispatchTimer);
    show("dispatch",false);
    show("mission",!!active);
    if(!active)return;
    label("mission","Mission · "+objective);
    closeMenu();
    selectOrder(selected);
    if(directives[objective]){
        label("directive",directives[objective]);
        show("dispatch",true);
        dispatchTimer=setTimeout(()=>show("dispatch",false),4500);
    }
}
let previewToken="";
let practice=null,practiceTimer,practiceState;
function canPractice(data){
    return viewer&&data?.queued&&!data.expired&&!data.blocked&&!data.open&&!data.pawn&&!data.preview&&!data.raid;
}
function drawPractice(now=performance.now()){
    cancelAnimationFrame(practiceTimer);
    if(!practice)return;
    if(practice.advance(now)){
        practiceState=practice.frame(now);
        viewerView({...practiceState,key,name:state.name});
        label("mode","PRACTICE");
    }else if(practice.active||now-scene.ms>=50)drawMap(now);
    if(practice.active||scene.view.effects.length)practiceTimer=requestAnimationFrame(drawPractice);
}
function endPractice(){
    cancelAnimationFrame(practiceTimer);
    practice=practiceState=null;
    closeMenu();
    selectOrder("");
    show("practiceBar",false);
    show("release",true);
}
function startPractice(){
    if(!canPractice(state))return;
    endPractice();
    scene=null;
    practice=practiceField();
    if(Lobby.hasPracticeArt())loadPracticeArt(key);
    show("practiceBar",true);
    show("release",false);
    show("viewerHelp",false);
    drawPractice();
}
function leavePractice(){
    endPractice();
    acceptState(state,"poll");
}
el("practice").onclick=startPractice;
el("endPractice").onclick=leavePractice;
el("retryPractice").onclick=startPractice;
function viewerView(data){
    updateMission(data);
    show("idleWarning",!!data.pawn?.view && data.idleMs!=null && data.idleMs<=15000);
    if(!el("idleWarning").hidden)label("idleText","AI takes over in "+Math.ceil(data.idleMs/1000)+"s");
    ViewerAudio.update(data);
    const preview=data.podsIncoming&&data.preview;
    const seat=preview||data.pawn;
    const token=seat?data.raid+"/"+seat.id:"";
    if(previewToken&&previewToken!==token)GameArt.clear();
    previewToken=preview?token:data.pawn&&!data.pawn.view?previewToken:"";
    if(!data.pawn?.view){if(scene)GameArt.clear();cancelAnimationFrame(animation);scene=null;selectOrder("")}
    if(!scene || data.pawn?.view?.airborne || data.stalled || data.paused || data.pending || scene.raid!==data.raid || scene.id!==data.pawn.id)closeMenu();
    if(data.expired){saveSession(null);key=null;Lobby.signin();show("poster",true);show("waiting",false);show("playing",false);return}
    if(key!==data.key)saveSession(data.key);
    key=data.key;
    show("signin",false);
    const playing=!!data.pawn?.view;
    show("signup",false);show("waiting",!playing);show("playing",playing);show("poster",!playing);
    label("identity",data.name);
    if(playing){
        const {view,name,status,result}=data.pawn;
        const planning=data.phase==="staging";
        show("briefing",planning);
        if(planning)label("briefing",data.deploy?.waitMs?deploymentStatus(data):data.immediate?
            "Immediate raid · Inspect your raider · "+Math.ceil(data.briefMs/1000)+"s of planning":
            "Planning · AI controls your raider until your group attacks.");
        show("mapHint",!planning||!!view.abilities?.length);
        label("release",planning?"Give up slot":"Return to AI");
        label("pawn",name+" · "+status);
        label("equipment",view.carrying?"Carrying · "+view.carrying:view.equipped?"Equipped · "+view.equipped+(view.canTargetGround?" · Ground fire":""):"");
        const names=[...Combat.sources(view).values()].map(s=>s.name).filter(Boolean);
        const from=names.length?" · "+names.slice(0,2).join(", ")+(names.length>2?" +"+(names.length-2):""):
            view.underFire&&view.shots?" · Source unseen":"";
        const warning=data.stalled?"":view.rangedHit?"RANGED HIT"+from:view.underFire?"UNDER FIRE"+from:"";
        el("playing").classList.toggle("alert",!!warning);
        if(el("incoming").textContent!==warning)label("incoming",warning);
        const heading=directions[view.facing];
        label("location",view.x+" / "+view.z+(heading?" · "+heading:""));
        const movement=view.movement;
        show("movement",!!movement);
        if(movement){
            const parts=["Move stat "+movement.stat.toFixed(2)+" c/s"];
            if(movement.pace)parts.push(movement.pace);
            if(movement.routeSpeed!=null)parts.push("Route "+movement.routeSpeed.toFixed(2)+" c/s at 1×");
            if(movement.ticksPerSecond!=null)parts.push(movement.ticksPerSecond+" ticks/s");
            label("movement",parts.join(" · "));
        }
        mapView(data);
        Abilities.update(data,view.airborne||planning||data.stalled||data.paused||data.pending);
        if(planning&&view.abilities?.length&&!el("mapHint").dataset.planning){
            label("mapHint","Tap an ability to inspect it before the assault.");
            el("mapHint").dataset.planning="yes";
        }else if(!planning)delete el("mapHint").dataset.planning;
        if(menuTarget && !validTarget(menuTarget,view))closeMenu();
        if(menuTarget?.contact)label("menuDetails",describeContact(view.contacts.find(p=>p.id===menuTarget.contact.id)));
        else if(menuTarget?.objects?.length&&!menuTarget.self){
            const obj=view.objects.find(o=>o.id===menuTarget.objects[0].id);
            label("menuTitle",obj.name);
            label("menuDetails",describeObject(obj,view));
        }
        else if(menuTarget?.turret)label("menuDetails",view.turrets.find(t=>t.id===menuTarget.turret.id).state);
        inspectContacts();
        label("feedback",data.stalled?"Waiting for RimWorld. Orders suspended.":
            planning?(data.paused?"Game paused. ":"")+"Zoom or tap a pawn to inspect. Orders are locked.":
            data.paused?"Game paused":view.airborne?"In flight · Orders resume on landing":data.pending?"Sending order…":view.casting?"Casting "+view.casting.name+" · "+(view.casting.left/60).toFixed(1)+"s remaining at 1×":result);
        for(const id of ["move","attack","hold","withdraw"])el(id).disabled=view.airborne||planning||data.stalled||data.paused||data.pending;
        return;
    }
    // Use the same assignment cache without creating a scene or enabling orders.
    let progress="";
    if(preview?.view&&illustrated&&data.live&&el("nativeArt").checked){
        GameArt.update({...data,pawn:preview},key,true);
        const coverage=GameArt.coverage();
        if(coverage?.visible)progress=" · Terrain "+Math.floor(100*(coverage.visible-coverage.blank)/coverage.visible)+"%";
    }
    const summary=data.summary;
    show("summary",!!summary);
    if(summary)label("summary",[summary.pawn,summary.outcome,"Last health "+summary.lastStatus,
        summary.assault?summary.orders+" order"+(summary.orders===1?"":"s")+" processed":"Planning only",
        summary.ending!==data.message?summary.ending:null].filter(Boolean).join(" · "));
    const checking=data.queued&&data.open&&!data.decision;
    show("check",checking);
    show("practice",!!canPractice(data));
    show("again",!data.blocked && !data.queued && !data.pawn);
    label("leave",data.queued?"Leave queue":"Leave lobby");
    label("message",data.pawn?"Assigned to "+data.pawn.name+" · Loading tactical map…":
        data.queued&&!data.live&&!data.raid?"Queued · Waiting for the host to connect RimWorld.":
        data.stalled&&data.decision==="ready"?"Ready confirmed. Waiting for RimWorld to resume.":
        preview&&data.deploy?.waitMs?preview.name+" reserved · "+deploymentStatus(data)+progress:
        preview&&data.briefMs?"Pod reserved · Planning "+Math.ceil(data.briefMs/1000)+"s"+progress:
        preview?"Drop pod descending · "+preview.name+" reserved"+progress:
        data.podsIncoming&&data.decision==="ready"?"Ready confirmed · Waiting for pods to open":
        data.decision==="ready"&&data.remaining>0?"Confirmed · Draw in "+Math.ceil(data.remaining/1000)+"s":
        data.queued&&!data.decision&&data.phase==="staging"&&!data.open?
            (data.slots?"Ready check closed. Queued for the next raid.":"No viewer slots. Queued for the next raid."):
        checking?"Incoming transmission!":data.message);
    label("countdown",(data.podsIncoming?"Pods incoming · ":"")+(data.immediate?"Immediate raid · Game paused · ":"")+Math.ceil(data.remaining/1000)+" seconds · "+data.slots+" viewer slots");
}

el("disconnectGame").onclick=()=>{
    if(Lobby.linkID() && confirm("Disconnect this game and close the lobby for everyone? All controlled raiders will return to AI."))
        send("disconnect");
};
async function send(action="poll", extra={}){
    if(practice && action!=="poll")return;
    if (inFlight) {
        if (action==="poll") return;
        const raid=state?.raid;
        await inFlight;
        if ((action!=="disconnect" && raid!==state?.raid) || inFlight) return;
    }
    inFlight=exchange(action,extra);
    try {await inFlight} finally {inFlight=null}
}
let pingMs=null;
function deploymentStatus(data){
    const d=data.deploy;
    return "Loading · Forward "+(d.buffered||0)+"/"+d.assigned+" · Terrain "+d.terrain+"% · "+d.loaded+"/"+d.assigned+" maps ready · up to "+Math.ceil(d.waitMs/1000)+"s";
}
function loadedMap(){
    if(state?.phase!=="staging")return;
    const seat=state.preview||state.pawn;
    if(!seat?.view)return;
    if(!illustrated||!el("nativeArt").checked)return seat.id;
    const c=GameArt.coverage();
    return c?.visible&&c.blank*20<=c.visible?seat.id:-1;
}
function requestBody(action,extra){
    return viewer?{key,action,loadedPawn:loadedMap(),knownSample:state?.pawn?.view?state.sampleMs:0,knownPawn:state?.pawn?.id,pingMs:pingMs==null?null:Math.round(pingMs),sound:ViewerAudio.listening(),name:el("name").value,raid:state?.raid,number:(state?.sequence||0)+1,...extra}:
            {action,share:+el("share").value,limit:+el("limit").value,seconds:+el("seconds").value,idleSeconds:+el("idleSeconds").value,allowOne:el("one").checked,...extra};
}
let socket=null, retryAt=0, lastFrame=0, lastBeat=0;
function fallback(ws){
    if(socket!==ws)return;
    socket=null;
    ws.close();
    retryAt=performance.now()+10000;
    label("role","RAIDER TERMINAL · HTTP");
}
// Copy only from the last authorised scan on this socket. Its original bytes
// remain separate from the objects used by rendering and input.
function restoreView(ws,next){
    if(next.viewSeed==null&&next.viewPatch==null)return;
    const token=next.raid+"/"+next.pawn.id;
    let raw;
    if(next.viewSeed!=null)raw=new TextEncoder().encode(next.viewSeed);
    else{
        const prior=ws.scan;
        if(!prior||ws.scanToken!==token)throw Error("Missing scan baseline");
        const encoded=atob(next.viewPatch);
        const src=new Uint8Array(encoded.length);
        for(let i=0;i<src.length;i++)src[i]=encoded.charCodeAt(i);
        const msg=new DataView(src.buffer),size=msg.getUint32(0,true);
        if(size<1||size>1048576)throw Error("Bad scan length");
        raw=new Uint8Array(size);
        let pos=0;
        for(let off=4;off<src.length;){
            const tag=msg.getUint16(off,true),n=tag&32767;
            off+=2;
            if(!n||pos+n>size)throw Error("Bad scan run");
            if(tag&32768){
                const start=msg.getUint32(off,true);
                off+=4;
                if(start+n>prior.length)throw Error("Bad scan reference");
                raw.set(prior.subarray(start,start+n),pos);
            }else{
                if(off+n>src.length)throw Error("Bad scan literal");
                raw.set(src.subarray(off,off+n),pos);
                off+=n;
            }
            pos+=n;
        }
        if(pos!==size)throw Error("Short scan");
    }
    next.pawn.view=JSON.parse(new TextDecoder("utf-8",{fatal:true}).decode(raw));
    ws.scanToken=token;
    ws.scan=raw;
}
// Effect records are sorted by local cell. Apply only to this socket and
// assignment, after the ordinary view patch. Never mutate the previous scene.
function restoreEffects(ws,next,previous){
    if(next.effectData==null)return;
    const token=next.raid+"/"+next.pawn.id;
    const base=next.sameView?previous?.pawn?.view:next.pawn.view;
    if(!base||next.sameView&&(next.raid!==previous.raid||next.pawn.id!==previous.pawn.id))throw Error("Missing effect view");
    const data=atob(next.effectData);
    if(!data.length||data.length>1+65535*8||data.length%8!==1)throw Error("Bad effect block");
    const mode=data.charCodeAt(0);
    if(mode>1||mode===1&&(!ws.effects||ws.effectToken!==token))throw Error("Missing effect baseline");
    const read=i=>data.charCodeAt(i)|(data.charCodeAt(i+1)<<8);
    const old=mode?ws.effects:[];
    const cells=base.cells, effects=[];
    let j=0,last=-1;
    for(let i=1;i<data.length;i+=8){
        const cell=read(i),gas=(read(i+2)|(read(i+4)<<16))>>>0,fire=read(i+6);
        if(cell<=last)throw Error("Unsorted effects");
        last=cell;
        while(j<old.length&&old[j].cell<cell)effects.push(old[j++]);
        if(j<old.length&&old[j].cell===cell)j++;
        if(gas||fire)effects.push({cell,gas,fire});
    }
    while(j<old.length)effects.push(old[j++]);
    for(const e of effects)if(e.cell>=cells.length||cells[e.cell]==="?")throw Error("Hidden effect");
    ws.effects=effects;
    ws.effectToken=token;
    next.pawn.view={...base,effects};
    next.sameView=false;
}
function connect(){
    if(!viewer||!key||socket||performance.now()<retryAt||!window.WebSocket)return;
    const url=new URL(Lobby.api("/ws"),location.href);
    url.protocol=location.protocol==="https:"?"wss:":"ws:";
    const ws=socket=new WebSocket(url,GameArt.packed?["va.pack.v3","va.pack.v2","va.pack.v1"]:"va.pack.v1");
    ws.binaryType="arraybuffer";
    lastFrame=performance.now();
    ws.onclose=()=>fallback(ws);
    ws.onerror=()=>fallback(ws);
    ws.onopen=()=>{if(socket===ws)transmit("poll",{})};
    let graphics=Promise.resolve();
    ws.onmessage=async event=>{
        if(socket!==ws)return;
        try{
            lastFrame=performance.now();
            if(event.data instanceof ArrayBuffer){
                // ACK only after all earlier graphics have finished decoding.
                // Keep state and orders independent of image decompression.
                const seat=(state?.preview||state?.pawn)?.id,raid=state?.raid;
                graphics=graphics.then(()=>{
                    if(socket!==ws||seat!==(state?.preview||state?.pawn)?.id||raid!==state?.raid)
                        return new DataView(event.data).getUint32(0,true);
                    return GameArt.receive(event.data,ws.protocol!=="va.pack.v1",ws.protocol==="va.pack.v3");
                });
                const seq=await graphics;
                // A completed forecast can satisfy currently visible cells between state ticks.
                if(socket===ws&&scene&&state?.pawn?.view&&new DataView(event.data).getUint32(4,true)===0&&event.data.byteLength>=13&&new DataView(event.data).getUint8(8)!==4){
                    const v=scene;
                    if(v.illustrated&&v.artVersion!==GameArt.version){renderedWidth=Colony.paint(terrain,v.backdrop,v.width,v.span);v.artVersion=GameArt.version;}
                }
                if(socket===ws&&seq%4===0&&seq>(ws.acked||0)){
                    ws.acked=seq;
                    ws.send(JSON.stringify({packAck:seq}));
                }
                return;
            }
            const next=JSON.parse(event.data);
            restoreView(ws,next);
            restoreEffects(ws,next,state);
            label("role","RAIDER TERMINAL · WS");
            acceptState(next,"poll",next.echo);
            if(ws.protocol==="va.pack.v3"&&state?.pawn?.view&&illustrated&&el("nativeArt").checked&&
                performance.now()-(ws.lastReceipt||0)>=200){
                ws.lastReceipt=performance.now();
                ws.send(JSON.stringify({receiptOnly:true,raid:state.raid,...GameArt.receipt(state.pawn.id)}));
            }
            if(!key)fallback(ws);
        }catch{fallback(ws)}
    };
}
let receivedStateAt=0;
function transmit(action,extra){
    const echo=lastBeat=Math.round(performance.now());
    const pack=illustrated&&el("nativeArt").checked;
    const coverage=state?.pawn?.view?GameArt.coverage(true):undefined;
    if(coverage&&state.stateAgeMs!=null&&pingMs!=null)
        coverage.ageMs=Math.round(state.stateAgeMs+pingMs/2+performance.now()-receivedStateAt);
    socket.send(JSON.stringify({...requestBody(action,extra),...(pack?GameArt.receipt((state?.preview||state?.pawn)?.id):{}),echo,pack,terrainV4:pack&&GameArt.terrainV4,sectionCache:pack,viewDelta:true,viewPatch:true,effectDelta:true,coverage}));
}
async function exchange(action,extra){
    try{
        if(socket){
            if(performance.now()-lastFrame>3000||socket.bufferedAmount>65536)fallback(socket);
            else if(socket.readyState===WebSocket.OPEN){
                if(action!=="poll"||performance.now()-lastBeat>=900)transmit(action,extra);
                return;
            }else if(action==="poll"&&socket.readyState===WebSocket.CONNECTING)return;
            else fallback(socket);
        }
        const body=requestBody(action,extra);
        if(!viewer && action==="disconnect")body.key=Lobby.linkID();
        const start=performance.now();
        const response=await fetch(Lobby.api(viewer?"/viewer":"/host"),{method:"POST",headers:{"Content-Type":"application/json"},
            body:JSON.stringify(body),signal:AbortSignal.timeout(2500)});
        if(!viewer && action==="disconnect"){
            if(response.status===204){
                location.replace("/?disconnected");
            }else label("disconnectStatus","Could not disconnect. Reopen your host console and try again.");
            return;
        }
        if([401,403,404].includes(response.status)){
            if(viewer)saveSession(null);
            location.reload();
            return;
        }
        if(!response.ok)throw new Error("Relay error");
        const next=await response.json();
        acceptState(next,action,start);
        connect();
    }catch{
        if(practice){endPractice();scene=null;cancelAnimationFrame(animation)}
        pingMs=null;
        label("error",viewer?"Relay offline. Reconnecting… AI takes over after 4.5s. Your slot is held for 20s.":"Relay offline. Reconnecting…");show("error",true);
        if(viewer){ViewerAudio.reset();closeMenu();show("idleWarning",false);show("playing",false)}
    }
}
function acceptState(next,action,start){
        if(next.full){Lobby.signin("Lobby full. Try again shortly.");return}
        if(next.viewKeep){
            if(state?.raid!==next.raid||state?.pawn?.id!==next.pawn?.id||!state.pawn.view)
                throw Error("Missing view baseline");
            for(const field of next.viewKeep)next.pawn.view[field]=state.pawn.view[field];
        }
        if(next.sameView)next.pawn.view=state.pawn.view;
        state=next;
        if(practice){
            if(canPractice(next))return;
            endPractice();
        }
        show("viewerHelp",viewer&&!next.pawn&&!next.preview);
        receivedStateAt=performance.now();
        if(state.duplicate){Lobby.signin("Already joined in another tab. Return there or wait for that session to expire.");return}
        if(viewer && start!=null){
            const elapsed=performance.now()-start;
            pingMs=state.expired?null:pingMs==null?elapsed:pingMs*.75+elapsed*.25;
        }
        if(action==="settings"){
            hostsDirty=false;
            label("saveStatus",state.settingsError||(state.phase==="idle"?"Settings saved":"Raid already started. Settings unchanged."));
        }
        label("mode",state.stalled?"WAITING FOR RIMWORLD":state.live?"RIMWORLD CONNECTED":state.demo||state.raid?"SIMULATION":"RIMWORLD OFFLINE");
        show("error",false);
        if(viewer)viewerView(state);else hostView(state);
}
for(const action of ["demo","advance","lootDemo","kidnapDemo","stop","ready","skip","leave","release","present"])
    el(action).onclick=()=>send(action);
el("settings").oninput=()=>{hostsDirty=true;label("saveStatus","Unsaved changes");label("percent",el("share").value+"%")};
el("apply").onclick=()=>{if([...el("settings").querySelectorAll("input")].every(i=>i.reportValidity()))send("settings")};
el("signup").onsubmit=event=>{event.preventDefault();send("join")};
el("again").onclick=()=>send("join");
const map=el("map"), menu=el("ordersMenu");
let menuTarget;
setMapMode(true);
map.addEventListener("wheel",event=>{
    if(!scene||event.ctrlKey||!event.deltaY)return;
    event.preventDefault();
    changeZoom(event.deltaY<0?1:-1);
},{passive:false});
function selectOrder(action){
    selected=action;
    Abilities.aim(null);
    for(const b of el("abilities").children)b.setAttribute("aria-pressed",String(action==="cast/"+b.dataset.key));
    for(const option of ["move","attack"])el(option).setAttribute("aria-pressed",String(selected===option));
    if(practice&&!action)return label("mapHint","Click to move or attack. Right-click a wall for Set fire. Withdraw ends practice.");
    if(Abilities.prompt())return label("mapHint",Abilities.prompt());
    label("mapHint",action==="attack"?(scene?.view.canTargetGround?"Choose a hostile pawn, outlined object or visible ground.":"Choose a hostile pawn or outlined object.")+
        (scene?.view.rangedWeapon&&state?.live?" Follow visible targets · Hold to stop.":""):action==="move"?
        "Move only · Choose a destination.":
        (matchMedia("(pointer: coarse)").matches?"Tap a badge":"Right-click")+" to carry off map. + Rescue"+
        (state?.objective==="Looting"?" · ◆ Steal":state?.objective==="Kidnapping"?" · K Kidnap":""));
}
selectOrder("");
for(const action of ["move","attack"])el(action).onclick=()=>selectOrder(selected===action?"":action);
for(const action of ["hold","withdraw"])el(action).onclick=()=>issue(action);

function closeMenu(){
    menu.hidden=true;
    menuTarget=null;
}
function issue(action,extra){
    closeMenu();
    if(practice){
        selectOrder("");
        if(action==="withdraw")leavePractice();
        else {practice.order(action,extra);drawPractice()}
        return;
    }
    if(!scene||scene.view.airborne||state.phase!=="assault"||state.stalled||state.paused||state.pending||el("playing").hidden)return;
    selectOrder("");
    send(action,extra);
}
function terrainAt(view,x,z){
    const width=scene.width, radius=(width-1)/2;
    const col=radius+x-view.x, row=radius+view.z-z;
    return col<0||col>=width||row<0||row>=width?"?":view.cells[row*width+col];
}
function hitTest(event){
    const rect=map.getBoundingClientRect();
    const camera=scene.camera.position;
    const worldX=camera.x+((event.clientX-rect.left-map.clientLeft)/map.clientWidth-.5)*scene.span;
    const worldZ=camera.z+(.5-(event.clientY-rect.top-map.clientTop)/map.clientHeight)*scene.span;
    const x=Math.round(worldX), z=Math.round(worldZ);
    // Hit-test the topmost marker at its interpolated position.
    const covers=pos=>Math.abs(pos.x-worldX)<=.5 && worldZ-pos.z>=-.5 && worldZ-pos.z<=(illustrated ? .92 : .5);
    // A moving pawn can be drawn partway off its game tile. Accept both
    // positions and the painted name, before considering objects underneath.
    const tile=630/scene.span;
    const onTile=p=>p.x===x&&p.z===z;
    const onPawn=p=>covers(scene.contacts.get(p.id).position);
    const onBadge=p=>{
        const {position,badge}=scene.contacts.get(p.id);
        return illustrated&&badge&&Math.abs((worldX-position.x)*tile)<=badge.halfWidth&&
            Math.abs((position.z-worldZ)*tile-badge.y)<=badge.halfHeight;
    };
    const contacts=scene.view.contacts;
    const enemy=contacts.findLast(p=>p.side==="enemy"&&onPawn(p))??
        contacts.findLast(p=>p.side==="enemy"&&onTile(p));
    const self=!enemy&&covers(camera);
    const contact=!self&&(enemy??contacts.findLast(onPawn)??contacts.findLast(onTile)??contacts.findLast(onBadge));
    const turret=!self&&!contact&&scene.view.turrets?.find(t=>t.x===x&&t.z===z);
    const cell=terrainAt(scene.view,x,z);
    const objects=self||cell==="?"?[]:objectsAt(scene.view,x,z);
    const pickups=pickupsAt(scene.view,x,z,contact);
    return {x,z,self,contact,turret,objects,cell,pickups};
}
function pickupsAt(view,x,z,contact){
    const r=(scene.width-1)/2;
    const at=view.pickups??[];
    return at.map(p=>({...p,x:view.x+p.cell%scene.width-r,z:view.z+r-Math.floor(p.cell/scene.width)}))
        .filter(p=>p.id===contact?.id || p.x===x&&p.z===z);
}
function objectsAt(view,x,z){
    const r=(scene.width-1)/2;
    const i=(r+view.z-z)*scene.width+r+x-view.x;
    return (view.objects??[]).filter(o=>o.cell===i);
}
function canFire({x,z,self,contact},view){
    return view.canTargetGround && !self && !contact && terrainAt(view,x,z)!=="?" &&
        (view.x!==x||view.z!==z) && !view.contacts.some(p=>p.x===x&&p.z===z);
}
function validTarget({self,contact,turret,objects,x,z,cell,pickups},view){
    if(pickups.length){
        const current=pickupsAt(view,x,z,contact);
        if(!pickups.every(p=>current.some(q=>q.id===p.id && q.action===p.action && q.count===p.count &&
            q.x===p.x && q.z===p.z)))return false;
    }
    if(objects.length){
        if(terrainAt(view,x,z)==="?")return false;
        const current=objectsAt(view,x,z);
        if(!objects.every(o=>current.some(t=>o.id===t.id&&t.ranged===o.ranged&&t.melee===o.melee&&t.ignite===o.ignite)))return false;
    }
    if(self)return true;
    if(contact)return view.contacts.some(p=>p.id===contact.id&&p.side===contact.side);
    if(turret&&!view.turrets?.some(t=>t.id===turret.id&&t.x===x&&t.z===z))return false;
    return terrainAt(view,x,z)===cell;
}
function beside(view,target){
    const {x,z}=target.contact?view.contacts.find(p=>p.id===target.contact.id):target;
    const distance=p=>(p.x-view.x)**2+(p.z-view.z)**2;
    return [{x:x-1,z},{x:x+1,z},{x,z:z-1},{x,z:z+1}]
        .filter(p=>".TDE".includes(terrainAt(view,p.x,p.z))&&distance(p)>0&&
            !view.contacts.some(c=>c.x===p.x&&c.z===p.z))
        .sort((a,b)=>distance(a)-distance(b))[0];
}
const terrainNames={"#":"Wall",T:"Tree",D:"Door",E:"Map edge"};
function openMenu(event,target){
    const {x,z,self,contact,cell,objects}=target;
    menuTarget=target;
    label("menuTitle",self?state.pawn.name+" · You":contact?contact.name+" · "+sides[contact.side]:objects[0]?.name||target.turret?.name||terrainNames[cell]||"Ground");
    label("menuDetails",self?scene.view.equipped||"":contact?describeContact(contact):objects.length?describeObject(objects[0],scene.view):target.turret?.state||"");
    const choices=el("choices");
    choices.replaceChildren();
    function add(title,action,extra){
        const button=document.createElement("button");
        button.textContent=title;
        button.onclick=()=>{
            if(menuTarget!==target||!validTarget(target,scene.view))return closeMenu();
            if(action==="fire"&&!canFire(target,scene.view))return closeMenu();
            if(action==="beside"){
                const tile=beside(scene.view,target);
                if(!tile)return closeMenu();
                issue("move",tile);
            }else issue(action,extra);
        };
        choices.append(button);
    }
    if(contact?.side==="enemy"){
        const ranged=scene.view.rangedWeapon;
        add(ranged?"Ranged attack":"Attack","attack",{target:contact.id});
        if(ranged)add("Melee attack","melee",{target:contact.id});
    }
    for(const [name,args] of Abilities.choices(target))add(name,"cast",args);
    for(const p of target.pickups){
        const verb={rescue:"Rescue",kidnap:"Kidnap",steal:"Steal"}[p.action];
        add(verb+" "+(p.count>1?p.count+" × ":"")+p.name+" & exit",p.action,{x:p.x,z:p.z,target:p.id});
    }
    if(self){
        add("Hold position","hold");
        add("Withdraw","withdraw");
    }else{
        for(const obj of objects){
            const suffix=objects.length>1||contact?" · "+obj.name:"";
            const order={x,z,target:obj.id};
            if(obj.ranged)add("Shoot"+suffix,"shootObject",order);
            if(obj.melee)add("Melee attack"+suffix,"meleeObject",order);
            if(obj.ignite)add("Set fire"+suffix,"ignite",order);
        }
        if(canFire(target,scene.view))add("Fire here","fire",{x,z});
        if(!contact&&cell!=="#")add("Move here","move",{x,z});
        if(beside(scene.view,target))add("Move beside","beside");
        if(!contact&&cell==="E")add("Withdraw","withdraw");
    }
    menu.hidden=false;
    menu.style.left=Math.max(4,Math.min(event.clientX+5,innerWidth-menu.offsetWidth-5))+"px";
    menu.style.top=Math.max(4,Math.min(event.clientY+5,innerHeight-menu.offsetHeight-5))+"px";
    menu.querySelector("button").focus({preventScroll:true});
}
map.onpointermove=event=>{
    if(!scene||event.pointerType==="touch")return;
    const target=hitTest(event);
    Abilities.aim(target);
    hoverId=target.contact?.id??target.turret?.id??target.objects[0]?.id;
    inspectContacts();
};
map.onpointerleave=()=>{Abilities.aim(null);hoverId=null;inspectContacts()};
function inspectDuringPlanning(event){
    if(scene?.view.airborne)return true;
    if(practice||!scene||state.phase!=="staging")return false;
    const target=hitTest(event);
    hoverId=target.contact?.id??target.turret?.id??target.objects[0]?.id;
    inspectContacts();
    return true;
}
map.onclick=event=>{
    if(!menu.hidden)return closeMenu();
    if(inspectDuringPlanning(event))return;
    if(!scene||(!practice&&(state.stalled||state.paused||state.pending)))return;
    const target=hitTest(event), {x,z,contact,cell}=target;
    if(Abilities.target(target))return;
    if(selected!=="move"&&contact?.side==="enemy")issue("attack",{target:contact.id});
    else if(!selected&&target.pickups.length)return openMenu(event,target);
    else if(selected==="attack"&&!target.self&&!contact&&target.objects.length){
        const obj=target.objects[0];
        const touch=event.pointerType==="touch"||matchMedia("(pointer: coarse)").matches;
        if(target.objects.length>1||!obj.ranged&&!obj.melee||touch&&(obj.ignite||obj.ranged&&obj.melee||scene.view.canTargetGround))
            return openMenu(event,target);
        issue(obj.ranged?"shootObject":"meleeObject",{x,z,target:obj.id});
    }
    else if(selected==="attack"&&canFire(target,scene.view))issue("fire",{x,z});
    else if(selected!=="attack"&&cell!=="?"&&cell!=="#")issue("move",{x,z});
};
map.oncontextmenu=event=>{
    event.preventDefault();
    closeMenu();
    if(inspectDuringPlanning(event))return;
    if(!scene||(!practice&&(state.stalled||state.paused||state.pending)))return;
    const target=hitTest(event);
    if(Abilities.choices(target).length||target.pickups.length||target.self||target.contact||target.turret||target.objects.length||terrainNames[target.cell]||canFire(target,scene.view))openMenu(event,target);
    else if(target.cell===".")issue("move",{x:target.x,z:target.z});
};
el("cancelMenu").onclick=closeMenu;
document.addEventListener("pointerdown",event=>{
    if(event.target!==map&&!menu.contains(event.target))closeMenu();
});
document.addEventListener("keydown",event=>{
    if(event.key==="Escape"){closeMenu();selectOrder("")}
});
window.addEventListener("resize",closeMenu);
window.addEventListener("scroll",closeMenu);
// Reload resumes this tab. A newly opened tab can inherit a copy of sessionStorage,
// so never adopt an inherited key on a fresh navigation.
const sessionName="va.viewer."+Lobby.code;
function saveSession(value){
    try{
        if(value)sessionStorage.setItem(sessionName,value);
        else sessionStorage.removeItem(sessionName);
    }catch{ /* A storage-disabled tab can still play until it reloads. */ }
}
if(viewer){
    try{
        if(["reload","back_forward"].includes(performance.getEntriesByType("navigation")[0]?.type))
            key=sessionStorage.getItem(sessionName);
        else saveSession(null);
    }catch{}
}
// Sample more often than the game sends frames to keep the interpolation buffer full.
function poll() {
    if(!viewer||key)send();
    setTimeout(poll,scene&&!practice?(state.live?40:75):250);
}
Lobby.start().then(ready=>{
    if(!ready)return;
    show(viewer?"viewer":"host",true);
    if(!viewer||key)send();else Lobby.signin();
    setTimeout(poll,250);
}).catch(()=>{show("error",true);label("error","Lobby unavailable. Refresh to try again.")});

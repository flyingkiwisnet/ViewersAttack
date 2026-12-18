// Keep pixels private to the current assignment. The relay repeats the sight check
// on every fetch, including requests that raced a movement or a wall change.
const GameArt=(()=>{
    const size=17, cache=new Map();
    let assignment="", version=0, active=0;
    const tiles=new Map(), people=new Map(), equipment=new Map();
    // A dirty portrait can be absent for several scans before its replacement
    // arrives. Hold at most one completed canvas per facing for this assignment.
    const selfFacings=new Map();
    let native=false, sight, lastPush=-Infinity;
    // Unrendered terrain only. The visibility manifest controls what is painted.
    const sections=new Map(),repair=new Set();
    let instant=0,viewport=9,paintMax=0,paintMiss=0;
    const waitingPaint=new Map();
    function reject(id){if(repair.size<64)repair.add(id)}
    function promote(entry,records,indices){
        if(!indices.length)return;
        const bytes=new Uint8ClampedArray(indices.length*2306);
        indices.forEach((cell,i)=>bytes.set(records.subarray(cell*2306,(cell+1)*2306),i*2306));
        apply(entry,bytes,false);
        instant+=indices.length;cacheDecoded+=indices.length;
    }
    function receipt(pawn){
        if(bulk){
            const c=coverage(false,true);
            return {quick:true,fastCache:true,cachePawn:pawn,sharp:!!c&&c.visible>0&&!c.centralBlank&&c.blank*50<=c.visible};
        }
        const confirmed=new Map();
        for(const [id,e] of cache){
            if(e.info.width!==408||e.last!==now)continue;
            const tile=tiles.get(e.info.x+","+e.info.z);
            if(!tile)continue;
            for(let i=0;i<289;i++){
                const base=tile.revisions[i]||tile.parked[i];
                if(!base||!tile.raw[i])continue;
                if(!confirmed.has(base))confirmed.set(base,[base,0,0,0,0,0,0,0,0,0,0]);
                confirmed.get(base)[1+Math.floor(i/30)]|=1<<(i%30);
            }
        }
        const c=coverage(false,true);
        const msg={quick:true,fastCache:true,cachePawn:pawn,installed:[...sections.keys()],confirmed:[...confirmed.values()].slice(0,96),repair:[...repair],
            sharp:!!c&&c.visible>0&&!c.centralBlank&&c.blank*50<=c.visible};
        repair.clear();return msg;
    }
    const advertised=new Set(), fetching=new Map();
    const revealMs=180;
    let now=0, revealing=false;
    // V4 is scoped to the current assignment. Slot numbers are opaque.
    // A packet replaces an old baseline only after successful decode.
    const forceLegacy=new URLSearchParams(location.search).get("v3")==="1";
    let bulk=null, disableBulk=forceLegacy, attempts=0, retryAfter=0, spriteHits=0;
    // A socket can deliver art before its manifest, or while a contact turns.
    // Store pixels only. The current sight manifest still controls all drawing.
    const sprites=new Map();
    function rememberSprite(id,bytes){
        const width=bytes.length===65536?128:bytes.length===16384?64:0;
        if(!width)throw Error("Bad sprite size");
        const canvas=surface(width);
        canvas.getContext("2d").putImageData(new ImageData(bytes,width,width),0,0);
        sprites.delete(id);sprites.set(id,canvas);
        if(sprites.size>256)sprites.delete(sprites.keys().next().value);
        return canvas;
    }
    const slots=new Map();
    function stopBulk(){
        if(!bulk)return;
        const old=bulk;
        bulk=null;
        old.close();
        slots.clear();sections.clear();
    }
    async function installSection(ws,buf){
        const head=new DataView(buf);
        if(buf.byteLength<19||head.getUint8(8)!==6)throw Error("Invalid terrain message");
        const id=head.getUint32(9,true),slot=head.getUint8(13),base=head.getUint32(14,true);
        if(!id||slot>=48)throw Error("Invalid terrain slot");
        const raw=await inflate(new Uint8Array(buf,18),true);
        if(bulk!==ws)return false;
        if(raw.length!==289*2306)throw Error("Invalid terrain length");
        const old=slots.get(slot);
        if(base){
            const prev=sections.get(base);
            if(!prev||old!==base){cacheMiss++;return false}
            for(let i=0;i<raw.length;i++)raw[i]^=prev[i];
        }else{
            for(let cell=0;cell<289;cell++){
                const i=cell*2306;
                if((raw[i]+256*raw[i+1])!==(cell|0x4000))throw Error("Bad terrain index");
                raw[i+1]&=63;
                raw.set(decodePlanes(raw.subarray(i+2,i+2306)),i+2);
            }
        }
        if(old)sections.delete(old);
        slots.set(slot,id);
        sections.set(id,raw);
        const e=cache.get(id);
        if(e&&e.info.width===408&&e.last===now){
            const tile=tiles.get(e.info.x+","+e.info.z),indices=[];
            for(let i=0;i<289;i++)if(inSight(e.info,i)&&tile?.revisions[i]!==id)indices.push(i);
            promote(e,raw,indices);
        }
        return true;
    }
    function connectBulk(key,raid,pawn){
        if(bulk||disableBulk||performance.now()<retryAfter)return;
        const url=new URL(Lobby.api("/ws"),location.href);
        url.protocol=location.protocol==="https:"?"wss:":"ws:";
        url.searchParams.set("terrain","4");
        const ws=bulk=new WebSocket(url,"va.terrain.v4");
        slots.clear();sections.clear();
        ws.binaryType="arraybuffer";
        const fail=()=>{
            if(bulk!==ws)return;
            stopBulk();
            if(++attempts>2)disableBulk=true;
            else retryAfter=performance.now()+attempts*350+Math.random()*200;
        };
        const timer=setTimeout(()=>{if(ws.readyState!==1)fail()},4500);
        ws.onclose=ws.onerror=()=>{clearTimeout(timer);fail()};
        ws.onopen=()=>{if(bulk===ws)ws.send(JSON.stringify({key,raid,pawn,retry:attempts>0}))};
        let queue=Promise.resolve();
        ws.onmessage=({data})=>{
            queue=queue.then(async()=>{
                if(ws!==bulk)return;
                const header=new DataView(data),seq=header.getUint32(0,true);
                let ok=true;
                if(!header.getUint32(4,true))ok=await installSection(ws,data);
                else {
                    const id=header.getUint32(4,true);
                    const pixels=await inflate(new Uint8Array(data,8),true);
                    if(ws!==bulk)return;
                    const canvas=rememberSprite(id,pixels);
                    const entry=cache.get(id);
                    if(entry&&entry.info.width===canvas.width)entry.canvas=canvas;
                    lastPush=performance.now();
                }
                if(ws===bulk)ws.send(JSON.stringify({seq,ok}));
            }).catch(fail);
        };
    }
    function clear(){
        stopBulk();
        disableBulk=forceLegacy;
        attempts=retryAfter=spriteHits=0;sprites.clear();
        sections.clear();repair.clear();instant=0;waitingPaint.clear();paintMax=paintMiss=0;
        cache.clear(); tiles.clear(); people.clear(); equipment.clear();
        revealing=false;
        lastPush=-Infinity;
        advertised.clear(); fetching.clear();
        assignment=""; selfFacings.clear(); native=false; sight=null; version++;
    }
    function surface(width){
        const c=document.createElement("canvas");
        c.width=c.height=width;
        return c;
    }
    function inSight(info,i){
        const col=info.x+i%size-sight.left;
        const row=sight.top-(info.z+size-1-Math.floor(i/size));
        return col>=0&&col<sight.width&&row>=0&&row<sight.width&&sight.cells[row*sight.width+col]!=="?";
    }
    function updateSight(view){
        const width=Math.sqrt(view.cells.length), radius=(width-1)/2;
        const left=view.x-radius, top=view.z+radius;
        if(sight?.left===left&&sight.top===top&&sight.cells===view.cells)return;
        sight={left,top,width,cells:view.cells};
        for(const [k,wait] of waitingPaint){
            const x=wait.x-left,y=top-wait.z;
            if(x<0||y<0||x>=width||y>=width||sight.cells[y*width+x]==="?")waitingPaint.delete(k);
        }
        // Park previously seen pixels, but do not display them again until
        // an authorized manifest or cell reuse response confirms the revision.
        for(const [key,tile] of tiles){
            for(let i=0;i<size*size;i++)
                if(tile.revisions[i]&&!inSight(tile,i)){
                    tile.parked[i]=tile.revisions[i];
                    tile.revisions[i]=0;
                }
            if(tile.revisions.some(Boolean))tile.last=now;
        }
    }
    let httpErrors=0,limited=0,baseMiss=0,cacheDecoded=0,cacheMiss=0;
    let packed=false;
    try{new DecompressionStream("deflate-raw");packed=true}catch{}
    async function inflate(bytes,isolated=false){
        try{
            const stream=new Blob([bytes]).stream().pipeThrough(new DecompressionStream("deflate-raw"));
            return new Uint8ClampedArray(await new Response(stream).arrayBuffer());
        }catch(error){
            // Future fetches and reconnects can recover on the legacy protocol.
            if(!isolated)packed=false;
            throw error;
        }
    }
    function decodePlanes(src){
        const pixels=new Uint8ClampedArray(2304);
        let r=0,g=0,b=0,a=0;
        for(let j=0;j<576;j++){
            g=(g+src[j])&255;
            r=(r+src[j+576])&255;
            b=(b+src[j+1152])&255;
            a=(a+src[j+1728])&255;
            const i=j*4;
            pixels[i]=(r+g)&255;
            pixels[i+1]=g;
            pixels[i+2]=(b+g)&255;
            pixels[i+3]=a;
        }
        return pixels;
    }
    function decodeCell(pixels){
        let r=0,g=0,b=0,a=0;
        for(let i=0;i<pixels.length;i+=4){
            r=(r+pixels[i])&255;
            g=(g+pixels[i+1])&255;
            b=(b+pixels[i+2])&255;
            a=(a+pixels[i+3])&255;
            pixels[i]=(r+g)&255;
            pixels[i+1]=g;
            pixels[i+2]=(b+g)&255;
            pixels[i+3]=a;
        }
    }
    async function load(entry,key,raid,cells){
        const {id}=entry.info;
        const address=cells&&entry.info.x+","+entry.info.z;
        if(address&&fetching.has(address))return;
        if(address)fetching.set(address,entry);
        entry.busy=true;
        active++;
        try{
            const previous=tiles.get(entry.info.x+","+entry.info.z);
            const known=previous&&cells?cells.map(i=>previous.revisions[i]||previous.parked[i]):undefined;
            const response=await fetch(Lobby.api("/picture"),{method:"POST",headers:{"Content-Type":"application/json","X-VA-Filter":packed?"2":"1"},
                body:JSON.stringify({key,raid,id,cells,known}),signal:AbortSignal.timeout(2500)});
            if(!response.ok){if(response.status===429)limited++;throw Error("Picture expired")}
            const format=response.headers.get("X-VA-Filter");
            const body=await response.arrayBuffer();
            const bytes=format==="2"?await inflate(body):new Uint8ClampedArray(body);
            apply(entry,bytes,format==="1",cells,known);
        }catch{httpErrors++;entry.retry=performance.now()+250}
        finally{
            if(address&&fetching.get(address)===entry)fetching.delete(address);
            entry.busy=false;active--
        }
    }
    async function localPacket(buffer,header){
        if(!native||buffer.byteLength<13)return;
        const kind=header.getUint8(8), id=header.getUint32(9,true);
        if(kind===3||kind===5){
            const token=assignment;
            try{
                const records=await inflate(new Uint8Array(buffer,kind===5?17:13));
                if(!native||assignment!==token)return;
                if(records.length!==289*2306)throw Error("Invalid section");
                if(kind===5){
                    const base=sections.get(header.getUint32(13,true));
                    if(!base)throw Error("Missing section base");
                    for(let i=0;i<records.length;i++)records[i]^=base[i];
                }
                for(let i=0;i<289;i++){
                    const at=i*2306;
                    if(records[at]+256*records[at+1]!== (0x4000|i))throw Error("Invalid cell");
                }
                if(sections.size>=48)sections.delete(sections.keys().next().value);
                sections.set(id,records);
                const e=cache.get(id);
                if(e&&e.last===now&&e.info.width===408){
                    const tile=tiles.get(e.info.x+","+e.info.z),indices=[];
                    for(let i=0;i<289;i++)if(inSight(e.info,i)&&tile?.revisions[i]!==id)indices.push(i);
                    promote(e,records,indices);
                }
            }catch{cacheMiss++;reject(id)}
            return;
        }
        const entry=cache.get(id);
        if(kind!==4||!entry)return;
        const section=sections.get(id);
        if(!section){cacheMiss++;entry.recover=true;return}
        const count=(buffer.byteLength-13)/2;
        if(!Number.isInteger(count)||count>289)return;
        const visible=new Uint8ClampedArray(count*2306);
        for(let i=0;i<count;i++){
            const cell=header.getUint16(13+i*2,true);
            if(cell>=289)return;
            visible.set(section.subarray(cell*2306,(cell+1)*2306),i*2306);
        }
        apply(entry,visible,false);
        cacheDecoded+=count;
        lastPush=performance.now();
    }
    // Binary pushes are ordered with the manifest that authorized them.
    async function receive(buffer,compressed=false,v3=false){
        const header=new DataView(buffer);
        if(v3&&header.getUint32(4,true)===0){await localPacket(buffer,header);return header.getUint32(0,true)}
        const entry=cache.get(header.getUint32(4,true));
        if(native&&entry){
            // Hold the original entry across decompression. A reassignment or
            // newer revision must never receive the late pixels.
            const payload=new Uint8ClampedArray(buffer,8);
            const bytes=compressed?await inflate(payload):payload;
            if(!native||cache.get(entry.info.id)!==entry)return header.getUint32(0,true);
            apply(entry,bytes,false,null,null,v3);
            lastPush=performance.now();
        }
        return header.getUint32(0,true);
    }
    function apply(entry,bytes,filtered,cells,known,v3=false){
        const {id,width,pawn}=entry.info;
        if(cache.get(id)!==entry)return;
        if(entry.info.icon||pawn!=null||entry.info.projectileSpan>0){
            entry.canvas=rememberSprite(id,bytes);
            return;
        }
        // Requests expire by revision. Keep the displayed canvas by world
        // coordinates and replace only the cells actually returned by the relay.
        const {x,z}=entry.info, address=x+","+z;
        const scale=width/size, length=scale*scale*4;
        let tile=tiles.get(address), changed=false;
        for(let i=0;i+2<=bytes.length;){
            const reuse=bytes[i+1]&128;
            const planar=bytes[i+1]&64;
            const cell=bytes[i]+256*(bytes[i+1]&63);
            i+=2;
            if(reuse&&v3){
                const base=new DataView(bytes.buffer,bytes.byteOffset+i,4).getUint32(0,true);
                i+=4;
                const at=i;
                if(planar)i+=length;
                if(i>bytes.length)throw Error("Incomplete patch");
                if(cell>=size*size||!inSight(entry.info,cell)||(tile?.revisions[cell]||tile?.parked[cell]||0)>=id)continue;
                if(!tile?.raw[cell]||(tile.revisions[cell]||tile.parked[cell])!==base){
                    baseMiss++;reject(id);entry.recover=true;continue;
                }
                if(planar){
                    const pixels=tile.raw[cell];
                    for(let j=0;j<length;j++)pixels[j]^=bytes[at+j];
                    tile.canvas.getContext("2d").putImageData(new ImageData(pixels,scale,scale),cell%size*scale,Math.floor(cell/size)*scale);
                    changed=true;
                }
                if(!tile.revisions[cell]){tile.arrived[cell]=performance.now();changed=true}
                tile.parked[cell]=0;tile.revisions[cell]=id;
                continue;
            }
            if(reuse){
                const index=cells.indexOf(cell);
                if(tile && tile.revisions[cell]<=id && index>=0 && known?.[index] && (tile.revisions[cell]||tile.parked[cell])===known[index] && inSight(entry.info,cell)){
                    if(!tile.revisions[cell]){tile.arrived[cell]=performance.now();changed=true}
                    tile.parked[cell]=0;
                    tile.revisions[cell]=id;
                }
                continue;
            }
            if(i+length>bytes.length)throw Error("Incomplete tile");
            let pixels=bytes.subarray(i,i+length);
            i+=length;
            if(cell>=size*size||!inSight(entry.info,cell)||(tile?.revisions[cell]||tile?.parked[cell]||0)>id)continue;
            if(!tile||tile.canvas.width!==width){
                tile={raw:[],x,z,last:now,parked:new Uint32Array(size*size),canvas:surface(width),revisions:new Uint32Array(size*size),arrived:new Float64Array(size*size)};
                tiles.set(address,tile);
            }

            if(planar)pixels=decodePlanes(pixels);
            else if(filtered)decodeCell(pixels);
            tile.raw[cell]=pixels.slice();
            tile.parked[cell]=0;
            tile.canvas.getContext("2d").putImageData(new ImageData(pixels,scale,scale),
                cell%size*scale,Math.floor(cell/size)*scale);
            // Fade first sight only. An updated section replaces its old pixels directly.
            if(!tile.revisions[cell])tile.arrived[cell]=performance.now();
            tile.revisions[cell]=id;
            changed=true;
        }
        if(changed)version++;
    }
    function update(data,key,enabled){
        const {id,view}=data.pawn, token=data.raid+"/"+id;
        if(assignment!==token){clear();assignment=token}
        const lastPeople=new Map(people);
        now=performance.now();
        if(revealing){version++;revealing=false}
        native=enabled;
        if(enabled&&data.terrainV4)connectBulk(key,data.raid,id);
        else stopBulk();
        updateSight(view);
        people.clear(); equipment.clear(); advertised.clear();
        const pictures=view.pictures??[], wanted=new Set(pictures.map(p=>p.id));
        const visible=new Set([id,...view.contacts.map(c=>c.id)]);
        // A contact can still be visible while RimWorld rebuilds its portrait.
        // Only use cached canvases belonging to this assignment and contact.
        const recent=new Map();
        let retained=0;
        for(const [revision,entry] of cache){
            // A rendered projectile can be reused by later flights in this assignment.
            // Keep the returning cells for their coordinates during a refresh.
            // A newer revision can replace them, never the other way around.
            if(entry.busy&&fetching.get(entry.info.x+","+entry.info.z)===entry)continue;
            if(wanted.has(revision))continue;
            const {pawn,x,equipment}=entry.info;
            // Keep a facing while its pawn is in sight. A new revision for the
            // same facing always supersedes it, even if the old fetch is pending.
            if(pawn!=null&&pawn!==id&&!equipment&&entry.canvas&&visible.has(pawn)&&
                now-entry.last<15000&&(!recent.has(pawn)||recent.get(pawn).last<entry.last))
                recent.set(pawn,entry);
            if(pawn!=null&&!equipment&&visible.has(pawn)&&
                !pictures.some(p=>p.pawn===pawn&&!p.equipment&&p.x===x))continue;
            if(pawn!=null&&entry.canvas&&now-entry.last<15000&&retained++<96)continue;
            cache.delete(revision);
        }
        if(tiles.size>96){
            for(const [key,tile] of [...tiles].sort((a,b)=>a[1].last-b[1].last)){
                if(tiles.size<=96)break;
                if(!tile.revisions.some(Boolean))tiles.delete(key);
            }
        }
        if(!enabled)return {version:-1,sections:0,pawns:0};
        const priority=p=>p.icon?-2:p.projectileSpan>0?-4:p.pawn===id?-3:p.pawn!=null?12:
            (tiles.has(p.x+","+p.z)?0:-64)+Math.abs(view.x-p.x-8)+Math.abs(view.z-p.z-8);
        // Give the automatic pack a short head start. Recover lost or evicted
        // images over HTTP, without waiting for every other image to finish.
        const waiting=entry=>{
            if(!data.precache)return false;
            entry.waitSince??=now;
            const delay=now-entry.waitSince;
            return delay<850||(delay<2500&&now-lastPush<350);
        };
        for(const info of [...pictures].sort((a,b)=>priority(a)-priority(b))){
            let entry=cache.get(info.id);
            if(!entry){
                entry={info,retry:0};
                const saved=sprites.get(info.id);
                if(saved&&saved.width===info.width){
                    sprites.delete(info.id);sprites.set(info.id,saved);
                    entry.canvas=saved;spriteHits++;
                }
                cache.set(info.id,entry);
            }
            entry.last=now;
            const fetchable=!entry.busy&&active<4&&!data.stalled&&performance.now()>=entry.retry;
            if(info.icon||info.projectileSpan>0){
                if(!entry.canvas&&fetchable&&!waiting(entry))load(entry,key,data.raid);
                continue;
            }
            if(info.pawn!=null){
                if(!entry.canvas){
                    if(fetchable&&!waiting(entry))load(entry,key,data.raid);
                    continue;
                }
                if(info.equipment){equipment.set(info.pawn,entry.canvas);continue}
                if(info.pawn===id)selfFacings.set(info.x,entry.canvas);
                else if(visible.has(info.pawn))people.set(info.pawn,entry.canvas);
                continue;
            }
            advertised.add(info.x+","+info.z);
            const tile=tiles.get(info.x+","+info.z);
            const revisions=tile?.revisions;
            // Reuse only a locally installed, exact base in the current sight mask.
            for(const mask of data.carry??[]){
                if(mask[0]!==info.id)continue;
                for(let i=0;i<289;i++){
                    if(!(mask[2+Math.floor(i/30)]&(1<<(i%30)))||!inSight(info,i))continue;
                    const base=revisions?.[i]||tile?.parked[i];
                    if(base>=info.id)continue;
                    if(base!==mask[1]||!tile?.raw[i]){
                        reject(info.id);entry.recover=true;
                        continue;
                    }
                    if(!revisions[i])tile.arrived[i]=now;
                    tile.parked[i]=0;
                    revisions[i]=info.id;
                    instant++;version++;
                }
            }
            const cells=[],missing=[];
            for(let i=0;i<size*size;i++)
                if(revisions?.[i]!==info.id&&inSight(info,i)){
                    if(tile?.parked[i]===info.id){
                        revisions[i]=info.id;
                        tile.parked[i]=0;
                        tile.arrived[i]=now;
                        version++;
                    }else if(!revisions?.[i]&&!tile?.parked[i])missing.push(i);
                    else cells.push(i);
                }
            const decoded=sections.get(info.id);
            if(decoded&&info.width===408){
                promote(entry,decoded,[...missing,...cells]);
                continue;
            }
            // The terrain socket owns retries. Never race it with a second HTTP fill.
            if(bulk||(!disableBulk&&attempts))continue;
            if(!missing.length)entry.waitSince=null;
            else if(entry.recover||!waiting(entry))cells.push(...missing);
            if(!cells.length){if(tile)tile.waitForPush=null;continue;}
            // Bound the wait by section, even if the revision changes every scan.
            if(tile&&data.revisionPush&&!entry.recover&&!missing.length){
                tile.waitForPush??=now;
                if(now-tile.waitForPush<550)continue;
            }
            if(fetchable)load(entry,key,data.raid,cells);
        }
        const self=selfFacings.get(view.facing)??lastPeople.get(id)??selfFacings.get(2);
        if(self)people.set(id,self);
        for(const pawn of visible){
            if(pawn===id||people.has(pawn))continue;
            const fallback=lastPeople.get(pawn)??recent.get(pawn)?.canvas;
            if(fallback)people.set(pawn,fallback);
        }
        return {version,sections:tiles.size,pawns:people.size};
    }
    // Return "pending" while native graphics are missing, false for illustrated fallback,
    // or true for a native tile. Repaint on the normal viewer poll even when stationary.
    function paint(ctx,x,y,wx,wz){
        if(!native)return false;
        const col=wx%size, row=size-1-wz%size;
        const tile=tiles.get((wx-col)+","+(wz-wz%size));
        const i=row*size+col;
        const key=wx+wz*65536,wait=waitingPaint.get(key);
        if(!tile?.revisions[i]){
            if(!wait){waitingPaint.set(key,{x:wx,z:wz,start:performance.now()});paintMiss++}
            return "pending";
        }
        if(wait){paintMax=Math.max(paintMax,performance.now()-wait.start);waitingPaint.delete(key)}
        const progress=Math.max(0,(now-tile.arrived[i])/revealMs);
        if(progress<1){
            ctx.globalAlpha=.25+.75*progress;
            revealing=true;
        }
        const unit=tile.canvas.width/size;
        ctx.drawImage(tile.canvas,col*unit,row*unit,unit,unit,x,y,48,48);
        if(progress<1)ctx.globalAlpha=1;
        return true;
    }
    // Sample only aggregate counts for the relay diagnostics, never coordinates.
    function coverage(report=false,detail=false){
        if(!native||!sight)return;
        let visible=0,blank=0,unpublished=0,centralBlank=0,viewCells=0,viewBlank=0,staleCells=0;
        const expected=new Map();
        for(const [id,e] of cache)if(e.last===now&&e.info.width===408)expected.set(e.info.x+","+e.info.z,id);
        for(let i=0;i<sight.cells.length;i++){
            if(sight.cells[i]==="?")continue;
            visible++;
            const x=sight.left+i%sight.width,z=sight.top-Math.floor(i/sight.width);
            const address=(x-x%size)+","+(z-z%size);
            const distance=Math.max(Math.abs(i%sight.width-(sight.width-1)/2),Math.abs(Math.floor(i/sight.width)-(sight.width-1)/2));
            if(distance<=viewport)viewCells++;
            const rev=tiles.get(address)?.revisions[(size-1-z%size)*size+x%size];
            if(rev){if(expected.has(address)&&expected.get(address)!==rev)staleCells++;continue}
            if(distance<=9)centralBlank++;
            if(distance<=viewport)viewBlank++;
            blank++;
            if(!advertised.has(address))unpublished++;
        }
        if(report){
            const sample={spriteHits,paintMiss,paintMax:Math.round(paintMax),instant,viewCells,viewBlank,staleCells,visible,blank,unpublished,httpErrors,limited,baseMiss,cacheDecoded,cacheMiss};
            spriteHits=paintMax=paintMiss=instant=httpErrors=limited=baseMiss=cacheDecoded=cacheMiss=0;
            return sample;
        }
        return detail?{visible,blank,centralBlank}:{visible,blank,unpublished};
    }
    function projectile(id){
        const entry=native&&cache.get(id);
        return entry?.info?.projectileSpan>0&&entry.canvas?entry:null;
    }
    function icon(id){
        const entry=cache.get(id);
        return native&&entry?.info.icon?entry.canvas:null;
    }
    return {get terrainV4(){return packed&&!disableBulk},get version(){return version},receipt,setViewport:r=>viewport=r,icon,get packed(){return packed},update,receive,coverage,clear,paint,projectile,pawn:id=>people.get(id),gear:id=>equipment.get(id),portrait:()=>native?selfFacings.get(2):null};
})();

// Per-tab, opt-in Web Audio cues. Only use events already in the viewer's scan.
const ViewerAudio=(()=>{
    const toggle=document.getElementById("soundToggle"),volume=document.getElementById("volume");
    let context,master,noise,enabled=false,previous;
    const playing=new Set(),recent=new Map();
    const clips=new Map();
    let generation=0;
    const listening=()=>enabled&&volume.valueAsNumber>0;
    function reset(clear=true){
        generation++;
        if(clear){
            for(const clip of clips.values())clip.controller.abort();
            clips.clear();
            toggle.title="";
        }
        for(const src of playing)src.stop();
        playing.clear();
        recent.clear();
        previous=null;
    }
    function init(){
        context=new AudioContext();
        master=context.createGain();
        const limiter=context.createDynamicsCompressor();
        limiter.threshold.value=-13;
        master.connect(limiter).connect(context.destination);
        noise=context.createBuffer(1,context.sampleRate,context.sampleRate);
        const samples=noise.getChannelData(0);
        for(let i=0;i<samples.length;i++)samples[i]=2*Math.random()-1;
    }
    // A pitch sweep or filtered noise with a short attack and a decaying tail.
    function voice(type,from,to,duration,level,delay=0,pan=0){
        if(playing.size>=18)return;
        const start=context.currentTime+delay;
        let src,signal,pitch;
        if(type==="noise"){
            src=context.createBufferSource();src.buffer=noise;
            signal=context.createBiquadFilter();signal.type="lowpass";
            src.connect(signal);pitch=signal.frequency;
        }else{
            src=signal=context.createOscillator();src.type=type;pitch=src.frequency;
        }
        pitch.setValueAtTime(from,start);
        pitch.exponentialRampToValueAtTime(to,start+duration);
        const amp=context.createGain(),stereo=context.createStereoPanner();
        stereo.pan.value=pan;
        amp.gain.setValueAtTime(0,start);
        amp.gain.linearRampToValueAtTime(level,start+.005);
        amp.gain.exponentialRampToValueAtTime(.0001,start+duration);
        signal.connect(amp).connect(stereo).connect(master);
        playing.add(src);
        src.onended=()=>playing.delete(src);
        src.start(start);src.stop(start+duration+.01);
    }
    function chime(low,high){
        voice("sine",low,low,.24,.28);
        voice("sine",high,high,.34,.24,.12);
    }
    function unavailable(){
        enabled=false;reset();
        toggle.textContent="No audio";toggle.disabled=true;volume.disabled=true;
        toggle.setAttribute("aria-pressed","false");
    }
    toggle.onclick=async()=>{
        try{
            if(!context)init();
            if(!enabled)await context.resume();
            enabled=!enabled;
            reset();
            toggle.textContent=enabled?"Sound on":"Sound off";
            toggle.setAttribute("aria-pressed",String(enabled));
            master.gain.value=enabled?volume.valueAsNumber/100:0;
            if(enabled)chime(440,660);
        }catch{unavailable()}
    };
    volume.oninput=()=>{
        if(enabled)master.gain.setTargetAtTime(volume.valueAsNumber/100,context.currentTime,.012);
        if(!listening())reset();
    };
    function sound(kind,x,z,view,delay=0){
        const dx=x-view.x,dist=Math.hypot(dx,z-view.z);
        const gain=1/(1+dist*.085),pan=Math.max(-.85,Math.min(.85,dx/14));
        const play=(type,a,b,d,v)=>voice(type,a,b,d,v*gain,delay,pan);
        switch(kind){
            case "blast":play("sine",140,32,.7,.7);play("noise",4500,140,.88,1.2);break;
            case "emp":play("triangle",1100,65,.5,.4);play("noise",6800,400,.32,.6);break;
            case "shot":play("noise",7200,550,.18,.72);play("triangle",225,55,.15,.32);break;
            case "impact":play("noise",2400,210,.22,.62);play("sine",270,64,.14,.22);break;
            case "hurt":play("triangle",320,90,.31,.32);break;
            case "shield":play("sine",880,210,.34,.34);break;
        }
    }
    // Keep only raid-local, already rendered playback buffers. Concurrent events
    // for the same sample share one request and one decoded AudioBuffer.
    function loadClip(id,data){
        if(clips.has(id)){
            const hit=clips.get(id);
            clips.delete(id);clips.set(id,hit);
            return hit.buffer;
        }
        if(clips.size>=64){
            const oldest=clips.keys().next().value;
            clips.get(oldest).controller.abort();
            clips.delete(oldest);
        }
        const controller=new AbortController();
        const timer=setTimeout(()=>controller.abort(),650);
        const buffer=fetch(Lobby.api("/sound"),{method:"POST",headers:{"Content-Type":"application/json"},
            body:JSON.stringify({key:data.key,raid:data.raid,id}),signal:controller.signal})
            .then(async response=>{
                if(!response.ok)throw new Error("Sound expired");
                const pcm=new DataView(await response.arrayBuffer());
                const rate=pcm.getInt32(0,true),n=(pcm.byteLength-4)/2;
                if(rate<8000||rate>24000||n<=0||n>96000||!Number.isInteger(n))throw new Error("Invalid audio");
                const result=context.createBuffer(1,n,rate),samples=result.getChannelData(0);
                for(let i=0;i<n;i++)samples[i]=pcm.getInt16(4+i*2,true)/32768;
                return result;
            }).catch(()=>{
                if(clips.get(id)?.controller===controller)clips.delete(id);
                return null;
            }).finally(()=>clearTimeout(timer));
        clips.set(id,{controller,buffer});
        return buffer;
    }
    async function playMapSound(cue,data,delay){
        const token=generation,start=context.currentTime+delay;
        const buffer=await loadClip(cue.clip,data);
        if(token!==generation||!listening()||playing.size>=18||context.currentTime-start>.26)return;
        const view=previous?.pawn?.view;
        cue=view?.sounds?.find(s=>s.event===cue.event);
        if(!cue)return;
        if(!buffer){
            if(cue.muffledPan==null)sound("impact",cue.x,cue.z,view);
            return;
        }
        const src=context.createBufferSource(),amp=context.createGain(),stereo=context.createStereoPanner();
        const dx=cue.x-view.x,distance=Math.hypot(dx,cue.z-view.z);
        src.buffer=buffer;src.playbackRate.value=cue.pitch;
        stereo.pan.value=Math.max(-.85,Math.min(.85,dx/14));
        amp.gain.value=cue.gain/(1+.085*distance);
        if(cue.muffledPan!=null){
            const filter=context.createBiquadFilter();
            filter.type="lowpass";filter.frequency.value=1350;
            stereo.pan.value=.55*cue.muffledPan;
            src.connect(filter).connect(amp);
        }else src.connect(amp);
        amp.connect(stereo).connect(master);
        src.onended=()=>playing.delete(src);
        playing.add(src);
        src.start(Math.max(context.currentTime,start));
        toggle.title="RimWorld map audio · "+clips.size+" cached";
    }
    function events(data,old){
        const v=data.pawn.view,last=old.pawn.view,ms=data.sampleMs;
        for(const [key,time] of recent)if(ms-time>2500)recent.delete(key);
        // Polling repeats the same frame. Never replay old events on zoom, join or resume.
        function fresh(key,when){
            if(recent.has(key)||when<ms-450||when<old.sampleMs)return false;
            recent.set(key,ms);
            return true;
        }
        const delay=when=>Math.max(0,(when-ms+145)/1000);
        const native=v.sounds??[];
        for(const cue of native){
            const id="n"+cue.event;
            if(recent.has(id)||ms-cue.started>400||last.sounds?.some(s=>s.event===cue.event))continue;
            recent.set(id,ms);
            playMapSound(cue,data,delay(cue.started)).catch(()=>{});
        }
        // Suppress a matching synthetic cue when the game supplied the local sound.
        function fallback(kind,x,z,when=ms){
            if(!native.some(c=>c.muffledPan==null&&Math.abs(c.started-when)<175&&Math.hypot(c.x-x,c.z-z)<1.5))
                sound(kind,x,z,v,delay(when));
        }
        for(const b of v.blasts??[])
            if(fresh("b"+b.started+"/"+b.x+"/"+b.z,b.started))
                fallback(b.emp?"emp":"blast",b.x,b.z,b.started);
        for(const s of v.shots??[])
            if(s.origin&&fresh("s"+s.id+"/"+s.fired,s.fired))
                fallback("shot",s.origin.x,s.origin.z,s.fired);
        if(v.underFire&&!last.underFire)voice("triangle",740,470,.17,.16);
        if((v.rangedHit&&!last.rangedHit)||v.vitals?.health<last.vitals?.health)fallback("hurt",v.x,v.z);
        if(last.vitals?.shield&&!v.vitals?.shield)fallback("shield",v.x,v.z);
        if(v.contacts.length){
            const contacts=new Map(last.contacts.map(p=>[p.id,p.vitals]));
            for(const p of v.contacts){
                const before=contacts.get(p.id);
                if(p.vitals?.health<before?.health)fallback("impact",p.x,p.z);
                if(before?.shield&&p.vitals&&!p.vitals.shield)fallback("shield",p.x,p.z);
            }
        }
        if(!v.objects?.length)return;
        const hp=new Map(last.objects?.map(o=>[o.id,o.hp]));
        const width=Math.sqrt(v.cells.length),radius=(width-1)/2;
        for(const o of v.objects??[]){
            if(o.hp<hp.get(o.id)){
                hp.delete(o.id); // a large object can occupy several visible cells
                fallback("impact",v.x+o.cell%width-radius,v.z+radius-Math.floor(o.cell/width));
            }
        }
    }
    function update(data){
        if(!listening())return;
        try{
            const old=previous;
            if(data.stalled||data.expired||old?.raid!==data.raid||old?.pawn?.id!==data.pawn?.id)reset();
            else if(data.paused&&!old?.paused)reset(false);
            previous=data;
            if(data.stalled||data.paused||data.expired||context.state!=="running")return;
            if(data.queued&&data.open&&!data.decision&&(!old?.open||!old.queued||old.raid!==data.raid))chime(660,990);
            if(!data.pawn?.view)return;
            if(!old?.pawn?.view||old.pawn.id!==data.pawn.id||old.raid!==data.raid){
                if(old)chime(523,784);
                return;
            }
            if(old.phase==="staging"&&data.phase==="assault")chime(392,523);
            if(!old.paused&&!old.stalled&&data.sampleMs>old.sampleMs&&data.sampleMs-old.sampleMs<500)events(data,old);
        }catch{unavailable()}
    }
    return {update,reset,listening};
})();

// The scan is private to the leased pawn. Selection never grants permission to cast.
const Abilities=(()=>{
    const list=()=>scene?.view.abilities??[];
    const active=()=>list().find(a=>"cast/"+a.key===selected);
    const hint={jump:"Choose a clear landing tile",animal:"Choose a highlighted animal",ground:"Choose visible ground · Cone is approximate",enemy:"Choose a visible hostile pawn",
        ally:"Choose a wounded ally · Walk into reach",self:"Use on yourself"};
    let hover,aim,assignment;
    function command(a,t,view){
        if(!a||a.disabled)return null;
        const p=t.contact;
        const distance=Math.hypot((p?.x??t.x)-view.x,(p?.z??t.z)-view.z);
        const result={ability:a.key};
        switch(a.mode){
        case "self":return t.self?result:null;
        case "animal":
            return p&&a.targets?.includes(p.id)?{...result,target:p.id}:null;
        case "jump":
            if(t.self||p||t.cell==="?"||t.cell==="#"||distance===0||distance>a.range)return null;
            return {...result,x:t.x,z:t.z};
        case "ground":
            if(t.self||t.cell==="?"||p?.side==="ally"||Math.hypot(t.x-view.x,t.z-view.z)>a.range||
                (t.x===view.x&&t.z===view.z))return null;
            return {...result,x:t.x,z:t.z};
        case "enemy":
            return p?.side==="enemy"&&distance<=a.range?{...result,target:p.id}:null;
        case "ally":
            return p&&(p.side==="ally"||view.pickups?.some(q=>q.id===p.id&&q.action==="rescue"))?
                {...result,target:p.id}:null;
        default:return null;
        }
    }
    function details(a){
        return [a.description,a.range>0&&a.mode!=="self"&&"Range "+a.range.toFixed(1),
            a.radius>0&&"Radius "+a.radius.toFixed(1),a.warmup>0&&a.warmup+"s warmup",
            a.hemogen>0&&Math.round(a.hemogen*100)+" hemogen",a.disabled].filter(Boolean).join(" · ");
    }
    function remaining(ticks){
        const s=Math.ceil(ticks/60);
        return s>=3600?Math.ceil(s/60)+"m":s>=60?Math.floor(s/60)+"m "+s%60+"s":s+"s";
    }
    function update(data,locked){
        const bar=el("abilities"), token=data.raid+"/"+data.pawn.id;
        if(assignment!==token){
            assignment=token;hover=aim=null;bar.replaceChildren();
            if(selected.startsWith("cast/"))selectOrder("");
        }
        if(selected.startsWith("cast/")&&(!active()||active().disabled||locked))selectOrder("");
        show("abilities",list().length>0);
        for(const button of [...bar.children])if(!list().some(a=>a.key===button.dataset.key))button.remove();
        for(const a of list()){
            let b=[...bar.children].find(n=>n.dataset.key===a.key);
            if(!b){
                b=document.createElement("button");
                b.type="button";b.dataset.key=a.key;
                const image=document.createElement("canvas");
                image.width=image.height=64;image.hidden=true;
                b.append(image,document.createElement("span"),document.createElement("small"));
                b.onpointerenter=()=>{hover=b.dataset.key};
                b.onpointerleave=()=>{hover=null};
                b.onclick=()=>{
                    const current=list().find(v=>v.key===b.dataset.key);
                    if(!current)return;
                    if(b.getAttribute("aria-disabled")==="true"){show("mapHint",true);label("mapHint",details(current));return}
                    if(current.mode==="self")issue("cast",{ability:current.key});
                    else selectOrder(active()===current?"":"cast/"+current.key);
                };
                bar.append(b);
            }
            const [image,name,status]=b.children;
            const icon=GameArt.icon(a.icon);
            image.hidden=!icon;
            if(icon&&image.source!==icon){
                image.source=icon;
                image.getContext("2d").clearRect(0,0,64,64);
                image.getContext("2d").drawImage(icon,0,0);
            }
            b.title=details(a);
            b.setAttribute("aria-disabled",String(!!locked||!!a.disabled));
            b.setAttribute("aria-pressed",String(active()===a));
            name.textContent=a.name;
            status.textContent=[a.maxCharges>0&&a.charges+"/"+a.maxCharges,
                a.ticks>0?(a.disabled?"":"Recharge ")+remaining(a.ticks):a.disabled|| (a.hemogen>0?Math.round(a.hemogen*100)+" hemogen":hint[a.mode].split(" · ")[0])]
                .filter(Boolean).join(" · ");
        }
    }
    // Render the confirmed projection separately from the cursor preview. Stop
    // immediately when a later scan reports a cancellation, landing or completion.
    function projection(ctx,tile){
        const {view,width,camera}=scene,cast=view.casting;
        if(!cast)return;
        ctx.save();
        ctx.fillStyle="rgba(255,193,75,.35)";
        ctx.strokeStyle="#ffda82";ctx.lineWidth=1.3;
        for(const i of cast.cells){
            if(!view.cells[i]||view.cells[i]==="?")continue;
            const x=315+(view.x+i%width-width/2-camera.position.x)*tile;
            const y=315+(camera.position.z-view.z+Math.floor(i/width)-width/2)*tile;
            ctx.fillRect(x,y,tile,tile);ctx.strokeRect(x+.5,y+.5,tile-1,tile-1);
        }
        ctx.restore();
    }
    function progress(ctx,tile){
        const {casting,airborne}=scene.view;
        if(!casting&&!airborne)return;
        const fraction=casting?Math.max(0,Math.min(1,1-casting.left/casting.total)):0;
        const name=airborne?"In flight":casting.name+"  "+Math.floor(fraction*100)+"%";
        ctx.save();
        ctx.font="bold 14px Segoe UI,sans-serif";ctx.textAlign="center";
        const w=ctx.measureText(name).width+22,y=315-Math.max(30,tile*1.2)-32;
        ctx.fillStyle="#091c1ef2";ctx.fillRect(315-w/2,y,w,29);
        ctx.fillStyle="#ffda82";ctx.fillText(name,315,y+18);
        if(casting){
            ctx.fillStyle="#42645d";ctx.fillRect(315-w/2,y+25,w,4);
            ctx.fillStyle="#ffcf66";ctx.fillRect(315-w/2,y+25,w*fraction,4);
        }
        ctx.restore();
    }
    function draw(ctx,tile){
        projection(ctx,tile);
        const a=active()||list().find(v=>v.key===hover);
        if(!a||a.disabled||scene.view.airborne)return;
        const {view,camera}=scene;
        const x=315+(view.x-camera.position.x)*tile,y=315+(camera.position.z-view.z)*tile;
        ctx.save();
        ctx.strokeStyle="#ffcf66";ctx.lineWidth=1.6;
        if(a.range>0||a.radius>0){
            ctx.setLineDash([5,4]);
            ctx.beginPath();ctx.arc(x,y,(a.radius||a.range)*tile,0,Math.PI*2);ctx.stroke();
            ctx.setLineDash([]);
        }
        if(a.mode==="ground"&&aim&&active()){
            const angle=Math.atan2(view.z-aim.z,aim.x-view.x);
            ctx.translate(x,y);ctx.rotate(angle);
            ctx.fillStyle=command(a,aim,view)?"#ffbf4255":"#ff605855";
            ctx.beginPath();ctx.moveTo(0,0);ctx.lineTo(tile*a.range,-1.5*tile);
            ctx.lineTo(tile*a.range,1.5*tile);ctx.closePath();ctx.fill();ctx.stroke();
        }else if(a.mode==="jump"&&aim&&active()){
            const tx=315+(aim.x-camera.position.x)*tile,ty=315+(camera.position.z-aim.z)*tile;
            ctx.strokeStyle=command(a,aim,view)?"#a2edc9":"#ff7966";
            ctx.beginPath();ctx.moveTo(x,y);ctx.lineTo(tx,ty);ctx.stroke();
            ctx.strokeRect(tx-tile/2,ty-tile/2,tile,tile);
        }else if(a.mode==="enemy"||a.mode==="ally"||a.mode==="animal"){
            for(const contact of view.contacts){
                if(!command(a,{contact},view))continue;
                const p=scene.contacts.get(contact.id).position;
                ctx.beginPath();ctx.arc(315+(p.x-camera.position.x)*tile,315+(camera.position.z-p.z)*tile,
                    Math.max(7,tile*.7),0,Math.PI*2);ctx.stroke();
            }
        }
        ctx.restore();
    }
    function target(t){
        if(!selected.startsWith("cast/"))return false;
        const a=active(),args=command(a,t,scene.view);
        if(args)issue("cast",args);
        else label("mapHint","Invalid target · "+(hint[a?.mode]||"Choose another ability"));
        return true;
    }
    function choices(t){
        return list().map(a=>[a.name,command(a,t,scene.view)]).filter(([,args])=>args);
    }
    return {update,draw,progress,target,choices,command,remaining,aim:t=>{aim=t},
        prompt:()=>active()?active().name+" · "+hint[active().mode]:null};
})();

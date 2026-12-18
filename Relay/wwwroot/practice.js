// One fixed practice render per tab. Gameplay can continue in illustrated
// mode while it downloads or if the browser cannot decode the atlas.
let practiceArt=null,practiceLoad=false;
async function loadPracticeArt(viewer){
    if(practiceArt||practiceLoad)return;
    practiceLoad=true;
    try{
        const response=await fetch(Lobby.api("/practice"),{method:"POST",headers:{"X-VA-Viewer":viewer},signal:AbortSignal.timeout(10000)});
        if(!response.ok)throw Error("Practice image unavailable");
        const atlas=await createImageBitmap(await response.blob());
        if(atlas.width!==1280||atlas.height!==1216)throw Error("Invalid practice image");
        const sprites=Array.from({length:9},(_,i)=>{
            const canvas=document.createElement("canvas");
            canvas.width=canvas.height=128;
            canvas.getContext("2d").drawImage(atlas,i*128,1088,128,128,0,0,128,128);
            return canvas;
        });
        practiceArt={atlas,sprites};
    }catch(error){console.warn("Using illustrated practice terrain",error)}
    finally{practiceLoad=false}
    if(practiceArt&&practice){practice.invalidate();drawPractice()}
}

// 34 cells square, padded north and east for the odd-sized camera grid.
// The strip to the right of the map contains bare floor for breaches.
function paintPractice(canvas,field){
    canvas.width=canvas.height=1120;
    const c=canvas.getContext("2d"),atlas=practiceArt.atlas;
    c.fillStyle="#08181a";c.fillRect(0,0,1120,1120);
    c.drawImage(atlas,0,0,1088,1088,0,32,1088,1088);
    for(const {x,z} of field.removed){
        c.drawImage(atlas,1088+(x-14)*32,(19-z)*32,32,32,x*32,(34-z)*32,32,32);
    }
    if(!field.removed.some(w=>w.door)){
        c.save();c.translate(19*32,17*32);c.scale(32/48,32/48);
        Colony.decor(c,"D",1);c.restore();
    }
}

// One local field per tab. Keep fractional world coordinates separate from
// integer cells used for targeting. Practice never owns a relay session key.
function practiceField(){
    const me={x:22,z:15,facing:3},speed=4.6;
    const enemy={id:2,x:20,z:18,name:"Sage",side:"enemy",kind:"Colonist",facing:3,equipped:"Unarmed",hp:100};
    const walls=[];
    for(let z=15;z<=19;z++)for(let x=14;x<=19;x++){
        if(x!==14&&x!==19&&z!==15&&z!==19)continue;
        const door=x===19&&z===17,hp=door?104:195;
        walls.push({x,z,hp,maxHp:hp,id:z*100+x,door,name:door?"Wooden door":"Wooden wall"});
    }
    const trees=new Set([49,61,122,158,197,241,283,315,319,327,331,339,347,406,410,415,450,476,568,586,623,662,671,702,711,720,746,755,756,819,894,899,918,932,954,970,993,995,1001,1002,1040,1042,1071,1088,1102,1133,1160,1166,1170]);
    const cell=p=>({x:Math.round(p.x),z:Math.round(p.z)});
    const distance=(a,b)=>Math.hypot(a.x-b.x,a.z-b.z);
    const wallAt=p=>walls.find(w=>w.hp>0&&w.x===p.x&&w.z===p.z);
    const inside=p=>p.x>=0&&p.x<=33&&p.z>=0&&p.z<=33;
    const free=p=>inside(p)&&!wallAt(p)&&(!enemy.hp||distance(p,enemy)>0);
    let route=[],action=null,shot=null,last=null,dirty=true,background=null;
    let result="Click ground to move or Sage to attack. Right-click a wooden wall to set fire.";
    function face(p){
        const dx=p.x-me.x,dz=p.z-me.z;
        if(dx||dz)me.facing=Math.abs(dx)>Math.abs(dz)?dx>0?1:3:dz>0?0:2;
    }
    // Trace the cells crossed by a segment, including both sides of a
    // diagonal corner. Movement and shooting use the same wall geometry.
    function clear(a,b,shoot=false){
        let prev=cell(a);
        const steps=Math.ceil(distance(a,b)*8);
        const blocked=p=>shoot?!!wallAt(p):!free(p);
        for(let i=1;i<=steps;i++){
            const next=cell({x:a.x+(b.x-a.x)*i/steps,z:a.z+(b.z-a.z)*i/steps});
            if(next.x===prev.x&&next.z===prev.z)continue;
            if(next.x!==prev.x&&next.z!==prev.z&&
                (blocked({x:prev.x,z:next.z})||blocked({x:next.x,z:prev.z})))return false;
            if(shoot&&next.x===b.x&&next.z===b.z)return true;
            if(blocked(next))return false;
            prev=next;
        }
        return true;
    }
    function path(goal){
        if(goal(me))return [];
        const start=cell(me),queue=[{...start,cost:0,path:[]}],seen=new Set();
        while(queue.length){
            queue.sort((a,b)=>b.cost-a.cost);
            const p=queue.pop(),id=p.z*35+p.x;
            if(seen.has(id))continue;
            seen.add(id);
            if(goal(p)){
                const points=[start,...p.path],compact=[];
                let from=me;
                while(points.length){
                    let i=points.length-1;
                    while(i>0&&!clear(from,points[i]))i--;
                    from=points[i];
                    if(distance(compact.at(-1)??me,from)>.0001)compact.push(from);
                    points.splice(0,i+1);
                }
                return compact;
            }
            for(let dx=-1;dx<=1;dx++)for(let dz=-1;dz<=1;dz++){
                const q={x:p.x+dx,z:p.z+dz};
                if(!free(q)||seen.has(q.z*35+q.x)||!clear(p,q))continue;
                queue.push({...q,cost:p.cost+Math.hypot(dx,dz),path:[...p.path,q]});
            }
        }
        return null;
    }
    function order(kind,args={},now=performance.now()){
        route=[];action=null;dirty=true;last=now;
        if(kind==="hold"){result="Holding position";return}
        if(kind==="move"){
            const plan=free(args)&&path(p=>distance(p,args)<.001);
            if(plan)route=plan;
            result=!plan?"No path to target":route.length?"Moving":"Holding position";
            return;
        }
        const target=enemy.hp&&args.target===enemy.id?enemy:walls.find(w=>w.id===args.target&&w.hp>0);
        if(!target||kind==="ignite"&&(target===enemy||target.door||target.burning)){result="Target unavailable";return}
        const fire=kind==="ignite",ranged=kind==="attack"||kind==="shootObject";
        const plan=path(p=>distance(p,target)<=(ranged?12:1.42)&&clear(p,target,true));
        if(!plan){result="No path to target";return}
        route=plan;
        action={target,fire,ranged,at:null};
        result=route.length?"Moving into range":"";
    }
    function hit(target){
        if(!target.hp)return;
        target.hp=Math.max(0,target.hp-50);
        if(!target.hp){
            if(action?.target===target){action=null;route=[]}
            if(target!==enemy)background=null;
            result=target===enemy?"Sage defeated. Try setting fire to a wall or restart practice.":target.name+" destroyed";
        }else result=target===enemy?"Sage wounded · 50% health":target.name+" hit";
        dirty=true;
    }
    function advance(now){
        // Bound catch-up after background tabs and long frames.
        let remaining=Math.min(50,Math.max(0,now-(last??now)))*speed/1000;
        last=now;
        const before=cell(me);
        while(route.length&&remaining>0){
            const to=route[0],d=distance(me,to);
            face(to);
            if(d<=remaining){
                me.x=to.x;me.z=to.z;
                remaining-=d;route.shift();
                if(!route.length&&!action)result="Holding position";
                dirty=true;
            }else{
                me.x+=(to.x-me.x)*remaining/d;
                me.z+=(to.z-me.z)*remaining/d;
                break;
            }
        }
        if(distance(before,cell(me)))dirty=true;
        if(shot&&now>=shot.impact){
            hit(shot.target);shot=null;dirty=true;
        }
        if(!route.length&&action){
            const {target,fire,ranged}=action;
            face(target);
            if(action.at==null){
                action.at=now+(fire?550:ranged?360:210);
                result=fire?"Lighting wooden wall…":ranged?"Aiming…":"Melee attack";
                dirty=true;
            }else if(now>=action.at&&!shot){
                action.at=now+(ranged?1000:630);
                if(fire){
                    target.burning=true;action=null;result="Wooden wall ignited";
                }else if(ranged){
                    const flight=Math.max(110,distance(me,target)*34);
                    const trail=Array.from({length:9},(_,i)=>({x:me.x+(target.x-me.x)*i/8,z:me.z+(target.z-me.z)*i/8,ms:now+flight*i/8,start:i===0}));
                    shot={target,impact:now+flight,trace:{id:Math.round(now),source:1,fired:now,trail}};
                    result="Firing";
                }else hit(target);
                dirty=true;
            }
        }
        return dirty;
    }
    function terrain(center){
        let cells="",landscape="";
        for(let z=center.z+17;z>=center.z-17;z--)for(let x=center.x-17;x<=center.x+17;x++){
            const p={x,z},wall=wallAt(p);
            const tile=!inside(p)?"?":wall?.door?"D":wall?"#":".";
            cells+=tile;
            landscape+=wall?.door?"D":wall?"W":tile==="."?(trees.has(z*35+x)?"T":x>=14&&x<=19&&z>=15&&z<=19?"c":"g"):tile;
        }
        return {...center,cells,landscape,sight:cells};
    }
    function frame(now){
        dirty=false;
        const center=cell(me),objects=[],effects=[];
        const visible=p=>Math.abs(p.x-center.x)<=17&&Math.abs(p.z-center.z)<=17;
        for(const w of walls){
            if(!w.hp||!visible(w))continue;
            const index=(center.z+17-w.z)*35+w.x-center.x+17;
            objects.push({cell:index,id:w.id,hp:w.hp,maxHp:w.maxHp,name:w.name,melee:true,ranged:true,ignite:!w.door&&!w.burning});
            if(w.burning)effects.push({cell:index,fire:110,gas:0});
        }
        const contacts=enemy.hp&&visible(enemy)?[{...enemy,vitals:{health:enemy.hp,wounded:enemy.hp<100}}]:[];
        const view={...terrain(center),facing:me.facing,objects,effects,contacts,shots:shot?[shot.trace]:[],
            equipped:"Bolt-action rifle",rangedWeapon:true};
        background??={...terrain({x:17,z:17}),removed:walls.filter(w=>!w.hp)};
        return {raid:"practice",localField:background,phase:"assault",objective:"Practice",sampleMs:now,pawn:{id:1,name:"Finch",status:"Healthy",view,result}};
    }
    function drawRoute(ctx,tile){
        if(!route.length)return;
        ctx.save();
        ctx.translate(315,315);
        ctx.beginPath();
        ctx.moveTo(0,0);
        let x,z;
        for(const p of route){
            x=(p.x-me.x)*tile;z=(me.z-p.z)*tile;
            ctx.lineTo(x,z);
        }
        ctx.setLineDash([3,6]);
        ctx.lineWidth=2;
        ctx.strokeStyle="#ffe29bbc";
        ctx.stroke();
        ctx.setLineDash([]);
        ctx.beginPath();
        ctx.arc(x,z,tile*.28,0,2*Math.PI);
        ctx.fillStyle="#ffdb6838";
        ctx.fill();
        ctx.strokeStyle="#ffdb68";
        ctx.stroke();
        ctx.restore();
    }
    return {invalidate(){background=null;dirty=true},frame,order,advance,drawRoute,position:me,get moving(){return route.length>0},
        get active(){return !!(route.length||action||shot)}};
}

// Live annotations use the same camera and delayed clock as moving pawns.
const Battle=(()=>{
    const tau=Math.PI*2;
    const colours={Idle:"#bbd1cb",Tracking:"#ffcd60",Firing:"#ff7857",Offline:"#99a4ab"};
    function condition(v,showHealth=false){
        if(!v)return "";
        return [showHealth&&v.health+"% health",v.bleeding?"Bleeding":v.wounded?"Wounded":"",
            v.shield&&"Shield active"].filter(Boolean).join(" · ");
    }
    function update({view}){
        const stats=document.getElementById("condition");
        const text=condition(view.vitals);
        if(text!==stats.textContent)stats.textContent=text;
        stats.classList.toggle("bleeding",!!view.vitals?.bleeding);
        const key=document.getElementById("activity");
        const parts=[];
        if(view.bubbles?.length||view.vitals?.shield||view.contacts.some(p=>p.vitals?.shield))parts.push("◯ Shield");
        if(view.turrets?.length)parts.push("⬡ Turret");
        const all=[view,...view.contacts];
        if(all.some(p=>p.vitals?.wounded||p.vitals?.bleeding))parts.push("▬ Health");
        if(all.some(p=>p.vitals?.bleeding))parts.push("Drop = bleeding");
        const description=parts.join("   ");
        if(description!==key.textContent)key.textContent=description;
        key.hidden=!description;
    }
    function disk(c,x,y,r,fill,edge,line=1.5){
        c.beginPath();c.arc(x,y,r,0,tau);
        if(fill){c.fillStyle=fill;c.fill()}
        if(edge){c.lineWidth=line;c.strokeStyle=edge;c.stroke()}
    }
    // A single path of contiguous sight runs clips all area effects, even when
    // the camera is between grid cells. No second pass over the terrain artwork.
    let mask,grid;
    function clipSight(c,scene,tile){
        const {width,view,camera}=scene;
        if(grid!==view.cells){
            grid=view.cells;
            mask=new Path2D();
            for(let y=0;y<width;y++){
                let x=0;
                while(x<width){
                    if(grid[y*width+x]==="?"){x++;continue}
                    const start=x++;
                    while(x<width&&grid[y*width+x]!=="?")x++;
                    mask.rect(start-width/2,y-width/2,x-start,1);
                }
            }
        }
        const original=c.getTransform();
        c.translate(315+(view.x-camera.position.x)*tile,315+(camera.position.z-view.z)*tile);
        c.scale(tile,tile);
        c.clip(mask);
        c.setTransform(original);
    }
    function field(c,r){
        const gradient=c.createRadialGradient(0,0,0,0,0,r);
        gradient.addColorStop(0,"#74faff09");
        gradient.addColorStop(.88,"#68e6ff25");
        gradient.addColorStop(1,"#46cdff62");
        disk(c,0,0,r,gradient,"#7ceeff",2);
        c.setLineDash([6,6]);
        disk(c,0,0,r-3,null,"#ccffff94",1);
        c.setLineDash([]);
    }
    // Cache the soft-edged sprites. Spread them with fixed offsets so sparks
    // follow the same paths while the camera moves or the viewer changes zoom.
    function plume(core,mid,edge){
        const image=document.createElement("canvas");
        image.width=image.height=96;
        const c=image.getContext("2d"),g=c.createRadialGradient(48,48,0,48,48,48);
        g.addColorStop(0,core);g.addColorStop(.54,mid);g.addColorStop(1,edge+"00");
        c.fillStyle=g;c.fillRect(0,0,96,96);
        return image;
    }
    const embers=plume("#fff692","#ff7318ed","#d6380b");
    const ash=plume("#675952d6","#554641a1","#493735");
    function flash(c,r,age,emp){
        const u=age/780,front=r*(1-(1-Math.min(1,u*1.6))**3);
        const colour=emp?"#79e8ff":"#ffac45";
        c.save();
        c.globalAlpha=(1-u)**1.5;
        if(!emp){
            for(let i=0;i<12;i++){
                const offset=front*(.34+.26*Math.sin(i*17));
                const w=r*(.2+.54*u+.19*Math.cos(i*21));
                const x=offset*Math.cos(i*2.4),y=offset*Math.sin(i*2.4)-r*u*.25;
                c.globalAlpha=(1-u)*Math.min(1,u*6);
                c.drawImage(ash,x-w,y-w,2*w,2*w);
                c.globalAlpha=Math.max(0,1-u*1.5);
                c.drawImage(embers,x-w,y-w,2*w,2*w);
            }
            c.globalAlpha=(1-u)**1.5;
        }
        const glow=c.createRadialGradient(0,0,0,0,0,r);
        glow.addColorStop(0,emp?"#f2ffff":"#fff9cb");
        glow.addColorStop(.32,colour+"dc");
        glow.addColorStop(1,colour+"00");
        disk(c,0,0,r,glow);
        c.lineCap="round";
        if(emp){
            disk(c,0,0,front,null,colour,Math.min(6,r*.06));
            c.strokeStyle="#ebffff";c.lineWidth=1.8;
            c.beginPath();
            for(let i=0;i<=72;i++){
                const a=i*tau/72,d=front*(.82+.09*Math.sin(i*39+age*.037));
                c.lineTo(Math.cos(a)*d,Math.sin(a)*d);
            }
            c.stroke();
        }else{
            for(let i=0;i<27;i++){
                const d=front*(.52+.54*Math.abs(Math.sin(i*17)));
                c.rotate(2.4);
                c.strokeStyle=i%3?"#fff9bf":"#ff9c2e";
                c.lineWidth=1.2+i%3*.6;
                c.beginPath();c.moveTo(0,d*(.95-.32*Math.cos(i)**2));c.lineTo(0,d);c.stroke();
            }
        }
        c.restore();
    }
    function turret(c,t,tile,time){
        const ink=colours[t.state]||colours.Idle,r=Math.min(25,Math.max(7,tile*.45));
        c.save();
        c.rotate(t.angle*Math.PI/180);
        c.beginPath();
        for(let i=0;i<6;i++)c.lineTo(r*Math.cos(i*tau/6),r*Math.sin(i*tau/6));
        c.closePath();c.fillStyle="#152025";c.fill();
        c.lineWidth=2;c.strokeStyle=ink;c.stroke();
        c.fillStyle=ink;c.fillRect(-r*.15,-r*1.55,r*.3,r*1.55);
        disk(c,0,0,r*.57,"#47585b",ink);
        if(t.state==="Firing"){
            const pulse=.6+.2*Math.sin(time*.04);
            disk(c,0,-r*1.7,r*pulse,"#ff7423bf");
            disk(c,0,-r*1.7,r*.32,"#fff7b9");
        }
        c.restore();
        if(tile>=23){
            c.font="bold 11px 'Segoe UI',sans-serif";
            const w=c.measureText(t.state).width+10;
            c.fillStyle="#091618ed";c.beginPath();c.roundRect(-w/2,r+3,w,15,4);c.fill();
            c.fillStyle=ink;c.textAlign="center";c.textBaseline="middle";c.fillText(t.state,0,r+10);
        }
    }
    function draw(c,scene,time,tile){
        const {view,contacts,camera}=scene;
        const bursts=scene.stalled?[]:view.blasts??[];
        const at=(p,paint)=>{
            c.save();
            c.translate(315+(p.x-camera.position.x)*tile,315+(camera.position.z-p.z)*tile);
            paint();
            c.restore();
        };
        if(view.bubbles?.length||bursts.length){
            c.save();
            clipSight(c,scene,tile);
            for(const b of view.bubbles??[]){
                const pos=b.pawn===scene.id?camera.position:contacts.get(b.pawn)?.position??b;
                at(pos,()=>field(c,Math.max(5,b.radius*tile)));
            }
            for(const b of bursts){
                const age=time-b.started;
                if(age>=0&&age<780)at(b,()=>flash(c,Math.max(9,b.radius*tile),age,b.emp));
            }
            c.restore();
        }
        for(const t of view.turrets??[])at(t,()=>turret(c,t,tile,time));
        return bursts.some(b=>time-b.started<780)||view.turrets?.some(t=>t.state==="Firing");
    }
    function size(tile,illustrated){
        return illustrated?Math.max(16,Math.min(61,tile*1.17)):Math.min(27,Math.max(14,tile));
    }
    function shield(c,p,tile,illustrated){
        if(!p.vitals?.shield)return;
        const s=size(tile,illustrated);
        c.save();
        c.translate(0,illustrated?-s*.19:0);
        disk(c,0,0,s*.77,"#63f0ff30","#76e8ff",1.8);
        c.beginPath();c.arc(0,0,s*.69,3.7,4.85);c.lineWidth=2;c.strokeStyle="#d3ffff";c.stroke();
        c.restore();
    }
    function injury(c,p,tile,illustrated){
        const v=p.vitals;
        if(!v||(!v.wounded&&!v.bleeding&&v.health>=100&&p.side!=="down"))return;
        const s=size(tile,illustrated),w=Math.min(32,Math.max(12,s*.7));
        c.save();
        const above=illustrated?(p.facing===0?1.12:.87):.82;
        c.translate(0,-s*above-4);
        c.fillStyle="#201719";c.fillRect(-w/2-1,-3,w+2,6);
        c.fillStyle=v.bleeding||v.health<40?"#ff665c":"#ffc259";
        c.fillRect(-w/2,-2,w*v.health/100,4);
        if(v.bleeding){
            c.translate(w/2+6,0);
            c.beginPath();c.moveTo(0,-7);c.bezierCurveTo(1,-4,5,0,4,3);
            c.bezierCurveTo(2,8,-4,6,-4,2);c.quadraticCurveTo(-4,-1,0,-7);
            c.fillStyle="#ff4949";c.strokeStyle="#37181a";c.lineWidth=1.4;c.stroke();c.fill();
        }
        c.restore();
    }
    return {condition,update,draw,shield,injury};
})();

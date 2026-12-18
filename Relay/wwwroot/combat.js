// Replay only the portion of each flight actually observed by this viewer.
const Combat=(()=>{
    function sources(view){
        const result=new Map();
        for(const s of view.shots??[])
            if(s.incoming&&s.source!=null&&s.origin)result.set(s.source,s);
        return result;
    }

    function cues(scene,time){
        const result=new Map();
        for(const shot of scene.view.shots??[]){
            if(shot.source==null||time<shot.fired||time-shot.fired>520)continue;
            const [a,b]=shot.trail;
            if(!a||!b||b.start||a.ms-shot.fired>90)continue;
            result.set(shot.source,{angle:Math.atan2(a.z-b.z,b.x-a.x),age:time-shot.fired});
        }
        return result;
    }

    function equipment(c,p,cue){
        if(p.side==="down"||!p.equipped||p.equipped==="Unarmed")return;
        const image=p.practiceArt?.sprites[8]??GameArt.gear(p.id);
        if(!image)return;
        const facing=p.facing??2;
        const direction=cue?.angle??[-1.12,.28,.85,Math.PI-.28][facing];
        c.save();
        c.translate(!cue&&facing===0?15:0,6);
        c.rotate(direction);
        if(Math.cos(direction)<0)c.scale(1,-1);
        c.translate(cue?23:17,0);
        c.drawImage(image,-32,-32,64,64);
        c.restore();
    }

    function draw(ctx,scene,time,tile){
        const {view,camera,contacts}=scene;
        const screen=p=>[315+(p.x-camera.position.x)*tile,315+(camera.position.z-p.z)*tile];
        let active=false;
        ctx.save();
        ctx.lineCap="round";
        for(const shot of view.shots??[]){
            const points=shot.trail;
            if(!points.length||time-points.at(-1).ms>40)continue;
            active=true;
            let head,angle;
            for(let i=0;i<points.length;i++){
                const b=points[i],a=points[i-1];
                if(b.start||!a){
                    if(time<b.ms)break;
                    head=b;
                    angle=undefined;
                    continue;
                }
                // A north-facing game image rotates clockwise on the canvas.
                if(a.x!==b.x||a.z!==b.z)angle=Math.atan2(b.x-a.x,b.z-a.z);
                if(time>=b.ms){head=b;continue}
                const fraction=(time-a.ms)/(b.ms-a.ms);
                head={x:a.x+(b.x-a.x)*fraction,z:a.z+(b.z-a.z)*fraction,ms:time};
                break;
            }
            if(!head||time-head.ms>=40)continue;
            const [x,y]=screen(head);
            const sprite=GameArt.projectile(shot.sprite);
            ctx.save();
            ctx.translate(x,y);
            ctx.rotate(angle??0);
            ctx.globalAlpha=1-(time-head.ms)/40;
            if(sprite&&angle!=null){
                const span=tile*sprite.info.projectileSpan;
                ctx.drawImage(sprite.canvas,-span/2,-span/2,span,span);
            }else{
                // Simulations and custom renderers use a short mark without a glowing trail.
                const length=angle==null?1.3:Math.min(5,Math.max(2,tile*.12));
                ctx.strokeStyle=shot.incoming?"#ff9065":shot.source===scene.id?"#8ef6ed":"#ffe59c";
                ctx.lineWidth=1.15;
                ctx.beginPath();ctx.moveTo(0,-length/2);ctx.lineTo(0,length/2);ctx.stroke();
            }
            ctx.restore();
        }
        // Mark every known source. An edge chevron points to visible contacts beyond the zoom crop.
        for(const [id,shot] of scene.sources){
            const [x,y]=screen(contacts.get(id)?.position??shot.origin);
            const scale=Math.max(Math.abs(x-315),Math.abs(y-315))/295;
            ctx.save();
            ctx.strokeStyle="#ff744e";ctx.fillStyle="#ff9063";ctx.lineWidth=2.5;
            if(scale>1){
                const ax=315+(x-315)/scale,ay=315+(y-315)/scale;
                ctx.translate(ax,ay);ctx.rotate(Math.atan2(y-315,x-315));
                ctx.beginPath();ctx.moveTo(11,0);ctx.lineTo(-6,-9);ctx.lineTo(-2,0);ctx.lineTo(-6,9);
                ctx.closePath();ctx.strokeStyle="#381c16";ctx.stroke();ctx.fill();
            }else{
                const radius=Math.max(14,Math.min(38,tile*.78));
                ctx.beginPath();
                for(let i=0;i<4;i++){
                    const start=(i+.12)*Math.PI/2;
                    ctx.moveTo(x+Math.cos(start)*radius,y+Math.sin(start)*radius);
                    ctx.arc(x,y,radius,start,start+1.15);
                }
                ctx.stroke();
            }
            ctx.restore();
        }
        ctx.restore();
        return active;
    }
    return {draw,equipment,cues,sources};
})();

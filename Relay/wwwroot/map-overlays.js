// Coarse directions are the only information sent for unseen colonists.
// Visible contacts beyond the current zoom crop need the same treatment.
const MapOverlays=(()=>{
    const compass="N NNE NE ENE E ESE SE SSE S SSW SW WSW W WNW NW NNW".split(" ");
    const names=["Smoke","Toxic gas","Rot stink","Deadlife dust","Fire"];
    const colours=["#e0e6ee","#9ce14d","#c39a56","#cc8ff3","#ff913b"];
    let lastMask, lastHazards;

    function directions({view,span}){
        let mask=view.bearings||0;
        for(const p of view.contacts){
            if(p.kind!=="Colonist"||p.side!=="enemy")continue;
            const dx=p.x-view.x,dz=p.z-view.z;
            if(Math.max(Math.abs(dx),Math.abs(dz))<span/2)continue;
            mask|=1<<(Math.round(Math.atan2(dx,dz)*8/Math.PI)&15);
        }
        if(mask===lastMask)return;
        lastMask=mask;
        const ring=document.getElementById("bearings"),key=document.getElementById("bearingKey");
        ring.replaceChildren();
        const labels=[];
        for(let i=0;i<16;i++){
            if(!(mask&(1<<i)))continue;
            const angle=i*Math.PI/8,dx=Math.sin(angle),dy=-Math.cos(angle);
            const scale=1/Math.max(Math.abs(dx),Math.abs(dy));
            const arrow=document.createElement("i");
            arrow.style.left=(50+50*dx*scale)+"%";
            arrow.style.top=(50+50*dy*scale)+"%";
            arrow.style.transform="translate(-50%,-50%) rotate("+angle+"rad) translateY(-9px)";
            ring.append(arrow);
            labels.push(compass[i]);
        }
        key.hidden=!mask;
        key.textContent=mask?"▲ Colonists · Approx. "+labels.join(", "):"";
    }

    function update(scene){
        directions(scene);
        const {view,width}=scene;
        let present=0,here=0;
        for(const e of view.effects??[]){
            let bits=e.fire?16:0;
            for(let i=0;i<4;i++)if((e.gas>>>(8*i))&255)bits|=1<<i;
            present|=bits;
            if(e.cell===(width*width-1)/2)here|=bits;
        }
        const flags=(here<<5)|present;
        if(lastHazards===flags)return;
        lastHazards=flags;
        const legend=document.getElementById("hazards");
        legend.hidden=!present;
        legend.replaceChildren();
        names.forEach((name,i)=>{
            if(!(present&(1<<i)))return;
            const tag=document.createElement("span");
            tag.style.setProperty("--colour",colours[i]);
            const inside=here&(1<<i);
            tag.textContent=inside?name+" here":name;
            tag.classList.toggle("here",!!inside);
            legend.append(tag);
        });
    }

    // Reuse soft cloud stamps. Cell-relative seeds keep the texture still while the map scrolls.
    const stamps=colours.map(colour=>{
        const stamp=document.createElement("canvas");
        stamp.width=stamp.height=64;
        const c=stamp.getContext("2d"),g=c.createRadialGradient(32,32,0,32,32,32);
        g.addColorStop(0,colour);
        g.addColorStop(.45,colour+"bb");
        g.addColorStop(1,colour+"00");
        c.fillStyle=g;
        c.fillRect(0,0,64,64);
        return stamp;
    });
    function draw(ctx,{view,width,camera,span,ms},tile){
        if(!view.effects?.length)return;
        const radius=(width-1)/2;
        const dx=view.x-camera.position.x,dz=camera.position.z-view.z;
        const visible=[];
        const area=new Path2D();
        for(const e of view.effects){
            const col=e.cell%width-radius,row=Math.floor(e.cell/width)-radius;
            if(Math.max(Math.abs(col+dx),Math.abs(row+dz))>span/2+1||view.cells[e.cell]==="?")continue;
            const x=315+(col+dx)*tile,y=315+(row+dz)*tile;
            visible.push({x,y,e,seed:(view.x+col)*79+(view.z-row)*131});
            area.rect(x-tile/2,y-tile/2,tile,tile);
        }
        if(!visible.length)return;
        ctx.save();
        ctx.clip(area);
        for(const {x,y,e,seed} of visible){
            for(let i=0;i<4;i++){
                const density=(e.gas>>>(8*i))&255;
                if(!density)continue;
                const puff=stamps[i],s=tile*1.85;
                ctx.globalAlpha=.14+.46*Math.sqrt(density/255);
                ctx.drawImage(puff,x-s/2,y-s/2,s,s);
                ctx.drawImage(puff,x+tile*(Math.sin(seed+i)*.3-.5),y+tile*(Math.cos(seed)*.3-.5),tile,tile);
            }
        }
        ctx.globalAlpha=1;
        for(const {x,y,e,seed} of visible){
            if(!e.fire)continue;
            const flicker=Math.sin(seed+ms*.017);
            const size=tile*(.48+Math.min(1,e.fire/150)*.44);
            ctx.save();
            ctx.translate(x,y+size*.47);
            ctx.scale(size,size);
            ctx.drawImage(stamps[4],-.8,-1.25,1.6,1.6);
            ctx.fillStyle="#ff6318";
            ctx.beginPath();
            ctx.moveTo(0,0);
            ctx.bezierCurveTo(-.53,0,-.35,-.58,-.15,-.75);
            ctx.lineTo(-.1,-.48);
            ctx.quadraticCurveTo(.12,-.7,.08+.1*flicker,-1);
            ctx.bezierCurveTo(.3,-.8,.64,0,0,0);
            ctx.fill();
            ctx.fillStyle="#fff198";
            ctx.beginPath();
            ctx.moveTo(0,-.58+.06*flicker);
            ctx.bezierCurveTo(.55,.16,-.49,.16,0,-.58+.06*flicker);
            ctx.fill();
            ctx.restore();
        }
        ctx.restore();
    }
    return {update,draw};
})();

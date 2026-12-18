// Original canvas artwork. All placement and visual variation are anchored to world cells.
const Colony=(()=>{
    const ink="#271f1b", fog="#1e2528";
    const paths=new Map();
    function fill(c,color,line=0,stroke=ink){
        c.fillStyle=color;c.fill();
        if(line){c.lineWidth=line;c.strokeStyle=stroke;c.stroke()}
    }
    function shape(c,d,color,line=0,stroke=ink){
        if(!paths.has(d))paths.set(d,new Path2D(d));
        const path=paths.get(d);
        c.fillStyle=color;c.fill(path);
        if(line){c.strokeStyle=stroke;c.lineWidth=line;c.stroke(path)}
    }
    function oval(c,x,y,w,h,color,line=0,stroke=ink,angle=0){
        c.beginPath();c.ellipse(x,y,w,h,angle,0,Math.PI*2);fill(c,color,line,stroke);
    }
    function rect(c,x,y,w,h,color){
        c.fillStyle=color;c.fillRect(x,y,w,h);
    }
    function shade(color,percent){
        const n=parseInt(color.slice(1),16);
        const adjust=v=>Math.round(percent<0?v*(1+percent):v+(255-v)*percent);
        return "rgb("+[adjust(n>>16),adjust(n>>8&255),adjust(n&255)].join(",")+")";
    }
    function seed(x,z){
        let n=Math.imul(x,25783)^Math.imul(z,1327217885);
        n=Math.imul(n^(n>>>16),0x45d9f3b);
        return (n^(n>>>16))>>>0;
    }
    function random(n){
        return ()=>((n=Math.imul(1664525,n)+1013904223>>>0)/4294967296);
    }

    // Cache small painted ground swatches. Draw trees and walls in a second pass.
    const atlas=new Map();
    const ground={g:"#8b9151",d:"#a68b62",v:"#928676",m:"#716746",w:"#4d8586",s:"#d3b67f",
        f:"#96948b",p:"#a87c50",c:"#7c5c3e"};
    function swatch(code,variant){
        const key=code+variant;
        if(atlas.has(key))return atlas.get(key);
        const t=document.createElement("canvas");t.width=t.height=64;
        const c=t.getContext("2d"),r=random(variant*517+code.charCodeAt(0));
        c.scale(64/48,64/48);
        rect(c,0,0,48,48,ground[code]);
        for(let i=0;i<95;i++){
            const w=i<15?5+r()*14:.5+r()*2;
            oval(c,48*r(),48*r(),w,w*(.16+r()*.6),r()<.5?"#3528100c":"#ffebbb12");
        }
        if(code==="p"){
            for(let j=0;j<4;j++){
                rect(c,0,12*j,48,1.4,"#4b3528");
                rect(c,0,12*j+1,48,1,"#e7b66f");
                rect(c,Math.floor(r()*40),j*12,1.5,12,"#584128");
                for(let i=0;i<5;i++)rect(c,r()*48,j*12+2+r()*8,4+r()*16,.6,"#66442f80");
            }
        }else if(code==="f"){
            rect(c,0,0,48,2,"#5e594c");rect(c,0,0,2,48,"#5e594c");
            rect(c,2,2,46,2,"#d8cdbc85");rect(c,2,2,2,46,"#d8cdbc85");
        }else if(code==="w"){
            for(let i=0;i<11;i++)oval(c,48*r(),48*r(),2+r()*12,.5+r(),r()<.5?"#acd4bb88":"#225d6e88");
        }else if(code==="c"){
            for(let y=6;y<48;y+=12)oval(c,24,y,23,3,"#523a2f88");
        }else if(code==="g"){
            for(let i=0;i<5;i++){
                c.save();c.translate(4+r()*40,6+r()*40);c.scale(.55+r()*.55,.45+r()*.6);
                shape(c,"M-5 1L-8 -6L-2 -2L0 -12L2 -3L8 -8L5 1Z","#49522c91");
                shape(c,"M-4 0L-7 -5L-2 -2L0 -9L0 0Z","#e1d775a1");c.restore();
            }
        }
        atlas.set(key,t);return t;
    }
    function leaves(c,r,x,y,size){
        const hues=["#40532e","#4f672e","#667936","#81913e","#b3ae51"];
        oval(c,x,y,size,size*.8,hues[0],2,"#273621");
        for(let i=0;i<14;i++){
            const a=i*2.4,d=size*Math.sqrt(r())*.8;
            const u=x+Math.sin(a)*d,v=y+Math.cos(a)*d*.75;
            const tone=Math.min(4,Math.max(1,Math.floor(2.7+r()-(u-x+v-y)/size*1.6)));
            oval(c,u,v,size*.38,size*.3,hues[tone],1.2,"#374225",a);
            oval(c,u-size*.08,v-size*.12,size*.19,size*.085,"#ffed9070",0,ink,a);
        }
    }
    function decor(c,code,n){
        const r=random(n);
        c.save();c.translate(24,24);
        if(code==="T"||code==="P"){
            oval(c,11,9,31,14,"#19291952",0,ink,.35);
            rect(c,-5,-22,10,31,"#432f21");rect(c,-3,-20,3,27,"#896342");
            if(code==="T"){
                leaves(c,r,-11,-15,18);leaves(c,r,12,-20,18);leaves(c,r,-2,-34,20);
            }else{
                for(let j=0;j<3;j++){
                    c.save();c.translate(0,-j*16);c.scale(1-j*.19,1-j*.09);
                    shape(c,"M-24 0Q-10 -15 0 -40Q8 -15 24 -1L15 -3L20 3L7 0L3 6L-8 1L-17 4L-13 -2Z",
                        ["#314f37","#42613b","#63804a"][j],2,"#25311e");
                    shape(c,"M-20 -2Q-8 -15 0 -40L-3 -17L0 -12L-9 -7L-8 -11Z","#b2b95e88");
                    c.restore();
                }
            }
        }else if(code==="b"){
            oval(c,6,6,17,8,"#28261555");leaves(c,r,0,-2,14);
            for(let i=0;i<5;i++)oval(c,r()*21-11,r()*11-10,2,2,"#ca5341",.8);
        }else if(code==="c"){
            for(const x of [-11,11])for(const y of [-9,12]){
                oval(c,x+3,y+1,10,5,"#32200e70");
                for(let j=0;j<5;j++)oval(c,x+Math.sin(j*2.5)*4,y-4+Math.cos(j*2.5)*3,7,3.5,
                    ["#70933c","#8faa3b","#a4b94a"][j%3],1,"#374722",j*2.5);
                oval(c,x,y-5,3,3,"#e6be51",1);
            }
        }else if(code==="R"){
            oval(c,2,1,32,30,"#443f38");
            shape(c,"M-25 -9L-15 -23L9 -26L24 -11L25 9L7 22L-18 19L-25 5Z","#817d71",2,"#39372c");
            shape(c,"M-25 -8L-15 -23L9 -26L18 -16L-7 -5L-18 12Z","#ada591");
            shape(c,"M9 -4L24 -11L25 9L7 22L-18 19L4 10Z","#635f54");
        }else if(code==="#"||code==="W"){
            rect(c,-24,-24,48,48,"#312b24");rect(c,-22,-20,44,42,code==="W"?"#704425":"#686257");
            rect(c,-23,-23,46,34,code==="W"?"#b9834c":"#b7ad96");
            rect(c,-21,-22,42,3,"#f2deb999");rect(c,-22,11,44,2,"#484237");
            rect(c,19,-18,3,29,"#56483260");
            if(code==="W")for(let i=-14;i<18;i+=10)rect(c,i,-21,1,31,"#754922");
        }else if(code==="D"||code==="o"){
            if(code==="D")rect(c,-22,-21,44,42,"#6e4529");
            for(const x of [-21,14])rect(c,x,-23,7,46,"#3f352a");
            for(const y of [-17,13])rect(c,-21,y,42,4,"#42382e");
            if(code==="D"){rect(c,-17,-13,34,24,"#ab7542");oval(c,11,0,3,3,"#edc064",1)}
        }else if(code==="B"||code==="a"){
            rect(c,-18,-18,40,41,"#231e1bb0");rect(c,-20,-21,38,38,"#744c31");rect(c,-18,-18,34,29,"#bf9264");
            if(code==="B"){rect(c,-14,-16,26,8,"#efe3b9");rect(c,-15,-6,28,17,"#66817e")}
            else for(let j=-12;j<12;j+=9)rect(c,-16,j,30,1,"#735234");
        }
        c.restore();
    }
    function paint(canvas,view,width,span){
        // A small overscan keeps the edge complete while the camera is scrolling.
        const count=Math.min(width,span+4), unit=Math.ceil(1152/span);
        const skip=(width-count)/2;
        if(canvas.width!==count*unit)canvas.width=canvas.height=count*unit;
        const c=canvas.getContext("2d");
        c.setTransform(unit/48,0,0,unit/48,0,0);
        rect(c,0,0,48*count,48*count,fog);
        const items=[],pending=[];
        for(let row=0;row<count;row++)for(let col=0;col<count;col++){
            const i=(row+skip)*width+col+skip;
            const cell=view.cells[i];
            if(cell==="?")continue;
            const x=col*48,y=row*48;
            const wx=view.x+col-(count-1)/2,wz=view.z-row+(count-1)/2;
            const n=seed(wx,wz);
            const kind=view.landscape?.[i]??cell;
            const art=view.sight[i]!=="?"&&GameArt.paint(c,x,y,wx,wz);
            if(art==="pending"){
                // Keep the same dim terrain as memory until the game image arrives.
                pending.push({x,y});
            }else if(art){
                if(cell==="E")rect(c,x,y,48,48,"#ebc55766");
                if(cell==="D")items.push({kind,x,y,n});
                continue;
            }
            const base=ground[kind]?kind:kind==="D"||kind==="o"||kind==="B"?"p":"g";
            c.drawImage(swatch(base,n%16),x,y,48,48);
            if(base==="g"){
                const patch=Math.sin(wx*.51+wz*.18)+Math.sin(wz*.46-Math.cos(wx*.5));
                rect(c,x,y,48,48,patch>0?"rgba(200,166,84,"+patch*.1+")":"rgba(47,66,36,"+(-patch*.12)+")");
                if(n%6===0)for(let j=0;j<4;j++)oval(c,x+9+(n>>(j+2)&23),y+7+(n>>(j+6)&25),1.4,1.5,"#f5d68b");
            }
            if(cell==="E")rect(c,x,y,48,48,"#ebc55766");
            if(art!=="pending"&&(kind==="c"||(!ground[kind]&&kind!=="."&&kind!=="E")))items.push({kind,x,y,n});
        }
        for(const {x,y,kind,n} of items){
            c.save();c.translate(x,y);decor(c,kind,n);c.restore();
        }
        for(let row=0;row<count;row++)for(let col=0;col<count;col++){
            const i=(row+skip)*width+col+skip;
            if(view.sight[i]==="?")rect(c,col*48,row*48,48,48,view.cells[i]==="?"?fog:"#09161dc2");
        }
        for(const {x,y} of pending)rect(c,x,y,48,48,"#09161dc2");
        return count;
    }
    const skins=["#c1855d","#f1c698","#bc7855","#89573e","#d5966a","#edb981"];
    const coats=["#b4553d","#548b95","#746493","#6a8960","#b28749","#53657e","#99585c","#65847b"];
    const hairs=["#553126","#c68a46","#e8d7b4","#42322a","#2a2222","#a24928"];
    function person(c,p,portrait){
        const n=seed(p.id,33),look=p.look;
        const skin=look?.skin||skins[n%skins.length],hair=look?.hair||hairs[(n>>5&255)%6];
        const coat=look?.clothing||coats[(p.id+2)%8];
        const band=p.side==="enemy"?"#d15842":"#bb975c";
        const back=!portrait&&p.facing===0,side=!portrait&&(p.facing===1||p.facing===3);
        const style=look?.style||"";
        const cut=/bald|shaved/i.test(style)?0:/mohawk/i.test(style)?2:/long|pony/i.test(style)?3:
            style?1+[...style].reduce((a,v)=>a+v.charCodeAt(0),0)%4:1+(p.id%4);
        c.save();c.lineJoin="round";c.lineCap="round";
        if(!portrait&&p.facing===3)c.scale(-1,1);
        if(side)c.scale(.9,1);
        if(cut===3)oval(c,-11,-4,8,15,hair,2.5);
        // A stitched vest with a contrasting collar and satchel strap.
        shape(c,"M-13 -2Q-18 5 -17 19Q-15 26 0 26Q15 26 17 19Q18 4 12 -2Q7 -6 -13 -2Z",coat,2.6);
        shape(c,"M8 -2Q17 3 15 19Q9 25 -9 23Q7 22 8 -2Z",shade(coat,-.31));
        shape(c,"M-12 0L-15 13L-10 11L-7 -2Z",shade(coat,.24));
        shape(c,"M-12 1L10 23L14 20L-6 -3Z","#614532",1.4);
        rect(c,1,12,5,4,"#dbb66c");
        if(!back){
            shape(c,"M-12 -1L-4 9L0 4L6 9L13 -3Z",band,1.8);
            shape(c,"M-11 -1L-2 3L0 6L-5 5Z","#f5d498");
        }else{
            shape(c,"M-12 4Q0 1 12 4L11 21Q0 25 -11 21Z","#68583d",2);
            rect(c,-9,9,18,3,"#b1925d");
        }
        if(side)oval(c,-12,9,5.5,9,shade(coat,-.15),1.8);
        // Distinct head silhouettes, hairlines and headwear, including a rear view.
        oval(c,0,-13,15.7,17.8,skin,2.5);
        shape(c,"M-13 -11Q-8 4 8 -1Q-2 8 -10 0Z",shade(skin,-.17));
        if(back&&(cut||look?.hat))oval(c,0,-14,15.5,16,hair,2);
        if(!back){
            const face=side?7:portrait?1.8:0;
            if(!side)oval(c,-6.4+face,-10,1.85,3.2,ink);
            oval(c,(side?3.1:6.4)+face,-10,1.85,3.2,ink);
            if(look?look.beard&&!/NoBeard|Shaved/i.test(look.beard):n%3===0)
                shape(c,"M-12 -6Q0 5 12 -6Q10 7 1 8Q-11 8 -12 -6Z",hair,1.3);
            oval(c,face,-4,2.3,.65,shade(skin,-.52));
            if(side)oval(c,-5,-8,3,4,skin,1.5);
        }
        if(look?.hat){
            shape(c,"M-17 -11Q-19 -34 0 -34Q18 -34 17 -14L12 -16Q0 -20 -12 -14L-13 -10Z",look.hat,2.5);
            shape(c,"M-13 -21Q-7 -35 8 -30Q-2 -29 -7 -21Z",shade(look.hat,.4));
            rect(c,-12,-18,26,2.5,ink);
        }else if(cut){
            const outlines=["",
                "M-15 -6Q-23 -24 -12 -27L-15 -32L-4 -31L0 -36L5 -31Q21 -32 16 -13L10 -21L-2 -17L-1 -22L-10 -18L-12 -6Z",
                "M-7 -20L-8 -32L-5 -38L-1 -34L4 -39L7 -31L7 -20L1 -17Z",
                "M-14 1Q-25 -16 -14 -30Q0 -40 12 -28Q19 -23 15 -11L8 -23Q1 -16 -9 -15L-11 -2Z",
                "M-15 -4Q-24 -12 -18 -20Q-23 -27 -13 -29Q-11 -36 -3 -33Q3 -40 9 -32Q22 -33 16 -23Q21 -16 14 -14L9 -19Q3 -16 -2 -21L-10 -17L-11 -7Z"];
            shape(c,outlines[cut],hair,2.3);
            if(cut!==2)shape(c,"M-14 -22Q-9 -32 1 -29L-4 -25L-4 -27Z",shade(hair,.32));
        }
        c.restore();
    }
    function animal(c,p){
        const wool=/sheep|muffalo|alpaca/i.test(p.species);
        const fur=wool?"#e7ddbe":/husky|wolf/i.test(p.species)?"#787e82":"#ae7750";
        c.save();if(p.facing===3)c.scale(-1,1);
        for(const x of [-12,9])rect(c,x-2,3,5,12,ink);
        shape(c,"M-11 1Q-32 4 -23 -12Q-19 -4 -11 -9Z",fur,2.4);
        oval(c,-3,-1,16,wool?13:10,fur,2.4);
        c.translate(p.facing===0?4:p.facing===2?3:13,p.facing===2?1:-10);
        shape(c,"M-10 -2L-11 -16L-3 -9L5 -9L11 -16L10 2Q6 12 0 11Q-10 11 -10 -2Z",fur,2.2);
        if(p.facing!==0){
            shape(c,"M-9 -4L-2 0L1 -5L4 0L9 -4Q9 10 1 11Q-8 10 -9 -4Z","#eee1c7");
            for(const x of [-4,5])oval(c,x,0,1.5,2,ink);
            oval(c,1,5,3,2,ink);
        }
        c.restore();
    }
    function mech(c){
        for(const x of [-18,18])oval(c,x,3,6,14,"#524f46",2.5);
        shape(c,"M-15 -14L0 -25L15 -14L13 13L0 20L-13 13Z","#b4afa3",3);
        rect(c,-12,-10,24,10,"#333534");rect(c,-7,-8,14,4,"#ef7654");
        rect(c,-6,6,12,4,"#645e54");
    }
    function portrait(canvas,p,image){
        const c=canvas.getContext("2d");
        c.setTransform(1,0,0,1,0,0);c.clearRect(0,0,128,128);
        if(image){c.drawImage(image,-16,-12,160,160);return}
        c.translate(64,77);c.scale(1.9,1.9);person(c,p,true);
    }
    function draw(c,p,tile,now,moving,alert,source,focus,cue,underFire){
        const you=p.side==="you",enemy=p.side==="enemy";
        const accent=you?"#ffdb68":enemy?"#ff826b":p.side==="ally"?"#8aefce":"#dae1de";
        const size=Math.max(16,Math.min(61,tile*1.17));
        const detailed=tile>=26;
        c.save();
        c.scale(size/48,size/48);
        oval(c,3,12,20,8,"#18160769");
        if(you||focus||source){
            oval(c,0,7,24,17,"#15151736",5,"#302417aa");
            oval(c,0,7,24,17,"#0000",2.8,you&&alert?"#ff5d3e":accent);
        }
        c.save();c.translate(0,-6);
        if(moving)c.translate(0,-Math.abs(Math.sin(now*.018)));
        const behind=p.facing===0&&!cue;
        if(behind)Combat.equipment(c,p,cue);
        const rendered=p.practiceArt?.sprites[(p.side==="you"?0:4)+(p.facing??2)]??GameArt.pawn(p.id);
        if(rendered)c.drawImage(rendered,-44,-44,88,88);
        else {
            if(p.side==="down")c.rotate(-Math.PI/2);
            if(p.kind==="Animal"||p.kind==="Colony animal")animal(c,p);
            else if(p.kind?.includes("ech"))mech(c);
            else person(c,p,false);
        }
        if(!behind)Combat.equipment(c,p,cue);
        c.restore();
        if(p.facing!=null){
            c.save();c.rotate(p.facing*Math.PI/2);
            const arrow=p.facing===0?-46:p.facing===2?-25:-29;
            c.translate(0,arrow);
            shape(c,"M0 -5L6 3L0 1L-6 3Z",accent,1.6,"#231e19");c.restore();
        }
        c.restore();
        if(you||focus||source||detailed&&enemy&&!underFire){
            const text=p.name?.slice(0,15)||"";
            c.save();c.textAlign="center";c.textBaseline="middle";
            c.font=(you?"bold 14px":"bold 12px")+" 'Segoe UI',sans-serif";
            const injured=p.vitals&&(p.vitals.bleeding||p.vitals.wounded||p.vitals.health<100);
            const w=c.measureText(text).width+10,y=source&&!injured?-size*.88-10:size*.55+7;
            c.fillStyle="#171917d6";c.beginPath();c.roundRect(-w/2,y-8,w,17,4);c.fill();
            c.fillStyle=accent;c.fillText(text,0,y);c.restore();
            // Hit bounds relative to the marker in logical canvas pixels.
            return {halfWidth:w/2,y,halfHeight:8.5};
        }else{
            oval(c,0,size*.53,4.2,2.4,accent,1);
        }
    }
    return {paint,portrait,draw,decor};
})();

// Playwright fixture against the local relay's embedded viewer. No game or login needed.
const {chromium}=require("playwright");
const assert=require("node:assert/strict");
(async()=>{
 const browser=await chromium.launch({channel:"chrome",headless:true});
 try{
    for(const width of [1280,390]){
        const p=await browser.newPage({viewport:{width,height:850}});
        const errors=[];
        p.on("pageerror",e=>errors.push(e.message));
        p.setDefaultTimeout(5000);
        await p.goto((process.env.VA_TEST_ORIGIN||"http://localhost:47986")+"/?viewer");
        await p.waitForSelector("#landing");
        await p.evaluate(()=>{
            show("viewer",true);show("landing",false);
            window.sent=[];
            send=(action,extra)=>sent.push({action,...extra});
            const abilities=[
                {key:"FireSpew",name:"Fire spew",mode:"ground",range:7.9,description:"Cone"},
                {key:"smoke-11",name:"Pop smoke",mode:"self",radius:4,charges:2,maxCharges:3},
                {key:"Coagulate",name:"Coagulate",mode:"ally",hemogen:.2},
                {key:"PiercingSpine",name:"Piercing spine",mode:"enemy",range:3.9},
                {key:"FireBurst",name:"Fire burst",mode:"self",ticks:2700,disabled:"Cooling down"}];
            state={key:"test",raid:"raid",phase:"staging",objective:"Assault",name:"Viewer",pawn:{id:11,name:"Pawn",status:"Healthy",
                view:{x:20,z:20,cells:".".repeat(39*39),contacts:[{id:4,name:"Scout",x:22,z:20,side:"enemy"},{id:5,name:"Medic",x:18,z:20,side:"ally"}],abilities}}};
            viewerView(state);
        });
        const btn=k=>p.locator('#abilities button[data-key="'+k+'"]');
        await btn("FireSpew").click({force:true});
        assert.match(await p.textContent("#mapHint"),/Cone/);
        await p.evaluate(()=>{state.phase="assault";viewerView(state)});
        await btn("FireBurst").click({force:true});
        assert.match(await btn("FireBurst").textContent(),/45s/);
        await btn("smoke-11").click();
        async function tile(x,y,button="left"){
            await p.locator("#map").scrollIntoViewIfNeeded();
            const [cx,cy]=await p.evaluate(([x,y])=>{
                const r=map.getBoundingClientRect();
                return [r.left+r.width*(.5+x/scene.span),r.top+r.height*(.5-y/scene.span)];
            },[x,y]);
            await p.mouse.click(cx,cy,{button});
        }
        await btn("FireSpew").click();
        await tile(0,3);
        await btn("PiercingSpine").click();
        await tile(2,0);
        await tile(-2,0,"right");
        await p.locator("#choices button",{hasText:"Coagulate"}).click();
        assert.deepEqual(await p.evaluate(()=>sent),[
            {action:"cast",ability:"smoke-11"},{action:"cast",ability:"FireSpew",x:20,z:23},
            {action:"cast",ability:"PiercingSpine",target:4},{action:"cast",ability:"Coagulate",target:5}]);
        await p.evaluate(()=>{
            const v=state.pawn.view;
            v.abilities.push({key:"Longjump",name:"Longjump",mode:"jump",range:19.9},
                {key:"jump-23",name:"Jump pack",mode:"jump",range:22},
                {key:"AnimalWarcall",name:"Animal warcall",mode:"animal",range:49.9,targets:[15],charges:1,maxCharges:2,ticks:4000});
            v.contacts.push({id:15,name:"Yak",side:"neutral",kind:"Animal",x:20,z:22});
            v.casting={name:"Fire spew",key:"FireSpew",left:30,total:60,cells:[761,762,763]};
            window.paint=[];
            const ctx=map.getContext("2d");
            const rect=ctx.strokeRect.bind(ctx),text=ctx.fillText.bind(ctx);
            ctx.strokeRect=(...args)=>{if(ctx.strokeStyle==="#ffda82")paint.push("projected");rect(...args)};
            ctx.fillText=(s,...args)=>{if(s.includes("50%"))paint.push(s);text(s,...args)};
            viewerView(state);
        });
        assert.match(await p.textContent("#feedback"),/0.5s/);
        assert.equal(await p.evaluate(()=>paint.includes("Fire spew  50%")&&paint.filter(s=>s==="projected").length>=3),true);
        await p.evaluate(()=>{state.paused=true;viewerView(state)});
        assert.equal(await btn("Longjump").getAttribute("aria-disabled"),"true");
        await p.evaluate(()=>{state.paused=false;state.pawn.view.casting=null;viewerView(state)});
        await btn("AnimalWarcall").click();
        await tile(2,0);
        await tile(0,2);
        await btn("Longjump").click();
        await tile(0,-3);
        await tile(3,0,"right");
        await p.locator("#choices button",{hasText:"Jump pack"}).click();
        await p.evaluate(()=>{state.pawn.view.airborne=true;viewerView(state)});
        assert.equal(await p.isDisabled("#move"),true);
        await tile(1,1);
        assert.deepEqual(await p.evaluate(()=>sent.slice(4)),[
            {action:"cast",ability:"AnimalWarcall",target:15},{action:"cast",ability:"Longjump",x:20,z:17},
            {action:"cast",ability:"jump-23",x:23,z:20}]);
        await p.evaluate(()=>{state.pawn.view.airborne=false;state.pawn.view.abilities=[];viewerView(state)});
        assert.equal(await p.isEnabled("#move"),true);
        assert.equal(await p.isVisible("#abilities"),false);
        await p.evaluate(()=>{state.pawn.view.rangedWeapon=true;viewerView(state)});
        await p.evaluate(()=>{state.live=true;selectOrder("attack")});
        assert.match(await p.textContent("#mapHint"),/Follow visible targets/);
        await p.evaluate(()=>selectOrder(""));
        await tile(2,0,"right");
        assert.equal(await p.getByRole("button",{name:"Ranged attack",exact:true}).isVisible(),true);
        await p.getByRole("button",{name:"Melee attack",exact:true}).click();
        await tile(2,0);
        assert.deepEqual(await p.evaluate(()=>sent.slice(-2)),[
            {action:"melee",target:4},{action:"attack",target:4}]);
        await tile(-2,0,"right");
        assert.equal(await p.locator("#choices button",{hasText:"Melee attack"}).count(),0);
        assert.deepEqual(errors,[]);
        console.log(width,"ability bar PASS");
    }
 }finally{await browser.close()}
})().catch(e=>{console.error(e);process.exitCode=1});

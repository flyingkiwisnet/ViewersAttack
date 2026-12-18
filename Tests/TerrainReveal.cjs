// Run with Node and Playwright from the project root. No relay or colony needed.
const {chromium}=require("playwright");
const path=require("node:path");
const assert=require("node:assert/strict");

async function run(){
    const browser=await chromium.launch({channel:"chrome",headless:true});
    try{
        const page=await browser.newPage();
        for(const name of ["lobby","game-art","colony"])
            await page.addScriptTag({path:path.resolve(__dirname,"../Relay/wwwroot/"+name+".js")});
        const result=await page.evaluate(async()=>{
            let clock=100,requests=[];
            performance.now=()=>clock;
            window.fetch=(_,options)=>new Promise(resolve=>{
                const {cells,known}=JSON.parse(options.body);
                requests.push(value=>{
                    if(value==="reuse"){
                        if(!known.every(v=>v===1))throw Error("missing base");
                        resolve(new Response(new Uint8Array(cells.flatMap(i=>[i&255,(i>>8)|128]))));
                        return;
                    }
                    const stride=2+24*24*4;
                    const buf=new Uint8Array(stride*cells.length);
                    cells.forEach((i,k)=>{
                        let pos=k*stride;
                        buf[pos++]=i&255;buf[pos++]=i>>8;
                        for(let j=0;j<576;j++){
                            buf[pos++]=value;buf[pos++]=value;buf[pos++]=value;buf[pos++]=255;
                        }
                    });
                    resolve(new Response(buf));
                });
            });
            const canvas=document.createElement("canvas"),ctx=canvas.getContext("2d");
            const view={x:8,z:8,cells:".........",landscape:"sssssssss",contacts:[],pictures:[]};
            const data={raid:"a",pawn:{id:1,view}};
            let previous;
            function sample(time,enabled=true){
                clock=time;
                const {version}=GameArt.update(data,"key",enabled);
                const signature=[version,view.x,view.cells].join("/");
                if(previous!==signature)Colony.paint(canvas,{...view,sight:view.cells},3,3);
                previous=signature;
                return ctx.getImageData(576,576,1,1).data[0];
            }
            async function respond(value){
                requests.shift()(value);
                await new Promise(r=>setTimeout(r,5));
            }
            const illustrated=sample(100,false);
            const reveal=[sample(150)];
            view.pictures=[{id:1,x:0,z:0,width:408}];
            reveal.push(sample(230),sample(350));
            await respond(100);
            for(const t of [390,430,470,510,550])reveal.push(sample(t));
            view.pictures=[{id:2,x:0,z:0,width:408}];
            const replacement=[sample(600),sample(740)];
            await respond("reuse");
            if(sample(750)!==100||requests.length)throw Error("reuse lost existing pixels");
            view.pictures=[{id:3,x:0,z:0,width:408}];
            sample(760);
            await respond(65);
            replacement.push(sample(780));
            view.cells="....?....";
            const hidden=sample(800);
            view.cells=".........";
            const revisit=sample(820);
            if(requests.length)throw Error("unchanged revisit fetched again");
            if(sample(1020)!==65)throw Error("same revision failed to restore");
            view.cells="....?....";
            sample(1040);
            view.pictures=[{id:4,x:0,z:0,width:408}];
            view.cells=".........";
            sample(1050);
            view.cells="....?....";
            sample(1060);
            await respond(255);
            view.cells=".........";
            const late=sample(1070);
            await respond(90);
            const restored=sample(1300);
            const mask=[5,4,...Array(10).fill(0)];
            for(const i of [126,127,128,143,144,145,160,161,162])mask[2+Math.floor(i/30)]|=1<<(i%30);
            data.carry=[mask];
            view.pictures=[{id:5,x:0,z:0,width:408}];
            if(sample(1320)!==restored||requests.length)throw Error("carry fetched pixels");
            if(!GameArt.receipt(1).confirmed.some(m=>m[0]===5))throw Error("missing carry receipt");
            view.pictures=[{id:6,x:0,z:0,width:408}];
            mask[0]=6;
            sample(1330);
            if(!GameArt.receipt(1).repair.includes(6))throw Error("wrong base accepted");
            delete data.carry;
            data.raid="b";view.pictures=[];
            const reset=sample(1400),fallback=sample(3500);
            return {illustrated,reveal,replacement,hidden,revisit,late,restored,reset,fallback};
        });
        console.log(result);
        const {illustrated,reveal,replacement,hidden,revisit,late,restored,reset,fallback}=result;
        assert(illustrated>150);
        assert(reveal.slice(0,3).every(v=>v<80));
        assert(reveal.every(v=>v<=101)&&reveal.at(-1)===100);
        assert(reveal[4]>reveal[3]&&reveal[5]>reveal[4]);
        assert.deepEqual(replacement,[100,100,65]);
        assert([hidden,revisit,late,reset].every(v=>v<80));
        assert.equal(restored,90);
        assert.equal(fallback,reset,"a slow section must stay dim");
    }finally{await browser.close()}
}
run().catch(e=>{console.error(e);process.exitCode=1});

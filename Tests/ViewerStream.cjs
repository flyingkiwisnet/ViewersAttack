// Run with Playwright and Chrome against an isolated Go relay (VA_DEV_MODE=1).
const {chromium}=require("playwright");
const assert=require("node:assert/strict");
(async()=>{
 const browser=await chromium.launch({channel:"chrome",headless:true});
 try {
    const origin=process.env.VA_TEST_ORIGIN||"http://localhost:47986";
    const host=await browser.newPage();
    host.setDefaultTimeout(7000);
    await host.goto(origin);
    await host.click("#sandbox");
    await host.waitForSelector("#demo");
    const url=await host.locator("#testTab").getAttribute("href");
    const errors=[];
    const pages=await Promise.all([1,2,3,4].map(async i=>{
        const p=await browser.newPage();
        p.setDefaultTimeout(7000);
        p.on("pageerror",e=>{console.log(e.message);errors.push(e.message)});
        await p.goto(url);
        await p.fill("#name","Tester"+i);
        await p.click("#signup button");
        await p.locator("#role",{hasText:"· WS"}).waitFor();
        return p;
    }));
    await host.click("#demo");
    await Promise.all(pages.map(async p=>{
        await p.click("#ready");
        await p.waitForFunction(()=>state.decision==="ready");
    }));
    await host.click("#advance");
    await Promise.all(pages.map(p=>p.waitForFunction(()=>state.phase==="assault")));
    const ids=await Promise.all(pages.map(p=>p.evaluate(()=>state.pawn?.id)));
    const assigned=ids.filter(Boolean);
    assert(assigned.length>0&&new Set(assigned).size===assigned.length);
    const playing=pages[ids.findIndex(Boolean)];
    const sample=await playing.evaluate(()=>state.sampleMs);
    await playing.waitForFunction(t=>state.sampleMs>t&&state.pawn.view&&pingMs!=null,sample);
    const keyBefore=await playing.evaluate(()=>key);
    const resumed=playing.waitForResponse(r=>r.url().includes("/viewer?")&&r.ok());
    await playing.evaluate(()=>socket.close());
    await resumed;
    await playing.waitForFunction(()=>socket===null&&state.pawn?.view);
    assert.equal(await playing.evaluate(()=>key),keyBefore);
    assert.deepEqual(errors,[]);
    console.log("Four WS viewers confirmed, assigned",assigned.length,"unique pawns, HTTP fallback retained assignment");
 } finally { await browser.close() }
})().catch(e=>{console.error(e);process.exitCode=1});

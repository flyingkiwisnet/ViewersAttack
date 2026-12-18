const assert=require("node:assert/strict");
const fs=require("node:fs");
const vm=require("node:vm");
const src=fs.readFileSync(require.resolve("../Relay/wwwroot/practice.js"),"utf8");
const create=vm.runInNewContext(src+"\npracticeField");
for(const hz of [30,60,120,144]){
    const p=create();
    p.order("move",{x:26,z:18},0);
    p.advance(0);
    assert.equal(p.position.x,22);
    let last={...p.position};
    for(let i=1;i<=hz;i++){
        p.advance(i*1000/hz);
        assert(Math.abs(Math.hypot(p.position.x-last.x,p.position.z-last.z)-4.6/hz)<1e-8);
        last={...p.position};
    }
    p.order("hold",{},1000);
    p.advance(1010);
    assert.deepEqual({...p.position},last);
    p.order("move",{x:12,z:17},1010);
    p.advance(1010);
    assert.equal(p.position.x,last.x);
    for(let i=1;i<300;i++){
        p.advance(1010+20*i);
        const {x,z}=p.position;
        assert(!(Math.round(z)>=15&&Math.round(z)<=19&&Math.round(x)>=14&&Math.round(x)<=19),"walked through wall");
    }
    assert.equal(p.position.z,17);
    assert.equal(p.position.x,12);
}
const p=create();
p.order("attack",{target:2},0);
p.advance(0);p.advance(370);
assert.equal(p.frame(370).pawn.view.shots.length,1);
assert.equal(p.frame(370).pawn.view.contacts[0].hp,100);
p.advance(600);
assert.equal(p.frame(600).pawn.view.contacts[0].hp,50);
p.order("hold",{},620);p.advance(2000);
assert.equal(p.frame(2000).pawn.view.contacts[0].hp,50);
console.log("Practice movement, hold, redirection, wall routing and impact timing PASS");

const house=create();
const door=house.frame(0).pawn.view.objects.find(o=>o.name==="Wooden door");
house.order("move",{x:17,z:17},0);
assert.equal(house.frame(0).pawn.result,"No path to target");
house.order("shootObject",{target:door.id},0);
for(let t=0;t<=3500;t+=20)house.advance(t);
assert(house.frame(3500).localField.removed.some(w=>w.door));
house.order("move",{x:17,z:17},3500);
for(let t=3500;t<=7000;t+=20)house.advance(t);
assert.equal(house.position.x,17);
assert.equal(house.position.z,17);

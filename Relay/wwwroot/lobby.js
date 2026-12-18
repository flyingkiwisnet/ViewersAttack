const Lobby=(()=>{
    const query=new URLSearchParams(location.search);
    const code=(query.get("lobby")||"").toUpperCase();
    const guestLink=query.get("guest")==="1";
    const api=path=>path+"?lobby="+encodeURIComponent(code)+(query.get("test")==="1"?"&test=1":"")+(guestLink&&path!=="/auth/twitch"?"&guest=1":"");
    const viewerUrl=id=>"/?viewer&lobby="+encodeURIComponent(id);
    const hostUrl=id=>"/?lobby="+encodeURIComponent(id);
    let info;
    function error(text){
        label("error",text);
        show("error",true);
    }
    async function create(path,body){
        const response=await fetch(path,{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify(body)});
        if(!response.ok){
            error("Pairing expired. Open the lobby again from RimWorld.");
            return;
        }
        const data=await response.json();
        location.replace(data.setup?"/?setup":hostUrl(data.code));
    }
    function signin(message){
        show("signin",true);
        const guest=guestLink&&info.testGuests&&!info.login;
        show("guest",info.testGuests&&!info.login&&!guest);
        el("guest").href=viewerUrl(code)+"&guest=1";
        show("signup",!!info.login||info.dev||guest);
        show("alias",!info.login&&(info.dev||guest));
        label("aliasLabel",guest?"Guest callsign":"Development callsign");
        el("name").maxLength=guest?12:18;
        if(guest)el("name").focus();
        el("name").disabled=!!info.login;
        show("logout",!!info.login);
        show("twitch",!info.login&&info.twitch);
        el("twitch").href=api("/auth/twitch");
        el("logout").onclick=async()=>{
            await fetch("/auth/logout",{method:"POST"});
            location.replace(viewerUrl(code));
        };
        label("loginNote",info.login?"Signed in as "+info.login+" on Twitch.":
            guest?"Choose a callsign for this test. You’ll appear as Guest- followed by your callsign.":
            info.dev?"Use Twitch or enter a test callsign. Each test tab can play independently.":
            info.twitch?"Sign in to queue for the next raid.":"Twitch is not configured on this relay.");
        show("loginError",!!message);
        label("loginError",message||"");
        label("mode",guest?"TEST GUEST":info.dev?"DEVELOPMENT":"TWITCH");
    }
    function hostSetup(){
        show("soundControls",false);
        label("mode","HOST SETUP");
        if(!info.hostSetup){
            error("This setup expired. Open your lobby again from RimWorld.");
            return;
        }
        show("hostSetup",true);
        label("matchCode",info.hostSetup.match);
        const blocked=info.hostSetup.allowed===false;
        const identity=info.hostSetup.twitchID?" Your Twitch ID is "+info.hostSetup.twitchID+".":"";
        label("hostAccount",info.login?"Signed in as "+info.login+" on Twitch."+identity:"Use the Twitch account you want to host with.");
        show("hostLogin",!info.login);
        show("switchHost",!!info.login);
        show("connectHost",!!info.login&&!blocked);
        if(blocked)label("setupStatus","This account can join as a viewer. To host, ask the relay operator to add your Twitch ID or change accounts.");
        if(query.has("loginFailed")) error("Twitch sign-in did not finish. Please try again.");
        el("switchHost").onclick=async()=>{
            try{
                const result=await fetch("/auth/logout",{method:"POST"});
                if(!result.ok)throw Error();
                location.replace("/?setup");
            }catch{error("Could not sign out. Please try again.")}
        };
        el("connectHost").onclick=async()=>{
            const button=el("connectHost");
            button.disabled=true;
            label("setupStatus","Connecting your colony…");
            show("error",false);
            try{
                const result=await fetch("/claim",{method:"POST",headers:{"Content-Type":"application/json"},
                    body:JSON.stringify({confirm:info.hostSetup.confirm})});
                if(result.ok){location.replace(hostUrl((await result.json()).code));return}
                label("setupStatus",result.status===409?"This account or installation is already linked to another lobby. Use the original game and Twitch account.":
                    result.status===503?"The relay is busy. Wait a moment and try again.":
                    result.status===401?"Sign in to Twitch again. Refresh this page to continue.":
                    "Setup expired or changed. Open the lobby again from RimWorld.");
            }catch{label("setupStatus","Could not connect. Check your connection and try again.")}
            button.disabled=false;
        };
    }
    async function start(){
        const ticket=new URLSearchParams(location.hash.slice(1)).get("pair");
        if(ticket)history.replaceState(null,"","/");
        info=await (await fetch(api("/info"))).json();
        if(info.origin!==location.origin){
            location.replace(info.origin+location.pathname+location.search+(ticket?"#pair="+encodeURIComponent(ticket):""));
            return false;
        }
        if(query.has("setup")){hostSetup();return false}
        if(query.has("loginFailed")){
            error("Twitch sign-in did not finish. Please try again.");
            history.replaceState(null,"",code?viewerUrl(code):"/");
        }
        if(ticket){await create("/claim",{ticket});return false}
        if(!code||!info.found||(!viewer&&!info.owner)){
            if(code)error(info.found?"Open the host console from RimWorld to manage this lobby.":"Lobby unavailable. Check the code and game connection.");
            label("mode",info.dev?"DEVELOPMENT":"LOBBIES");
            show("soundControls",false);
            show("landing",true);
            show("disconnected",query.has("disconnected"));
            if(info.hosting)label("hostHow","Load your colony with Viewers Attack! enabled. Click Connect with Twitch in the game overlay or Open lobby in browser in Mod settings. Check the matching code, sign in and select Connect this game.");
            show("sandbox",info.dev);
            el("sandbox").onclick=()=>create("/dev-lobby",{}).catch(()=>error("Could not create a lobby."));
            el("enterLobby").onsubmit=e=>{
                e.preventDefault();
                location.assign(viewerUrl(el("code").value.trim().toUpperCase()));
            };
            let last;
            try{last=localStorage.getItem("va.lastLobby")}catch{}
            if(last && (await (await fetch("/info?lobby="+encodeURIComponent(last))).json()).owner){
                el("recent").href=hostUrl(last);
                show("recent",true);
            }
            return false;
        }
        show("roomLine",true);
        label("roomCode","LOBBY · "+code);
        if(!viewer){
            try{localStorage.setItem("va.lastLobby",code)}catch{}
            if(info.history){
                const historyLink=document.createElement("a");
                historyLink.textContent="Download diagnostics · today (UTC)";
                historyLink.href=api("/history");
                el("diagnostics").append(historyLink);
            }
            show("linkControls",!!info.disconnect);
            const link=info.origin+viewerUrl(code);
            el("invite").value=link;
            el("viewerLink").href=link;
            show("testTab",info.dev);
            el("testTab").href=link+"&test=1";
            el("copyInvite").onclick=async()=>{
                try{
                    await navigator.clipboard.writeText(link);
                    label("copyInvite","Copied!");
                    setTimeout(()=>label("copyInvite","Copy link"),1600);
                }catch{el("invite").select();label("copyInvite","Press Ctrl+C")}
            };
            label("reach",info.local?"Local test · Links work on this computer only.":info.testGuests?"Testing lobby · Anyone with this link can join as a guest.":"Share this viewer link with your audience. Viewers sign in with Twitch.");
        }
        return true;
    }
    return {start,signin,api,code,linkID:()=>info?.disconnect,hasPracticeArt:()=>info?.practiceArt===true};
})();

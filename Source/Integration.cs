using HarmonyLib;
using RimWorld;
using UnityEngine;
using Verse;
using Verse.AI.Group;

namespace ViewersAttack;

public sealed class ViewerSettings : ModSettings
{
    public override void ExposeData()
    {
        Scribe_Values.Look(ref Integration.ShowOverlay, "showOverlay", true);
        Scribe_Values.Look(ref Integration.OverlayX, "overlayX", 1f);
        Scribe_Values.Look(ref Integration.OverlayY, "overlayY", 0f);
        Scribe_Values.Look(ref Integration.LobbySecret, "lobbySecret");
        Scribe_Values.Look(ref Integration.SavedRelay, "relayServer", "");
        Scribe_Values.Look(ref Integration.SightRadius, "sightRadius", Scan.DefaultRadius);
        Scribe_Values.Look(ref Integration.ExtraHearing, "extraHearing", 6);
        Scribe_Values.Look(ref Integration.TerrainCache, "terrainCache", 96);
        Integration.TerrainCache = Math.Clamp(Integration.TerrainCache, 48, 128);
        Integration.SightRadius = Math.Clamp(Integration.SightRadius,10,40);
        Integration.ExtraHearing = Math.Clamp(Integration.ExtraHearing,0,12);
    }
}

public sealed class Integration : Mod
{
    internal static Integration Instance;
    internal static bool ShowOverlay = true;
    internal static float OverlayX = 1f, OverlayY;
    internal static string LobbySecret;
    internal static string SavedRelay = "";
    internal static readonly string LaunchRelay = Environment.GetEnvironmentVariable("VA_PUBLIC_ORIGIN");
    internal static string ActiveRelay { get; private set; }
    private Vector2 settingsScroll;
    private float settingsHeight;
    internal static int ExtraHearing = 6;
    internal static int TerrainCache = 96;
    internal static int SightRadius = Scan.DefaultRadius;
    public Integration(ModContentPack pack) : base(pack)
    {
        Instance = this;
        GetSettings<ViewerSettings>();
        ActiveRelay = RelayIdentity.Resolve(SavedRelay, LaunchRelay);
        if (!Guid.TryParseExact(LobbySecret,"N",out _))
        {
            LobbySecret = Guid.NewGuid().ToString("N");
            WriteSettings();
        }
        new Harmony("flyingkiwis.viewersattack").PatchAll(typeof(Integration).Assembly);
    }

    internal void SaveRelay(string selection, RaidLink game)
    {
        var next = RelayIdentity.Resolve(selection, LaunchRelay);
        if (next != ActiveRelay)
        {
            game?.SwitchRelay(next);
            ActiveRelay = next;
            RaidLink.TestNextSignup = false;
        }
        SavedRelay = selection;
        WriteSettings();
    }

    public override string SettingsCategory() => "Viewers Attack!";
    public override void DoSettingsWindowContents(Rect rect)
    {
        var list = new Listing_Standard();
        var view = new Rect(0, 0, rect.width - 18f, Math.Max(rect.height, settingsHeight));
        Widgets.BeginScrollView(rect, ref settingsScroll, view);
        list.Begin(new Rect(0, 0, view.width, 2000f));
        var game = Current.ProgramState == ProgramState.Playing ? Current.Game?.GetComponent<RaidLink>() : null;
        if (list.ButtonTextLabeled("Relay server", RelayWindow.Description, TextAnchor.MiddleLeft))
            Find.WindowStack.Add(new RelayWindow(game));
        list.Label((game?.SignupTest == true ? "SIGNUP TEST · " : "") +
            (game?.Status ?? "Load a colony, then open your lobby to host a raid."));
        if (game == null && Prefs.DevMode && RaidLink.Hosted)
        {
            list.CheckboxLabeled("Test streamer signup on next colony load", ref RaidLink.TestNextSignup);
            if (RaidLink.TestNextSignup)
                list.Label("Uses a temporary identity. Disconnect any current lobby first. Disconnect the test before reloading to return to your normal identity.");
        }
        if (game != null)
        {
            if (list.ButtonText("Open lobby in browser")) game.OpenLobby();
            list.Label(game.LobbyStatus);
            if (game.CanDisconnect && list.ButtonText("Disconnect game")) game.ConfirmDisconnect();
        }
        list.CheckboxLabeled("Show draggable viewer lobby overlay", ref ShowOverlay);
        if (ShowOverlay && list.ButtonText("Reset overlay to top right"))
        {
            OverlayX = 1f;
            OverlayY = 0f;
        }
        if (!Prefs.RunInBackground)
            list.Label("Enable Run in background in Options → General to keep the game connected while using your browser.");
        list.Label($"Viewer sight radius: {SightRadius} cells");
        SightRadius = Mathf.RoundToInt(list.Slider(SightRadius, 10f, 40f));
        list.Label(ExtraHearing == 0 ? "Hearing limited to sight" :
            $"Hear through fog and up to {ExtraHearing} cells beyond sight");
        ExtraHearing = Mathf.RoundToInt(list.Slider(ExtraHearing, 0f, 12f));
        list.Label($"Cached terrain sections: {TerrainCache} (visible sections take priority)");
        TerrainCache = Mathf.RoundToInt(list.Slider(TerrainCache, 48f, 128f));
        if (game?.LastReport != null && list.ButtonText("View last raid report"))
            Find.WindowStack.Add(new Dialog_MessageBox(game.LastReport, title: "Viewers Attack! · Raid report"));
        settingsHeight = list.CurHeight + 8f;
        list.End();
        Widgets.EndScrollView();
    }
}

// Watch the full overload so shots that miss or arrive between scans are still reported.
[HarmonyPatch(typeof(Projectile), nameof(Projectile.Launch), new Type[] {
    typeof(Thing), typeof(Vector3), typeof(LocalTargetInfo), typeof(LocalTargetInfo),
    typeof(ProjectileHitFlags), typeof(bool), typeof(Thing), typeof(ThingDef) })]
internal static class IncomingFire
{
    static void Postfix(Projectile __instance)
    {
        Current.Game?.GetComponent<RaidLink>()?.Launched(__instance);
    }
}

[HarmonyPatch(typeof(Explosion), nameof(Explosion.StartExplosion))]
internal static class VisibleExplosion
{
    static void Postfix(Explosion __instance)
    {
        if (__instance.Spawned && __instance.doVisualEffects)
            Current.Game?.GetComponent<RaidLink>()?.Exploded(__instance);
    }
}

// Only admit groups created by this incident. Arrival workers have already
// populated the group lists, even when pawns are still inside incoming pods.
[HarmonyPatch(typeof(RaidStrategyWorker), nameof(RaidStrategyWorker.MakeLords))]
internal static class EdgeRaid
{
    internal static bool SupportedArrival(Type arrival, out bool pods)
    {
        pods = arrival == typeof(PawnsArrivalModeWorker_EdgeDrop)
            || arrival == typeof(PawnsArrivalModeWorker_EdgeDropGroups);
        return pods || arrival == typeof(PawnsArrivalModeWorker_EdgeWalkIn)
            || arrival == typeof(PawnsArrivalModeWorker_EdgeWalkInGroups)
            || arrival == typeof(PawnsArrivalModeWorker_EdgeWalkInDistributedGroups);
    }

    static void Postfix(IncidentParms parms, List<Pawn> pawns)
    {
        if (!SupportedArrival(parms.raidArrivalMode?.Worker?.GetType(), out bool pods)
            || parms.quest != null || parms.questScriptDef != null || !string.IsNullOrEmpty(parms.questTag)
            || !string.IsNullOrEmpty(parms.inSignalEnd) || parms.faction?.HostileTo(Faction.OfPlayer) != true
            || pawns == null || pawns.Count == 0 || parms.target is not Map map) return;
        var worker = parms.raidStrategy?.Worker?.GetType();
        bool immediate = worker == typeof(RaidStrategyWorker_ImmediateAttack)
            || worker == typeof(RaidStrategyWorker_ImmediateAttackSmart);
        if (!immediate && worker != typeof(RaidStrategyWorker_StageThenAttack)) return;
        foreach (var lord in pawns.Select(p => p.GetLord()).Distinct())
            if (lord == null || lord.faction != parms.faction || (immediate
                ? lord.LordJob is not LordJob_AssaultColony || lord.CurLordToil is not LordToil_AssaultColony
                : lord.LordJob is not LordJob_StageThenAttack || lord.CurLordToil is not LordToil_Stage)) return;
        Current.Game?.GetComponent<RaidLink>()?.Observe(map, pawns, immediate, pods, parms.podOpenDelay);
    }
}

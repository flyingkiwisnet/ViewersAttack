using UnityEngine;
using Verse;

namespace ViewersAttack;

// Edits stay in this window until Apply. Closing or testing cannot change a live game.
internal sealed class RelayWindow : Window
{
    private enum Choice { Default, Custom, Local }
    private readonly RaidLink game;
    private readonly string official = RelayIdentity.DefaultOrigin();
    private readonly bool locked = !string.IsNullOrEmpty(Integration.LaunchRelay);
    private Choice choice;
    private string custom = "";
    private string tested;
    private Task<string> test;
    public override Vector2 InitialSize => new(630f, 495f);

    internal static string Description => Integration.ActiveRelay switch
    {
        null => "Choose a server…",
        RelayIdentity.Loopback => "Local development",
        var address when address == RelayIdentity.DefaultOrigin() => "Official server",
        var address => address
    };

    internal RelayWindow(RaidLink game)
    {
        this.game = game;
        forcePause = true;
        doCloseX = true;
        closeOnAccept = false;
        absorbInputAroundWindow = true;
        var current = Integration.ActiveRelay;
        if (current == RelayIdentity.Loopback) choice = Choice.Local;
        else if (current != official || official == null)
        {
            choice = Choice.Custom;
            custom = current ?? "";
        }
    }

    public override void DoWindowContents(Rect rect)
    {
        var list = new Listing_Standard();
        list.Begin(rect);
        Text.Font = GameFont.Medium;
        list.Label("Relay server");
        Text.Font = GameFont.Small;
        list.GapLine();
        if (locked)
        {
            list.Label("This session uses VA_PUBLIC_ORIGIN. Start RimWorld normally without the override to change the saved server.");
            list.Label(Integration.ActiveRelay ?? "Invalid launch address. No connection will be made.");
        }
        else
        {
            if (official != null && list.RadioButton("Official server   ·   " + official, choice == Choice.Default))
                choice = Choice.Default;
            if (list.RadioButton("Custom server", choice == Choice.Custom)) choice = Choice.Custom;
            if (choice == Choice.Custom)
            {
                list.Label("HTTPS address, for example https://raid.example.org");
                custom = Widgets.TextField(list.GetRect(32f), custom, 300);
                list.Gap(5f);
                list.Label("Use a server you trust. Its operator can see raid data, map graphics and sounds, and relay orders to your game.");
            }
            if (list.RadioButton("Local development   ·   127.0.0.1:47831", choice == Choice.Local))
                choice = Choice.Local;
            if (choice == Choice.Local) list.Label("Start the local relay on this computer before connecting.");
        }
        list.GapLine();
        string address = locked ? Integration.ActiveRelay : choice switch
        {
            Choice.Custom => RelayIdentity.Custom(custom),
            Choice.Local => RelayIdentity.Loopback,
            _ => official
        };
        bool valid = address != null || (!locked && choice == Choice.Default);
        if (!valid && !locked) list.Label("Enter an HTTPS server address without a path, credentials or query string.");
        if (address != null)
        {
            bool running = test is { IsCompleted: false };
            if (Widgets.ButtonText(list.GetRect(32f), running ? "Testing…" : "Test connection", active: !running) && !running)
            {
                tested = address;
                test = RelayCheck.Test(address);
            }
            if (tested == address && test?.IsCompleted == true)
                list.Label(test.IsCompletedSuccessfully ? test.Result : "Could not check this relay.");
        }
        if (choice == Choice.Default && official == null && !locked)
            list.Label("This source build has no default server. Applying will turn off the connection.");
        list.End();

        float y = rect.height - 36f;
        if (!locked && Widgets.ButtonText(new Rect(0f, y, 180f, 36f), "Reset to default"))
        {
            choice = Choice.Default;
            custom = "";
        }
        if (Widgets.ButtonText(new Rect(rect.width - 270f, y, 130f, 36f), locked ? "Close" : "Cancel")) Close();
        if (!locked && Widgets.ButtonText(new Rect(rect.width - 130f, y, 130f, 36f), "Apply", active: valid) && valid)
        {
            string saved = address == official ? "" : address;
            void Apply()
            {
                Integration.Instance.SaveRelay(saved, game);
                Close();
            }
            if (game != null && address != Integration.ActiveRelay && Integration.ActiveRelay != null)
                Find.WindowStack.Add(Dialog_MessageBox.CreateConfirmation(
                    "Stop using the current relay? Viewer control ends immediately and raiders return to AI. Open your lobby again to connect on the new server.",
                    Apply, destructive: true, title: "Switch relay server?"));
            else Apply();
        }
    }
}

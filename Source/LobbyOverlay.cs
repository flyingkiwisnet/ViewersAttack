using UnityEngine;
using Verse;

namespace ViewersAttack;

public sealed partial class RaidLink
{
    private const float PanelWidth = 232f, PanelHeight = 36f;
    private int? overlayWaiting;
    private int overlayActive;
    private long overlayUpdated = -10000;
    private bool movingPanel;
    private Vector2 grabOffset;

    private void DrawLobbyOverlay()
    {
        float dx = Math.Max(1f, UI.screenWidth - PanelWidth - 24f);
        float dy = Math.Max(1f, UI.screenHeight - PanelHeight - 24f);
        if (movingPanel)
        {
            Vector2 top = UI.MousePositionOnUIInverted - grabOffset;
            Integration.OverlayX = Mathf.Clamp01((top.x - 12f) / dx);
            Integration.OverlayY = Mathf.Clamp01((top.y - 12f) / dy);
            if (!Input.GetMouseButton(0))
            {
                movingPanel = false;
                Integration.Instance.WriteSettings();
            }
        }
        float x = 12f + dx * Mathf.Clamp01(Integration.OverlayX);
        float y = 12f + dy * Mathf.Clamp01(Integration.OverlayY);
        if (!movingPanel && Integration.OverlayX == 1f && Integration.OverlayY == 0f)
        {
            var bar = Find.ColonistBar;
            foreach (var pos in bar.DrawLocs)
                if (pos.x + bar.Size.x + 12f > x)
                    y = Math.Max(y, pos.y + bar.Size.y + 28f);
        }
        var rect = new Rect(Mathf.Round(x), Mathf.Round(y), PanelWidth, PanelHeight);
        Find.WindowStack.ImmediateWindow(71320665, rect, WindowLayer.GameUI, LobbyPanel,
            doBackground: false, shadowAlpha: 0f);
    }

    private void LobbyPanel()
    {
        var area = new Rect(0, 0, PanelWidth, PanelHeight);
        Widgets.DrawBoxSolid(area, new Color(.035f, .06f, .08f, Mouse.IsOver(area) ? .9f : .68f));
        var handle = new Rect(0, 0, PanelWidth - 36f, PanelHeight);
        var e = Event.current;
        if (e.type == EventType.MouseDown && e.button == 0 && handle.Contains(e.mousePosition) && (linked || e.mousePosition.x<20f))
        {
            grabOffset = e.mousePosition;
            movingPanel = true;
            e.Use();
        }
        TooltipHandler.TipRegion(linked ? handle : new Rect(0,0,20,PanelHeight), "Viewers Attack! · Drag to move the lobby overlay");
        for (int i = 0; i < 3; i++)
            Widgets.DrawBoxSolid(new Rect(7, 12 + i * 5, 6, 2), Color.gray);
        bool current = clock.ElapsedMilliseconds - overlayUpdated < 3000;
        string waiting = current ? overlayWaiting?.ToString() ?? "–" : "–";
        string active = current ? overlayActive.ToString() : "–";
        var font = Text.Font;
        var anchor = Text.Anchor;
        Text.Font = GameFont.Small;
        Text.Anchor = TextAnchor.MiddleLeft;
        if (linked)
        {
            Widgets.Label(new Rect(21, 0, 90, PanelHeight), (SignupTest ? "TEST · " : "Waiting  ") + waiting);
            Widgets.Label(new Rect(114, 0, 82, PanelHeight), "In raid  " + active);
        }
        else
        {
            var setup = new Rect(21, 0, 175, PanelHeight);
            Widgets.Label(setup, Relay == null ? "Choose relay server" : match==null ? "Connect with Twitch" : $"Match {match} · Reopen");
            TooltipHandler.TipRegion(setup, Relay == null ? "Choose where to host." : "Open your private host setup in the browser.");
            if (Widgets.ButtonInvisible(setup))
            {
                if (Relay == null) Find.WindowStack.Add(new RelayWindow(this));
                else OpenLobby();
            }
        }
        Text.Anchor = anchor;
        Text.Font = font;
        if (Widgets.ButtonImage(new Rect(PanelWidth - 29, 7, 22, 22), TexButton.Copy,
                tooltip: "Copy private host lobby link · Single use, expires in 60 seconds. Do not share."))
            OpenLobby(copy: true);
    }
}

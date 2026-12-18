using System.Collections.Concurrent;
using System.Net.Http;
using System.Net.WebSockets;
using System.Text.Json;
using Verse;
using Verse.AI.Group;

namespace ViewersAttack;

public sealed partial class RaidLink
{
    private record ControlMessage(string Raid, Lease[] Orders);
    private record Receipt(int Pawn, int Number, string Result);
    private record Delivery(ControlMessage Message, long At, CancellationToken Token,
        TaskCompletionSource<List<Receipt>> Reply);
    private readonly ConcurrentQueue<Delivery> deliveries = new();
    private CancellationTokenSource controlStop;
    private Task controlTask;
    private long retryControl;

    // Both transports enter here on the game thread. Accept ignores duplicate numbers.
    private void ApplyOrder(Lease lease, Pawn p, Orders controller, Participant entry)
    {
        int prior = controller.Ack;
        controller.Accept(lease.Order, Find.TickManager.Paused, MissionFor(p.GetLord()));
        if (controller.Ack == prior) return;
        processed[lease.Pawn] = controller.Ack;
        entry.Orders++;
    }

    private void StopControl()
    {
        controlStop?.Cancel();
        controlStop?.Dispose();
        controlStop = null;
        controlTask = null;
        deliveries.Clear();
    }

    private void PumpControl(long now)
    {
        if (!HasRaid || controls.Count == 0 || now - lastSuccess > 2500)
        {
            if (controlStop != null) StopControl();
            return;
        }
        if (controlTask?.IsCompleted == true)
        {
            StopControl();
            retryControl = now + 3000;
        }
        if (controlTask == null && now >= retryControl)
        {
            controlStop = new();
            var token = controlStop.Token;
            string current = raid, secret = gameKey;
            controlTask = Task.Run(() => ControlLoop(current, secret, token), token);
        }
        while (deliveries.TryDequeue(out var delivery))
        {
            var receipts = new List<Receipt>();
            if (!delivery.Token.IsCancellationRequested && delivery.Message.Raid == raid &&
                Environment.TickCount64 - delivery.At < 1500 && attacking && !Find.TickManager.Paused)
            {
                foreach (var lease in delivery.Message.Orders ?? [])
                {
                    if (lease.Order == null || !controls.TryGetValue(lease.Pawn, out var controller) ||
                        !participants.TryGetValue(lease.Pawn, out var entry)) continue;
                    var p = roster.FirstOrDefault(p => p.thingIDNumber == lease.Pawn);
                    if (p == null || !p.Spawned || p.Downed || p.Dead || p.GetLord() == null || Preparing(p)) continue;
                    ApplyOrder(lease, p, controller, entry);
                    if (controller.Ack == lease.Order.Number)
                        receipts.Add(new(lease.Pawn, controller.Ack, controller.Result));
                }
            }
            delivery.Reply.TrySetResult(receipts);
        }
    }

    private async Task ControlLoop(string current, string secret, CancellationToken token)
    {
        try
        {
            using var socket = new ClientWebSocket();
            // Custom game headers must stay on the configured relay even if
            // a proxy sends a redirect during the WebSocket handshake.
            using var transport = new HttpMessageInvoker(new SocketsHttpHandler
                { UseProxy = false, AllowAutoRedirect = false, UseCookies = false });
            socket.Options.SetRequestHeader("X-VA-Game", secret);
            socket.Options.SetRequestHeader("X-VA-Session", session);
            socket.Options.SetRequestHeader("X-VA-Raid", current);
            var endpoint = new UriBuilder(Relay) { Scheme = Relay.StartsWith("https") ? "wss" : "ws",
                Path = "/ws", Query = "control=1" };
            using var timeout = CancellationTokenSource.CreateLinkedTokenSource(token);
            timeout.CancelAfter(5000);
            await socket.ConnectAsync(endpoint.Uri, transport, timeout.Token);
            var buffer = new byte[65536];
            while (!token.IsCancellationRequested)
            {
                timeout.CancelAfter(4500);
                int count = 0;
                ValueWebSocketReceiveResult part;
                do
                {
                    if (count == buffer.Length) return;
                    part = await socket.ReceiveAsync(buffer.AsMemory(count), timeout.Token);
                    if (part.MessageType != WebSocketMessageType.Text) return;
                    count += part.Count;
                } while (!part.EndOfMessage);
                var msg = JsonSerializer.Deserialize<ControlMessage>(buffer.AsSpan(0, count), Wire);
                if (msg?.Raid != current) return;
                var reply = new TaskCompletionSource<List<Receipt>>(TaskCreationOptions.RunContinuationsAsynchronously);
                deliveries.Enqueue(new(msg, Environment.TickCount64, timeout.Token, reply));
                var accepted = await reply.Task.WaitAsync(timeout.Token);
                await socket.SendAsync(JsonSerializer.SerializeToUtf8Bytes(accepted, Wire).AsMemory(),
                    WebSocketMessageType.Text, true, timeout.Token);
            }
        }
        catch (Exception e) when (e is OperationCanceledException or WebSocketException or JsonException or IOException)
        {
            // The regular frame exchange always carries unacknowledged orders.
        }
    }
}

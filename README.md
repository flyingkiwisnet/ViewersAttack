# Viewers Attack!

*When chat attacks!* Let Twitch viewers join a RimWorld raid and control individual raiders from their browser. The streamer chooses how many raiders viewers can take over.

Each lobby supports up to **30 viewer-controlled raiders** per raid. The default is 25% of eligible raiders, up to 10. Viewers who miss the draw stay queued for the next raid.

The Go relay and browser client are included. You choose where to run the server. Practice uses an illustrated map. Your running game supplies the graphics and sound during a live raid. No RimWorld assets are bundled.

## 1. Install the mod

**Steam Workshop users** can use the installed mod if it has **Mod settings → Viewers Attack! → Relay server**. Enable [Harmony](https://steamcommunity.com/sharedfiles/filedetails/?id=2009463077) before Viewers Attack! and start RimWorld normally. To self-host, [set up the relay](#self-host-for-twitch-viewers). You only need to build the Go server.

<details>
<summary>Build the mod from source on Windows instead</summary>

Install RimWorld 1.7, [Harmony](https://steamcommunity.com/sharedfiles/filedetails/?id=2009463077) and the [.NET 10 SDK](https://dotnet.microsoft.com/download/dotnet/10.0). Close the game. Open PowerShell in the repository folder and run the following for a first install. Enter folder paths without quotes.

```powershell
$env:RimWorldDir = Read-Host 'Folder containing RimWorld.exe'
$env:HarmonyDir = Read-Host 'Harmony folder containing 1.7 (usually steamapps\workshop\content\294100\2009463077)'
dotnet build Source -c Release
if ($LASTEXITCODE) { throw 'Build failed' }
$target = Join-Path $env:RimWorldDir 'Mods/ViewersAttack'
if (Test-Path $target) { throw 'Viewers Attack is already installed' }
Copy-Item -LiteralPath Mod -Destination $target -Recurse
```

Enable **Harmony** before **Viewers Attack!** in the mod list. Keep only one copy enabled. The source build has no preset server. Select a custom or local relay below.

</details>

## 2. Choose how to play

### Try it on one PC

On Windows, install [Go](https://go.dev/dl/) 1.26.12 or newer and run `Start-Local.cmd` in this repository. In **Mod settings → Viewers Attack! → Relay server**, select **Local development**, then **Test connection** and **Apply**. Load a colony and open the lobby from the overlay. Open the viewer link in another tab, enter a test name and select **Practice raid**. No Twitch account is needed for this test.

### Self-host for Twitch viewers

Use a Linux server with Go 1.26.12 or newer and a domain pointing to it. Replace `raid.example.org` everywhere below with your hostname.

1. [Register a Twitch app](https://dev.twitch.tv/console/apps) with client type **Public** and redirect URL `https://raid.example.org/auth/callback`. Copy the **Client ID**. The relay uses the same callback for hosts and viewers.
2. On the server, from the repository root, run the following as a regular user. Replace `YOUR_CLIENT_ID`. This starts with hosting locked so you can look up your Twitch user ID safely.

```sh
cd Relay
go build -trimpath -o viewers-attack .
export VA_DATA_DIR="$HOME/.local/share/viewers-attack"
mkdir -p -m 700 "$VA_DATA_DIR"
export VA_PUBLIC_ORIGIN=https://raid.example.org
export VA_TWITCH_CLIENT_ID=YOUR_CLIENT_ID
export VA_TWITCH_HOSTS=allowlist
./viewers-attack
```

3. For HTTPS, add this site to your [Caddyfile](https://caddyserver.com/docs/quick-starts/reverse-proxy) and reload Caddy. Allow public traffic on ports 80 and 443. Keep port 47831 private.

```caddyfile
raid.example.org {
    reverse_proxy 127.0.0.1:47831
}
```

4. Visit `https://raid.example.org/info`. Check that `hosting`, `hostRestricted` and `twitch` are true and `dev` is false.
5. In RimWorld open **Mod settings → Viewers Attack! → Relay server**. Select **Custom server**, enter `https://raid.example.org` without a path and click **Test connection**. Check that hosting is restricted, then click **Apply**. The mod remembers your choice across restarts.

### Choose who can host

Load a colony, choose **Connect with Twitch** and sign in. The setup page shows your numeric **Twitch ID**. On the server, press Ctrl+C and restart from the same terminal with your ID in place of `12345678`.

```sh
export VA_TWITCH_HOSTS=allowlist:12345678
./viewers-attack
```

For multiple hosts, use `allowlist:12345678,87654321`. Save this setting in your service configuration for future restarts. Only listed accounts can host. Viewers can still join with any Twitch account.

Open **Connect with Twitch** again from RimWorld, sign in, check the matching code and choose **Connect this game**. Share only the **viewer invite** from the host console. Keep the setup link private.

### Change servers

Switch between raids. Applying a different address ends viewer control and disconnects the current game. Open your lobby on the new server and share its new viewer link. Only use a relay you trust with game data. **Reset to default → Apply** restores the official relay on Steam or clears the selection in a source build.

If the selector is locked, start the game without `VA_PUBLIC_ORIGIN`. Launch scripts that set this variable override your saved choice for that session.

See the [relay guide](Relay/README.md) for more settings and tests, plus [security notes](SECURITY.md), [MIT licence](LICENSE) and [third-party notices](THIRD_PARTY_NOTICES.md).

Portions of the materials used to create this content/mod are trademarks and/or copyrighted works of Ludeon Studios Inc. All rights reserved by Ludeon. This content/mod is not official and is not endorsed by Ludeon.

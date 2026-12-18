# Offline analysis of one uninterrupted assault in a Viewers Attack! host export.
# Bounds use the actual picture, sprite, binary pack and forecast accounting.
[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$Path,
    [Parameter(Mandatory)][DateTimeOffset]$FromUtc,
    [Parameter(Mandatory)][DateTimeOffset]$ToUtc
)
$ErrorActionPreference = 'Stop'
$rows = @(Import-Csv -LiteralPath $Path)
$selected = [System.Collections.Generic.List[object]]::new()
$prev = $null
foreach ($row in $rows) {
    $time = [DateTimeOffset]::Parse($row.utc, [Globalization.CultureInfo]::InvariantCulture)
    if ($time -lt $FromUtc) { $prev = $row; continue }
    if ($time -gt $ToUtc) { continue }
    if ($row.phase -ne 'assault' -or $row.paused -ne 'false') {
        throw "Select one uninterrupted unpaused assault. Check $($row.utc)"
    }
    if ($row.client_cache_bytes -eq '' -or
        $null -eq $row.client_cache_bytes -or $null -eq $row.terrain_compared_total) {
        throw "Missing terrain diagnostics at $($row.utc)"
    }
    $selected.Add($row)
}
if (!$selected.Count -or !$prev) { throw 'Need at least one sample and the preceding baseline.' }
# Synthetic guests exercise relay delivery without game-side pixel statistics.
$hostCounters = ![string]::IsNullOrEmpty($prev.terrain_compared_total)
$prior = $prev
$httpMin = $httpMax = $elapsed = $seatSeconds = 0.0
foreach ($r in $selected) {
    $dt = [double]::Parse($r.seconds, [Globalization.CultureInfo]::InvariantCulture)
    $gap = ([DateTimeOffset]$r.utc - [DateTimeOffset]$prior.utc).TotalSeconds
    if ($dt -le 0 -or $gap -le 0 -or [Math]::Abs($gap - $dt) -gt 1.1) { throw "Check gap at $($r.utc)" }
    if ([string]::IsNullOrEmpty($r.terrain_compared_total)) { $hostCounters = $false }
    foreach ($key in 'terrain_compared_total','terrain_no_base_total','terrain_pixels_changed_total','terrain_cells_changed_total','dirty_pixels_things_total','sections_unchanged_total') {
        if ($hostCounters -and [long]$r.$key -lt [long]$prior.$key) { throw "Counter reset at $($r.utc)" }
    }
    $elapsed += $dt
    $seatSeconds += [int]$r.controlling * $dt
    $terrain = [long]$r.terrain_bytes
    $sprite = [long]$r.sprite_bytes
    $pack = [long]$r.pack_bytes
    if ($terrain + $sprite -ne [long]$r.picture_bytes -or $pack -gt [long]$r.picture_bytes) {
        throw "Picture counters do not reconcile at $($r.utc)"
    }
    $httpMin += [Math]::Max([long]0, $terrain - $pack)
    $v4 = [long]$r.v4_full_bytes + [long]$r.v4_patch_bytes
    $httpMax += [Math]::Min(($terrain - $v4), [long]$r.picture_bytes - $pack)
    $prior = $r
}
function Get-IntervalSum([string]$Column) {
    [long]$result = 0
    foreach ($sample in $selected) { $result += [long]$sample.$Column }
    return $result
}
function Get-CounterChange([string]$Column) {
    if (!$hostCounters) { return $null }
    return [long]$selected[-1].$Column - [long]$prev.$Column
}
$total = Get-IntervalSum terrain_bytes
$ahead = Get-IntervalSum client_cache_bytes
$packets = (Get-IntervalSum client_cache_cells) / 289
# The v4 stream includes visible sections too. Its ahead counters are a subset.
$v4full = Get-IntervalSum v4_full_bytes
$v4patch = Get-IntervalSum v4_patch_bytes
$v4ahead = Get-IntervalSum v4_ahead_bytes
$visible = $total - $ahead - $v4ahead
$comparisons = Get-CounterChange terrain_compared_total
$changed = Get-CounterChange terrain_pixels_changed_total
[pscustomobject]@{
    FirstSampleUtc = $selected[0].utc
    LastSampleUtc = $selected[-1].utc
    Seconds = $elapsed
    ViewerSeconds = $seatSeconds
    ViewerBytes = Get-IntervalSum viewer_download_bytes
    TerrainBytes = $total
    TerrainBytesPerViewerSecond = if ($seatSeconds) { [Math]::Round($total / $seatSeconds) }
    WholeSectionBodies = $packets
    WholeSectionBytes = $ahead
    WholeSectionDeltaCount = Get-IntervalSum section_deltas
    FullEquivalentBytesPerSection = if ($packets) { [Math]::Round(($ahead + (Get-IntervalSum section_saved_bytes)) / $packets) }
    V4FullBytes = $v4full
    V4PatchBytes = $v4patch
    V4AheadBytes = $v4ahead
    V4RebaseBytes = Get-IntervalSum v4_rebase_bytes
    V4Installed = Get-IntervalSum v4_installed
    V4Repairs = Get-IntervalSum v4_repairs
    V4Expired = Get-IntervalSum v4_expired
    HTTPPictureBytes = (Get-IntervalSum picture_bytes) - (Get-IntervalSum pack_bytes)
    HTTPTerrainMin = $httpMin
    HTTPTerrainMax = $httpMax
    VisibleWSApproxMin = [Math]::Max(0.0, $visible - $httpMax)
    VisibleWSApproxMax = $visible - $httpMin
    WSFullCells = Get-IntervalSum push_full_cells
    WSXorCells = Get-IntervalSum push_xor_cells
    WSCarryCells = Get-IntervalSum carry_cells
    HostNoBase = Get-CounterChange terrain_no_base_total
    HostIdentical = Get-CounterChange sections_unchanged_total
    HostCompared = $comparisons
    HostChangedPixels = $changed
    HostChangedCells = Get-CounterChange terrain_cells_changed_total
    HostThingsFlagPercent = if ($changed) { [Math]::Round(100 * (Get-CounterChange dirty_pixels_things_total) / $changed, 2) }
    HostDeltaBytes = Get-IntervalSum delta_bytes
    HostDeltaSaved = Get-IntervalSum delta_saved_bytes
}

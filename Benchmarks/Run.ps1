# Requires .NET 10 and the Go toolchain specified in Relay/go.mod.
$ErrorActionPreference = 'Stop'
$previous = $env:VA_BENCH_DIR
$tiered = $env:DOTNET_TieredCompilation
Push-Location $PSScriptRoot
try {
    $env:VA_BENCH_DIR = Join-Path $PSScriptRoot 'bin/fixtures'
    $env:DOTNET_TieredCompilation = '0'
    dotnet run -c Release --project Transport.csproj -- $env:VA_BENCH_DIR
    if ($LASTEXITCODE) { throw 'Failed to generate transport fixtures' }
    Set-Location -LiteralPath (Join-Path $PSScriptRoot '../Relay')
    go test -timeout 6m -count=1 -v -run '^TestTransport' .
    if ($LASTEXITCODE) { throw 'Transport checks failed' }
}
finally {
    $env:VA_BENCH_DIR = $previous
    $env:DOTNET_TieredCompilation = $tiered
    Pop-Location
}

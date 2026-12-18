$ErrorActionPreference = 'Stop'
Push-Location -LiteralPath $PSScriptRoot
$previous = @($env:GOOS, $env:GOARCH, $env:CGO_ENABLED)
try {
    go test ./...
    if ($LASTEXITCODE -ne 0) { throw 'Go tests failed' }
    go vet ./...
    if ($LASTEXITCODE -ne 0) { throw 'Go vet failed' }
    New-Item -ItemType Directory -Force -Path dist | Out-Null
    $env:CGO_ENABLED = '0'
    $env:GOOS = 'linux'
    $checksums = foreach ($architecture in 'amd64', 'arm64') {
        $env:GOARCH = $architecture
        $name = "viewers-attack-linux-$architecture"
        go build -trimpath -ldflags="-s -w" -o "dist/$name" .
        if ($LASTEXITCODE -ne 0) { throw "Build failed for $architecture" }
        (Get-FileHash -Algorithm SHA256 -LiteralPath "dist/$name").Hash.ToLowerInvariant() + "  $name"
    }
    $checksums | Set-Content -Encoding ascii -LiteralPath dist/SHA256SUMS
    $checksums
} finally {
    $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $previous
    Pop-Location
}

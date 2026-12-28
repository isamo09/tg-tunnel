$ErrorActionPreference = 'Stop'
Push-Location (Join-Path $PSScriptRoot '..')
$oldOS = $env:GOOS
$oldArch = $env:GOARCH
$oldCgo = $env:CGO_ENABLED
try {
    New-Item -ItemType Directory -Force -Path dist | Out-Null
    python scripts/desktop-icon.py dist/icons
    if ($LASTEXITCODE -ne 0) { throw "Icon generation failed; install Python and Pillow" }
    go install github.com/tc-hib/go-winres@v0.3.3
    if ($LASTEXITCODE -ne 0) { throw "Resource compiler install failed" }
    $winres = Join-Path (go env GOPATH) 'bin/go-winres.exe'
    & $winres simply --arch amd64,arm64 --icon dist/icons/icon.png --out cmd/tg-tunnel/rsrc --product-name 'TG Tunnel' --file-description 'TG Tunnel'
    if ($LASTEXITCODE -ne 0) { throw "Windows resource generation failed" }
    $env:CGO_ENABLED = '0'
    foreach ($target in @('windows/amd64','windows/arm64','linux/amd64','linux/arm64','darwin/amd64','darwin/arm64')) {
        $parts = $target.Split('/')
        $env:GOOS = $parts[0]
        $env:GOARCH = $parts[1]
        $ext = if ($env:GOOS -eq 'windows') { '.exe' } else { '' }
        go build -buildvcs=false -trimpath '-ldflags=-s -w' -o "dist/tg-tunnel-$($env:GOOS)-$($env:GOARCH)$ext" ./cmd/tg-tunnel
        if ($LASTEXITCODE -ne 0) { throw "Go build failed: $target" }
    }
} finally {
    $env:GOOS = $oldOS
    $env:GOARCH = $oldArch
    $env:CGO_ENABLED = $oldCgo
    Pop-Location
}

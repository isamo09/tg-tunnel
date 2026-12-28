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
    & $winres simply --arch amd64,arm64 --icon dist/icons/icon.png --out cmd/tg-tray/rsrc --product-name 'TG Tunnel' --file-description 'TG Tunnel Desktop'
    if ($LASTEXITCODE -ne 0) { throw 'Tray resource generation failed' }
    $env:CGO_ENABLED = '0'
    foreach ($target in @('windows/amd64','windows/arm64','linux/amd64','linux/arm64','darwin/amd64','darwin/arm64')) {
        $parts = $target.Split('/')
        $env:GOOS = $parts[0]
        $env:GOARCH = $parts[1]
        $ext = if ($env:GOOS -eq 'windows') { '.exe' } else { '' }
        $name = if ($env:GOOS -eq 'windows') { "tg-tunnel-server-$($env:GOOS)-$($env:GOARCH)$ext" } else { "tg-tunnel-$($env:GOOS)-$($env:GOARCH)$ext" }
        go build -buildvcs=false -trimpath '-ldflags=-s -w' -o "dist/$name" ./cmd/tg-tunnel
        if ($LASTEXITCODE -ne 0) { throw "Go build failed: $target" }
        if ($env:GOOS -eq 'windows') {
            go build -buildvcs=false -trimpath '-ldflags=-s -w -H windowsgui' -o "dist/tg-tunnel-$($env:GOOS)-$($env:GOARCH)$ext" ./cmd/tg-tray
            if ($LASTEXITCODE -ne 0) { throw "Tray build failed: $target" }
        }
    }
} finally {
    $env:GOOS = $oldOS
    $env:GOARCH = $oldArch
    $env:CGO_ENABLED = $oldCgo
    Pop-Location
}

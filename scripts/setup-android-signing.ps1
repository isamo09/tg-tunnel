# Run on YOUR Windows computer. This never prints or commits the signing key.
# Requires JDK (keytool), GitHub CLI (gh), and repository admin access.
param([string]$ExistingKeystore = '', [string]$ExistingAlias = 'tg-tunnel')
$ErrorActionPreference = 'Stop'
$Repo = 'isamo09/tg-tunnel'
$Dir = Join-Path $HOME '.tg-tunnel-signing'
$Key = Join-Path $Dir 'tg-tunnel.p12'
$Alias = 'tg-tunnel'
if ($ExistingKeystore) {
    $Key = (Resolve-Path $ExistingKeystore).Path
    $Alias = $ExistingAlias
}
Get-Command keytool,gh -ErrorAction Stop | Out-Null
& gh auth status --hostname github.com
if ($LASTEXITCODE -ne 0) { throw 'First run gh auth login and authorize the GitHub account that owns the repository.' }
New-Item -ItemType Directory -Force $Dir | Out-Null
$Secure = Read-Host 'Enter a strong keystore password (remember it; do not share)' -AsSecureString
$Ptr = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($Secure)
try {
    $env:TG_KEY_PASS = [Runtime.InteropServices.Marshal]::PtrToStringBSTR($Ptr)
    if (-not $ExistingKeystore -and $env:TG_KEY_PASS.Length -lt 12) { throw 'Use at least 12 characters.' }
    if (-not (Test-Path $Key)) {
        & keytool -genkeypair -storetype PKCS12 -keystore $Key -storepass:env TG_KEY_PASS -keypass:env TG_KEY_PASS -alias $Alias -keyalg RSA -keysize 3072 -validity 10000 -dname 'CN=TG Tunnel'
        if ($LASTEXITCODE -ne 0) { throw 'Key generation failed' }
    } else {
        & keytool -list -keystore $Key -storepass:env TG_KEY_PASS -alias $Alias
        if ($LASTEXITCODE -ne 0) { throw 'Existing key/password does not match; never replace the key accidentally.' }
    }
    # For separately protected keys, prompt rather than changing the keystore.
    $keyPass = $env:TG_KEY_PASS
    if ($ExistingKeystore) {
        $answer = Read-Host 'If key password differs from store password, enter it here (otherwise press Enter)' -AsSecureString
        if ($answer.Length -gt 0) {
            $keyPtr = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($answer)
            try { $keyPass = [Runtime.InteropServices.Marshal]::PtrToStringBSTR($keyPtr) } finally { [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($keyPtr) }
        }
    }
    # Send the exact value without PowerShell pipeline's trailing newline.
    function Set-TunnelSecret([string]$Name, [string]$Value) {
        $info = New-Object System.Diagnostics.ProcessStartInfo
        $info.FileName = (Get-Command gh).Source
        $info.Arguments = "secret set $Name -R $Repo"
        $info.UseShellExecute = $false
        $info.RedirectStandardInput = $true
        $proc = [System.Diagnostics.Process]::Start($info)
        try {
            $proc.StandardInput.Write($Value)
            $proc.StandardInput.Close()
            $proc.WaitForExit()
            if ($proc.ExitCode -ne 0) { throw "Failed to save $Name" }
        } finally { $proc.Dispose() }
    }
    # Pin the public certificate fingerprint; no private key material is printed.
    $cert = Join-Path $Dir 'signer-public.der'
    & keytool -exportcert -keystore $Key -storepass:env TG_KEY_PASS -alias $Alias -file $cert
    if ($LASTEXITCODE -ne 0) { throw 'Certificate export failed' }
    $fingerprint = (Get-FileHash -Algorithm SHA256 $cert).Hash.ToLowerInvariant()
    Set-TunnelSecret TG_ANDROID_SIGNER_SHA256 $fingerprint
    Set-TunnelSecret TG_ANDROID_KEYSTORE_B64 ([Convert]::ToBase64String([IO.File]::ReadAllBytes($Key)))
    Set-TunnelSecret TG_ANDROID_STORE_PASSWORD $env:TG_KEY_PASS
    Set-TunnelSecret TG_ANDROID_KEY_ALIAS $Alias
    Set-TunnelSecret TG_ANDROID_KEY_PASSWORD $keyPass
    Write-Host 'Signing secrets saved. Keep a PRIVATE backup of the keystore and password. Never commit it.'
} finally { Remove-Item Env:TG_KEY_PASS -ErrorAction SilentlyContinue; [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($Ptr) }

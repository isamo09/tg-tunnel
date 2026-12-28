# Run on YOUR Windows computer. This never prints or commits the signing key.
# Requires JDK (keytool), GitHub CLI (gh), and repository admin access.
$ErrorActionPreference = 'Stop'
$Repo = 'isamo09/tg-tunnel'
$Dir = Join-Path $HOME '.tg-tunnel-signing'
$Key = Join-Path $Dir 'tg-tunnel.p12'
$Alias = 'tg-tunnel'
Get-Command keytool,gh -ErrorAction Stop | Out-Null
& gh auth status --hostname github.com
if ($LASTEXITCODE -ne 0) { throw 'First run gh auth login and authorize the GitHub account that owns the repository.' }
New-Item -ItemType Directory -Force $Dir | Out-Null
$Secure = Read-Host 'Enter a strong keystore password (remember it; do not share)' -AsSecureString
$Ptr = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($Secure)
try {
    $env:TG_KEY_PASS = [Runtime.InteropServices.Marshal]::PtrToStringBSTR($Ptr)
    if ($env:TG_KEY_PASS.Length -lt 12) { throw 'Use at least 12 characters.' }
    if (-not (Test-Path $Key)) {
        & keytool -genkeypair -storetype PKCS12 -keystore $Key -storepass:env TG_KEY_PASS -keypass:env TG_KEY_PASS -alias $Alias -keyalg RSA -keysize 3072 -validity 10000 -dname 'CN=TG Tunnel'
        if ($LASTEXITCODE -ne 0) { throw 'Key generation failed' }
    } else {
        & keytool -list -keystore $Key -storepass:env TG_KEY_PASS -alias $Alias
        if ($LASTEXITCODE -ne 0) { throw 'Existing key/password does not match; never replace the key accidentally.' }
    }
    # gh accepts secret values over stdin; do not pass them as command-line arguments.
    [Convert]::ToBase64String([IO.File]::ReadAllBytes($Key)) | & gh secret set TG_ANDROID_KEYSTORE_B64 -R $Repo
    if ($LASTEXITCODE -ne 0) { throw 'Failed to save keystore secret' }
    $env:TG_KEY_PASS | & gh secret set TG_ANDROID_STORE_PASSWORD -R $Repo
    if ($LASTEXITCODE -ne 0) { throw 'Failed to save password secret' }
    $Alias | & gh secret set TG_ANDROID_KEY_ALIAS -R $Repo
    if ($LASTEXITCODE -ne 0) { throw 'Failed to save alias secret' }
    $env:TG_KEY_PASS | & gh secret set TG_ANDROID_KEY_PASSWORD -R $Repo
    if ($LASTEXITCODE -ne 0) { throw 'Failed to save key password secret' }
    Write-Host 'Signing secrets saved. Keep a PRIVATE backup of the keystore and password. Never commit it.'
} finally { Remove-Item Env:TG_KEY_PASS -ErrorAction SilentlyContinue; [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($Ptr) }

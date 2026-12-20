# AI Butler one-line installer for Windows (PowerShell 5.1+ / 7+).
#
# Usage:
#   irm https://get.aibutler.dev/install.ps1 | iex
#
# The installer:
#   1. resolves the latest signed GitHub release (or AIBUTLER_VERSION),
#   2. verifies checksums.txt with cosign keyless verification pinned to the
#      release workflow at that exact git tag,
#   3. verifies the release archive's SHA-256 against checksums.txt,
#   4. extracts aibutler.exe into a user-local directory (no admin rights),
#   5. runs `aibutler up` to start the loopback UI and browser onboarding.
#
# Only documented downloads are used: GitHub release assets for
# LumabyteCo/aibutler, and — only if cosign is not already on PATH — the
# pinned cosign v3.1.7 Windows amd64 binary from sigstore/cosign (verified
# against the SHA-256 hard-coded below before execution). `aibutler up` may
# then download Ollama and local models using its own SHA-256-verified
# installer.
#
# Environment overrides:
#   AIBUTLER_VERSION=v0.9.0        install a specific release tag
#   AIBUTLER_INSTALL_DIR=...       install directory
#                                  (default %LOCALAPPDATA%\Programs\aibutler\bin)
#   AIBUTLER_NO_UP=1               install only; do not run `aibutler up`
#   AIBUTLER_COSIGN=C:\path\cosign.exe  use this cosign binary
#   AIBUTLER_RELEASES_BASE_URL=... override release base URL (mirrors/testing)

function Install-Aibutler {
  $ErrorActionPreference = "Stop"
  try {
    [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
  } catch {
    # PowerShell 7 / .NET Core already negotiates TLS correctly.
  }

  $Repo = "LumabyteCo/aibutler"
  $ReleasesBase = if ($env:AIBUTLER_RELEASES_BASE_URL) {
    $env:AIBUTLER_RELEASES_BASE_URL.TrimEnd("/")
  } else {
    "https://github.com/$Repo/releases"
  }
  if ($ReleasesBase -notmatch '^https://' -and $ReleasesBase -notmatch '^http://(localhost|127\.0\.0\.1)(:\d+)?(/|$)') {
    throw "aibutler installer: error: AIBUTLER_RELEASES_BASE_URL must use https://"
  }
  $CosignVersion = "v3.1.7"
  $CosignDownloadBase = "https://github.com/sigstore/cosign/releases/download/$CosignVersion"
  $CosignWindowsAmd64Sha = "be12bfd0f59136ea1c044edbca976a15b448a931239c58e020edc90dd6721695"
  $WorkflowIdentityBase = "https://github.com/$Repo/.github/workflows/release.yml"
  $OidcIssuer = "https://token.actions.githubusercontent.com"

  function Fail([string]$Message) {
    throw "aibutler installer: error: $Message"
  }

  function Info([string]$Message) {
    Write-Host "aibutler installer: $Message"
  }

  function Get-RemoteFile([string]$Url, [string]$OutFile) {
    $params = @{
      Uri     = $Url
      OutFile = $OutFile
      Headers = @{ "User-Agent" = "aibutler-installer" }
    }
    if ($PSVersionTable.PSVersion.Major -lt 6) {
      $params.UseBasicParsing = $true
    }
    try {
      Invoke-WebRequest @params
    } catch {
      Fail "could not download $Url : $($_.Exception.Message)"
    }
  }

  if ([Environment]::OSVersion.Platform -ne [PlatformID]::Win32NT) {
    Fail "this installer is for Windows; use https://get.aibutler.dev on Linux/macOS"
  }

  $rawArch = $env:PROCESSOR_ARCHITECTURE
  if (-not $rawArch) {
    $rawArch = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()
  }
  switch ($rawArch.ToUpperInvariant()) {
    "AMD64" { $GoArch = "amd64" }
    "ARM64" { $GoArch = "arm64" }
    default { Fail "unsupported Windows architecture: $rawArch" }
  }

  $Version = $env:AIBUTLER_VERSION
  if ($Version) {
    $Version = $Version -replace "^[vV]", ""
  } else {
    try {
      $release = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases/latest" `
        -Headers @{ "User-Agent" = "aibutler-installer"; "Accept" = "application/vnd.github+json" }
    } catch {
      Fail "could not resolve the latest AI Butler release: $($_.Exception.Message)"
    }
    if (-not $release.tag_name) {
      Fail "could not determine the latest release tag"
    }
    $Version = ([string]$release.tag_name) -replace "^[vV]", ""
  }
  if (-not $Version -or $Version -notmatch '^[A-Za-z0-9._-]+$') {
    Fail "invalid AI Butler version: $Version"
  }
  $Tag = "v$Version"

  $Tmp = Join-Path ([IO.Path]::GetTempPath()) ("aibutler-install-" + [Guid]::NewGuid().ToString("N"))
  New-Item -ItemType Directory -Path $Tmp -Force | Out-Null

  try {
    # Resolve cosign: explicit override, existing PATH binary, or pinned
    # download (only the Windows amd64 cosign release asset is published).
    $Cosign = $env:AIBUTLER_COSIGN
    if ($Cosign) {
      if (-not (Test-Path -LiteralPath $Cosign -PathType Leaf)) {
        Fail "AIBUTLER_COSIGN not found: $Cosign"
      }
    } else {
      $cosignCmd = Get-Command cosign -ErrorAction SilentlyContinue
      if ($cosignCmd) {
        $Cosign = $cosignCmd.Source
      } else {
        if ($GoArch -ne "amd64") {
          Fail "cosign not found and no pinned cosign build is published for Windows $GoArch; install cosign from https://docs.sigstore.dev/cosign/system_config/installation/ and rerun"
        }
        Info "cosign not found - downloading pinned cosign $CosignVersion (SHA-256 verified)"
        $Cosign = Join-Path $Tmp "cosign.exe"
        Get-RemoteFile "$CosignDownloadBase/cosign-windows-amd64.exe" $Cosign
        $cosignActual = (Get-FileHash -LiteralPath $Cosign -Algorithm SHA256).Hash.ToLowerInvariant()
        if ($cosignActual -ne $CosignWindowsAmd64Sha) {
          Fail "cosign download SHA-256 mismatch (got $cosignActual, want $CosignWindowsAmd64Sha)"
        }
      }
    }

    Info "Installing AI Butler $Tag (windows/$GoArch)"

    $checksums = Join-Path $Tmp "checksums.txt"
    $bundle = Join-Path $Tmp "checksums.txt.sigstore.json"
    Get-RemoteFile "$ReleasesBase/download/$Tag/checksums.txt" $checksums
    Get-RemoteFile "$ReleasesBase/download/$Tag/checksums.txt.sigstore.json" $bundle

    Info "Verifying cosign keyless signature (release.yml@refs/tags/$Tag)"
    $oldEap = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    try {
      $verifyOutput = & $Cosign verify-blob `
        --bundle $bundle `
        --certificate-identity "$WorkflowIdentityBase@refs/tags/$Tag" `
        --certificate-oidc-issuer $OidcIssuer `
        $checksums 2>&1
      $verifyCode = $LASTEXITCODE
    } finally {
      $ErrorActionPreference = $oldEap
    }
    if ($verifyCode -ne 0) {
      $verifyOutput | ForEach-Object { Write-Host $_ }
      Fail "cosign signature verification failed for $Tag"
    }
    Info "Signature verified"

    $archive = "aibutler_${Version}_windows_${GoArch}.zip"
    $line = Get-Content -LiteralPath $checksums |
      Where-Object { $_ -match ('^\s*[0-9a-fA-F]{64}\s+\*?' + [regex]::Escape($archive) + '\s*$') } |
      Select-Object -First 1
    if (-not $line) {
      Fail "checksums.txt has no entry for $archive"
    }
    $expected = ([regex]::Match($line, '^[0-9a-fA-F]{64}')).Value.ToLowerInvariant()
    $archivePath = Join-Path $Tmp $archive
    Get-RemoteFile "$ReleasesBase/download/$Tag/$archive" $archivePath
    $actual = (Get-FileHash -LiteralPath $archivePath -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($actual -ne $expected) {
      Fail "SHA-256 mismatch for $archive (got $actual, want $expected)"
    }
    Info "Archive checksum verified"

    $unpack = Join-Path $Tmp "unpack"
    Expand-Archive -LiteralPath $archivePath -DestinationPath $unpack -Force
    $binary = Join-Path $unpack "aibutler.exe"
    if (-not (Test-Path -LiteralPath $binary -PathType Leaf)) {
      Fail "archive did not contain aibutler.exe"
    }

    $installDir = $env:AIBUTLER_INSTALL_DIR
    if (-not $installDir) {
      $localAppData = $env:LOCALAPPDATA
      if (-not $localAppData) {
        $localAppData = Join-Path $env:USERPROFILE "AppData\Local"
      }
      $installDir = Join-Path $localAppData "Programs\aibutler\bin"
    }
    New-Item -ItemType Directory -Path $installDir -Force | Out-Null
    $dest = Join-Path $installDir "aibutler.exe"
    $tmpDest = Join-Path $installDir (".aibutler.tmp." + [Guid]::NewGuid().ToString("N") + ".exe")
    Copy-Item -LiteralPath $binary -Destination $tmpDest -Force
    if (Test-Path -LiteralPath $dest) {
      Remove-Item -LiteralPath $dest -Force
    }
    Move-Item -LiteralPath $tmpDest -Destination $dest
    Unblock-File -LiteralPath $dest -ErrorAction SilentlyContinue

    $oldEap = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    try {
      $versionOutput = (& $dest version 2>&1 | Select-Object -First 1)
      $versionCode = $LASTEXITCODE
    } finally {
      $ErrorActionPreference = $oldEap
    }
    if ($versionCode -ne 0) {
      Fail "installed binary failed to run: $versionOutput"
    }
    Info "Installed $dest ($versionOutput)"

    $userPath = [Environment]::GetEnvironmentVariable("Path", "User")
    $effectivePath = (@($userPath, $env:Path) | Where-Object { $_ }) -join ";"
    if (($effectivePath -split ";") -notcontains $installDir) {
      Info ("Add {0} to your PATH, e.g.: [Environment]::SetEnvironmentVariable('Path', [Environment]::GetEnvironmentVariable('Path','User') + ';{0}', 'User')" -f $installDir)
    }

    if ($env:AIBUTLER_NO_UP -eq "1") {
      Info "Skipping 'aibutler up' (AIBUTLER_NO_UP=1)"
    } else {
      Info "Starting AI Butler (first run may download Ollama and a local model)..."
      $oldEap = $ErrorActionPreference
      $ErrorActionPreference = "Continue"
      try {
        & $dest up
        $upCode = $LASTEXITCODE
      } finally {
        $ErrorActionPreference = $oldEap
      }
      if ($upCode -ne 0) {
        Fail "'aibutler up' failed with exit code $upCode"
      }
    }
  } finally {
    Remove-Item -LiteralPath $Tmp -Recurse -Force -ErrorAction SilentlyContinue
  }
}

Install-Aibutler

# Standalone Windows PowerShell installer for wg-skills (SHA-256 verified GitHub Release binary).
# Stamped by tooling/generate-manifests.mjs from release-meta.json (v1.3.0).
param(
  [string]$Version = "1.3.0",
  [string]$InstallDir = "$env:LOCALAPPDATA\Programs\wg-skills"
)
$ErrorActionPreference = "Stop"

$Repo = "wundergraph/skills"
$Arch = if ([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture -eq "Arm64") { "arm64" } else { "amd64" }
$Archive = "wg-skills_${Version}_windows_${Arch}.zip"
$BaseUrl = "https://github.com/${Repo}/releases/download/v${Version}"
$Tmp = Join-Path ([System.IO.Path]::GetTempPath()) ("wg-skills-" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Force -Path $Tmp | Out-Null

try {
  $ZipPath = Join-Path $Tmp $Archive
  $SumPath = Join-Path $Tmp "checksums.txt"
  Invoke-WebRequest -Uri "${BaseUrl}/${Archive}" -OutFile $ZipPath
  Invoke-WebRequest -Uri "${BaseUrl}/checksums.txt" -OutFile $SumPath

  $Match = Select-String -Path $SumPath -Pattern " ${Archive}$" | Select-Object -First 1
  if (-not $Match) { throw "Checksum entry not found for ${Archive}" }
  $Expected = ($Match.Line -split "\s+")[0].ToLower()
  $Actual = (Get-FileHash -Algorithm SHA256 -Path $ZipPath).Hash.ToLower()
  if ($Expected -ne $Actual) { throw "SHA-256 checksum mismatch for ${Archive}" }

  Expand-Archive -Path $ZipPath -DestinationPath $Tmp -Force
  New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
  Copy-Item (Join-Path $Tmp "wg-skills.exe") (Join-Path $InstallDir "wg-skills.exe") -Force
  Write-Host "Installed wg-skills v${Version} to ${InstallDir}\wg-skills.exe"
} finally {
  Remove-Item -Recurse -Force $Tmp -ErrorAction SilentlyContinue
}

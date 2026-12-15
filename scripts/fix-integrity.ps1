# Sets the Medium integrity label on built Windows executables.
#
# In sandboxed workspaces the repository directory can be marked Low integrity;
# new executables then inherit that label and WebView2 cannot create its user
# data folder or write to %APPDATA%. Re-labeling the built app and installer
# fixes that. On normal machines or CI the label is already Medium and this
# script is a harmless no-op.

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
$appDir = Join-Path $root "release\windows-amd64"
$targets = @()

$app = Join-Path $appDir "Wenshu.exe"
if (Test-Path $app) { $targets += $app }
if (Test-Path $appDir) {
  $targets += Get-ChildItem $appDir -Filter "wenshu-setup-*-amd64.exe" -ErrorAction SilentlyContinue |
    ForEach-Object { $_.FullName }
}
foreach ($dir in @($appDir, (Join-Path $root "release"))) {
  if (Test-Path $dir) {
    $targets += Get-ChildItem $dir -Filter "wenshu-setup-*-amd64.exe" -ErrorAction SilentlyContinue |
      ForEach-Object { $_.FullName }
  }
}
$targets = $targets | Select-Object -Unique

if ($targets.Count -eq 0) {
  Write-Host "no built executables to relabel"
  exit 0
}
foreach ($target in $targets) {
  icacls $target /setintegritylevel M | Out-Null
  Write-Host "integrity M: $target"
}

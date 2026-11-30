# rox's guest stages for Windows guests, the PowerShell counterpart of bootstrap.sh. rox pipes
# this script in over SSH and runs it with the stage and its arguments. Paths it prints use
# forward slashes (C:/Users/workspace/.rox/NAME), which Windows accepts and rox splits like
# a Unix guest's. Only prepare and agents exist so far; see docs/research/windows-guests.md.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
$stage = $args[0]
# @() keeps the rest an array: with one argument left, PowerShell would unwrap it to a string.
$rest = @($args | Select-Object -Skip 1)

function Add-UserPath([string]$dir) {
  $path = [Environment]::GetEnvironmentVariable('Path', 'User')
  if (($path -split ';') -notcontains $dir) {
    [Environment]::SetEnvironmentVariable('Path', (@($dir) + ($path -split ';' | Where-Object { $_ })) -join ';', 'User')
  }
  if (($env:Path -split ';') -notcontains $dir) { $env:Path = "$dir;$env:Path" }
}
Add-UserPath "$HOME\.local\bin"

function Installed-Version([string]$name) {
  if (-not (Get-Command $name -ErrorAction SilentlyContinue)) { return '' }
  $out = & $name --version 2>$null | Out-String
  if ($out -match '[0-9]+\.[0-9]+\.[0-9]+[^\s]*') { return $Matches[0] }
  return ''
}

function Forward([string]$p) { return $p -replace '\\', '/' }

switch ($stage) {
  'prepare' {
    if (-not (Get-Command git -ErrorAction SilentlyContinue)) { [Console]::Error.WriteLine('Install Git for Windows in the guest.'); exit 1 }
    $base = Join-Path $HOME ".rox\$($rest[0])"
    New-Item -ItemType Directory -Force -Path $base | Out-Null
    # No Rex server runs in a Windows guest, so the socket path is only where one would go.
    Write-Output (Forward $base)
    Write-Output (Forward (Join-Path $base 'r.sock'))
  }
  'agents' {
    foreach ($spec in $rest) {
      $agent, $version = $spec -split '=', 2
      $current = Installed-Version $agent
      if ($current -and ($version -eq 'latest' -or $version -eq $current)) {
        [Console]::Error.WriteLine("$agent $current is installed")
        continue
      }
      [Console]::Error.WriteLine("Installing $agent $version")
      switch ($agent) {
        # Claude Code's native Windows installer; its Bash tool runs in Git for Windows' bash.
        'claude' { & ([scriptblock]::Create((Invoke-RestMethod -UseBasicParsing https://claude.ai/install.ps1))) $version *>&1 | ForEach-Object { [Console]::Error.WriteLine("$_") } }
        default { [Console]::Error.WriteLine("rox can't install $agent in a Windows guest yet"); exit 1 }
      }
      if (-not (Installed-Version $agent)) { [Console]::Error.WriteLine("Installing $agent did not put it on PATH"); exit 1 }
      if ($agent -eq 'claude') {
        # rox supplies the credentials, so skip Claude Code's first-run sign-in screens.
        $file = Join-Path $HOME '.claude.json'
        if (-not (Test-Path $file) -or (Get-Item $file).Length -eq 0) {
          [IO.File]::WriteAllText($file, "{`"hasCompletedOnboarding`": true}`n")
        } elseif (-not (Select-String -Path $file -SimpleMatch '"hasCompletedOnboarding"' -Quiet)) {
          $json = Get-Content -Raw $file | ConvertFrom-Json
          $json | Add-Member -NotePropertyName hasCompletedOnboarding -NotePropertyValue $true -Force
          [IO.File]::WriteAllText($file, ($json | ConvertTo-Json -Depth 64))
        }
      }
    }
  }
  default {
    [Console]::Error.WriteLine("rox has no $stage stage for Windows guests yet")
    exit 1
  }
}

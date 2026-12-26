# Installs the finished app like a person without administrator rights would, lets it open a server, and removes it.
# It would replace your own Workngn, so it runs only on GitHub's computers.
$ErrorActionPreference = "Stop"
if ($env:GITHUB_ACTIONS -ne "true") { throw "This would replace your own Workngn." }
function Check($what, $right) { if (-not $right) { throw "Wrong: $what" }; Write-Output "Right: $what" }

$setup = @(Get-ChildItem "$PSScriptRoot/../target/release/bundle/nsis/*-setup.exe")
Check "there is one installer" ($setup.Count -eq 1)

# What is inside. A computer without WebView2 runs Microsoft's setup, and these computers all have it already.
$text = [System.Text.Encoding]::Latin1.GetString([System.IO.File]::ReadAllBytes($setup[0].FullName))
$rights = @([regex]::Matches($text, 'requestedExecutionLevel\s+level="(\w+)"') | ForEach-Object { $_.Groups[1].Value })
Check "it asks for no administrator rights: $rights" ($rights.Count -eq 1 -and $rights[0] -eq "asInvoker")
$inside = Join-Path $env:RUNNER_TEMP "inside"
& "$env:ProgramFiles\7-Zip\7z.exe" x -y "-o$inside" $setup[0].FullName | Out-Null
Check "it can be unpacked" ($LASTEXITCODE -eq 0)
$files = @(Get-ChildItem $inside -Recurse -File -Force)
Write-Output "Inside: $($files.Name -join ', ')"
Check "it holds the app, so this looks at the right place" ($files.Name -contains "workngn.exe")
Check "it brings nothing that downloads" (-not ($files.Name -match "^(NSISdl|INetC|NScurl)"))
$webview = @($files | Where-Object Name -like "*Webview2Setup*.exe")
Check "Microsoft's setup is inside" ($webview.Count -eq 1)
$signed = Get-AuthenticodeSignature $webview[0].FullName
Check "Microsoft has signed it: $($signed.SignerCertificate.Subject)" ($signed.Status -eq "Valid" -and $signed.SignerCertificate.Subject -match "O=Microsoft Corporation")

$done = Start-Process $setup[0].FullName -ArgumentList "/S" -Wait -PassThru
Check "it ends well" ($done.ExitCode -eq 0)

$place = "$env:LOCALAPPDATA\Workngn"
Check "the app is in the person's own folder" (Test-Path "$place\workngn.exe")
Check "the runner is beside it" (Test-Path "$place\workbench-runner.exe")
Check "nothing is in the folder for everybody" (-not (Test-Path "$env:ProgramFiles\Workngn"))
# This person could write there, so an installer that tried would have left something.
$common = @("HKLM:\Software", "HKLM:\Software\WOW6432Node") | ForEach-Object {
  "$_\Workngn", "$_\workngn", "$_\Networkngn, Inc.", "$_\Classes\workngn", "$_\Microsoft\Windows\CurrentVersion\Uninstall\Workngn"
}
$found = @($common | Where-Object { Test-Path $_ })
$found += @(Get-ItemProperty "HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall\*", "HKLM:\Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\*" -ErrorAction SilentlyContinue |
  Where-Object { "$($_.PSObject.Properties['DisplayName'].Value)" -like "*Workngn*" } | ForEach-Object PSPath)
Check "nothing is in the registry for everybody: $found" ($found.Count -eq 0)
$link = (Get-Item "HKCU:\Software\Classes\workngn\shell\open\command").GetValue("")
Check "links open the app: $link" ($link -like "*$place\workngn.exe*%1*")
Check "it is in the start menu" (@(Get-ChildItem "$env:APPDATA\Microsoft\Windows\Start Menu\Programs" -Recurse -Filter "Workngn.lnk").Count -eq 1)
$version = & "$place\workbench-runner.exe" version
Check "the runner starts: $version" ($LASTEXITCODE -eq 0)

# This person has chosen a server before. Its page tells the server that it was really shown.
$server = "http://127.0.0.1:8765"
$settings = "$env:APPDATA\ai.workngn.desktop"
New-Item $settings -ItemType Directory -Force | Out-Null
@{ server = "$server/"; told = @("closed") } | ConvertTo-Json | Set-Content "$settings\settings.json"
# Nobody answers there. It only matters which program is asked to open it.
$other = "https://127.0.0.1:8766/another-website"
$listener = [System.Net.HttpListener]::new()
$listener.Prefixes.Add("$server/")
$listener.Start()
$app = Start-Process "$place\workngn.exe" -PassThru
$asked = @()
$next = $null
$end = (Get-Date).AddSeconds(90)
while ($asked -notcontains "/shown" -and (Get-Date) -lt $end) {
  if ($null -eq $next) { $next = $listener.GetContextAsync() }
  if (-not $next.Wait(500)) { continue }
  $visit = $next.Result
  $next = $null
  $asked += $visit.Request.Url.AbsolutePath
  $type = "text/html; charset=utf-8"
  $text = "<!doctype html><title>Workngn</title><h1>The installed app shows this page</h1><a href='$other' target='_blank' rel='noopener'>another website</a><script>document.querySelector('a').click(); fetch('/shown')</script>"
  if ($asked[-1] -eq "/api/v1/health") { $type = "application/json"; $text = '{"database":"ok","version":"test"}' }
  $bytes = [System.Text.Encoding]::UTF8.GetBytes($text)
  $visit.Response.ContentType = $type
  $visit.Response.OutputStream.Write($bytes, 0, $bytes.Length)
  $visit.Response.Close()
}
Start-Sleep 3
# Only for people who want to see it. Without a screen there is none, and that is no mistake of the app.
try {
  Add-Type -AssemblyName System.Windows.Forms, System.Drawing
  $screen = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
  $picture = [System.Drawing.Bitmap]::new($screen.Width, $screen.Height)
  [System.Drawing.Graphics]::FromImage($picture).CopyFromScreen($screen.Location, [System.Drawing.Point]::Empty, $screen.Size)
  $picture.Save([System.IO.Path]::GetFullPath("$PSScriptRoot/../target/picture.png"))
} catch { Write-Output "No picture: $_" }
Check "the app shows the page of its server, after asking for: $asked" ($asked -contains "/shown")
$browser = @()
for ($i = 0; $i -lt 30 -and $browser.Count -eq 0; $i++) {
  $browser = @(Get-CimInstance Win32_Process | Where-Object { "$($_.CommandLine)" -like "*$other*" })
  if ($browser.Count -eq 0) { Start-Sleep 1 }
}
Check "a link to another website opens in the browser: $($browser.Name)" ($browser.Count -gt 0 -and $browser.Name -notcontains "workngn.exe")
$browser | ForEach-Object { Stop-Process $_.ProcessId -Force -ErrorAction SilentlyContinue }
Check "the app stays open" (-not $app.HasExited)
$second = Start-Process "$place\workngn.exe" -PassThru
Check "a second start ends by itself" ($second.WaitForExit(10000))
Check "the first one is still open" (-not $app.HasExited)
$listener.Close()
Stop-Process $app.Id
Start-Sleep 3
$before = Get-Content "$settings\settings.json" -Raw
$signIns = "$env:LOCALAPPDATA\ai.workngn.desktop"
Check "the app has kept something for its server" (Test-Path "$signIns\servers\*")

$remove = Start-Process "$place\uninstall.exe" -ArgumentList "/S" -Wait -PassThru
Check "removing ends well" ($remove.ExitCode -eq 0)
for ($i = 0; $i -lt 30 -and (Test-Path "$place\workngn.exe"); $i++) { Start-Sleep 1 } # it goes on in the background
Check "the app is gone" (-not (Test-Path "$place\workngn.exe"))
Check "links don't lead to it any more" (-not (Test-Path "HKCU:\Software\Classes\workngn"))
Check "the settings are still there" ((Get-Content "$settings\settings.json" -Raw) -eq $before -and $before -like "*$server*")
Check "the sign-ins are still there" (Test-Path "$signIns\servers\*")

# Installs the finished app like a person without administrator rights would, lets it open a server, and removes it.
# If another of our three apps lies in target/beside, that one is there the whole time, and must stay as it was.
# It would replace your own Workngn, so it runs only on GitHub's computers.
$ErrorActionPreference = "Stop"
if ($env:GITHUB_ACTIONS -ne "true") { throw "This would replace your own Workngn." }
function Check($what, $right) { if (-not $right) { throw "Wrong: $what" }; Write-Output "Right: $what" }

# The installer's name says which app it is, and everything that belongs to it follows from that.
function App($setup, $port) {
  $kind = if ($setup.Name -match "^Workngn-(Beta|Canary)_") { $Matches[1] } else { "" }
  $name = "Workngn $kind".Trim()
  $end = if ($kind) { $kind.ToLower() } else { "" }
  $link = "workngn-$end".TrimEnd("-")
  $id = "ai.workngn.desktop.$end".TrimEnd(".")
  $place = "$env:LOCALAPPDATA\$name"
  @{
    setup = $setup.FullName; name = $name; link = $link; place = $place
    version = ($setup.Name -split "_")[1]
    program = "$place\$link.exe"; runner = "$place\$("workbench-runner-$end".TrimEnd("-")).exe"
    opens = "HKCU:\Software\Classes\$link"; entry = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\$name"
    settings = "$env:APPDATA\$id\settings.json"; signIns = "$env:LOCALAPPDATA\$id\servers"
    server = "http://127.0.0.1:$port"
  }
}
function Install($app) {
  $done = Start-Process $app.setup -ArgumentList "/S" -Wait -PassThru
  Check "the installer of $($app.name) ends well" ($done.ExitCode -eq 0)
  Check "the app is in the person's own folder" (Test-Path $app.program)
  Check "the runner is beside it" (Test-Path $app.runner)
  Check "nothing is in the folder for everybody" (-not (Test-Path "$env:ProgramFiles\$($app.name)"))
  # This person could write there, so an installer that tried would have left something.
  $common = @("HKLM:\Software", "HKLM:\Software\WOW6432Node") | ForEach-Object {
    "$_\$($app.name)", "$_\Networkngn, Inc.", "$_\Classes\$($app.link)", "$_\Microsoft\Windows\CurrentVersion\Uninstall\$($app.name)"
  }
  $found = @($common | Where-Object { Test-Path $_ })
  $found += @(Get-ItemProperty "HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall\*", "HKLM:\Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\*" -ErrorAction SilentlyContinue |
    Where-Object { "$($_.PSObject.Properties['DisplayName'].Value)" -like "*Workngn*" } | ForEach-Object PSPath)
  Check "nothing is in the registry for everybody: $found" ($found.Count -eq 0)
  $opens = (Get-Item "$($app.opens)\shell\open\command").GetValue("")
  Check "its links open it: $opens" ($opens -like "*$($app.program)*%1*")
  Check "it is in the start menu" (@(Get-ChildItem "$env:APPDATA\Microsoft\Windows\Start Menu\Programs" -Recurse -Filter "$($app.name).lnk").Count -eq 1)
  $entry = Get-ItemProperty $app.entry
  Check "Windows lists it as $($entry.DisplayName) $($entry.DisplayVersion)" ($entry.DisplayName -eq $app.name -and $entry.DisplayVersion -eq $app.version)
  $about = (Get-Item $app.program).VersionInfo
  Check "the program calls itself $($about.ProductName) $($about.ProductVersion)" ($about.ProductName -eq $app.name -and $about.ProductVersion -eq $app.version)
  $version = & $app.runner version
  Check "the runner starts: $version" ($LASTEXITCODE -eq 0 -and "$version" -like "*$($app.version)*")
}
# Everything that the installer has made, with the content of each file.
function Traces($app) {
  $files = @(Get-ChildItem $app.place -Recurse -File -Force | Sort-Object FullName | ForEach-Object { "$($_.FullName) $((Get-FileHash $_.FullName).Hash)" })
  $keys = @($app.opens, "$($app.opens)\shell\open\command", $app.entry | ForEach-Object { $key = Get-Item $_; "$_ " + (@($key.GetValueNames() | ForEach-Object { "$_=$($key.GetValue($_))" }) -join " ") })
  $menu = @(Get-ChildItem "$env:APPDATA\Microsoft\Windows\Start Menu\Programs" -Recurse -Filter "$($app.name).lnk" | ForEach-Object FullName)
  ($files + $keys + $menu) -join "`n"
}

# Nobody answers there. It only matters which program is asked to open it.
$other = "https://127.0.0.1:8766/another-website"
# Answers the app until it has asked for this path, or the time is over.
function Answer($app, $until, $seconds) {
  $end = (Get-Date).AddSeconds($seconds)
  while ($app.asked -notcontains $until -and (Get-Date) -lt $end) {
    if ($null -eq $app.next) { $app.next = $app.listener.GetContextAsync() }
    if (-not $app.next.Wait(500)) { continue }
    $visit = $app.next.Result
    $app.next = $null
    $app.asked += $visit.Request.Url.AbsolutePath
    $type = "text/html; charset=utf-8"
    # A link to the app moves inside the page. So the page tells the server where it is, now and after each move.
    $text = "<!doctype html><title>Workngn</title><h1>$($app.name) shows this page</h1><a href='$other' target='_blank' rel='noopener'>another website</a><script>const say = () => fetch('/at' + location.pathname); addEventListener('popstate', say); say(); $($app.click); fetch('/shown')</script>"
    if ($app.asked[-1] -eq "/api/v1/health") { $type = "application/json"; $text = '{"database":"ok","version":"test"}' }
    $bytes = [System.Text.Encoding]::UTF8.GetBytes($text)
    $visit.Response.ContentType = $type
    $visit.Response.OutputStream.Write($bytes, 0, $bytes.Length)
    $visit.Response.Close()
  }
}
# This person has chosen a server before. Its page tells the server that it was really shown.
function Open($app, $click = "") {
  New-Item (Split-Path $app.settings) -ItemType Directory -Force | Out-Null
  @{ server = "$($app.server)/"; told = @("closed") } | ConvertTo-Json | Set-Content $app.settings
  $app.click = $click
  $app.asked = @()
  $app.next = $null
  $app.listener = [System.Net.HttpListener]::new()
  $app.listener.Prefixes.Add("$($app.server)/")
  $app.listener.Start()
  $app.process = Start-Process $app.program -PassThru
  Answer $app "/shown" 90
  Start-Sleep 3
}
# Only for people who want to see it. Without a screen there is none, and that is no mistake of the app.
function Picture($file) {
  try {
    Add-Type -AssemblyName System.Windows.Forms, System.Drawing
    $screen = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
    $picture = [System.Drawing.Bitmap]::new($screen.Width, $screen.Height)
    [System.Drawing.Graphics]::FromImage($picture).CopyFromScreen($screen.Location, [System.Drawing.Point]::Empty, $screen.Size)
    $picture.Save([System.IO.Path]::GetFullPath("$PSScriptRoot/../target/$file"))
  } catch { Write-Output "No picture: $_" }
}
function Remove($app) {
  $before = Get-Content $app.settings -Raw
  Check "$($app.name) has kept something for its server" (Test-Path "$($app.signIns)\*")
  $remove = Start-Process "$($app.place)\uninstall.exe" -ArgumentList "/S" -Wait -PassThru
  Check "removing $($app.name) ends well" ($remove.ExitCode -eq 0)
  for ($i = 0; $i -lt 30 -and (Test-Path $app.program); $i++) { Start-Sleep 1 } # it goes on in the background
  Check "the app is gone" (-not (Test-Path $app.program))
  Check "links don't lead to it any more" (-not (Test-Path $app.opens))
  Check "the settings are still there" ((Get-Content $app.settings -Raw) -eq $before -and $before -like "*$($app.server)*")
  Check "the sign-ins are still there" (Test-Path "$($app.signIns)\*")
}

$setup = @(Get-ChildItem "$PSScriptRoot/../target/release/bundle/nsis/*-setup.exe")
Check "there is one installer" ($setup.Count -eq 1)
$app = App $setup[0] 8765
$beside = $null
$setup = @(Get-ChildItem "$PSScriptRoot/../target/beside/*-setup.exe" -ErrorAction SilentlyContinue)
if ($setup.Count -gt 0) {
  $beside = App $setup[0] 8767
  Check "$($beside.name) is another app than $($app.name)" ($beside.name -ne $app.name)
}

# What is inside. A computer without WebView2 runs Microsoft's setup, and these computers all have it already.
$text = [System.Text.Encoding]::Latin1.GetString([System.IO.File]::ReadAllBytes($app.setup))
$rights = @([regex]::Matches($text, 'requestedExecutionLevel\s+level="(\w+)"') | ForEach-Object { $_.Groups[1].Value })
Check "it asks for no administrator rights: $rights" ($rights.Count -eq 1 -and $rights[0] -eq "asInvoker")
$inside = Join-Path $env:RUNNER_TEMP "inside"
& "$env:ProgramFiles\7-Zip\7z.exe" x -y "-o$inside" $app.setup | Out-Null
Check "it can be unpacked" ($LASTEXITCODE -eq 0)
$files = @(Get-ChildItem $inside -Recurse -File -Force)
Write-Output "Inside: $($files.Name -join ', ')"
Check "it holds the app, so this looks at the right place" ($files.Name -contains "$($app.link).exe")
Check "it brings nothing that downloads" (-not ($files.Name -match "^(NSISdl|INetC|NScurl)"))
$webview = @($files | Where-Object Name -like "*Webview2Setup*.exe")
Check "Microsoft's setup is inside" ($webview.Count -eq 1)
$signed = Get-AuthenticodeSignature $webview[0].FullName
Check "Microsoft has signed it: $($signed.SignerCertificate.Subject)" ($signed.Status -eq "Valid" -and $signed.SignerCertificate.Subject -match "O=Microsoft Corporation")

if ($beside) {
  Install $beside
  $traces = Traces $beside
}
Install $app
if ($beside) {
  Check "installing $($app.name) left $($beside.name) as it was" ((Traces $beside) -eq $traces)
  Open $beside
  Picture "picture-beside.png"
  Check "$($beside.name) shows the page of its server, after asking for: $($beside.asked)" ($beside.asked -contains "/shown")
}

Open $app "document.querySelector('a').click()"
Picture "picture.png"
Check "$($app.name) shows the page of its server, after asking for: $($app.asked)" ($app.asked -contains "/shown")
$browser = @()
for ($i = 0; $i -lt 30 -and $browser.Count -eq 0; $i++) {
  $browser = @(Get-CimInstance Win32_Process | Where-Object { "$($_.CommandLine)" -like "*$other*" })
  if ($browser.Count -eq 0) { Start-Sleep 1 }
}
Check "a link to another website opens in the browser: $($browser.Name)" ($browser.Count -gt 0 -and $browser.Name -notcontains "$($app.link).exe")
$browser | ForEach-Object { Stop-Process $_.ProcessId -Force -ErrorAction SilentlyContinue }
Check "the app stays open" (-not $app.process.HasExited)
$second = Start-Process $app.program -PassThru
Check "a second start ends by itself" ($second.WaitForExit(10000))
Check "the first one is still open" (-not $app.process.HasExited)

if ($beside) {
  Check "$($beside.name) is open at the same time" (-not $beside.process.HasExited)
  # Windows itself finds the app for each link, as after a click on a website.
  foreach ($pair in @($app, $beside), @($beside, $app)) {
    $mine, $not = $pair
    $page = "/w/for-$($mine.link)"
    Start-Process "$($mine.link)://$($mine.server -replace '^http://')$page"
    Answer $mine "/at$page" 30
    Answer $not "/at$page" 3
    Check "a link with $($mine.link):// opens a page in $($mine.name)" ($mine.asked -contains "/at$page")
    Check "$($not.name) doesn't get it" (-not ("$($not.asked)" -like "*$page*"))
  }
  Check "both are still open" (-not $app.process.HasExited -and -not $beside.process.HasExited)
}
$app.listener.Close()
Stop-Process $app.process.Id
Start-Sleep 3
Remove $app

if ($beside) {
  Check "removing $($app.name) left $($beside.name) as it was" ((Traces $beside) -eq $traces)
  Check "$($beside.name) is still open" (-not $beside.process.HasExited)
  $beside.listener.Close()
  Stop-Process $beside.process.Id
  Start-Sleep 3
  Remove $beside
}

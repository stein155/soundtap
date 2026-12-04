# SoundTap installer for Windows (PowerShell 5.1 or later).
#
#   irm <site>/installer/install.ps1 | iex
#
# Finds SoundTouch speakers that still run Bose's software on this computer's networks,
# lets you pick which ones get SoundTap, and asks each to install it. Stock firmware cannot
# fetch from GitHub over https once its clock is lost: a speaker that was unplugged starts at
# 6 July 2015 and does not set its clock while its only time server, ntp.bose.com, does not
# resolve, so every certificate of today is not yet valid. This computer downloads SoundTap's
# update feed and package and hands them to the speaker over the local network. Nothing is installed
# on this computer.
& {
$ErrorActionPreference = 'Stop'
# Windows PowerShell 5.1 offers only old TLS versions by default; GitHub needs TLS 1.2.
[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
# Non-zero until every picked speaker runs SoundTap (a script run through iex cannot "exit" without closing the window).
$global:LASTEXITCODE = 1
$feed = 'https://raw.githubusercontent.com/stein155/soundtap/main/updates/soundtouch'
# A preview model installs only from the preview package (ADR 0133), which this feed names; a
# speaker is sent here only after its owner picked it and typed "preview".
$previewFeed = 'https://raw.githubusercontent.com/stein155/soundtap/main/updates/soundtouch-preview'
# This script's own site: its versions.json names the models SoundTap installs on, for this
# script, install.sh and the browser installer alike.
$site = 'https://stein155.github.io/soundtap/installer'
$waitMinutes = 10
# A SoundTouch 20 also rewrites its network chip and restarts again, and one install took
# almost nine minutes: it gets twice as long.
$waitMinutesSt20 = 20
# Bose's own web API on the speaker. Tests point these at a fake speaker on this computer.
$stockPort = if ($env:SOUNDTAP_STOCK_PORT) { $env:SOUNDTAP_STOCK_PORT } else { 8090 }
$webPort = if ($env:SOUNDTAP_WEB_PORT) { ":$($env:SOUNDTAP_WEB_PORT)" } else { '' }
$tick = if ($env:SOUNDTAP_TICK) { [int]$env:SOUNDTAP_TICK } else { 5 }
# A speaker that has not left idle by then did not start: 30 seconds after a start that was
# not confirmed, 60 after one that was.
$graceUnconfirmed = if ($env:SOUNDTAP_GRACE_UNCONFIRMED) { [int]$env:SOUNDTAP_GRACE_UNCONFIRMED } else { 30 }
$grace = if ($env:SOUNDTAP_GRACE) { [int]$env:SOUNDTAP_GRACE } else { 60 }

function Test-Private([string]$a) {
    $o = $a.Split('.') | ForEach-Object { [int]$_ }
    ($o[0] -eq 10) -or ($o[0] -eq 172 -and $o[1] -ge 16 -and $o[1] -le 31) -or ($o[0] -eq 192 -and $o[1] -eq 168)
}

# Test-Rule: the speaker's /info type and module type fit one versions.json rule.
function Test-Rule($rule, [string]$type, [string]$moduleType) {
    if ($rule.type -and $type -cne $rule.type) { return $false }
    if ($rule.typeContains -and -not $type.Contains($rule.typeContains)) { return $false }
    if ($rule.moduleType -and $moduleType -cne $rule.moduleType) { return $false }
    $true
}

# Get-Verdict: Status ok, preview (installable, but nobody has run SoundTap on the model) or no
# (not supported yet), and Note, what the list says about the speaker. The Bose software version
# does not count. Unsupported rules count first, then preview rules, then supported ones: a
# SoundTouch 20 that reports the Series III's module is the Series III preview.
function Get-Verdict($table, [string]$type, [string]$moduleType) {
    foreach ($rule in @($table.unsupported)) {
        if (Test-Rule $rule $type $moduleType) {
            return [pscustomobject]@{ Status = 'no'; Note = "  ($($rule.model): not supported yet; skipped)" }
        }
    }
    $rules = @(@($table.preview) | Where-Object { $_ }) + @($table.supported)
    foreach ($rule in $rules) {
        if (-not (Test-Rule $rule $type $moduleType)) { continue }
        if ($rule.preview) {
            return [pscustomobject]@{ Status = 'preview'; Note = "  ($($rule.model): preview, worked out from Bose's software; nobody has run SoundTap on this model yet)" }
        }
        return [pscustomobject]@{ Status = 'ok'; Note = '' }
    }
    [pscustomobject]@{ Status = 'no'; Note = '  (not supported yet: SoundTap has not run on this model; skipped)' }
}

# Get-Feed: the feed to send a listed speaker to. The preview feed only for one whose verdict is
# preview, which the owner picked and confirmed; every other speaker gets the supported feed.
function Get-Feed($speaker) {
    if ($speaker.Model -eq 'preview') { $previewFeed } else { $feed }
}

# Find-Moved: the address of the speaker with that deviceID on any of the /24 networks, scanned
# as at the start, or $null. A SoundTouch 20 often comes back from the install with another
# address. SoundTap reports stock's deviceID (the board's MAC) as deviceId on /api/info.
function Find-Moved($http, [string]$id, $prefixes) {
    $scan = @{}
    foreach ($net in $prefixes) {
        foreach ($i in 1..254) { $a = "$net.$i"; $scan[$a] = $http.GetStringAsync("http://$a/api/info") }
    }
    try { [System.Threading.Tasks.Task]::WaitAll([System.Threading.Tasks.Task[]]$scan.Values) } catch { }
    foreach ($a in ($scan.Keys | Sort-Object { [version]$_ })) {
        $t = $scan[$a]
        if ($t.Status -ne 'RanToCompletion') { continue }
        if ($t.Result -match ('"deviceId": *"' + [regex]::Escape($id) + '"')) { return $a }
    }
    $null
}

# Get-Body: the text of a web response, whatever content type it came with (an unknown type
# leaves Content as bytes).
function Get-Body($r) { [Text.Encoding]::UTF8.GetString($r.RawContentStream.ToArray()) }

# Get-Crc32: the CRC-32 of a file, as the feed writes it (zlib's).
function Get-Crc32([string]$path) {
    if (-not ('SoundTapCrc' -as [type])) {
        Add-Type -TypeDefinition @'
public static class SoundTapCrc {
    public static uint Of(string path) {
        var table = new uint[256];
        for (uint i = 0; i < 256; i++) { uint c = i; for (int k = 0; k < 8; k++) c = (c & 1) != 0 ? 0xEDB88320u ^ (c >> 1) : c >> 1; table[i] = c; }
        uint crc = 0xFFFFFFFFu;
        using (var f = System.IO.File.OpenRead(path)) {
            var b = new byte[1 << 20]; int n;
            while ((n = f.Read(b, 0, b.Length)) > 0) for (int i = 0; i < n; i++) crc = table[(crc ^ b[i]) & 0xFF] ^ (crc >> 8);
        }
        return ~crc;
    }
}
'@
    }
    [SoundTapCrc]::Of($path)
}

# The web server that hands the package over. It runs in a runspace of this process, serves the
# feed (/feed) and the package (/p/<name>) and answers 404 to everything else, so no listings;
# it takes one connection at a time, which is all Bose's software opens. It stops when this
# script stops its listener, or after limit seconds. A TcpListener, not HttpListener: HttpListener
# on an address of this computer needs an http.sys URL ACL, which needs administrator rights.
$serverScript = {
    param($listener, $feedPath, $name, $pkgPath, $limit)
    $deadline = [DateTime]::UtcNow.AddSeconds($limit)
    while ([DateTime]::UtcNow -lt $deadline) {
        try {
            if (-not $listener.Pending()) { Start-Sleep -Milliseconds 100; continue }
            $client = $listener.AcceptTcpClient()
        } catch { break }
        try {
            $client.ReceiveTimeout = 10000; $client.SendTimeout = 60000
            $stream = $client.GetStream()
            $buf = New-Object byte[] 8192; $n = 0; $text = ''
            while ($n -lt $buf.Length -and -not $text.Contains("`r`n`r`n")) {
                $r = $stream.Read($buf, $n, $buf.Length - $n)
                if ($r -le 0) { break }
                $n += $r; $text = [Text.Encoding]::ASCII.GetString($buf, 0, $n)
            }
            $m = [regex]::Match($text, '^(GET|HEAD) (/[^ ?#]*)')
            $file = $null; $type = ''
            if ($m.Success -and $m.Groups[2].Value -ceq '/feed') { $file = $feedPath; $type = 'text/xml' }
            elseif ($m.Success -and $m.Groups[2].Value -ceq "/p/$name") { $file = $pkgPath; $type = 'application/octet-stream' }
            if ($file) { $head = "HTTP/1.1 200 OK`r`nContent-Type: $type`r`nContent-Length: $((Get-Item -LiteralPath $file).Length)`r`nConnection: close`r`n`r`n" }
            else { $head = "HTTP/1.1 404 Not Found`r`nContent-Length: 0`r`nConnection: close`r`n`r`n" }
            $bytes = [Text.Encoding]::ASCII.GetBytes($head)
            $stream.Write($bytes, 0, $bytes.Length)
            if ($file -and $m.Groups[1].Value -eq 'GET') {
                $f = [IO.File]::OpenRead($file)
                try { $f.CopyTo($stream) } finally { $f.Dispose() }
            }
        } catch { } finally { $client.Close() }
    }
}

# Start-Feed: the address of the feed this computer hands to the speaker at $ip, or $null, with
# the reason printed, when the feed or the package cannot be fetched or does not match. It
# fetches the feed and the package once per feed, and starts one web server per computer address.
$script:cleanups = New-Object System.Collections.ArrayList
$script:packages = @{}
$script:served = @{}
function Start-Feed([string]$feedUrl, [string]$ip) {
    $ProgressPreference = 'SilentlyContinue'
    if (-not $script:packages[$feedUrl]) {
        $dir = Join-Path ([IO.Path]::GetTempPath()) ('soundtap-' + [guid]::NewGuid().ToString('N'))
        [void](New-Item -ItemType Directory -Path $dir)
        [void]$script:cleanups.Add({ Remove-Item -LiteralPath $dir -Recurse -Force -ErrorAction SilentlyContinue }.GetNewClosure())
        try { $orig = Get-Body (Invoke-WebRequest -UseBasicParsing -TimeoutSec 30 -Uri $feedUrl) } catch { $orig = '' }
        $index = $orig -replace '[\r\n]', ''
        $img = [regex]::Match($index, '<IMAGE [^>]*>').Value
        $name = [regex]::Match($img, 'FILENAME="([^"]*)"').Groups[1].Value
        $len = [regex]::Match($img, 'LENGTH="([0-9]+)"').Groups[1].Value
        $crc = [regex]::Match($img, 'CRC="0x([0-9a-fA-F]+)"').Groups[1].Value
        $hostUrl = [regex]::Match($index, 'HTTPHOST="([^"]*)"').Groups[1].Value
        $path = [regex]::Match($index, 'URLPATH="([^"]*)"').Groups[1].Value
        if ($name -notmatch '^[A-Za-z0-9._-]+$' -or -not $len -or -not $crc -or -not $hostUrl -or -not $path) {
            Write-Host "  (could not read the feed $feedUrl)"; return $null
        }
        Write-Host "Downloading $name ($([int]([int64]$len / 1MB)) MB) to this computer, to hand it to the speaker..."
        $file = Join-Path $dir $name
        try { Invoke-WebRequest -UseBasicParsing -TimeoutSec 1800 -Uri "$hostUrl/$path/$name" -OutFile $file } catch { Write-Host '  (the download failed)'; return $null }
        if ((Get-Item -LiteralPath $file).Length -ne [int64]$len) { Write-Host '  (the download has the wrong size)'; return $null }
        if ((Get-Crc32 $file) -ne [Convert]::ToUInt32($crc, 16)) { Write-Host "  (the download is damaged: its CRC differs from the feed's)"; return $null }
        $script:packages[$feedUrl] = [pscustomobject]@{ Dir = $dir; Name = $name; File = $file; Feed = $orig }
    }
    $pkg = $script:packages[$feedUrl]
    # Served from this computer's address toward this speaker, on a port the system picks.
    try {
        $udp = New-Object Net.Sockets.UdpClient
        try { $udp.Connect($ip, 80); $me = $udp.Client.LocalEndPoint.Address.ToString() } finally { $udp.Close() }
    } catch { $me = '' }
    if (-not $me) { Write-Host "  (could not find this computer's address on the speaker's network)"; return $null }
    $key = "$feedUrl|$me"
    if (-not $script:served[$key]) {
        $listener = New-Object Net.Sockets.TcpListener ([Net.IPAddress]::Parse($me)), 0
        try { $listener.Start() } catch { Write-Host "  (the web server did not start: $($_.Exception.Message))"; return $null }
        $port = $listener.LocalEndpoint.Port
        $feedFile = Join-Path $pkg.Dir "feed.$port"
        $feedText = $pkg.Feed -replace 'HTTPHOST="[^"]*"', "HTTPHOST=`"http://${me}:$port`"" -replace 'URLPATH="[^"]*"', 'URLPATH="p"'
        [IO.File]::WriteAllText($feedFile, $feedText)
        $ps = [powershell]::Create()
        [void]$ps.AddScript($serverScript).AddArgument($listener).AddArgument($feedFile).AddArgument($pkg.Name).AddArgument($pkg.File).AddArgument(($waitMinutesSt20 + 5) * 60)
        [void]$ps.BeginInvoke()
        [void]$script:cleanups.Add({ $listener.Stop(); $ps.Stop(); $ps.Dispose() }.GetNewClosure())
        $script:served[$key] = "http://${me}:$port/feed"
    }
    $script:served[$key]
}

# Each speaker is sent to the feed this computer hands over (Start-Feed) when it can, else to
# the one on GitHub, which Bose's software may not be able to open.
$speakerFeed = @{}; $github = @{}
function Send-Start($ip) {
    $url = "http://${ip}:$stockPort/swUpdateStart"
    try {
        $r = Invoke-WebRequest -UseBasicParsing -TimeoutSec 15 -Method Post -ContentType 'text/plain' `
            -Body "<swUpdateStart indexUrl=`"$($speakerFeed[$ip])`"/>" -Uri $url
        $answer = Get-Body $r
        if ($answer -match '<error') { return "HTTP $($r.StatusCode), but it says: $answer" }
        return ''
    } catch {
        if ($_.Exception.Response) { return "HTTP $([int]$_.Exception.Response.StatusCode)" }
        return "no answer ($($_.Exception.Message))"
    }
}
$confirmed = @{}
# Wait-Install: follows each picked speaker through Bose's own status, :8090/swUpdateQuery, until
# it runs SoundTap or the install is seen not to have started; needs $ids, $prefixes, $http,
# $confirmed, $github, $speakerFeed and $waitMinutes of the main script.
function Wait-Install($picked) {
    $start = Get-Date
    $end = $start.AddMinutes($waitMinutes)
    $scanned = $start
    $left = $picked
    $idleSince = @{}; $active = @{}; $late = @{}; $failed = @(); $retried = @{}; $shown = @{}; $gone = @{}
    foreach ($ip in $picked) { $idleSince[$ip] = Get-Date }
    while ($left -and (Get-Date) -lt $end) {
        Start-Sleep -Seconds $tick
        # Once a minute after the first two, look on the whole network for speakers that are not
        # back at their old address.
        $rescan = ((Get-Date) - $start).TotalSeconds -ge 120 -and ((Get-Date) - $scanned).TotalSeconds -ge 60
        if ($rescan) { $scanned = Get-Date }
        $still = @()
        foreach ($ip in $left) {
            $at = $null
            try {
                $v = Invoke-RestMethod -TimeoutSec 4 -Uri "http://$ip$webPort/api/version"
                if ($null -ne $v.api) { $at = $ip }
            } catch { }
            if (-not $at -and $rescan -and $ids[$ip]) { $at = Find-Moved $http $ids[$ip] $prefixes }
            if ($at) {
                if ($at -ne $ip) { Write-Host "${ip}: the speaker came back at a new address, $at." }
                Write-Host "${at}: done, it runs SoundTap. Opening http://$at/ to set it up."
                try { Start-Process "http://$at$webPort/" } catch { }
                continue
            }
            # Bose's own status: IDLE, DOWNLOADING, AUTHENTICATING, INSTALLING, COMPLETED or CHECKING,
            # with percentComplete.
            $reply = ''
            try { $reply = (Get-Body (Invoke-WebRequest -UseBasicParsing -TimeoutSec 4 -Uri "http://${ip}:$stockPort/swUpdateQuery")) -replace '[\r\n]', '' } catch { }
            $st = ''
            # The <state> element first, as install.sh reads it; else the first state word anywhere in the reply.
            $word = if ($reply -match '<state>([A-Za-z]+)</state>') { $Matches[1] } else { '' }
            if ($word -match '^(?i:idle|downloading|authenticating|installing|completed|checking)$') { $st = $word.ToLower() }
            elseif ($reply -match '(?i)(idle|downloading|authenticating|installing|completed|checking)') { $st = $Matches[1].ToLower() }
            if (-not $st) {
                if (-not $gone[$ip]) { Write-Host "${ip}: Bose's software stopped answering; the speaker is restarting into SoundTap. Waiting for it..." }
                $gone[$ip] = $true
                $still += $ip
                continue
            }
            $gone[$ip] = $false
            $pct = 0
            if ($reply -match 'percentComplete[^0-9<]*([0-9]+)') { $pct = [int]$Matches[1] }
            if ($st -ne 'idle' -or $pct -gt 0) {
                $active[$ip] = $true
                $idleSince[$ip] = Get-Date
                if ($st -eq 'installing' -or $st -eq 'completed') { $late[$ip] = $true }
                $line = switch ($st) {
                    'downloading' { "downloading $pct%" }
                    'installing' { 'installing' }
                    'authenticating' { 'checking the package' }
                    'checking' { 'checking the update feed' }
                    'completed' { 'install finished, restarting' }
                    default { $st }
                }
                if ($shown[$ip] -ne $line) { Write-Host "${ip}: $line"; $shown[$ip] = $line }
                $still += $ip
                continue
            }
            # Idle after installing or completed: Bose's software is about to die, the speaker restarts.
            if ($late[$ip]) {
                if (-not $gone[$ip]) { Write-Host "${ip}: Bose's software went idle after installing; the speaker is restarting into SoundTap. Waiting for it..." }
                $gone[$ip] = $true
                $still += $ip
                continue
            }
            # Idle at 0 %. Before any progress it has not started; after progress it stopped.
            $limit = if ($confirmed[$ip] -and -not $active[$ip]) { $grace } else { $graceUnconfirmed }
            if (((Get-Date) - $idleSince[$ip]).TotalSeconds -lt $limit) {
                if ($shown[$ip] -ne 'waiting') { Write-Host "${ip}: Bose's software is idle; waiting for the install to start..."; $shown[$ip] = 'waiting' }
                $still += $ip
            } elseif ($active[$ip]) {
                Write-Host "${ip}: Bose's software went back to idle: the install stopped. Its last answer: $reply"
                Write-Host '    Nothing was changed if the speaker still plays as before. Power it off and on, then run this again.'
                $failed += $ip
            } elseif (-not $retried[$ip]) {
                Write-Host "${ip}: the install did not start (Bose's software stays idle at 0%). Asking again..."
                $retried[$ip] = $true
                $why = Send-Start $ip
                if ($why) { Write-Host "${ip}: the request was not confirmed again: $why" } else { $confirmed[$ip] = $true; Write-Host "${ip}: install request sent again." }
                $idleSince[$ip] = Get-Date
                $shown[$ip] = ''
                $still += $ip
            } else {
                Write-Host "${ip}: the install did not start, also not after asking twice. Bose's software answers but stays idle at 0%."
                Write-Host "    Its last answer: $reply"
                if ($github[$ip]) { Write-Host "    The speaker was sent to GitHub's https address, which stock firmware cannot open while its clock is not set (it starts at 2015 after a power cut): this computer could not hand the package over (see above)." }
                Write-Host "    If Windows asked whether PowerShell may use the network, choose Allow (private networks); a firewall that blocks it stops the speaker from fetching the package. On a standard account the Allow needs an administrator, and a prompt you dismissed can leave a block rule: look for PowerShell under Windows Defender Firewall, Allowed apps."
                Write-Host '    Nothing was changed on the speaker. Power it off and on (unplug it for 10 seconds), wait until it'
                Write-Host "    is ready, and run this again. If it still does not start, see 'When something goes wrong' in the install guide."
                $failed += $ip
            }
        }
        $left = $still
    }
    foreach ($ip in $left) {
        Write-Host "${ip}: SoundTap not confirmed after $waitMinutes minutes. Keep it powered and look for it later:"
        Write-Host "    at http://$ip/, under its name in your router's list of devices (its address may have"
        Write-Host "    changed), or at http://soundtap.local. Or see 'When something goes wrong' in the install guide."
        $failed += $ip
    }
    -not $failed
}

# Tests load the functions above without running the installer.
if ($env:SOUNDTAP_INSTALLER_FUNCTIONS) { return }

# Ctrl-C ends the script through this block: the web server and the downloaded package go with it.
try {
try { $table = Invoke-RestMethod -TimeoutSec 15 -Uri "$site/versions.json" } catch { $table = $null }
if (-not ($table -and $table.supported)) {
    Write-Host "Could not load the list of supported speakers ($site/versions.json). Is this computer online?"
    return
}
Add-Type -AssemblyName System.Net.Http
$http = New-Object System.Net.Http.HttpClient
$http.Timeout = [TimeSpan]::FromSeconds(2)

Write-Host "Looking for SoundTouch speakers with Bose's software..."
# The /24 networks of this computer's private addresses; Hyper-V and WSL switches hold no speakers.
$prefixes = Get-NetIPAddress -AddressFamily IPv4 -ErrorAction SilentlyContinue |
    Where-Object { (Test-Private $_.IPAddress) -and $_.InterfaceAlias -notmatch 'vEthernet|WSL|VirtualBox|VMware' } |
    ForEach-Object { ($_.IPAddress.Split('.')[0..2]) -join '.' } | Sort-Object -Unique
if (-not $prefixes) { Write-Host 'This computer has no private IPv4 network address.'; return }

$tasks = @{}
foreach ($net in $prefixes) {
    foreach ($i in 1..254) { $ip = "$net.$i"; $tasks[$ip] = $http.GetStringAsync("http://${ip}:$stockPort/info") }
}
try { [System.Threading.Tasks.Task]::WaitAll([System.Threading.Tasks.Task[]]$tasks.Values) } catch { }

$found = @(); $seen = @{}
foreach ($ip in ($tasks.Keys | Sort-Object { [version]$_ })) {
    $t = $tasks[$ip]
    if ($t.Status -ne 'RanToCompletion') { continue }
    try { $info = ([xml]$t.Result).info } catch { continue }
    if (-not $info) { continue }
    if ($info.deviceID -and $seen[$info.deviceID]) { continue }  # one speaker, several addresses
    $seen[$info.deviceID] = $true
    $verdict = Get-Verdict $table $info.type $info.moduleType
    $found += [pscustomobject]@{ N = $found.Count + 1; Ip = $ip; Id = ($info.deviceID -replace '[^0-9A-Za-z]', ''); Name = $info.name; Type = $info.type; Model = $verdict.Status; Note = $verdict.Note }
}
if (-not $found) {
    Write-Host "No speaker with Bose's software answered. Is it on, and on the same network as this computer?"
    Write-Host 'Speakers that already run SoundTap are not listed: update those from their own web page.'
    return
}
foreach ($s in $found) {
    Write-Host ("  {0}) {1} - {2} at {3}{4}" -f $s.N, $s.Name, $s.Type, $s.Ip, $s.Note)
}

$ok = @($found | Where-Object { $_.Model -eq 'ok' })
$previews = @($found | Where-Object { $_.Model -eq 'preview' })
if (-not $ok -and -not $previews) { Write-Host 'None of these speakers can get SoundTap (see above).'; return }
Write-Host ''
# A preview speaker is never in "all of them": it is picked by its number, then confirmed.
$pickedPreview = $false
if ($ok.Count -eq 1 -and -not $previews) {
    $picked = @($ok[0].Ip)
    if ((Read-Host "Install SoundTap on $($ok[0].Name)? (y/n)") -notmatch '^[yYjJ]') { Write-Host 'Stopped; nothing was changed.'; return }
} else {
    $prompt = if ($ok) { 'Which speakers? Press Enter for all supported ones, or type their numbers (like: 1 3)' } else { 'Only previews here. Type the numbers of the speakers to install (like: 1 3), or press Enter to stop' }
    $choice = Read-Host $prompt
    $numbers = if ($choice.Trim()) { $choice -split '\s+' | Where-Object { $_ } } else { $ok.N }
    $picked = @()
    foreach ($k in $numbers) {
        $s = $found | Where-Object { "$($_.N)" -eq "$k" }
        if (-not $s) { Write-Host "There is no speaker $k."; return }
        if ($s.Model -eq 'preview') { $pickedPreview = $true }
        elseif ($s.Model -ne 'ok') { Write-Host "Speaker $k cannot get SoundTap (see above); skipped."; continue }
        $picked += $s.Ip
    }
    if (-not $picked) { Write-Host 'Nothing to install.'; return }
}
if ($pickedPreview) {
    Write-Host ''
    Write-Host "A preview model: SoundTap is worked out from Bose's own software and nobody has run it on"
    Write-Host 'this model yet. It may not play, its buttons or lamps may be wrong, and its way back may be'
    Write-Host 'unproven. Read first:'
    Write-Host '  https://stein155.github.io/soundtap/owners/compatibility/#previews'
    if ((Read-Host 'Type preview to install on it anyway') -cne 'preview') { Write-Host 'Stopped; nothing was changed.'; return }
}

Write-Host ''
Write-Host "SoundTap replaces Bose's software on the speaker. You can go back to Bose later:"
Write-Host '  https://stein155.github.io/soundtap/owners/install/#going-back-to-bose'
if ((Read-Host 'Continue? (y/n)') -notmatch '^[yYjJ]') { Write-Host 'Stopped; nothing was changed.'; return }

foreach ($ip in $picked) {
    $github_feed = Get-Feed ($found | Where-Object { $_.Ip -eq $ip } | Select-Object -First 1)
    $local = Start-Feed $github_feed $ip
    if ($local) { $speakerFeed[$ip] = $local } else { $speakerFeed[$ip] = $github_feed; $github[$ip] = $true }
    $why = Send-Start $ip
    if (-not $why) { $confirmed[$ip] = $true; Write-Host "${ip}: install request sent." }
    else {
        Write-Host "${ip}: the install request was not confirmed: $why"
        Write-Host "    It may still have arrived; watching Bose's own status to see."
    }
}
# Each speaker is followed by the address it had and by its deviceID, which stays the same
# when the address does not.
$ids = @{}; $st20 = $false
foreach ($ip in $picked) {
    $s = $found | Where-Object { $_.Ip -eq $ip } | Select-Object -First 1
    $ids[$ip] = $s.Id
    if ($s.Type -ceq 'SoundTouch 20') { $st20 = $true }
}
if ($st20) { $waitMinutes = $waitMinutesSt20 }

Write-Host ''
Write-Host "Following the install through the speaker's own status. Leave the speakers alone and keep them"
Write-Host 'plugged in; once it starts, this takes about five minutes.'
if ($st20) { Write-Host "A SoundTouch 20 takes longer, and often comes back at another address: this waits up to $waitMinutes minutes." }
if (Wait-Install $picked) { $global:LASTEXITCODE = 0 }
} finally {
    foreach ($c in $script:cleanups) { try { & $c } catch { } }
}
}

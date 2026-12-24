# SoundTap installer for Windows (PowerShell 5.1 or later).
#
#   irm <site>/installer/install.ps1 | iex
#
# Finds SoundTouch speakers that still run Bose's software on this computer's networks,
# lets you pick which ones get SoundTap, and asks each to download and install it from
# SoundTap's update feed on GitHub. Stock firmware cannot fetch over https while its clock is
# wrong: a speaker that was unplugged starts at 6 July 2015 and sets its clock itself
# once it has internet. This waits for that first. Nothing is installed on this computer.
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
# script and install.sh alike.
$site = 'https://stein155.github.io/soundtap/installer'
$waitMinutes = 10
# A SoundTouch 20 also rewrites its network chip and restarts again, and one install took
# almost nine minutes: it gets twice as long, and so do the models with that chip.
$waitMinutesSt20 = 20
# How long to wait for a speaker's clock to be right before the install is asked for.
$clockWait = if ($env:SOUNDTAP_CLOCK_WAIT) { [int]$env:SOUNDTAP_CLOCK_WAIT } else { 600 }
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

# Get-Verdict: Status ok, preview or untested (both installable after the extra confirmation) or
# no (not supported), Note, what the list says about the speaker, and for an untested model its
# Name and its Device id in the feed. The Bose software version does not count. Unsupported rules
# count first, then preview rules, then untested ones, then supported ones: a SoundTouch 20 that
# reports the Series III's module is the untested Series III.
function Get-Verdict($table, [string]$type, [string]$moduleType) {
    foreach ($rule in @($table.unsupported)) {
        if (Test-Rule $rule $type $moduleType) {
            return [pscustomobject]@{ Status = 'no'; Note = "  ($($rule.model): not supported; skipped)" }
        }
    }
    $rules = @((@($table.preview) + @($table.untested) + @($table.supported)) | Where-Object { $_ })
    foreach ($rule in $rules) {
        if (-not (Test-Rule $rule $type $moduleType)) { continue }
        if ($rule.preview) {
            return [pscustomobject]@{ Status = 'preview'; Note = "  ($($rule.model): preview, not validated)" }
        }
        if ($rule.untested) {
            return [pscustomobject]@{ Status = 'untested'; Note = "  ($($rule.model): SoundTap has not been tested on this model yet)"; Name = $rule.model; Device = $rule.device }
        }
        return [pscustomobject]@{ Status = 'ok'; Note = '' }
    }
    [pscustomobject]@{ Status = 'no'; Note = '  (not supported; skipped)' }
}

# Confirm-Release: an untested model installs only from a release that takes it, and this site may
# be ahead of the newest one: its feed has to list the model's device. Where it does not, or cannot
# be read, the verdict becomes no and says why, so the speaker is not offered and nothing is asked
# of it. The feed is fetched once.
$feedText = @{}
function Confirm-Release($verdict, [string]$url) {
    if ($verdict.Status -ne 'untested') { return $verdict }
    if (-not $feedText[$url]) {
        try { $feedText[$url] = Get-Body (Invoke-WebRequest -UseBasicParsing -TimeoutSec 15 -Uri $url) } catch { }
    }
    $text = [string]$feedText[$url]
    if ($text.Contains("<DEVICE ID=`"$($verdict.Device)`"")) { return $verdict }
    $why = if ($text.Contains('<DEVICE ID=')) { 'the newest SoundTap release does not install on this model yet, a later one will; skipped' }
    else { "could not read SoundTap's update feed to see whether it has this model; skipped, try again later" }
    [pscustomobject]@{ Status = 'no'; Note = "  ($($verdict.Name): $why)" }
}

# Get-Feed: the feed to send a listed speaker to. The preview feed only for one whose verdict is
# preview, which the owner picked and confirmed; every other speaker, an untested one too, gets
# the ordinary feed.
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

# Wait-Clock: stock fetches SoundTap from GitHub over https, which fails while the speaker's clock
# is wrong (every certificate of today is then not yet valid). A speaker that lost power starts
# at 6 July 2015 (the ST10 has no clock battery) and sets its clock itself once
# it has internet, usually within a minute; one night it stayed at 2015 for at least 27 minutes.
# This waits until the speaker's :8090/clockTime is within 5 minutes of this computer's, and
# gives up after $clockWait seconds (10 minutes) with advice; it returns $true when the clock is right.
function Wait-Clock([string]$ip) {
    $end = (Get-Date).AddSeconds($clockWait)
    $next = Get-Date
    while ($true) {
        $t = $null
        try {
            $body = Get-Body (Invoke-WebRequest -UseBasicParsing -TimeoutSec 4 -Uri "http://${ip}:$stockPort/clockTime")
            if ($body -match 'utcTime="([0-9]+)"') { $t = [int64]$Matches[1] }
        } catch { }
        if ($null -ne $t -and [math]::Abs([DateTimeOffset]::UtcNow.ToUnixTimeSeconds() - $t) -le 300) { return $true }
        if ((Get-Date) -ge $end) { break }
        if ((Get-Date) -ge $next) {
            $minutes = [int]($clockWait / 60)
            if ($null -ne $t) { Write-Host "${ip}: the speaker's clock is not set yet (it needs the internet for that); waiting for it, up to $minutes minutes..." }
            else { Write-Host "${ip}: the speaker does not report its clock yet; waiting for it, up to $minutes minutes..." }
            $next = (Get-Date).AddSeconds(60)
        }
        Start-Sleep -Seconds $tick
    }
    Write-Host "${ip}: the speaker's clock is still not set after $([int]($clockWait / 60)) minutes, so it cannot download SoundTap from GitHub."
    Write-Host '    Nothing was changed on the speaker. Check that it has internet access (the router, and that the speaker'
    Write-Host '    is on the network), unplug it for 10 seconds and plug it in again, wait two minutes, and run this again.'
    $false
}

# Each speaker downloads SoundTap from the feed on GitHub (Get-Feed) itself.
$speakerFeed = @{}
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
# The picked speakers of an untested model: they end with the owner's question (ADR 0146), which
# nothing here waits for.
$onTrial = @{}
function Write-Trial {
    Write-Host "    SoundTap has not been tested on this model yet, so it asks you one thing: open the speaker's page"
    Write-Host '    or the SoundTap app and answer whether its sound and network work. Without an answer within 24 hours,'
    Write-Host '    or without a network in the first hour after switching on, the speaker goes back to'
    Write-Host "    Bose's software by itself."
}
# Wait-Install: follows each picked speaker through Bose's own status, :8090/swUpdateQuery, until
# it runs SoundTap or the install is seen not to have started; needs $ids, $prefixes, $http,
# $confirmed, $onTrial, $speakerFeed and $waitMinutes of the main script.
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
                if ($onTrial[$ip]) { Write-Trial }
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
                Write-Host '    The speaker downloads SoundTap from GitHub over https, which fails when it has no internet access or its clock is wrong.'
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

# Get-ReleaseFeeds: the feeds belong to their release, every OS release carries its own two as
# assets (RELEASING.md). The newest published stable OS release decides, found by paging GitHub's
# release list (it mixes app and OS releases, newest first): its feeds are returned as Feed and
# Preview, $null when it has none (made before the feeds were assets) or the lookup fails, and the
# files on main (above) stay the way. Only while no stable OS release exists at all does the newest
# alpha that has them decide. A draft or a withdrawn release never counts.
function Get-ReleaseFeeds {
    try {
        $found = @()
        for ($page = 1; $page -le 20; $page++) {
            $list = Invoke-RestMethod -TimeoutSec 15 -Uri "https://api.github.com/repos/stein155/soundtap/releases?per_page=100&page=$page" -Headers @{ Accept = 'application/vnd.github+json' }
            if (-not $list) { break }
            foreach ($r in $list) {
                if ($r.draft -or $r.body -match '(?m)^Withdrawn:') { continue }
                $m = [regex]::Match([string]$r.tag_name, '^(?:os-)?v(\d+)\.(\d+)\.(\d+)(-alpha\.(\d+))?$')
                if (-not $m.Success) { continue }
                $main = @($r.assets | Where-Object { $_.name -ceq 'soundtouch' })
                $preview = @($r.assets | Where-Object { $_.name -ceq 'soundtouch-preview' })
                $alpha = $m.Groups[4].Success
                $found += [pscustomobject]@{
                    Alpha = $alpha; Feed = if ($main -and $preview) { $main[0].browser_download_url } else { $null }
                    Preview = if ($main -and $preview) { $preview[0].browser_download_url } else { $null }
                    Version = [version]::new([int]$m.Groups[1].Value, [int]$m.Groups[2].Value, [int]$m.Groups[3].Value, $(if ($alpha) { [int]$m.Groups[5].Value } else { 0 }))
                }
            }
            # GitHub lists newest first, so the first page with a stable release has the newest one.
            if ($found | Where-Object { -not $_.Alpha }) { break }
        }
        $newest = @($found | Where-Object { -not $_.Alpha } | Sort-Object Version -Descending)
        if (-not $newest) { $newest = @($found | Where-Object { $_.Feed } | Sort-Object Version -Descending) }
        if ($newest -and $newest[0].Feed) { return $newest[0] }
    } catch { }
    return $null
}

# Tests load the functions above without running the installer.
if ($env:SOUNDTAP_INSTALLER_FUNCTIONS) { return }
$latest = Get-ReleaseFeeds
if ($latest) { $feed = $latest.Feed; $previewFeed = $latest.Preview }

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
    $verdict = Confirm-Release (Get-Verdict $table $info.type $info.moduleType) $feed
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
$untested = @($found | Where-Object { $_.Model -eq 'untested' })
if (-not $ok -and -not $previews -and -not $untested) { Write-Host 'None of these speakers can get SoundTap (see above).'; return }
Write-Host ''
# A preview or untested speaker is never in "all of them": it is picked by its number, then confirmed.
$pickedPreview = $false; $pickedUntested = $false
if ($ok.Count -eq 1 -and -not $previews -and -not $untested) {
    $picked = @($ok[0].Ip)
    if ((Read-Host "Install SoundTap on $($ok[0].Name)? (y/n)") -notmatch '^[yYjJ]') { Write-Host 'Stopped; nothing was changed.'; return }
} else {
    $prompt = if ($ok) { 'Which speakers? Press Enter for all tested models, or type their numbers (like: 1 3)' } else { 'No tested models here. Type the numbers of the speakers to install (like: 1 3), or press Enter to stop' }
    $choice = Read-Host $prompt
    $numbers = if ($choice.Trim()) { $choice -split '\s+' | Where-Object { $_ } } else { $ok.N }
    $picked = @()
    foreach ($k in $numbers) {
        $s = $found | Where-Object { "$($_.N)" -eq "$k" }
        if (-not $s) { Write-Host "There is no speaker $k."; return }
        if ($s.Model -eq 'preview') { $pickedPreview = $true }
        elseif ($s.Model -eq 'untested') { $pickedUntested = $true; $onTrial[$s.Ip] = $true }
        elseif ($s.Model -ne 'ok') { Write-Host "Speaker $k cannot get SoundTap (see above); skipped."; continue }
        $picked += $s.Ip
    }
    if (-not $picked) { Write-Host 'Nothing to install.'; return }
}
if ($pickedPreview) {
    Write-Host ''
    Write-Host "Preview, not validated: SoundTap on this model may not play,"
    Write-Host 'its buttons or lamps may be wrong, and it may have no way back to Bose. Read first:'
    Write-Host '  https://stein155.github.io/soundtap/owners/compatibility/'
    if ((Read-Host 'Type preview to install on it anyway') -cne 'preview') { Write-Host 'Stopped; nothing was changed.'; return }
}
if ($pickedUntested) {
    Write-Host ''
    Write-Host 'SoundTap has not been tested on this model yet. Its sound, buttons, lamps or display may be wrong.'
    Write-Host "After installing, open the speaker's page or the SoundTap app and answer whether sound and network"
    Write-Host 'work. Without an answer within 24 hours, or without a network in the first hour after switching on,'
    Write-Host "the speaker goes back to Bose's software by itself. Read first:"
    Write-Host '  https://stein155.github.io/soundtap/owners/compatibility/'
    if ((Read-Host 'Type untested to install on it anyway') -cne 'untested') { Write-Host 'Stopped; nothing was changed.'; return }
}

Write-Host ''
Write-Host "SoundTap replaces Bose's software on the speaker. You can go back to Bose later:"
Write-Host '  https://stein155.github.io/soundtap/owners/install/#going-back-to-bose'
if ((Read-Host 'Continue? (y/n)') -notmatch '^[yYjJ]') { Write-Host 'Stopped; nothing was changed.'; return }

# The speaker fetches SoundTap from GitHub over https, which needs its clock to be right.
$ready = @(); $notReady = @()
foreach ($ip in $picked) { if (Wait-Clock $ip) { $ready += $ip } else { $notReady += $ip } }
if (-not $ready) { return }
$picked = $ready
foreach ($ip in $picked) {
    $speakerFeed[$ip] = Get-Feed ($found | Where-Object { $_.Ip -eq $ip } | Select-Object -First 1)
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
    if ($s.Type -cin 'SoundTouch 20', 'SoundTouch 30', 'SoundTouch Portable') { $st20 = $true }
}
if ($st20) { $waitMinutes = $waitMinutesSt20 }

Write-Host ''
Write-Host "Following the install through the speaker's own status. Leave the speakers alone and keep them"
Write-Host 'plugged in; once it starts, this takes about five minutes.'
if ($st20) { Write-Host "A SoundTouch 20, 30 or Portable takes longer, and often comes back at another address: this waits up to $waitMinutes minutes." }
if ((Wait-Install $picked) -and -not $notReady) { $global:LASTEXITCODE = 0 }
}

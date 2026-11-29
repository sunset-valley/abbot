#requires -Version 5.1
param(
    [Parameter(Mandatory = $true)]
    [string]$InstallScriptPath,
    [string]$WorkParent = ''
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

if (-not (Test-Path -LiteralPath $InstallScriptPath -PathType Leaf)) {
    throw "Install script not found: $InstallScriptPath"
}

$script:Utf8NoBom = New-Object System.Text.UTF8Encoding($false)
$script:CurrentExe = (Get-Process -Id $PID).Path
$script:Assertions = 0

if (-not ('TestHttpMockServer' -as [type])) {
    Add-Type -TypeDefinition @'
using System;
using System.IO;
using System.Net;
using System.Net.Sockets;
using System.Text;
using System.Threading;

public sealed class TestHttpMockServer : IDisposable {
    private readonly TcpListener _listener;
    private readonly Thread _thread;
    private volatile bool _running;
    private volatile string _body;
    public int Port { get; private set; }
    public string BaseUrl { get { return "http://127.0.0.1:" + Port; } }
    public int InstallerRequests;

    public TestHttpMockServer(string installerBody) {
        _body = installerBody;
        _listener = new TcpListener(IPAddress.Loopback, 0);
        _listener.Start();
        Port = ((IPEndPoint)_listener.LocalEndpoint).Port;
        _running = true;
        _thread = new Thread(Loop);
        _thread.IsBackground = true;
        _thread.Start();
    }

    private void Loop() {
        while (_running) {
            try {
                using (var client = _listener.AcceptTcpClient())
                using (var stream = client.GetStream()) {
                    var reader = new StreamReader(stream, Encoding.ASCII, false, 1024, true);
                    var requestLine = reader.ReadLine() ?? "";
                    while (true) {
                        var line = reader.ReadLine();
                        if (string.IsNullOrEmpty(line)) break;
                    }
                    if (requestLine.StartsWith("GET /install/linger-computer.ps1 ", StringComparison.Ordinal)) {
                        Interlocked.Increment(ref InstallerRequests);
                        var bytes = Encoding.UTF8.GetBytes(_body);
                        var header = Encoding.ASCII.GetBytes(
                            "HTTP/1.1 200 OK\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Length: " +
                            bytes.Length + "\r\nConnection: close\r\n\r\n");
                        stream.Write(header, 0, header.Length);
                        stream.Write(bytes, 0, bytes.Length);
                    } else {
                        var header = Encoding.ASCII.GetBytes(
                            "HTTP/1.1 404 Not Found\r\nContent-Length: 0\r\nConnection: close\r\n\r\n");
                        stream.Write(header, 0, header.Length);
                    }
                }
            } catch {
                if (!_running) break;
            }
        }
    }

    public void Dispose() {
        _running = false;
        try { _listener.Stop(); } catch {}
        try { _thread.Join(1000); } catch {}
    }
}
'@
}

function Assert-True([bool]$Condition, [string]$Message) {
    $script:Assertions++
    if (-not $Condition) {
        throw "ASSERTION FAILED: $Message"
    }
}

function Assert-Equal($Actual, $Expected, [string]$Message) {
    $script:Assertions++
    if ($Actual -cne $Expected) {
        throw "ASSERTION FAILED ($Message): expected='$Expected' actual='$Actual'"
    }
}

function Assert-Exit($Result, [int]$ExpectedCode, [string]$Message) {
    $script:Assertions++
    if ($Result.Code -ne $ExpectedCode) {
        throw "ASSERTION FAILED ($Message): expectedCode='$ExpectedCode' actualCode='$($Result.Code)'`nSTDOUT:`n$($Result.StdOut)`nSTDERR:`n$($Result.StdErr)"
    }
}

function Assert-Contains([string]$Haystack, [string]$Needle, [string]$Message) {
    $script:Assertions++
    if ($null -eq $Haystack -or -not $Haystack.Contains($Needle)) {
        throw "ASSERTION FAILED ($Message): expected to contain '$Needle'`nACTUAL:`n$Haystack"
    }
}

function Assert-NotContains([string]$Haystack, [string]$Needle, [string]$Message) {
    $script:Assertions++
    if ($null -ne $Haystack -and $Haystack.Contains($Needle)) {
        throw "ASSERTION FAILED ($Message): expected NOT to contain '$Needle'`nACTUAL:`n$Haystack"
    }
}

function Quote-Arg([string]$Arg) {
    if ($null -eq $Arg -or $Arg.Length -eq 0) { return '""' }
    if ($Arg -notmatch '[\s"\\]') { return $Arg }
    $sb = New-Object System.Text.StringBuilder
    $null = $sb.Append('"')
    $bs = 0
    for ($i = 0; $i -lt $Arg.Length; $i++) {
        $c = $Arg[$i]
        if ($c -eq '\') { $bs++ }
        elseif ($c -eq '"') { $null = $sb.Append('\', $bs * 2 + 1); $null = $sb.Append('"'); $bs = 0 }
        else { if ($bs -gt 0) { $null = $sb.Append('\', $bs); $bs = 0 }; $null = $sb.Append($c) }
    }
    if ($bs -gt 0) { $null = $sb.Append('\', $bs * 2) }
    $null = $sb.Append('"')
    return $sb.ToString()
}

function Invoke-Script([string[]]$ScriptArgs, [hashtable]$EnvOverrides = @{}, [string]$StdIn = '', [string]$ScriptOverride = '', [string]$Cwd = '') {
    $targetScript = if ($ScriptOverride) { $ScriptOverride } else { $InstallScriptPath }
    $all = @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', $targetScript) + $ScriptArgs
    $argStr = ($all | ForEach-Object { Quote-Arg $_ }) -join ' '

    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = $script:CurrentExe
    $psi.Arguments = $argStr
    if ($Cwd) { $psi.WorkingDirectory = $Cwd }
    $psi.UseShellExecute = $false
    $psi.CreateNoWindow = $true
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    $psi.RedirectStandardInput = $true
    $psi.StandardOutputEncoding = [Text.Encoding]::UTF8
    $psi.StandardErrorEncoding = [Text.Encoding]::UTF8
    foreach ($k in $EnvOverrides.Keys) {
        if ($null -eq $EnvOverrides[$k]) { $psi.EnvironmentVariables.Remove($k) }
        else { $psi.EnvironmentVariables[$k] = [string]$EnvOverrides[$k] }
    }

    $proc = [System.Diagnostics.Process]::Start($psi)
    if ($StdIn) {
        $sw = New-Object System.IO.StreamWriter($proc.StandardInput.BaseStream, $script:Utf8NoBom)
        $sw.Write($StdIn)
        $sw.Dispose()
    } else {
        $proc.StandardInput.Close()
    }
    $outTask = $proc.StandardOutput.ReadToEndAsync()
    $errTask = $proc.StandardError.ReadToEndAsync()
    $proc.WaitForExit()
    return [PSCustomObject]@{
        Code = $proc.ExitCode
        StdOut = $outTask.Result
        StdErr = $errTask.Result
    }
}

function Remove-TreeClean([string]$Path) {
    if (-not (Test-Path -LiteralPath $Path)) { return }
    # Remove junctions cleanly without recursing into targets
    Get-ChildItem -LiteralPath $Path -Recurse -Force -ErrorAction SilentlyContinue | ForEach-Object {
        if (($_.Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0 -and $_.PSIsContainer) {
            cmd /c rmdir "$($_.FullName)" 2>$null | Out-Null
        } else {
            try { $_.Attributes = $_.Attributes -band (-bnot [IO.FileAttributes]::ReadOnly) } catch {}
        }
    }
    Remove-Item -LiteralPath $Path -Recurse -Force -ErrorAction SilentlyContinue
}

function New-TestHome([string]$Dir) {
    $homeDir = Join-Path $Dir 'home'
    $null = New-Item -ItemType Directory -Path $homeDir -Force
    return $homeDir
}

function Start-MockServer([string]$Dir, [bool]$Authorized = $false) {
    $compLog = Join-Path $Dir 'computer-calls.jsonl'
    $authLit = if ($Authorized) { 'true' } else { 'false' }
    $psTemplate = @'
$rec = @{
    argv = @($args)
    path = $env:PATH
    systemRoot = $env:SystemRoot
    pathext = $env:PATHEXT
} | ConvertTo-Json -Compress
Add-Content -LiteralPath '__COMP_LOG__' -Value $rec
if ($args.Count -ge 2 -and $args[0] -eq 'auth' -and $args[1] -eq 'status') {
    if ($args -contains '--json') {
        Write-Output '{"version":1,"authorized":__AUTH_LIT__}'
    } else {
        Write-Output 'Authorized: __AUTH_LIT__'
    }
    exit 0
}
if ($args.Count -ge 2 -and $args[0] -eq 'daemon' -and $args[1] -eq 'status') {
    Write-Output 'Daemon: running'
    exit 0
}
exit 0
'@
    $psBody = $psTemplate.Replace('__COMP_LOG__', $compLog.Replace("'", "''")).Replace('__AUTH_LIT__', $authLit)
    $psB64 = [Convert]::ToBase64String($script:Utf8NoBom.GetBytes($psBody))
    $launcherTemplate = (@'
# LingerInstallerEmbedded = $true
$LingerInstallerEmbedded = $true
$web = $env:LINGER_WEB_URL
$uri = [Uri]$web
$h = $uri.Host.ToLowerInvariant()
$envName = if ($h -eq 'localhost' -or $h -eq '127.0.0.1') { 'local-' + $uri.Port } else { 'env-' + $uri.Port }
$bin = if ($env:LINGER_COMPUTER_BIN_DIR) { $env:LINGER_COMPUTER_BIN_DIR } else { Join-Path $env:LOCALAPPDATA 'Linger\bin' }
$null = New-Item -ItemType Directory -Path $bin -Force
$cmdFile = Join-Path $bin "linger-computer-$envName.cmd"
$psHelper = Join-Path $bin "linger-computer-$envName-mock.ps1"
$exe = (Get-Process -Id $PID).Path
$utf8 = New-Object Text.UTF8Encoding($false)
[IO.File]::WriteAllText($psHelper, [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('__PS_B64__')), $utf8)
[IO.File]::WriteAllText($cmdFile, "@echo off`r`n`"$exe`" -NoProfile -ExecutionPolicy Bypass -File `"$psHelper`" %*`r`n", $utf8)
exit 0
'@).Replace('__PS_B64__', $psB64)
    $srv = New-Object TestHttpMockServer($launcherTemplate)
    return @{ Server = $srv; LogPath = $compLog }
}

$baseParent = if ($WorkParent) { $WorkParent } else { [IO.Path]::GetTempPath() }

$baseParent = if ($WorkParent) { $WorkParent } else { [IO.Path]::GetTempPath() }
if (-not (Test-Path -LiteralPath $baseParent)) { $null = New-Item -ItemType Directory -Path $baseParent -Force }
$workRoot = Join-Path $baseParent ("linger-ps-branches-" + [Guid]::NewGuid().ToString('N'))
$null = New-Item -ItemType Directory -Path $workRoot -Force

try {
    Write-Host "Running install.ps1 branch suite on $($script:CurrentExe) (PS $($PSVersionTable.PSVersion))..."

    # 1. AST parse
    $tokens = $null
    $errors = $null
    $null = [System.Management.Automation.Language.Parser]::ParseFile($InstallScriptPath, [ref]$tokens, [ref]$errors)
    Assert-Equal $errors.Count 0 "AST parse errors: $($errors | Out-String)"

    # 2. CLI flags, conflicts, elevation & standalone
    $d1 = Join-Path $workRoot 't1'
    $h1 = New-TestHome $d1
    $env1 = @{ USERPROFILE = $h1; HOME = $h1; LOCALAPPDATA = (Join-Path $d1 'localapp'); LINGER_INSTALL_TEST_ELEVATED = '0' }

    $rHelp = Invoke-Script @('--help') $env1
    Assert-Exit $rHelp 0 '--help exit code'
    Assert-Contains $rHelp.StdOut '--web-url' 'help --web-url'
    Assert-Contains $rHelp.StdOut '--connect' 'help --connect'
    Assert-Contains $rHelp.StdOut '--status' 'help --status'
    Assert-NotContains $rHelp.StdOut '--remove' 'help has no --remove'
    Assert-NotContains $rHelp.StdOut 'stack.ps1' 'help has no stack.ps1'
    Assert-NotContains $rHelp.StdOut 'PI_CODING_AGENT_DIR' 'help has no PI_CODING_AGENT_DIR'

    $rShort = Invoke-Script @('-h') $env1
    Assert-Exit $rShort 0 '-h exit code'

    $rBogus = Invoke-Script @('--bogus') $env1
    Assert-Exit $rBogus 1 '--bogus exit'
    Assert-Contains $rBogus.StdErr 'Unknown option: --bogus' '--bogus msg'

    $rRemoved = Invoke-Script @('--remove') $env1
    Assert-Exit $rRemoved 1 '--remove is no longer an option'
    Assert-Contains $rRemoved.StdErr 'Unknown option: --remove' '--remove msg'

    $rConf = Invoke-Script @('--connect', '--status') $env1
    Assert-Exit $rConf 1 '--connect --status'
    Assert-Contains $rConf.StdErr 'Options --connect and --status cannot be combined' 'conflict'

    $rMissUrl = Invoke-Script @('--web-url') $env1
    Assert-Exit $rMissUrl 1 'missing url'
    Assert-Contains $rMissUrl.StdErr '--web-url requires an origin URL' 'missing url msg'

    $rBadUrl = Invoke-Script @('--web-url=not-an-origin') $env1
    Assert-Exit $rBadUrl 1 'bad url'
    Assert-Contains $rBadUrl.StdErr 'Invalid Linger server URL' 'bad url msg'

    $standaloneDir = Join-Path $d1 'standalone'
    $null = New-Item -ItemType Directory -Path $standaloneDir -Force
    $copiedStandalone = Join-Path $standaloneDir 'install.ps1'
    Copy-Item -LiteralPath $InstallScriptPath -Destination $copiedStandalone
    $rSaHelp = Invoke-Script @('--help') $env1 '' $copiedStandalone $standaloneDir
    Assert-Contains $rSaHelp.StdOut 'Usage: .\install.ps1' 'standalone usage'
    $rSaBad = Invoke-Script @('--web-url', 'http://127.0.0.1:9') $env1 "9`n" $copiedStandalone $standaloneDir
    Assert-Exit $rSaBad 1 'standalone bad choice'
    Assert-NotContains $rSaBad.StdOut 'Docker Compose' 'standalone hides compose'
    Assert-Contains $rSaBad.StdErr 'Invalid choice: 9' 'standalone invalid choice'
    $rSaSkip = Invoke-Script @('--web-url', 'http://127.0.0.1:9') $env1 "`n" $copiedStandalone $standaloneDir
    Assert-Exit $rSaSkip 0 'standalone default skips'
    Assert-Contains $rSaSkip.StdOut '[1/2] Checking Linger server' 'step 1 header'
    Assert-Contains $rSaSkip.StdOut '--connect --web-url http://127.0.0.1:9' 'standalone reconnect hint'

    # Elevation guards (test hook in any session, plus real token check when the host shell itself is elevated)
    $rHookElevConn = Invoke-Script @('--connect', '--web-url', 'http://127.0.0.1:9') @{ USERPROFILE = $h1; HOME = $h1; LOCALAPPDATA = (Join-Path $d1 'localapp'); LINGER_INSTALL_TEST_ELEVATED = '1' }
    Assert-Exit $rHookElevConn 1 'elevated hook rejected on --connect'
    Assert-Contains $rHookElevConn.StdErr 'non-elevated PowerShell' 'elevated hook --connect message'

    $idNow = [Security.Principal.WindowsIdentity]::GetCurrent()
    $isHostElev = (New-Object Security.Principal.WindowsPrincipal($idNow)).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
    if ($isHostElev) {
        $rRealElev = Invoke-Script @('--connect', '--web-url', 'http://127.0.0.1:9') @{ USERPROFILE = $h1; HOME = $h1; LOCALAPPDATA = (Join-Path $d1 'localapp'); LINGER_INSTALL_TEST_ELEVATED = $null }
        Assert-Exit $rRealElev 1 'real elevated token rejected on --connect'
        Assert-Contains $rRealElev.StdErr 'non-elevated PowerShell' 'real elevated message'
    }

    $rElevGuideCancel = Invoke-Script @('--web-url', 'http://127.0.0.1:9') @{ USERPROFILE = $h1; HOME = $h1; LOCALAPPDATA = (Join-Path $d1 'localapp'); LINGER_INSTALL_TEST_ELEVATED = '1' } "n`n"
    Assert-Exit $rElevGuideCancel 0 'elevated guide cancel exit 0'
    Assert-Contains $rElevGuideCancel.StdOut 'running as Administrator' 'elevated warning printed'
    Assert-Contains $rElevGuideCancel.StdOut 'Installation cancelled.' 'elevated guide cancelled'

    # 3. Compose port remapping, semicolon COMPOSE_FILE, owner retry, explicit URL reset
    $dComp = Join-Path $workRoot 't-compose'
    $hComp = New-TestHome $dComp
    $fakeRepo = Join-Path $dComp 'repo'
    $fakeBin = Join-Path $dComp 'fakebin'
    $null = New-Item -ItemType Directory -Path (Join-Path $fakeRepo 'scripts\install') -Force
    $null = New-Item -ItemType Directory -Path $fakeBin -Force
    $copiedCompInstall = Join-Path $fakeRepo 'scripts\install\install.ps1'
    Copy-Item -LiteralPath $InstallScriptPath -Destination $copiedCompInstall
    [IO.File]::WriteAllText((Join-Path $fakeRepo 'docker-compose.yml'), "services:`n  web:`n", $script:Utf8NoBom)
    [IO.File]::WriteAllText((Join-Path $fakeRepo '.env.example'), "WEB_PUBLIC_ORIGIN=http://localhost:3000`nLIVEKIT_URL=ws://127.0.0.1:17880`n# WEB_HTTP_PORT=3000`n", $script:Utf8NoBom)

    $mComp = Start-MockServer $dComp $false
    try {
        $mockPort = ([Uri]$mComp.Server.BaseUrl).Port
        $dockerLog = Join-Path $dComp 'docker.log'
        $teamhubLog = Join-Path $dComp 'teamhub.log'
        $dockerPs1 = Join-Path $dComp 'fake-docker.ps1'
        $dockerPsCode = @"
Add-Content -LiteralPath '$dockerLog' -Value (`$args -join ' ')
if (`$args.Count -ge 2 -and `$args[0] -eq 'compose' -and `$args[1] -eq 'version') { Write-Output 'Docker Compose version v2.40.2'; exit 0 }
if (`$args.Count -ge 2 -and `$args[0] -eq 'compose' -and `$args[1] -eq 'ps') { Write-Output '127.0.0.1:5432->5432/tcp'; exit 0 }
if (`$args.Count -ge 2 -and `$args[0] -eq 'compose' -and `$args[1] -eq 'exec') {
    `$stdinVal = [Console]::In.ReadToEnd()
    [IO.File]::WriteAllText('$teamhubLog', `$stdinVal.Trim(), (New-Object Text.UTF8Encoding(`$false)))
    if (`$env:FAKE_OWNER_FAIL -eq '1') { exit 1 }
    exit 0
}
exit 0
"@
        [IO.File]::WriteAllText($dockerPs1, $dockerPsCode, $script:Utf8NoBom)
        [IO.File]::WriteAllText((Join-Path $fakeBin 'docker.cmd'), "@echo off`r`n`"$($script:CurrentExe)`" -NoProfile -ExecutionPolicy Bypass -File `"$dockerPs1`" %*`r`n", $script:Utf8NoBom)

        $envComp = @{
            USERPROFILE = $hComp
            HOME = $hComp
            LOCALAPPDATA = (Join-Path $dComp 'la')
            LINGER_COMPUTER_BIN_DIR = (Join-Path $dComp 'cbin')
            PATH = "$fakeBin;$env:PATH"
            LINGER_INSTALL_TEST_ELEVATED = '0'
            LINGER_INSTALL_BUSY_PORTS = '3000,17880,7881,7882'
        }

        $rDecline = Invoke-Script @('--web-url', 'http://127.0.0.1:9') $envComp "1`nn`n" $copiedCompInstall $fakeRepo
        Assert-Exit $rDecline 1 'decline port remap'
        Assert-Contains $rDecline.StdErr 'Free those ports' 'decline port message'

        [IO.File]::WriteAllText((Join-Path $fakeRepo '.env'), "WEB_PUBLIC_ORIGIN=$($mComp.Server.BaseUrl)`nWEB_HTTP_PORT=$mockPort`nLIVEKIT_URL=ws://127.0.0.1:17880`n", $script:Utf8NoBom)
        $envCompFail = $envComp.Clone()
        $envCompFail['LINGER_INSTALL_BUSY_PORTS'] = '17880,7881,7882'
        $envCompFail['FAKE_OWNER_FAIL'] = '1'
        $rRemap = Invoke-Script @('--web-url', 'http://127.0.0.1:9') $envCompFail "1`ny`ny`n`nshort`n`n" $copiedCompInstall $fakeRepo
        Assert-Exit $rRemap 0 'compose remap then connect'
        Assert-Contains $rRemap.StdOut 'Port(s) already in use: 17880, 7881, 7882' 'busy ports listed'
        Assert-Contains $rRemap.StdOut 'Password must be at least 8 characters' 'short password warning'
        Assert-Contains $rRemap.StdOut 'Could not create owner account' 'owner create fail msg'
        Assert-Contains $rRemap.StdOut "Linger server is ready at $($mComp.Server.BaseUrl)" 'reset explicit url to compose origin'
        Assert-Contains $rRemap.StdOut '[2/2] Connecting this computer to Linger' 'compose continues to connect'
        Assert-Contains $rRemap.StdOut 'Done.' 'compose connect done'

        $envTxt = [IO.File]::ReadAllText((Join-Path $fakeRepo '.env'), $script:Utf8NoBom)
        $envBytes = [IO.File]::ReadAllBytes((Join-Path $fakeRepo '.env'))
        Assert-True (-not ($envBytes.Length -ge 3 -and $envBytes[0] -eq 0xEF -and $envBytes[1] -eq 0xBB -and $envBytes[2] -eq 0xBF)) '.env has no UTF-8 BOM'
        Assert-Contains $envTxt 'COMPOSE_FILE=docker-compose.yml;.local/compose.ports.yml' 'semicolon COMPOSE_FILE on Windows'
        $ymlTxt = [IO.File]::ReadAllText((Join-Path $fakeRepo '.local\compose.ports.yml'), $script:Utf8NoBom)
        Assert-Contains $ymlTxt 'entrypoint: /livekit-server --rtc.tcp_port 7883 --udp-port 7884' 'livekit entrypoint flags'
        Assert-Contains $ymlTxt 'ports: !override' 'override tag'
        Assert-Contains $ymlTxt '127.0.0.1:17881:7880' 'livekit http remap'
        Assert-Contains $ymlTxt '7883:7883' 'livekit tcp remap'
        Assert-Contains $ymlTxt '7884:7884/udp' 'livekit udp remap'

        # Verify owner default password 'test1234' arrives via stdin when owner succeeds
        $envCompOk = $envComp.Clone()
        $envCompOk['LINGER_INSTALL_BUSY_PORTS'] = ''
        $rOwnerOk = Invoke-Script @('--web-url', 'http://127.0.0.1:9') $envCompOk "1`ny`n`n`n" $copiedCompInstall $fakeRepo
        Assert-Exit $rOwnerOk 0 'owner success flow'
        Assert-Contains $rOwnerOk.StdOut 'Reminder: change the default password in Settings -> Security.' 'default owner password reminder'
        Assert-Equal ([IO.File]::ReadAllText($teamhubLog, $script:Utf8NoBom).Trim()) 'test1234' 'default owner password sent'

        # Custom URL retry, unreachable URL forced, choice 3 skip
        $rCustom = Invoke-Script @('--web-url', 'http://127.0.0.1:9') $envCompOk "2`nnot-a-url`nhttp://127.0.0.1:9`nn`n$($mComp.Server.BaseUrl)`n" $copiedCompInstall $fakeRepo
        Assert-Exit $rCustom 0 'custom url retry'
        Assert-Contains $rCustom.StdOut 'Invalid URL' 'invalid url prompt'
        Assert-Contains $rCustom.StdOut "Found Linger server at $($mComp.Server.BaseUrl)" 'found server after retry'

        $rForce = Invoke-Script @('--web-url', 'http://127.0.0.1:9') $envCompOk "2`nhttp://127.0.0.1:8`ny`n" $copiedCompInstall $fakeRepo
        Assert-Exit $rForce 1 'forced unreachable url cannot download the computer'
        Assert-Contains $rForce.StdErr 'Could not download the Linger Computer installer' 'forced unreachable url message'

        $rChoice3 = Invoke-Script @('--web-url', 'http://127.0.0.1:9') $envCompOk "3`n" $copiedCompInstall $fakeRepo
        Assert-Exit $rChoice3 0 'choice 3 skip'
        Assert-Contains $rChoice3.StdOut 'When your Linger server is running, connect with:' 'choice 3 note'
        Assert-Contains $rChoice3.StdOut '--connect --web-url' 'reconnect hint'
    } finally {
        $mComp.Server.Dispose()
    }

    # 4. Guided connect against a live server
    $dFull = Join-Path $workRoot 't-full'
    $hFull = New-TestHome $dFull
    $binFull = Join-Path $hFull '.local\bin'
    $null = New-Item -ItemType Directory -Path $binFull -Force
    [IO.File]::WriteAllText((Join-Path $binFull 'pi.cmd'), "@echo off`r`nexit /b 0`r`n", $script:Utf8NoBom)
    $mFull = Start-MockServer $dFull $false
    try {
        $envFull = @{
            USERPROFILE = $hFull
            HOME = $hFull
            LOCALAPPDATA = (Join-Path $dFull 'la')
            LINGER_COMPUTER_BIN_DIR = (Join-Path $dFull 'cbin')
            LINGER_INSTALL_TEST_ELEVATED = '0'
        }
        $rFull = Invoke-Script @('--web-url', $mFull.Server.BaseUrl) $envFull
        Assert-Exit $rFull 0 'full flow exit 0'
        Assert-Contains $rFull.StdOut '[2/2] Connecting this computer to Linger' 'step 2 header'
        Assert-Contains $rFull.StdOut 'Done.' 'done printed'
        Assert-NotContains $rFull.StdOut 'local model' 'no local model output'
        $compCalls = @(Get-Content -LiteralPath $mFull.LogPath | ForEach-Object { $_ | ConvertFrom-Json })
        Assert-Equal $compCalls.Count 2 '2 computer calls'
        Assert-Equal ($compCalls[0].argv -join ' ') 'auth status --json' 'call 0'
        Assert-Equal ($compCalls[1].argv[0..1] -join ' ') 'login --web-url' 'call 1'
        Assert-Contains $compCalls[1].argv[4] 'pi.cmd' 'pi.cmd passed'
        Assert-True ([bool]$compCalls[1].systemRoot) 'SystemRoot preserved'
        Assert-True ([bool]$compCalls[1].pathext) 'PATHEXT preserved'
    } finally {
        $mFull.Server.Dispose()
    }

    # 5. Already linked computer: guided restart, --connect, --status
    $dDay2 = Join-Path $workRoot 't-day2'
    $hDay2 = New-TestHome $dDay2
    $mDay2 = Start-MockServer $dDay2 $true
    try {
        $envDay2 = @{
            USERPROFILE = $hDay2
            HOME = $hDay2
            LOCALAPPDATA = (Join-Path $dDay2 'la')
            LINGER_COMPUTER_BIN_DIR = (Join-Path $dDay2 'cbin')
            LINGER_INSTALL_TEST_ELEVATED = '0'
        }
        $rStatusMissing = Invoke-Script @('--status', '--web-url', $mDay2.Server.BaseUrl) $envDay2
        Assert-Exit $rStatusMissing 1 'status before install'
        Assert-Contains $rStatusMissing.StdErr 'is not installed' 'status before install msg'

        $rReuse = Invoke-Script @('--web-url', $mDay2.Server.BaseUrl) $envDay2
        Assert-Exit $rReuse 0 'linked guide exit 0'
        $callsDay2 = @(Get-Content -LiteralPath $mDay2.LogPath | ForEach-Object { $_ | ConvertFrom-Json })
        Assert-Equal ($callsDay2[1].argv[0..1] -join ' ') 'daemon restart' 'authorized triggers daemon restart'

        $rConnSkip = Invoke-Script @('--connect', '--web-url', 'http://127.0.0.1:9') $envDay2 "skip`n"
        Assert-Exit $rConnSkip 0 'connect skip'
        Assert-NotContains $rConnSkip.StdOut 'Done.' 'connect skip does not connect'

        $rConnLive = Invoke-Script @('--connect', '--web-url', $mDay2.Server.BaseUrl) $envDay2
        Assert-Exit $rConnLive 0 'connect live'

        $rStatus = Invoke-Script @('--status', '--web-url', $mDay2.Server.BaseUrl) $envDay2
        Assert-Exit $rStatus 0 'status exit 0'
        Assert-NotContains $rStatus.StdOut 'localmodels' 'status hides localmodels'
        Assert-Contains $rStatus.StdOut 'Daemon: running' 'status checks daemon'
    } finally {
        $mDay2.Server.Dispose()
    }

    Write-Host "ALL $($script:Assertions) ASSERTIONS PASSED under $($script:CurrentExe)!"
} finally {
    Remove-TreeClean $workRoot
}

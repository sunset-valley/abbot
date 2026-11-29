#requires -Version 5.1
<#
.SYNOPSIS
Guided installer that finds or starts a Linger server and installs and
connects this computer's Linger Computer on Windows 10/11 (x64).
#>

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

$env:PYTHONUTF8 = '1'
try {
    [Console]::OutputEncoding = New-Object System.Text.UTF8Encoding($false)
} catch {
}
try {
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
} catch {
}

if (-not ('LingerProcessRunner' -as [type])) {
    Add-Type -TypeDefinition @'
using System;
using System.Collections;
using System.Collections.Generic;
using System.Diagnostics;
using System.Text;
using System.Threading;

public sealed class LingerProcessResult {
    public int ExitCode;
    public string StdOut;
    public string StdErr;
}

public sealed class LingerStreamChunk {
    public bool IsErr;
    public string Line;
}

public static class LingerProcessRunner {
    public static LingerProcessResult Run(
        string fileName,
        string arguments,
        string workingDirectory,
        Dictionary<string, string> envOverrides,
        string stdInText
    ) {
        return RunWithPump(fileName, arguments, workingDirectory, envOverrides, stdInText, null);
    }

    public static LingerProcessResult RunWithPump(
        string fileName,
        string arguments,
        string workingDirectory,
        Dictionary<string, string> envOverrides,
        string stdInText,
        Action<LingerStreamChunk[]> onBatch
    ) {
        var psi = new ProcessStartInfo();
        psi.FileName = fileName;
        psi.Arguments = arguments ?? "";
        if (!string.IsNullOrEmpty(workingDirectory)) {
            psi.WorkingDirectory = workingDirectory;
        }
        psi.UseShellExecute = false;
        psi.CreateNoWindow = true;
        psi.RedirectStandardOutput = true;
        psi.RedirectStandardError = true;
        psi.RedirectStandardInput = stdInText != null;
        psi.StandardOutputEncoding = Encoding.UTF8;
        psi.StandardErrorEncoding = Encoding.UTF8;

        if (envOverrides != null) {
            foreach (var kv in envOverrides) {
                if (kv.Value == null) {
                    psi.EnvironmentVariables.Remove(kv.Key);
                } else {
                    psi.EnvironmentVariables[kv.Key] = kv.Value;
                }
            }
        }

        using (var proc = Process.Start(psi)) {
            if (stdInText != null) {
                using (var sw = new System.IO.StreamWriter(proc.StandardInput.BaseStream, new UTF8Encoding(false))) {
                    sw.Write(stdInText);
                }
            }

            var outLines = new List<string>();
            var errLines = new List<string>();
            var liveQueue = new Queue();

            var outThread = new Thread(() => {
                string line;
                while ((line = proc.StandardOutput.ReadLine()) != null) {
                    lock (outLines) { outLines.Add(line); }
                    if (onBatch != null) {
                        lock (liveQueue) {
                            liveQueue.Enqueue(new LingerStreamChunk { IsErr = false, Line = line });
                        }
                    }
                }
            });

            var errThread = new Thread(() => {
                string line;
                while ((line = proc.StandardError.ReadLine()) != null) {
                    lock (errLines) { errLines.Add(line); }
                    if (onBatch != null) {
                        lock (liveQueue) {
                            liveQueue.Enqueue(new LingerStreamChunk { IsErr = true, Line = line });
                        }
                    }
                }
            });

            outThread.IsBackground = true;
            errThread.IsBackground = true;
            outThread.Start();
            errThread.Start();

            if (onBatch != null) {
                while (!proc.WaitForExit(25)) {
                    FlushQueue(liveQueue, onBatch);
                }
                outThread.Join();
                errThread.Join();
                FlushQueue(liveQueue, onBatch);
            } else {
                proc.WaitForExit();
                outThread.Join();
                errThread.Join();
            }

            var res = new LingerProcessResult();
            res.ExitCode = proc.ExitCode;
            res.StdOut = string.Join("\n", outLines.ToArray());
            res.StdErr = string.Join("\n", errLines.ToArray());
            return res;
        }
    }

    private static void FlushQueue(Queue liveQueue, Action<LingerStreamChunk[]> onBatch) {
        LingerStreamChunk[] batch = null;
        lock (liveQueue) {
            if (liveQueue.Count > 0) {
                batch = new LingerStreamChunk[liveQueue.Count];
                for (int i = 0; i < batch.Length; i++) {
                    batch[i] = (LingerStreamChunk)liveQueue.Dequeue();
                }
            }
        }
        if (batch != null && batch.Length > 0) {
            onBatch(batch);
        }
    }
}
'@
}

$script:CliArgs = @($args)
$script:ScriptPath = $MyInvocation.MyCommand.Path
$script:ScriptDir = if ($PSScriptRoot) { $PSScriptRoot } else { Split-Path -Parent $script:ScriptPath }
$script:PowerShellExe = (Get-Process -Id $PID).Path
$script:Utf8NoBom = New-Object System.Text.UTF8Encoding($false)
$script:TempDirsToClean = New-Object System.Collections.Generic.List[string]

function Detect-RepoLayout {
    $leaf = Split-Path -Leaf $script:ScriptDir
    $parentDir = Split-Path -Parent $script:ScriptDir
    $parentLeaf = if ($parentDir) { Split-Path -Leaf $parentDir } else { '' }
    if ($leaf -eq 'install' -and $parentLeaf -eq 'scripts') {
        $candidate = Split-Path -Parent $parentDir
        $hasCompose = Test-Path -LiteralPath (Join-Path $candidate 'docker-compose.yml')
        if ($hasCompose) {
            $script:InRepo = $true
            $script:RepoRoot = $candidate
            $script:HasCompose = $hasCompose
            $script:DisplayCmd = '.\scripts\install\install.ps1'
            return
        }
    }
    $script:InRepo = $false
    $script:RepoRoot = ''
    $script:HasCompose = $false
    $script:DisplayCmd = '.\install.ps1'
}

Detect-RepoLayout

function Write-OutLine([string]$Text = '') {
    [Console]::Out.WriteLine($Text)
}

function Write-ErrLine([string]$Text = '') {
    [Console]::Error.WriteLine($Text)
}

function Exit-Fail([string]$Message, [int]$Code = 1) {
    Write-ErrLine ("install.ps1: " + $Message)
    exit $Code
}

function Cleanup-TempDirs {
    foreach ($dir in $script:TempDirsToClean) {
        if ($dir -and (Test-Path -LiteralPath $dir)) {
            try {
                Get-ChildItem -LiteralPath $dir -Recurse -Force -ErrorAction SilentlyContinue | ForEach-Object {
                    try {
                        $_.Attributes = $_.Attributes -band (-bnot [IO.FileAttributes]::ReadOnly)
                    } catch {
                    }
                }
                Remove-Item -LiteralPath $dir -Recurse -Force -ErrorAction SilentlyContinue
            } catch {
            }
        }
    }
}

function Quote-Arg([string]$Arg) {
    if ($null -eq $Arg) { return '""' }
    if ($Arg.Length -eq 0) { return '""' }
    if ($Arg -notmatch '[\s"\\]') { return $Arg }
    $sb = New-Object System.Text.StringBuilder
    $null = $sb.Append('"')
    $backslashes = 0
    for ($i = 0; $i -lt $Arg.Length; $i++) {
        $ch = $Arg[$i]
        if ($ch -eq '\') {
            $backslashes++
        } elseif ($ch -eq '"') {
            $null = $sb.Append('\', $backslashes * 2 + 1)
            $null = $sb.Append('"')
            $backslashes = 0
        } else {
            if ($backslashes -gt 0) {
                $null = $sb.Append('\', $backslashes)
                $backslashes = 0
            }
            $null = $sb.Append($ch)
        }
    }
    if ($backslashes -gt 0) {
        $null = $sb.Append('\', $backslashes * 2)
    }
    $null = $sb.Append('"')
    return $sb.ToString()
}

function Join-CommandArgs([string[]]$Arguments) {
    if (-not $Arguments -or $Arguments.Count -eq 0) { return '' }
    $parts = New-Object System.Collections.Generic.List[string]
    foreach ($a in $Arguments) {
        $null = $parts.Add((Quote-Arg $a))
    }
    return ($parts -join ' ')
}

function ConvertTo-EnvDict([hashtable]$Overrides) {
    $dict = New-Object 'System.Collections.Generic.Dictionary[string,string]' ([StringComparer]::OrdinalIgnoreCase)
    if ($Overrides) {
        foreach ($k in $Overrides.Keys) {
            $dict[[string]$k] = if ($null -eq $Overrides[$k]) { $null } else { [string]$Overrides[$k] }
        }
    }
    return $dict
}

function Read-PromptLine([string]$PromptText) {
    [Console]::Out.Write($PromptText)
    [Console]::Out.Flush()
    $line = [Console]::In.ReadLine()
    if ($null -eq $line) {
        return $null
    }
    return $line.Trim()
}

function Read-YesNoPrompt([string]$PromptText, [bool]$DefaultYes, [bool]$AssumeYes) {
    if ($AssumeYes) {
        Write-OutLine ($PromptText + 'y')
        return $true
    }
    while ($true) {
        $ans = Read-PromptLine $PromptText
        if ($null -eq $ans -or $ans -eq '') {
            return $DefaultYes
        }
        $lower = $ans.ToLowerInvariant()
        if ($lower -eq 'y' -or $lower -eq 'yes') { return $true }
        if ($lower -eq 'n' -or $lower -eq 'no') { return $false }
        Write-OutLine "  Please answer y or n."
    }
}

function Read-PasswordPrompt([string]$PromptText) {
    if ([Console]::IsInputRedirected) {
        return (Read-PromptLine $PromptText)
    }
    try {
        [Console]::Out.Write($PromptText)
        [Console]::Out.Flush()
        $sec = Read-Host -AsSecureString
        if ($null -eq $sec) { return '' }
        $ptr = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($sec)
        try {
            return [Runtime.InteropServices.Marshal]::PtrToStringAuto($ptr)
        } finally {
            [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($ptr)
        }
    } catch {
        return (Read-PromptLine $PromptText)
    }
}

function Show-Usage {
    $cmd = $script:DisplayCmd
    $lines = @(
        "Usage: $cmd [OPTIONS]"
        ""
        "Guided setup that finds or starts a Linger server and installs and"
        "connects this computer's Linger Computer on Windows."
        ""
        "Options:"
        "  --web-url <url>     Linger server URL (default: http://localhost:3000)"
        "  --connect           Install and connect this computer to Linger only"
        "  --status            Show the computer connection status"
        "  -y, --yes           Accept confirmation prompts automatically"
        "  -h, --help          Show this help message and exit"
        ""
        "Examples:"
        "  $cmd --status"
        "  $cmd --connect --web-url http://localhost:3000"
    )
    Write-OutLine ($lines -join "`n")
}

function Normalize-Origin([string]$Raw) {
    if ([string]::IsNullOrWhiteSpace($Raw)) { return $null }
    $trimmed = $Raw.Trim().TrimEnd('/')
    if ($trimmed -notmatch '^https?://[^/\s?#]+$') {
        return $null
    }
    $uri = $null
    if (-not [Uri]::TryCreate($trimmed, [UriKind]::Absolute, [ref]$uri)) {
        return $null
    }
    if ($uri.Scheme -ne 'http' -and $uri.Scheme -ne 'https') {
        return $null
    }
    if ([string]::IsNullOrWhiteSpace($uri.Host)) {
        return $null
    }
    if ($uri.IsDefaultPort) {
        return ($uri.Scheme + '://' + $uri.Host).ToLowerInvariant()
    }
    return ($uri.Scheme + '://' + $uri.Host + ':' + $uri.Port).ToLowerInvariant()
}

function Get-ComputerEnvironmentName([string]$Origin) {
    $uri = [Uri]$Origin
    $hostName = $uri.Host.ToLowerInvariant()
    $name = ''
    if ($hostName -eq 'localhost' -or $hostName -eq '127.0.0.1' -or $hostName -eq '[::1]' -or $hostName -eq '::1' -or $hostName.EndsWith('.localhost')) {
        $name = 'local'
    } elseif ($hostName.StartsWith('[')) {
        $inner = $hostName.Substring(1, $hostName.Length - 2)
        $name = 'ip-' + ($inner -replace '[:.]', '-')
    } elseif ($hostName.Contains(':')) {
        $name = 'ip-' + ($hostName -replace '[:.]', '-')
    } elseif ($hostName -match '^[0-9.]+$') {
        $name = 'ip-' + ($hostName.Replace('.', '-'))
    } else {
        $firstLabel = $hostName.Split('.')[0]
        if ($firstLabel -cne 'linger') {
            $firstLabel = $firstLabel -replace '-linger$', ''
        }
        $name = $firstLabel
    }
    if (-not $uri.IsDefaultPort) {
        return "$name-$($uri.Port)"
    }
    return $name
}

function Get-UserHome {
    if ($env:USERPROFILE) { return $env:USERPROFILE }
    if ($env:HOME) { return $env:HOME }
    return [Environment]::GetFolderPath('UserProfile')
}

function Get-LocalAppDataRoot {
    if ($env:LOCALAPPDATA) { return $env:LOCALAPPDATA }
    return (Join-Path (Get-UserHome) 'AppData\Local')
}

function Test-IsElevated {
    $override = $env:LINGER_INSTALL_TEST_ELEVATED
    if ($override -eq '1') { return $true }
    if ($override -eq '0') { return $false }
    try {
        $id = [Security.Principal.WindowsIdentity]::GetCurrent()
        $principal = New-Object Security.Principal.WindowsPrincipal($id)
        return $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
    } catch {
        return $false
    }
}

function Set-PrivateWindowsDirectoryAcl([string]$Path) {
    if (-not (Test-Path -LiteralPath $Path)) {
        $null = New-Item -ItemType Directory -Path $Path -Force
    }
    $item = Get-Item -LiteralPath $Path -Force
    $userSid = [Security.Principal.WindowsIdentity]::GetCurrent().User
    $systemSid = New-Object Security.Principal.SecurityIdentifier('S-1-5-18')
    $inherit = [Security.AccessControl.InheritanceFlags]::ContainerInherit -bor [Security.AccessControl.InheritanceFlags]::ObjectInherit
    $prop = [Security.AccessControl.PropagationFlags]::None
    $allow = [Security.AccessControl.AccessControlType]::Allow
    $acl = New-Object System.Security.AccessControl.DirectorySecurity
    try {
        $acl.SetOwner($userSid)
        $acl.SetAccessRuleProtection($true, $false)
        $acl.AddAccessRule((New-Object System.Security.AccessControl.FileSystemAccessRule($userSid, [Security.AccessControl.FileSystemRights]::FullControl, $inherit, $prop, $allow)))
        $acl.AddAccessRule((New-Object System.Security.AccessControl.FileSystemAccessRule($systemSid, [Security.AccessControl.FileSystemRights]::FullControl, $inherit, $prop, $allow)))
        if ($PSVersionTable.PSEdition -eq 'Core') {
            [IO.FileSystemAclExtensions]::SetAccessControl($item, $acl)
        } else {
            $item.SetAccessControl($acl)
        }
    } catch {
        $acl2 = Get-Acl -LiteralPath $Path
        $acl2.SetAccessRuleProtection($true, $false)
        foreach ($existing in @($acl2.Access)) { $null = $acl2.RemoveAccessRule($existing) }
        $acl2.AddAccessRule((New-Object System.Security.AccessControl.FileSystemAccessRule($userSid, [Security.AccessControl.FileSystemRights]::FullControl, $inherit, $prop, $allow)))
        $acl2.AddAccessRule((New-Object System.Security.AccessControl.FileSystemAccessRule($systemSid, [Security.AccessControl.FileSystemRights]::FullControl, $inherit, $prop, $allow)))
        if ($PSVersionTable.PSEdition -eq 'Core') {
            [IO.FileSystemAclExtensions]::SetAccessControl($item, $acl2)
        } else {
            $item.SetAccessControl($acl2)
        }
    }
}

$script:RawBatchPrinter = [Action[LingerStreamChunk[]]]{
    param($batch)
    foreach ($chunk in $batch) {
        if ($chunk.IsErr) {
            Write-ErrLine $chunk.Line
        } else {
            Write-OutLine $chunk.Line
        }
    }
}

function Invoke-HttpGetText([string]$Url, [int]$TimeoutSec = 5) {
    $res = New-Object PSObject -Property @{
        Ok = $false
        StatusCode = 0
        Content = ''
    }
    try {
        $resp = Invoke-WebRequest -UseBasicParsing -Uri $Url -TimeoutSec $TimeoutSec
        $res.StatusCode = [int]$resp.StatusCode
        $res.Content = [string]$resp.Content
        $res.Ok = ($res.StatusCode -ge 200 -and $res.StatusCode -lt 300)
    } catch {
        $res.Ok = $false
    }
    return $res
}

function Test-LingerServer([string]$Origin) {
    if (-not $Origin) { return $false }
    $url = "$Origin/install/linger-computer.ps1"
    $r = Invoke-HttpGetText $url 5
    if (-not $r.Ok) { return $false }
    return ($r.Content -match 'LingerInstallerEmbedded' -or $r.Content -match 'linger-computer-launcher-v2')
}

function Read-DotEnvFile([string]$Path) {
    $map = @{}
    if (-not (Test-Path -LiteralPath $Path -PathType Leaf)) { return $map }
    $lines = [IO.File]::ReadAllLines($Path, $script:Utf8NoBom)
    foreach ($raw in $lines) {
        if ($raw -match '^\s*#' -or $raw -match '^\s*$') { continue }
        $idx = $raw.IndexOf('=')
        if ($idx -gt 0) {
            $k = $raw.Substring(0, $idx).Trim()
            $v = $raw.Substring($idx + 1).Trim()
            if (($v.StartsWith('"') -and $v.EndsWith('"')) -or ($v.StartsWith("'") -and $v.EndsWith("'"))) {
                if ($v.Length -ge 2) { $v = $v.Substring(1, $v.Length - 2) }
            }
            $map[$k] = $v
        }
    }
    return $map
}

function Set-DotEnvKey([string]$Path, [string]$Key, [string]$Value) {
    $lines = New-Object System.Collections.Generic.List[string]
    if (Test-Path -LiteralPath $Path -PathType Leaf) {
        foreach ($l in [IO.File]::ReadAllLines($Path, $script:Utf8NoBom)) {
            $null = $lines.Add($l)
        }
    }
    $found = $false
    for ($i = 0; $i -lt $lines.Count; $i++) {
        if ($lines[$i] -match ("^\s*#?\s*" + [regex]::Escape($Key) + "=")) {
            if (-not $found) {
                $lines[$i] = "$Key=$Value"
                $found = $true
            }
        }
    }
    if (-not $found) {
        $null = $lines.Add("$Key=$Value")
    }
    $text = ($lines.ToArray() -join "`n") + "`n"
    [IO.File]::WriteAllText($Path, $text, $script:Utf8NoBom)
}

function Get-HostListeningPorts {
    $ports = New-Object 'System.Collections.Generic.HashSet[int]'
    if ($null -ne $env:LINGER_INSTALL_BUSY_PORTS) {
        foreach ($tok in $env:LINGER_INSTALL_BUSY_PORTS.Split(',')) {
            $trimmed = $tok.Trim()
            $p = 0
            if ($trimmed -and [int]::TryParse($trimmed, [ref]$p)) {
                $null = $ports.Add($p)
            }
        }
        return , $ports
    }
    try {
        $props = [Net.NetworkInformation.IPGlobalProperties]::GetIPGlobalProperties()
        foreach ($ep in $props.GetActiveTcpListeners()) {
            $null = $ports.Add($ep.Port)
        }
        foreach ($ep in $props.GetActiveUdpListeners()) {
            $null = $ports.Add($ep.Port)
        }
    } catch {
    }
    return , $ports
}

function Invoke-ExternalCommand(
    [string]$CommandName,
    [string[]]$Arguments,
    [string]$WorkingDirectory = '',
    [hashtable]$EnvOverrides = $null,
    [string]$StdInText = $null,
    [bool]$StreamOutput = $false
) {
    $resolvedPath = ''
    if (Test-Path -LiteralPath $CommandName -PathType Leaf) {
        $resolvedPath = $CommandName
    } else {
        $cmdObj = Get-Command $CommandName -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
        if ($cmdObj -and $cmdObj.Source) {
            $resolvedPath = $cmdObj.Source
        }
    }
    if (-not $resolvedPath) {
        $missing = New-Object LingerProcessResult
        $missing.ExitCode = 127
        $missing.StdOut = ''
        $missing.StdErr = "Command not found: $CommandName"
        return $missing
    }
    $onBatch = $null
    if ($StreamOutput) {
        $onBatch = $script:RawBatchPrinter
    }
    $envDict = ConvertTo-EnvDict $EnvOverrides
    if ($resolvedPath -imatch '\.(cmd|bat)$') {
        $inner = Join-CommandArgs (@($resolvedPath) + $Arguments)
        $cmdArgs = '/d /s /c "' + $inner + '"'
        return [LingerProcessRunner]::RunWithPump('cmd.exe', $cmdArgs, $WorkingDirectory, $envDict, $StdInText, $onBatch)
    }
    $argStr = Join-CommandArgs $Arguments
    return [LingerProcessRunner]::RunWithPump($resolvedPath, $argStr, $WorkingDirectory, $envDict, $StdInText, $onBatch)
}

function Get-OwnComposePorts {
    $ports = New-Object 'System.Collections.Generic.HashSet[int]'
    $psRes = Invoke-ExternalCommand 'docker' @('compose', 'ps') $script:RepoRoot
    if ($psRes.ExitCode -eq 0 -and $psRes.StdOut) {
        $matches = [regex]::Matches($psRes.StdOut, ':(\d+)->\d+/')
        foreach ($m in $matches) {
            $p = 0
            if ([int]::TryParse($m.Groups[1].Value, [ref]$p)) {
                $null = $ports.Add($p)
            }
        }
    }
    return , $ports
}

function Find-FreePort([int]$StartPort, $BusySet, $ReservedSet) {
    $candidate = $StartPort
    while ($BusySet.Contains($candidate) -or $ReservedSet.Contains($candidate)) {
        $candidate++
    }
    $null = $ReservedSet.Add($candidate)
    return $candidate
}

function Parse-PortFromUrl([string]$Url, [int]$Fallback) {
    if (-not $Url) { return $Fallback }
    $uri = $null
    if ([Uri]::TryCreate($Url, [UriKind]::Absolute, [ref]$uri) -and $uri.Port -gt 0) {
        return $uri.Port
    }
    return $Fallback
}

function Parse-IntOrDefault([string]$Raw, [int]$Fallback) {
    $n = 0
    if ($Raw -and [int]::TryParse($Raw.Trim(), [ref]$n) -and $n -gt 0) {
        return $n
    }
    return $Fallback
}

function Ensure-ComposePorts([string]$EnvPath, [bool]$AssumeYes) {
    $envMap = Read-DotEnvFile $EnvPath

    $webPort = Parse-IntOrDefault $envMap['WEB_HTTP_PORT'] (Parse-PortFromUrl $envMap['WEB_PUBLIC_ORIGIN'] 3000)
    $pgPort = Parse-IntOrDefault $envMap['POSTGRES_PORT'] 5432
    $thPort = Parse-IntOrDefault $envMap['TEAMHUB_HTTP_PORT'] 8080
    $nsPort = Parse-IntOrDefault $envMap['NODE_SERVICES_HTTP_PORT'] (Parse-PortFromUrl $envMap['AGENT_RUNNER_PUBLIC_GATEWAY_URL'] 4319)
    $drPort = Parse-IntOrDefault $envMap['DOCUMENT_RUNTIME_HTTP_PORT'] 4321
    $lkHttp = Parse-PortFromUrl $envMap['LIVEKIT_URL'] 17880
    $lkTcp = 7881
    $lkUdp = 7882

    $overrideRel = '.local/compose.ports.yml'
    $overridePath = Join-Path $script:RepoRoot '.local\compose.ports.yml'
    if (Test-Path -LiteralPath $overridePath -PathType Leaf) {
        $rawYml = [IO.File]::ReadAllText($overridePath, $script:Utf8NoBom)
        if ($rawYml -match '127\.0\.0\.1:(\d+):7880') { $lkHttp = [int]$Matches[1] }
        if ($rawYml -match '--rtc\.tcp_port\s+(\d+)') {
            $lkTcp = [int]$Matches[1]
        } elseif ($rawYml -match ':(\d+):7881') {
            $lkTcp = [int]$Matches[1]
        }
        if ($rawYml -match '--udp-port\s+(\d+)') {
            $lkUdp = [int]$Matches[1]
        } elseif ($rawYml -match ':(\d+):7882/udp') {
            $lkUdp = [int]$Matches[1]
        }
    }

    $listening = Get-HostListeningPorts
    $ownPorts = Get-OwnComposePorts
    $externalBusy = New-Object 'System.Collections.Generic.HashSet[int]'
    foreach ($p in $listening) {
        if (-not $ownPorts.Contains($p)) {
            $null = $externalBusy.Add($p)
        }
    }

    $specs = @(
        @{ Key = 'WEB'; Label = 'Web HTTP'; Current = $webPort },
        @{ Key = 'LK_HTTP'; Label = 'LiveKit HTTP'; Current = $lkHttp },
        @{ Key = 'LK_TCP'; Label = 'LiveKit RTC TCP'; Current = $lkTcp },
        @{ Key = 'LK_UDP'; Label = 'LiveKit RTC UDP'; Current = $lkUdp },
        @{ Key = 'PG'; Label = 'PostgreSQL'; Current = $pgPort },
        @{ Key = 'TH'; Label = 'TeamHub HTTP'; Current = $thPort },
        @{ Key = 'NS'; Label = 'Node Services HTTP'; Current = $nsPort },
        @{ Key = 'DR'; Label = 'Document Runtime HTTP'; Current = $drPort }
    )

    $colliding = New-Object System.Collections.Generic.List[object]
    $reserved = New-Object 'System.Collections.Generic.HashSet[int]'
    foreach ($s in $specs) {
        if ($externalBusy.Contains($s.Current)) {
            $null = $colliding.Add($s)
        } else {
            $null = $reserved.Add($s.Current)
        }
    }

    if ($colliding.Count -eq 0) {
        return
    }

    $busyList = ($colliding | ForEach-Object { $_.Current }) -join ', '
    Write-OutLine "  Port(s) already in use: $busyList"

    $newMap = @{
        WEB = $webPort
        LK_HTTP = $lkHttp
        LK_TCP = $lkTcp
        LK_UDP = $lkUdp
        PG = $pgPort
        TH = $thPort
        NS = $nsPort
        DR = $drPort
    }

    foreach ($s in $colliding) {
        $nextPort = Find-FreePort ($s.Current + 1) $externalBusy $reserved
        $newMap[$s.Key] = $nextPort
        Write-OutLine ("    {0} {1} -> {2}" -f $s.Label, $s.Current, $nextPort)
    }

    $newOrigin = "http://localhost:$($newMap['WEB'])"
    if (-not (Read-YesNoPrompt "  Port(s) $busyList are already in use. Reassign to free local ports automatically (Web -> $newOrigin)? [Y/n]: " $true $AssumeYes)) {
        Exit-Fail "Free those ports or update .env and run $($script:DisplayCmd) again."
    }

    $lkChanged = ($newMap['LK_HTTP'] -ne $lkHttp) -or ($newMap['LK_TCP'] -ne $lkTcp) -or ($newMap['LK_UDP'] -ne $lkUdp)
    if ($lkChanged) {
        $verRes = Invoke-ExternalCommand 'docker' @('compose', 'version', '--short') $script:RepoRoot
        $verText = if ($verRes.ExitCode -eq 0) { [string]$verRes.StdOut } else { '' }
        if ($verText -notmatch 'v?(\d+)\.(\d+)\.(\d+)') {
            $verRes2 = Invoke-ExternalCommand 'docker' @('compose', 'version') $script:RepoRoot
            $verText = if ($verRes2.ExitCode -eq 0) { [string]$verRes2.StdOut } else { '' }
        }
        $composeVerOk = $false
        if ($verText -match 'v?(\d+)\.(\d+)\.(\d+)') {
            $maj = [int]$Matches[1]; $min = [int]$Matches[2]; $pat = [int]$Matches[3]
            if ($maj -gt 2 -or ($maj -eq 2 -and ($min -gt 24 -or ($min -eq 24 -and $pat -ge 4)))) {
                $composeVerOk = $true
            }
        }
        if (-not $composeVerOk) {
            Exit-Fail "Automatic LiveKit port reassignment requires Docker Compose 2.24.4 or later. Update Docker Compose and run $($script:DisplayCmd) again."
        }
    }

    if ($newMap['WEB'] -ne $webPort) {
        Set-DotEnvKey $EnvPath 'WEB_HTTP_PORT' "$($newMap['WEB'])"
        Set-DotEnvKey $EnvPath 'WEB_PUBLIC_ORIGIN' $newOrigin
    }
    if ($newMap['PG'] -ne $pgPort) {
        Set-DotEnvKey $EnvPath 'POSTGRES_PORT' "$($newMap['PG'])"
    }
    if ($newMap['TH'] -ne $thPort) {
        Set-DotEnvKey $EnvPath 'TEAMHUB_HTTP_PORT' "$($newMap['TH'])"
    }
    if ($newMap['NS'] -ne $nsPort) {
        Set-DotEnvKey $EnvPath 'NODE_SERVICES_HTTP_PORT' "$($newMap['NS'])"
        Set-DotEnvKey $EnvPath 'AGENT_RUNNER_PUBLIC_GATEWAY_URL' "ws://127.0.0.1:$($newMap['NS'])/v1/runner-gateway"
    }
    if ($newMap['DR'] -ne $drPort) {
        Set-DotEnvKey $EnvPath 'DOCUMENT_RUNTIME_HTTP_PORT' "$($newMap['DR'])"
    }

    if ($lkChanged) {
        Set-DotEnvKey $EnvPath 'LIVEKIT_URL' "ws://127.0.0.1:$($newMap['LK_HTTP'])"
        $localDir = Join-Path $script:RepoRoot '.local'
        if (-not (Test-Path -LiteralPath $localDir)) {
            $null = New-Item -ItemType Directory -Path $localDir -Force
        }
        $ymlContent = @(
            'services:'
            '  livekit:'
            "    entrypoint: /livekit-server --rtc.tcp_port $($newMap['LK_TCP']) --udp-port $($newMap['LK_UDP'])"
            '    ports: !override'
            "      - ""127.0.0.1:$($newMap['LK_HTTP']):7880"""
            "      - ""`${LIVEKIT_RTC_BIND_ADDRESS:-127.0.0.1}:$($newMap['LK_TCP']):$($newMap['LK_TCP'])"""
            "      - ""`${LIVEKIT_RTC_BIND_ADDRESS:-127.0.0.1}:$($newMap['LK_UDP']):$($newMap['LK_UDP'])/udp"""
        ) -join "`n"
        [IO.File]::WriteAllText($overridePath, $ymlContent + "`n", $script:Utf8NoBom)

        $existingComposeFile = $envMap['COMPOSE_FILE']
        $sep = [string][IO.Path]::PathSeparator
        if (-not $existingComposeFile) {
            Set-DotEnvKey $EnvPath 'COMPOSE_FILE' "docker-compose.yml$sep$overrideRel"
        } elseif (-not ($existingComposeFile.Split($sep) -contains $overrideRel)) {
            Set-DotEnvKey $EnvPath 'COMPOSE_FILE' "$existingComposeFile$sep$overrideRel"
        }
    }
}

function Prompt-OwnerCreation([bool]$AssumeYes) {
    if (-not (Read-YesNoPrompt "  Create the initial owner account now? [Y/n]: " $true $AssumeYes)) {
        return
    }
    $email = Read-PromptLine "  Owner email (default: owner@linger.local): "
    if (-not $email) { $email = 'owner@linger.local' }

    $password = ''
    while ($true) {
        $rawPassword = Read-PasswordPrompt "  Owner password (min 8 characters, default: test1234): "
        if ($null -eq $rawPassword) {
            Write-OutLine "  Skipping owner creation (no password provided)."
            return
        }
        if ($rawPassword -eq '') {
            $password = 'test1234'
            Write-OutLine "  Reminder: change the default password in Settings -> Security."
            break
        }
        if ($rawPassword.Length -ge 8) {
            $password = $rawPassword
            break
        }
        Write-OutLine "  Password must be at least 8 characters."
    }

    $res = Invoke-ExternalCommand 'docker' @('compose', 'exec', '-T', 'teamhub', 'teamhub-account', 'create-owner', '--email', $email, '--password-stdin') $script:RepoRoot $null ($password + "`n")
    if ($res.ExitCode -eq 0) {
        Write-OutLine "  Owner account ready for $email."
    } else {
        Write-OutLine "  Could not create owner account (it may already exist, or teamhub is still initializing)."
    }
}

function Start-ComposeServer([bool]$AssumeYes) {
    $verRes = Invoke-ExternalCommand 'docker' @('compose', 'version') $script:RepoRoot
    if ($verRes.ExitCode -ne 0) {
        Exit-Fail "Docker Compose v2 is required to start Linger locally. Start Docker Desktop and try again."
    }

    $envPath = Join-Path $script:RepoRoot '.env'
    $examplePath = Join-Path $script:RepoRoot '.env.example'
    if (-not (Test-Path -LiteralPath $envPath -PathType Leaf)) {
        if (-not (Test-Path -LiteralPath $examplePath -PathType Leaf)) {
            Exit-Fail ".env.example is missing in $($script:RepoRoot)."
        }
        Copy-Item -LiteralPath $examplePath -Destination $envPath
    }

    Ensure-ComposePorts $envPath $AssumeYes

    Write-OutLine "  Starting Linger with Docker Compose..."
    $upRes = Invoke-ExternalCommand 'docker' @('compose', 'up', '--build', '--detach', '--wait') $script:RepoRoot $null $null $true
    if ($upRes.ExitCode -ne 0) {
        Exit-Fail "Docker Compose failed to start Linger."
    }

    $finalEnv = Read-DotEnvFile $envPath
    $composeOrigin = Normalize-Origin $finalEnv['WEB_PUBLIC_ORIGIN']
    if (-not $composeOrigin) {
        $port = Parse-IntOrDefault $finalEnv['WEB_HTTP_PORT'] 3000
        $composeOrigin = "http://localhost:$port"
    }

    if (-not (Test-LingerServer $composeOrigin)) {
        Exit-Fail "Linger server did not become reachable at $composeOrigin."
    }

    Write-OutLine "  Linger server is ready at $composeOrigin."
    Prompt-OwnerCreation $AssumeYes
    return $composeOrigin
}

function Prompt-CustomUrl([string]$DefaultOrigin, [bool]$AllowSkip = $true) {
    while ($true) {
        $hint = if ($AllowSkip) { " (or type 'skip' to connect later)" } else { '' }
        $raw = Read-PromptLine ("  Enter Linger server URL" + $hint + ": ")
        if ($null -eq $raw) {
            Exit-Fail "No server URL provided."
        }
        if ($AllowSkip -and $raw.ToLowerInvariant() -eq 'skip') {
            return ''
        }
        $normalized = Normalize-Origin $raw
        if (-not $normalized) {
            Write-OutLine "  Invalid URL. Please enter an origin like http://localhost:3000."
            continue
        }
        if (Test-LingerServer $normalized) {
            Write-OutLine "  Found Linger server at $normalized."
            return $normalized
        }
        if (Read-YesNoPrompt "  Could not reach a Linger server at $normalized. Use it anyway? [y/N]: " $false $false) {
            return $normalized
        }
    }
}

function Resolve-InitialOrigin([string]$ExplicitOrigin) {
    if ($ExplicitOrigin) {
        return $ExplicitOrigin
    }
    if ($env:LINGER_WEB_URL) {
        $fromEnv = Normalize-Origin $env:LINGER_WEB_URL
        if (-not $fromEnv) {
            Exit-Fail "Invalid LINGER_WEB_URL: $($env:LINGER_WEB_URL)"
        }
        return $fromEnv
    }
    if ($script:InRepo -and $script:RepoRoot) {
        $dotEnv = Read-DotEnvFile (Join-Path $script:RepoRoot '.env')
        $fromDotEnv = Normalize-Origin $dotEnv['WEB_PUBLIC_ORIGIN']
        if ($fromDotEnv) { return $fromDotEnv }
        $dotExample = Read-DotEnvFile (Join-Path $script:RepoRoot '.env.example')
        $fromExample = Normalize-Origin $dotExample['WEB_PUBLIC_ORIGIN']
        if ($fromExample) { return $fromExample }
    }
    return 'http://localhost:3000'
}

function Invoke-StepCheckServer([string]$Origin, [bool]$AssumeYes) {
    Write-OutLine ""
    Write-OutLine "[1/2] Checking Linger server"
    if (Test-LingerServer $Origin) {
        Write-OutLine "  Found Linger server at $Origin."
        return @{ Origin = $Origin; LocalOnly = $false }
    }

    Write-OutLine "  Could not reach a Linger server at $Origin."
    if ($script:HasCompose) {
        Write-OutLine "  Choose how to proceed:"
        Write-OutLine "    1) Start Linger on this computer with Docker Compose (recommended)"
        Write-OutLine "    2) Enter the URL of an existing Linger server"
        Write-OutLine "    3) Skip (connect this computer to Linger later)"
        $choice = if ($AssumeYes) { '1' } else { Read-PromptLine "  Choice [1-3] (default: 1): " }
        if (-not $choice) { $choice = '1' }
        switch ($choice) {
            '1' {
                $startedOrigin = Start-ComposeServer $AssumeYes
                return @{ Origin = $startedOrigin; LocalOnly = $false }
            }
            '2' {
                $custom = Prompt-CustomUrl $Origin $true
                if (-not $custom) {
                    return @{ Origin = $Origin; LocalOnly = $true }
                }
                return @{ Origin = $custom; LocalOnly = $false }
            }
            '3' {
                return @{ Origin = $Origin; LocalOnly = $true }
            }
            default {
                Exit-Fail "Invalid choice: $choice"
            }
        }
    } else {
        Write-OutLine "  Choose how to proceed:"
        Write-OutLine "    1) Enter the URL of an existing Linger server"
        Write-OutLine "    2) Skip (connect this computer to Linger later)"
        $choice = if ($AssumeYes) { '2' } else { Read-PromptLine "  Choice [1-2] (default: 2): " }
        if (-not $choice) { $choice = '2' }
        switch ($choice) {
            '1' {
                $custom = Prompt-CustomUrl $Origin $true
                if (-not $custom) {
                    return @{ Origin = $Origin; LocalOnly = $true }
                }
                return @{ Origin = $custom; LocalOnly = $false }
            }
            '2' {
                return @{ Origin = $Origin; LocalOnly = $true }
            }
            default {
                Exit-Fail "Invalid choice: $choice"
            }
        }
    }
}

function Get-ObjProp($Obj, [string]$Name, $Default = $null) {
    if ($null -eq $Obj) { return $Default }
    $prop = $Obj.PSObject.Properties[$Name]
    if ($null -ne $prop -and $null -ne $prop.Value) {
        $val = $prop.Value
        if ($val -is [System.Collections.ICollection] -and -not ($val -is [System.Collections.IDictionary])) {
            return , $val
        }
        return $val
    }
    return $Default
}

function Resolve-ComputerLauncher([string]$Origin) {
    $envName = Get-ComputerEnvironmentName $Origin
    $binDir = if ($env:LINGER_COMPUTER_BIN_DIR) { $env:LINGER_COMPUTER_BIN_DIR } else { Join-Path (Get-LocalAppDataRoot) 'Linger\bin' }
    $exePath = Join-Path $binDir ("linger-computer-$envName.exe")
    if (Test-Path -LiteralPath $exePath -PathType Leaf) {
        return @{ Path = $exePath; BinDir = $binDir; EnvName = $envName }
    }
    $cmdPath = Join-Path $binDir ("linger-computer-$envName.cmd")
    if (Test-Path -LiteralPath $cmdPath -PathType Leaf) {
        return @{ Path = $cmdPath; BinDir = $binDir; EnvName = $envName }
    }
    return @{ Path = $exePath; BinDir = $binDir; EnvName = $envName }
}

function Build-ComputerEnvOverrides([string]$BinDir) {
    $userHome = Get-UserHome
    $localBin = Join-Path $userHome '.local\bin'

    $pathParts = New-Object System.Collections.Generic.List[string]
    if ($BinDir) { $null = $pathParts.Add($BinDir) }
    if ($localBin) { $null = $pathParts.Add($localBin) }
    if ($env:PATH) { $null = $pathParts.Add($env:PATH) }
    $joinedPath = $pathParts -join ';'

    $overrides = @{
        'PATH' = $joinedPath
    }
    if ($env:SystemRoot) { $overrides['SystemRoot'] = $env:SystemRoot }
    if ($env:PATHEXT) { $overrides['PATHEXT'] = $env:PATHEXT }
    return $overrides
}

function Resolve-PiBinary {
    $localBin = Join-Path (Get-UserHome) '.local\bin'
    foreach ($candidateName in @('pi.cmd', 'pi.exe', 'pi')) {
        $p = Join-Path $localBin $candidateName
        if (Test-Path -LiteralPath $p -PathType Leaf) {
            return $p
        }
    }
    $cmd = Get-Command pi -ErrorAction SilentlyContinue
    if ($cmd -and $cmd.Source) {
        return $cmd.Source
    }
    return ''
}

function Invoke-ComputerCommand([string]$LauncherPath, [string[]]$CompArgs, [hashtable]$EnvOverrides, [bool]$StreamOutput = $true) {
    return Invoke-ExternalCommand $LauncherPath $CompArgs '' $EnvOverrides $null $StreamOutput
}

function Invoke-ConnectStep([string]$Origin) {
    Write-OutLine ""
    Write-OutLine "[2/2] Connecting this computer to Linger"

    if (Test-IsElevated) {
        Exit-Fail "Cannot connect this computer from an elevated Administrator PowerShell window. Open an ordinary non-elevated PowerShell window and run: $($script:DisplayCmd) --connect --web-url $Origin"
    }

    $tmpDir = Join-Path ([IO.Path]::GetTempPath()) ("linger-comp-" + [Guid]::NewGuid().ToString('N'))
    Set-PrivateWindowsDirectoryAcl $tmpDir
    $script:TempDirsToClean.Add($tmpDir)
    $installerPs1 = Join-Path $tmpDir 'linger-computer.ps1'

    $resp = Invoke-HttpGetText "$Origin/install/linger-computer.ps1" 30
    if (-not $resp.Ok -or (-not ($resp.Content -match 'LingerInstallerEmbedded' -or $resp.Content -match 'linger-computer-launcher-v2'))) {
        Exit-Fail "Could not download the Linger Computer installer from $Origin."
    }
    [IO.File]::WriteAllText($installerPs1, $resp.Content, $script:Utf8NoBom)

    $bootEnv = @{
        'LINGER_WEB_URL' = $Origin
    }
    if ($env:LINGER_COMPUTER_BIN_DIR) { $bootEnv['LINGER_COMPUTER_BIN_DIR'] = $env:LINGER_COMPUTER_BIN_DIR }
    if ($env:LINGER_COMPUTER_DATA_DIR) { $bootEnv['LINGER_COMPUTER_DATA_DIR'] = $env:LINGER_COMPUTER_DATA_DIR }
    if ($env:LINGER_COMPUTER_CONFIG) { $bootEnv['LINGER_COMPUTER_CONFIG'] = $env:LINGER_COMPUTER_CONFIG }

    $bootArgs = Join-CommandArgs @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', $installerPs1)
    $bootRes = [LingerProcessRunner]::RunWithPump($script:PowerShellExe, $bootArgs, '', (ConvertTo-EnvDict $bootEnv), $null, $script:RawBatchPrinter)
    if ($bootRes.ExitCode -ne 0) {
        Exit-Fail "Linger Computer installation failed."
    }

    $resolved = Resolve-ComputerLauncher $Origin
    $launcher = $resolved.Path
    if (-not (Test-Path -LiteralPath $launcher -PathType Leaf)) {
        Exit-Fail "Linger Computer launcher was not found after installation: $launcher"
    }

    $compEnv = Build-ComputerEnvOverrides $resolved.BinDir
    $piBin = Resolve-PiBinary

    $authorized = $false
    $authRes = Invoke-ComputerCommand $launcher @('auth', 'status', '--json') $compEnv $false
    if ($authRes.ExitCode -eq 0 -and $authRes.StdOut.Trim()) {
        try {
            $authObj = $authRes.StdOut | ConvertFrom-Json
            if ([bool](Get-ObjProp $authObj 'authorized' $false)) {
                $authorized = $true
            }
        } catch {
        }
    }

    if ($authorized) {
        Write-OutLine "  This computer is already linked to Linger. Restarting background service..."
        $restartRes = Invoke-ComputerCommand $launcher @('daemon', 'restart') $compEnv $true
        if ($restartRes.ExitCode -ne 0) {
            Exit-Fail "Failed to restart the Linger Computer daemon."
        }
    } else {
        Write-OutLine "  Sign in to link this computer to Linger (a browser window may open)..."
        $loginArgs = New-Object System.Collections.Generic.List[string]
        $null = $loginArgs.Add('login')
        $null = $loginArgs.Add('--web-url')
        $null = $loginArgs.Add($Origin)
        if ($piBin) {
            $null = $loginArgs.Add('--pi-path')
            $null = $loginArgs.Add($piBin)
        }
        $loginRes = Invoke-ComputerCommand $launcher ($loginArgs.ToArray()) $compEnv $true
        if ($loginRes.ExitCode -ne 0) {
            Exit-Fail "Failed to link this computer to Linger."
        }
    }

    Write-OutLine "Done."
}

function Invoke-ModeStatus([string]$Origin) {
    $resolved = Resolve-ComputerLauncher $Origin
    if (-not (Test-Path -LiteralPath $resolved.Path -PathType Leaf)) {
        Exit-Fail "The Linger Computer is not installed; run $($script:DisplayCmd) --connect first."
    }
    $compEnv = Build-ComputerEnvOverrides $resolved.BinDir
    $stRes = Invoke-ComputerCommand $resolved.Path @('daemon', 'status') $compEnv $true
    if ($stRes.ExitCode -ne 0) {
        exit $stRes.ExitCode
    }
}

function Invoke-ModeConnect([string]$Origin) {
    if (Test-IsElevated) {
        Exit-Fail "Cannot connect this computer from an elevated Administrator PowerShell window. Open an ordinary non-elevated PowerShell window and run: $($script:DisplayCmd) --connect --web-url $Origin"
    }
    $targetOrigin = $Origin
    if (-not (Test-LingerServer $targetOrigin)) {
        Write-OutLine "  Could not reach a Linger server at $targetOrigin."
        $targetOrigin = Prompt-CustomUrl $targetOrigin $true
        if (-not $targetOrigin) {
            return
        }
    } else {
        Write-OutLine "  Found Linger server at $targetOrigin."
    }
    Invoke-ConnectStep $targetOrigin
}

# --- Main ---

$mode = 'guide'
$modeFlag = ''
$explicitOrigin = ''
$assumeYes = $false

$i = 0
while ($i -lt $script:CliArgs.Count) {
    $arg = [string]$script:CliArgs[$i]
    switch -Wildcard ($arg) {
        '--help' { Show-Usage; exit 0 }
        '-h'     { Show-Usage; exit 0 }
        '-?'     { Show-Usage; exit 0 }
        '--yes'  { $assumeYes = $true }
        '-y'     { $assumeYes = $true }
        '--web-url' {
            if ($i + 1 -ge $script:CliArgs.Count) {
                Exit-Fail "--web-url requires an origin URL"
            }
            $rawUrl = [string]$script:CliArgs[$i + 1]
            $norm = Normalize-Origin $rawUrl
            if (-not $norm) {
                Exit-Fail "Invalid Linger server URL: $rawUrl"
            }
            $explicitOrigin = $norm
            $i++
        }
        '--web-url=*' {
            $rawUrl = $arg.Substring('--web-url='.Length)
            if (-not $rawUrl) {
                Exit-Fail "--web-url requires an origin URL"
            }
            $norm = Normalize-Origin $rawUrl
            if (-not $norm) {
                Exit-Fail "Invalid Linger server URL: $rawUrl"
            }
            $explicitOrigin = $norm
        }
        '--connect' {
            if ($modeFlag -and $modeFlag -ne '--connect') {
                Exit-Fail "Options $modeFlag and --connect cannot be combined"
            }
            $mode = 'connect'
            $modeFlag = '--connect'
        }
        '--status' {
            if ($modeFlag -and $modeFlag -ne '--status') {
                Exit-Fail "Options $modeFlag and --status cannot be combined"
            }
            $mode = 'status'
            $modeFlag = '--status'
        }
        default {
            Exit-Fail "Unknown option: $arg"
        }
    }
    $i++
}

try {
    $origin = Resolve-InitialOrigin $explicitOrigin

    switch ($mode) {
        'status' {
            Invoke-ModeStatus $origin
        }
        'connect' {
            Invoke-ModeConnect $origin
        }
        'guide' {
            if (Test-IsElevated) {
                Write-OutLine "Note: PowerShell is running as Administrator. Connecting this computer to Linger in step [2/2] requires a non-elevated PowerShell window."
                if (-not (Read-YesNoPrompt "Continue with the server check anyway? [Y/n]: " $true $assumeYes)) {
                    Write-OutLine "Installation cancelled."
                    exit 0
                }
            }

            $serverState = Invoke-StepCheckServer $origin $assumeYes
            $resolvedOrigin = $serverState.Origin
            $localOnly = [bool]$serverState.LocalOnly

            if ($localOnly) {
                Write-OutLine ""
                Write-OutLine "When your Linger server is running, connect with:"
                Write-OutLine "  $($script:DisplayCmd) --connect --web-url $resolvedOrigin"
            } else {
                Invoke-ConnectStep $resolvedOrigin
            }
        }
    }
} finally {
    Cleanup-TempDirs
}

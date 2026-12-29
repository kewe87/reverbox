@setlocal DisableDelayedExpansion & set "REVERBOX_SELF=%~f0" & set "REVERBOX_STARTER_DIR=%~dp0" & set "PSModulePath=" & set REVERBOX_ARGS=%*& powershell.exe -NoLogo -NoProfile -ExecutionPolicy Bypass -Command "& ([ScriptBlock]::Create(([IO.File]::ReadAllText($env:REVERBOX_SELF) -split '\r?\n#PS#\r?\n', 2)[1]))" & call exit /b %%errorlevel%%
#PS#
# Reverbox: set up and update an Echo. Double-click this file.
# It needs nothing installed: when Python is missing, the official package from python.org is fetched once.
# The line above is all cmd.exe runs, so the file works with either kind of line ending.
# Everything below is run by PowerShell: find Python and the tools, then start tools\reverbox.py.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
try { [Console]::OutputEncoding = New-Object Text.UTF8Encoding $false } catch { }

# The version of Python fetched when the computer has none, and what each package must hash to.
$pythonVersion = '3.14.11'
$pythonHashes = @{
    'amd64' = '52b9775fe08eb7344068fb2ea161482cd78fdccbbe921603271cd60aaaec5964'
    'arm64' = 'e3468b4af2bec7dd6390a271f347213b1a18658b0bf33a9d2b73554a2fba536e'
    'win32' = 'f1543601436a99754e06c366269424551fe78fd204a17d08b159ff6e64ac0128'
}
$pythonFrom = 'https://www.python.org/ftp/python'
if ($env:REVERBOX_PYTHON_BASE) { $pythonFrom = $env:REVERBOX_PYTHON_BASE }
$releaseApi = 'https://api.github.com/repos/kewe87/reverbox/releases/latest'
if ($env:REVERBOX_RELEASE_API) { $releaseApi = $env:REVERBOX_RELEASE_API }

$german = (Get-UICulture).TwoLetterISOLanguageName -eq 'de'
if ($env:REVERBOX_LANG) { $german = $env:REVERBOX_LANG -like 'de*' }
function Say($de, $en) { if ($german) { Write-Host "  $de" } else { Write-Host "  $en" } }

# Started by a double-click (without arguments), the window stays until a key is pressed.
function Stop-Here($code) {
    if (-not $env:REVERBOX_ARGS) { Write-Host ''; cmd.exe /d /c pause }
    exit $code
}

$own = Join-Path $env:LOCALAPPDATA 'Reverbox'
if ($env:REVERBOX_HOME) { $own = $env:REVERBOX_HOME }

function Get-File($url, $path) {
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
    $web = New-Object Net.WebClient
    $web.Headers.Add('User-Agent', 'reverbox-starter')
    $web.DownloadFile($url, $path)
}

function Get-Sha256($path) {
    $stream = [IO.File]::OpenRead($path)
    try { $bytes = [Security.Cryptography.SHA256]::Create().ComputeHash($stream) } finally { $stream.Dispose() }
    return ([BitConverter]::ToString($bytes) -replace '-', '').ToLowerInvariant()
}

function Expand-Zip($zip, $into) {
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    if (Test-Path -LiteralPath $into) { Remove-Item -LiteralPath $into -Recurse -Force }
    [IO.Compression.ZipFile]::ExtractToDirectory($zip, $into)
}

# Whether this is a Python that can run the program. The empty stand-in of the Microsoft Store is none.
function Test-Python($exe, $first) {
    $ErrorActionPreference = 'Continue'
    try {
        & $exe @first -c 'import sys, ssl, ctypes, lzma; sys.exit(0 if sys.version_info >= (3, 8) else 1)' 2>$null | Out-Null
        return $LASTEXITCODE -eq 0
    } catch { return $false }
}

function Find-Python {
    if ($env:REVERBOX_OWN_PYTHON -ne '1') {
        foreach ($candidate in @(@('py', '-3'), @('python3'), @('python'))) {
            $found = Get-Command $candidate[0] -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
            if (-not $found) { continue }
            $first = @($candidate | Select-Object -Skip 1)
            if (Test-Python $found.Source $first) { return @{ Exe = $found.Source; First = $first } }
        }
    }
    $arch = $env:PROCESSOR_ARCHITECTURE
    if ($env:PROCESSOR_ARCHITEW6432) { $arch = $env:PROCESSOR_ARCHITEW6432 }
    $arch = switch ($arch) { 'ARM64' { 'arm64' } 'x86' { 'win32' } default { 'amd64' } }
    $folder = Join-Path $own "python-$pythonVersion-$arch"
    $exe = Join-Path $folder 'python.exe'
    if (Test-Path -LiteralPath $exe) { return @{ Exe = $exe; First = @() } }

    Say 'Ich lade einmalig Python von python.org (etwa 12 MB). Es wird nichts installiert ...' `
        'Fetching Python from python.org once (about 12 MB). Nothing is installed ...'
    [IO.Directory]::CreateDirectory($own) | Out-Null
    $name = "python-$pythonVersion-embed-$arch.zip"
    $zip = Join-Path $own $name
    Get-File "$pythonFrom/$pythonVersion/$name" $zip
    if ((Get-Sha256 $zip) -ne $pythonHashes[$arch]) {
        Remove-Item -LiteralPath $zip -Force
        Say 'Die geladene Datei ist nicht die erwartete. Sie wurde gelöscht und nicht ausgeführt.' `
            'The downloaded file is not the expected one. It was deleted and not run.'
        Say 'Prüfe deine Internetverbindung und starte Reverbox noch einmal.' 'Check your internet connection and start Reverbox again.'
        Stop-Here 1
    }
    Expand-Zip $zip "$folder.new"
    if (Test-Path -LiteralPath $folder) { Remove-Item -LiteralPath $folder -Recurse -Force }
    [IO.Directory]::Move("$folder.new", $folder)
    Remove-Item -LiteralPath $zip -Force
    return @{ Exe = $exe; First = @() }
}

# tools\reverbox.py: beside this file, or else the one of the newest release, kept in the program folder.
function Find-Tools {
    $beside = Join-Path $env:REVERBOX_STARTER_DIR 'tools\reverbox.py'
    if (Test-Path -LiteralPath $beside) { return $beside }
    $apps = Join-Path $own 'app'
    [IO.Directory]::CreateDirectory($apps) | Out-Null
    $latest = $null
    try {
        $json = Join-Path $apps 'latest.json'
        Get-File $releaseApi $json
        $latest = [IO.File]::ReadAllText($json) | ConvertFrom-Json
        Remove-Item -LiteralPath $json -Force
    } catch { }
    if ($latest -and $latest.tag_name -match '^[A-Za-z0-9][A-Za-z0-9._-]*$') {
        $folder = Join-Path $apps $latest.tag_name
        $script = Join-Path $folder 'tools\reverbox.py'
        if (Test-Path -LiteralPath $script) { return $script }
        Say "Ich lade Reverbox $($latest.tag_name) ..." "Fetching Reverbox $($latest.tag_name) ..."
        try {
            $zip = "$folder.zip"
            Get-File $latest.zipball_url $zip
            Expand-Zip $zip "$folder.new"
            Remove-Item -LiteralPath $zip -Force
            $top = @(Get-ChildItem -LiteralPath "$folder.new" -Directory)
            if ($top.Count -eq 1 -and (Test-Path -LiteralPath (Join-Path $top[0].FullName 'tools\reverbox.py'))) {
                if (Test-Path -LiteralPath $folder) { Remove-Item -LiteralPath $folder -Recurse -Force }
                [IO.Directory]::Move($top[0].FullName, $folder)
                Remove-Item -LiteralPath "$folder.new" -Recurse -Force
                return $script
            }
            Remove-Item -LiteralPath "$folder.new" -Recurse -Force
        } catch { }
    }
    # Offline, or the newest release could not be fetched: the newest copy from before.
    $earlier = Get-ChildItem -LiteralPath $apps -Directory -ErrorAction SilentlyContinue |
        Where-Object { Test-Path -LiteralPath (Join-Path $_.FullName 'tools\reverbox.py') } |
        Sort-Object LastWriteTime -Descending | Select-Object -First 1
    if ($earlier) { return (Join-Path $earlier.FullName 'tools\reverbox.py') }
    Say 'Ich konnte die Werkzeuge von Reverbox nicht laden.' 'The Reverbox tools could not be fetched.'
    Say 'Prüfe deine Internetverbindung, oder lade das ganze Paket von github.com/kewe87/reverbox und entpacke es.' `
        'Check your internet connection, or download the whole package from github.com/kewe87/reverbox and unpack it.'
    Stop-Here 1
}

try {
    $script = Find-Tools
    $python = Find-Python
} catch {
    Say 'Die Vorbereitung ist fehlgeschlagen.' 'Getting ready failed.'
    Say 'Prüfe deine Internetverbindung und starte Reverbox noch einmal.' 'Check your internet connection and start Reverbox again.'
    Write-Host "  ($($_.Exception.Message))"
    Stop-Here 1
}
$first = $python.First
# Ctrl+C is the program's to answer (while it writes to the Echo it asks twice). Without this, PowerShell would end
# on the same key press and close the window before the outcome can be read.
try {
    Add-Type -TypeDefinition 'public static class ReverboxKeys { public static void Keep() { System.Console.CancelKeyPress += (s, e) => e.Cancel = true; } }'
    [ReverboxKeys]::Keep()
} catch { }
& $python.Exe @first -u -X utf8 $script
Stop-Here $LASTEXITCODE

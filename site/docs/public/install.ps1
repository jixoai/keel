<#
Keel one-line installer for Windows PowerShell 5.1 and PowerShell 7.

  irm https://raw.githubusercontent.com/jixoai/keel/main/site/docs/public/install.ps1 | iex

That raw.githubusercontent.com URL is served as text/plain; charset=utf-8, so
Invoke-RestMethod returns a string on both Windows PowerShell 5.1 and
PowerShell 7. The canonical site URL (https://keel.jixoai.com/install.ps1) is
served by GitHub Pages as application/octet-stream. PowerShell 7 decodes that
to a string; Windows PowerShell 5.1 behavior varies by build (windows-latest
CI observes a string, other 5.1 builds have returned byte[], which piping to
iex cannot execute). On 5.1 use the raw URL above, or decode explicitly:

  $s = irm https://keel.jixoai.com/install.ps1
  if ($s -is [byte[]]) { $s = [System.Text.Encoding]::UTF8.GetString($s) }
  $s | iex

The whole executable body runs inside `& { ... }`, so invoking this script via
`iex` does not leak functions, variables, strict mode or the error preference
into the caller's interactive session.

The script is versionless: it resolves the latest vX.Y.Z release, downloads
the matching keel archive and SHA256SUMS.txt through the same optional mirror,
verifies SHA-256 before extracting, checks the binary's reported version, and
only then installs to a user-level location:

  %LOCALAPPDATA%\Keel\keel.exe, then `keel.exe install --no-open --force`
  (current-user URL scheme and Start Menu shortcut; no administrator prompt)

No elevation, no system directories, no interactive prompt. A failure at any
step before placement leaves an existing install untouched. Errors are thrown
rather than calling exit so `irm ... | iex` does not close the session.

Environment (all optional):
  KEEL_INSTALL_MIRROR / KEEL_UPDATE_MIRROR / KEEL_DOWNLOAD_MIRROR / KEEL_GH_PROXY
      GitHub acceleration mirror: prefix or {url} template (GitHub hosts only;
      plain HTTP only for loopback).
  KEEL_INSTALL_BASE
      Self-hosted repository base with the GitHub releases layout, e.g.
      https://mirror.example/jixoai/keel.
  KEEL_INSTALL_MANIFEST (or KEEL_UPDATE_MANIFEST)
      Explicit release page or latest.json manifest URL.
  KEEL_INSTALL_DRY_RUN=1
      Run discovery, download, checksum, archive and version checks, print the
      planned install, and modify nothing.
  KEEL_INSTALL_OS / KEEL_INSTALL_ARCH
      Test/CI overrides for platform detection (windows; amd64/arm64/x86).
#>

& {
$KeelHadExitCode = $null -ne (Get-Variable -Name LASTEXITCODE -Scope Global -ErrorAction SilentlyContinue)
$KeelPrevExitCode = 0
if ($KeelHadExitCode) { $KeelPrevExitCode = [int]$global:LASTEXITCODE }
try {
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version 2.0
# Windows PowerShell 5.1's progress rendering slows large downloads; it is
# scoped to this block and restored by the caller scope when the block ends.
$ProgressPreference = 'SilentlyContinue'

try {
    [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
} catch {
    # Older hosts may already default to a TLS config that includes TLS 1.2.
}

$KeelDefaultManifest = 'https://github.com/jixoai/keel/releases/latest'
$KeelMaxManifestBytes = 8388608
$KeelMaxSumsBytes = 1048576
$KeelMaxArchiveBytes = 536870912
$KeelMaxRedirects = 5
$KeelUserAgent = 'keel-install/1'

function Write-KeelInfo([string]$Message) {
    Write-Host "keel-install: $Message"
}

function Write-KeelWarn([string]$Message) {
    Write-Host "keel-install: $Message"
}

function Write-KeelError([string]$Message) {
    [Console]::Error.WriteLine("keel-install: error: $Message")
}

function Throw-KeelError([string]$Message) {
    Write-KeelError $Message
    throw $Message
}

function Get-KeelEnv([string]$Name) {
    $value = [Environment]::GetEnvironmentVariable($Name)
    if ($null -eq $value) { return '' }
    return $value
}

function Test-KeelHostIsWindows {
    $variable = Get-Variable -Name IsWindows -ErrorAction SilentlyContinue
    if ($null -ne $variable) { return [bool]$variable.Value }
    # Windows PowerShell 5.1 has no automatic $IsWindows variable.
    return $true
}

# ---------------------------------------------------------------------------
# URL policy
# ---------------------------------------------------------------------------

function ConvertTo-KeelUri([string]$Url) {
    if ([string]::IsNullOrWhiteSpace($Url)) { return $null }
    if ($Url -match '[\s\\]') { return $null }
    try {
        $uri = New-Object System.Uri -ArgumentList $Url
        if (-not $uri.IsAbsoluteUri) { return $null }
        return $uri
    } catch {
        return $null
    }
}

function Get-KeelUriHost([string]$Url) {
    $uri = ConvertTo-KeelUri $Url
    if ($null -eq $uri) { return '' }
    $hostName = $uri.Host.ToLowerInvariant()
    return $hostName.Trim('[', ']')
}

function Assert-KeelUrl([string]$Url) {
    $uri = ConvertTo-KeelUri $Url
    if ($null -eq $uri) {
        Throw-KeelError "refusing insecure or invalid URL: $(Redact-KeelUrl $Url)"
    }
    if ($uri.Scheme -eq 'https') { return }
    if ($uri.Scheme -eq 'http') {
        $hostName = $uri.Host.ToLowerInvariant().Trim('[', ']')
        if ($hostName -eq 'localhost' -or $hostName -eq '127.0.0.1' -or $hostName -eq '::1') { return }
    }
    Throw-KeelError "refusing insecure URL (HTTPS required except loopback): $(Redact-KeelUrl $Url)"
}

function Redact-KeelUrl([string]$Url) {
    if ([string]::IsNullOrEmpty($Url)) { return '<empty-url>' }
    $hasQuery = $Url.Contains('?')
    $base = $Url
    $q = $base.IndexOf('?')
    if ($q -ge 0) { $base = $base.Substring(0, $q) }
    $h = $base.IndexOf('#')
    if ($h -ge 0) { $base = $base.Substring(0, $h) }
    $base = $base -replace '://[^/@]*@', '://'
    if ($hasQuery) { return $base + '?redacted' }
    return $base
}

function Get-KeelMirror {
    foreach ($name in @('KEEL_INSTALL_MIRROR', 'KEEL_UPDATE_MIRROR', 'KEEL_DOWNLOAD_MIRROR', 'KEEL_GH_PROXY')) {
        $value = (Get-KeelEnv $name).Trim()
        if (-not [string]::IsNullOrEmpty($value)) { return $value }
    }
    return ''
}

function Test-KeelGitHubUrl([string]$Url) {
    $hostName = Get-KeelUriHost $Url
    switch ($hostName) {
        'github.com' { return $true }
        'api.github.com' { return $true }
        'codeload.github.com' { return $true }
        'objects.githubusercontent.com' { return $true }
        'raw.githubusercontent.com' { return $true }
    }
    return $false
}

function Get-KeelRewrittenUrl([string]$Url) {
    $mirror = Get-KeelMirror
    if ([string]::IsNullOrEmpty($mirror) -or -not (Test-KeelGitHubUrl $Url)) { return $Url }
    if ($mirror.Contains('{url}')) {
        $encoded = [System.Uri]::EscapeDataString($Url)
        return $mirror.Replace('{url}', $encoded)
    }
    $prefix = $mirror.TrimEnd('/')
    if ([string]::IsNullOrEmpty($prefix)) { return $Url }
    if ($Url -eq $prefix -or $Url.StartsWith($prefix + '/')) { return $Url }
    return $prefix + '/' + $Url
}

function Resolve-KeelUrl([string]$Base, [string]$Reference) {
    $baseUri = ConvertTo-KeelUri $Base
    if ($null -eq $baseUri) { Throw-KeelError "invalid base URL: $(Redact-KeelUrl $Base)" }
    try {
        $resolved = New-Object System.Uri -ArgumentList $baseUri, $Reference
        if (-not $resolved.IsAbsoluteUri) { Throw-KeelError "invalid redirect target from $(Redact-KeelUrl $Base)" }
        return $resolved.AbsoluteUri
    } catch {
        Throw-KeelError "invalid redirect target from $(Redact-KeelUrl $Base)"
    }
}

# ---------------------------------------------------------------------------
# HTTP (manual redirects so every hop is validated and mirror-rewritten)
# ---------------------------------------------------------------------------

function Read-KeelResponseBody($Stream, [long]$MaxBytes, [string]$OutFile) {
    $buffer = New-Object byte[] 65536
    $total = [long]0
    if ([string]::IsNullOrEmpty($OutFile)) {
        $memory = New-Object System.IO.MemoryStream
        try {
            while ($true) {
                $read = $Stream.Read($buffer, 0, $buffer.Length)
                if ($read -le 0) { break }
                $total += $read
                if ($total -gt $MaxBytes) {
                    Throw-KeelError "response exceeds $MaxBytes bytes"
                }
                $memory.Write($buffer, 0, $read)
            }
            return ,$memory.ToArray()
        } finally {
            $memory.Dispose()
        }
    }
    $fileStream = [System.IO.File]::Create($OutFile)
    try {
        while ($true) {
            $read = $Stream.Read($buffer, 0, $buffer.Length)
            if ($read -le 0) { break }
            $total += $read
            if ($total -gt $MaxBytes) {
                Throw-KeelError "response exceeds $MaxBytes bytes"
            }
            $fileStream.Write($buffer, 0, $read)
        }
    } finally {
        $fileStream.Dispose()
    }
    return $total
}

function Invoke-KeelHttp {
    param(
        [Parameter(Mandatory = $true)][string]$Url,
        [long]$MaxBytes = 8388608,
        [int]$TimeoutMs = 30000,
        [string]$OutFile = '',
        [switch]$NoRedirects,
        [switch]$AllowAbsent
    )
    $current = $Url
    $hops = 0
    while ($true) {
        $target = Get-KeelRewrittenUrl $current
        Assert-KeelUrl $target
        $request = $null
        try {
            $request = [System.Net.HttpWebRequest]::Create($target)
        } catch {
            Throw-KeelError "invalid request URL: $(Redact-KeelUrl $target)"
        }
        $request.Method = 'GET'
        $request.AllowAutoRedirect = $false
        $request.Timeout = $TimeoutMs
        $request.ReadWriteTimeout = $TimeoutMs
        $request.UserAgent = $KeelUserAgent
        $response = $null
        $absorbNoRedirect = $false
        try {
            $response = $request.GetResponse()
        } catch [System.Net.WebException] {
            $webResponse = $_.Exception.Response
            if ($null -eq $webResponse) {
                if ($AllowAbsent) { return $null }
                Throw-KeelError "download failed: $(Redact-KeelUrl $target): $($_.Exception.Message)"
            }
            $response = $webResponse
            # .NET raises WebException for 3xx when AllowAutoRedirect is false only
            # for some verbs; absorb it the same way as an explicit redirect.
            if ($NoRedirects) { $absorbNoRedirect = $true }
        }
        try {
            $status = [int]$response.StatusCode
            if ($status -eq 301 -or $status -eq 302 -or $status -eq 303 -or $status -eq 307 -or $status -eq 308) {
                if ($NoRedirects -or $absorbNoRedirect) {
                    return [pscustomobject]@{ Status = $status; FinalUrl = $target; Bytes = $null }
                }
                if ($hops -ge $KeelMaxRedirects) {
                    Throw-KeelError "too many redirects for $(Redact-KeelUrl $target)"
                }
                $location = $response.Headers['Location']
                if ([string]::IsNullOrEmpty($location)) {
                    Throw-KeelError "redirect without Location header from $(Redact-KeelUrl $target)"
                }
                $current = Resolve-KeelUrl $target $location
                $hops += 1
                continue
            }
            if ($status -ne 200) {
                return [pscustomobject]@{ Status = $status; FinalUrl = $target; Bytes = $null }
            }
            $stream = $response.GetResponseStream()
            try {
                $body = Read-KeelResponseBody $stream $MaxBytes $OutFile
            } finally {
                $stream.Dispose()
            }
            if ([string]::IsNullOrEmpty($OutFile)) {
                return [pscustomobject]@{ Status = $status; FinalUrl = $target; Bytes = $body }
            }
            return [pscustomobject]@{ Status = $status; FinalUrl = $target; Bytes = $null; Size = $body }
        } finally {
            $response.Close()
        }
    }
}

function ConvertFrom-KeelBytes([byte[]]$Bytes) {
    if ($null -eq $Bytes -or $Bytes.Length -eq 0) { return '' }
    $text = [System.Text.Encoding]::UTF8.GetString($Bytes)
    if ($text.Length -gt 0 -and [int]$text[0] -eq 0xFEFF) { $text = $text.Substring(1) }
    return $text
}

# ---------------------------------------------------------------------------
# Release discovery
# ---------------------------------------------------------------------------

function Test-KeelTag([string]$Tag) {
    if ([string]::IsNullOrEmpty($Tag) -or $Tag.Length -gt 64) { return $false }
    return ($Tag -cmatch '^v?[0-9]+\.[0-9]+\.[0-9]+$')
}

function Get-KeelLatestJsonCandidate([string]$ManifestUrl) {
    $stripped = $ManifestUrl.TrimEnd('/')
    if ($stripped.EndsWith('/releases/latest')) { return $stripped + '.json' }
    return ''
}

function Get-KeelRepoFromUrl([string]$Url) {
    $uri = ConvertTo-KeelUri $Url
    if ($null -eq $uri) { return '' }
    $path = $uri.AbsolutePath
    $marker = $path.IndexOf('/releases/')
    if ($marker -lt 0) { return '' }
    $prefix = $path.Substring(0, $marker).Trim('/')
    if ([string]::IsNullOrEmpty($prefix)) { return '' }
    $parts = $prefix -split '/'
    if ($parts.Length -lt 2) { return '' }
    return $parts[$parts.Length - 2] + '/' + $parts[$parts.Length - 1]
}

function Get-KeelTagFromUrl([string]$Url) {
    $uri = ConvertTo-KeelUri $Url
    if ($null -eq $uri) { return '' }
    $path = $uri.AbsolutePath
    $marker = '/releases/tag/'
    $at = $path.IndexOf($marker)
    if ($at -lt 0) { return '' }
    $tag = $path.Substring($at + $marker.Length).TrimEnd('/')
    if ([string]::IsNullOrEmpty($tag)) { return '' }
    if ($tag.Contains('/')) { Throw-KeelError "unexpected release tag in $(Redact-KeelUrl $Url)" }
    if (-not (Test-KeelTag $tag)) { Throw-KeelError "unexpected release tag '$tag' in $(Redact-KeelUrl $Url)" }
    return $tag
}

function Get-KeelManifestTag([byte[]]$Bytes, [string]$Url) {
    $text = (ConvertFrom-KeelBytes $Bytes).TrimStart()
    if (-not $text.StartsWith('{')) { return '' }
    $document = $null
    try {
        $document = $text | ConvertFrom-Json
    } catch {
        Throw-KeelError "release manifest at $(Redact-KeelUrl $Url): invalid JSON"
    }
    if ($null -eq $document) { return '' }
    $property = $document.PSObject.Properties['tag']
    if ($null -eq $property) { return '' }
    $value = $property.Value
    if ($null -eq $value) { return '' }
    if ($value -isnot [string]) {
        Throw-KeelError "release manifest at $(Redact-KeelUrl $Url) has an invalid tag"
    }
    if (-not (Test-KeelTag $value)) {
        Throw-KeelError "release manifest at $(Redact-KeelUrl $Url) has invalid tag '$value'"
    }
    return $value
}

function Get-KeelPageRefs([string]$Html) {
    $refs = New-Object System.Collections.ArrayList
    $head = $Html
    $headEnd = $Html.IndexOf('</head', [System.StringComparison]::OrdinalIgnoreCase)
    if ($headEnd -ge 0) { $head = $Html.Substring(0, $headEnd) }
    $tagRegex = New-Object System.Text.RegularExpressions.Regex '([<](link|meta)\b[^>]*[>])', ([System.Text.RegularExpressions.RegexOptions]::IgnoreCase)
    $attrRegex = New-Object System.Text.RegularExpressions.Regex '([A-Za-z_:][-A-Za-z0-9_:.]*)\s*=\s*(?:"([^"]*)"|''([^'']*)''|([^\s">]+))'
    foreach ($tagMatch in $tagRegex.Matches($head)) {
        $tagText = $tagMatch.Groups[1].Value
        $tagName = $tagMatch.Groups[2].Value.ToLowerInvariant()
        $attrs = @{}
        foreach ($attrMatch in $attrRegex.Matches($tagText)) {
            $attrName = $attrMatch.Groups[1].Value.ToLowerInvariant()
            $attrValue = $attrMatch.Groups[2].Value
            if ($attrMatch.Groups[3].Success) { $attrValue = $attrMatch.Groups[3].Value }
            elseif ($attrMatch.Groups[4].Success) { $attrValue = $attrMatch.Groups[4].Value }
            $attrValue = $attrValue.Replace('&amp;', '&').Replace('&quot;', '"').Replace('&#39;', "'").Replace('&lt;', '<').Replace('&gt;', '>')
            $attrs[$attrName] = $attrValue
        }
        if ($tagName -eq 'link') {
            $rel = ' ' + ([string]$attrs['rel']).ToLowerInvariant() + ' '
            if ($rel -match '\s+canonical\s+') {
                if ($attrs.ContainsKey('href') -and -not [string]::IsNullOrEmpty($attrs['href'])) {
                    [void]$refs.Add([pscustomobject]@{ Kind = 'canonical'; Value = $attrs['href'].Trim() })
                }
            }
        } elseif ($tagName -eq 'meta') {
            $property = [string]$attrs['property']
            if ($property.ToLowerInvariant() -eq 'og:url') {
                if ($attrs.ContainsKey('content') -and -not [string]::IsNullOrEmpty($attrs['content'])) {
                    [void]$refs.Add([pscustomobject]@{ Kind = 'og'; Value = $attrs['content'].Trim() })
                }
            }
        }
    }
    return $refs
}

function Resolve-KeelCanonicalTag([string]$Reference, [string]$WantRepo) {
    if ([string]::IsNullOrEmpty($Reference)) { throw 'empty canonical reference' }
    if ($Reference.StartsWith('//')) { throw 'protocol-relative canonical reference' }
    $path = ''
    if ($Reference.StartsWith('/')) {
        $path = $Reference
    } elseif ($Reference.StartsWith('https://')) {
        $uri = ConvertTo-KeelUri $Reference
        if ($null -eq $uri) { throw 'canonical URL is invalid' }
        $hostName = $uri.Host.ToLowerInvariant().Trim('[', ']')
        if ($hostName -ne 'github.com' -and $hostName -ne 'api.github.com') {
            throw "canonical URL host $hostName is not a GitHub host"
        }
        $path = $uri.AbsolutePath
    } else {
        throw 'canonical reference is neither an absolute GitHub URL nor an absolute path'
    }
    $q = $path.IndexOf('?')
    if ($q -ge 0) { $path = $path.Substring(0, $q) }
    $h = $path.IndexOf('#')
    if ($h -ge 0) { $path = $path.Substring(0, $h) }
    $marker = '/releases/tag/'
    $at = $path.IndexOf($marker)
    if ($at -lt 0) { throw 'canonical path carries no /releases/tag/<tag> segment' }
    $tag = $path.Substring($at + $marker.Length).TrimEnd('/')
    if ([string]::IsNullOrEmpty($tag) -or $tag.Contains('/')) {
        throw 'canonical path carries no single /releases/tag/<tag> segment'
    }
    if (-not (Test-KeelTag $tag)) { throw "canonical tag '$tag' is not vX.Y.Z" }
    $prefix = $path.Substring(0, $at).Trim('/')
    $repo = ''
    if (-not [string]::IsNullOrEmpty($prefix)) {
        $parts = $prefix -split '/'
        if ($parts.Length -ge 2) {
            $repo = $parts[$parts.Length - 2] + '/' + $parts[$parts.Length - 1]
        }
    }
    if ([string]::IsNullOrEmpty($WantRepo)) { throw 'configured manifest does not name a repository to match' }
    if ([string]::IsNullOrEmpty($repo)) { throw 'canonical path does not name a repository' }
    if ($repo -ne $WantRepo) { throw "canonical repository '$repo' is not the configured '$WantRepo'" }
    return $tag
}

function Find-KeelReleaseTag([string]$ManifestUrl) {
    $wantRepo = Get-KeelRepoFromUrl $ManifestUrl
    $candidate = Get-KeelLatestJsonCandidate $ManifestUrl
    if (-not [string]::IsNullOrEmpty($candidate)) {
        $probe = Invoke-KeelHttp -Url $candidate -MaxBytes $KeelMaxManifestBytes -TimeoutMs 15000 -NoRedirects -AllowAbsent
        if ($null -ne $probe -and $probe.Status -eq 200) {
            $manifestTag = Get-KeelManifestTag $probe.Bytes $probe.FinalUrl
            if (-not [string]::IsNullOrEmpty($manifestTag)) { return $manifestTag }
        }
    }
    $page = Invoke-KeelHttp -Url $ManifestUrl -MaxBytes $KeelMaxManifestBytes -TimeoutMs 120000
    if ($page.Status -ne 200) {
        Throw-KeelError "release page $(Redact-KeelUrl $page.FinalUrl) answered HTTP $($page.Status)"
    }
    $fromUrl = Get-KeelTagFromUrl $page.FinalUrl
    if (-not [string]::IsNullOrEmpty($fromUrl)) { return $fromUrl }
    $bodyManifestTag = Get-KeelManifestTag $page.Bytes $page.FinalUrl
    if (-not [string]::IsNullOrEmpty($bodyManifestTag)) { return $bodyManifestTag }
    $html = ConvertFrom-KeelBytes $page.Bytes
    $seen = @()
    $reasons = @()
    foreach ($ref in @(Get-KeelPageRefs $html)) {
        try {
            $tag = Resolve-KeelCanonicalTag $ref.Value $wantRepo
            if (-not ($seen -contains $tag)) { $seen += $tag }
        } catch {
            $reasons += $_.Exception.Message
        }
    }
    if ($seen.Length -gt 1) {
        Throw-KeelError "release page $(Redact-KeelUrl $page.FinalUrl) advertises more than one release tag"
    }
    if ($seen.Length -eq 0) {
        $reason = 'no /releases/tag/<vX.Y.Z> canonical link or og:url'
        if ($reasons.Length -gt 0) { $reason = ($reasons -join '; ') }
        Throw-KeelError "cannot read a release tag from $(Redact-KeelUrl $page.FinalUrl): $reason"
    }
    return $seen[0]
}

function Get-KeelDownloadBase([string]$ManifestUrl, [string]$Tag) {
    # GitHub tag names are v-prefixed: a v-less manifest tag ("1.2.3") still
    # downloads from /releases/download/v1.2.3/.
    $urlTag = 'v' + $Tag.TrimStart('v', 'V')
    $baseOverride = (Get-KeelEnv 'KEEL_INSTALL_BASE').TrimEnd('/')
    if (-not [string]::IsNullOrEmpty($baseOverride)) {
        return $baseOverride + '/releases/download/' + $urlTag
    }
    $uri = ConvertTo-KeelUri $ManifestUrl
    if ($null -ne $uri) {
        $path = $uri.AbsolutePath
        $marker = $path.IndexOf('/releases/')
        if ($marker -ge 0) {
            $prefix = $uri.Scheme + '://' + $uri.Authority + $path.Substring(0, $marker).TrimEnd('/')
            return $prefix + '/releases/download/' + $urlTag
        }
    }
    Throw-KeelError "cannot derive a download base from $(Redact-KeelUrl $ManifestUrl); set KEEL_INSTALL_BASE or use a /releases/ manifest URL"
}

# ---------------------------------------------------------------------------
# Checksums and archive handling
# ---------------------------------------------------------------------------

function Get-KeelFileSha256([string]$Path) {
    $sha = [System.Security.Cryptography.SHA256]::Create()
    $stream = [System.IO.File]::OpenRead($Path)
    try {
        $hash = $sha.ComputeHash($stream)
        return ([System.BitConverter]::ToString($hash)).Replace('-', '').ToLowerInvariant()
    } finally {
        $stream.Dispose()
        $sha.Dispose()
    }
}

function Get-KeelChecksumForAsset([byte[]]$Bytes, [string]$Asset) {
    $text = ConvertFrom-KeelBytes $Bytes
    foreach ($line in ($text -split "\r?\n")) {
        $fields = @($line.Trim() -split '\s+')
        if ($fields.Length -lt 2) { continue }
        $hash = $fields[0]
        $name = $fields[1]
        if ($name.StartsWith('*')) { $name = $name.Substring(1) }
        if ($name -ne $Asset) { continue }
        if ($hash -cmatch '^[0-9a-fA-F]{64}$') { return $hash.ToLowerInvariant() }
    }
    return ''
}

function Expand-KeelBinaryFromZip([string]$ArchivePath, [string]$ExtractDir, [long]$MaxBytes) {
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $zip = [System.IO.Compression.ZipFile]::OpenRead($ArchivePath)
    try {
        $keelEntry = $null
        $readmeSeen = 0
        $keelSeen = 0
        foreach ($entry in $zip.Entries) {
            $name = $entry.FullName.Replace('\', '/')
            if ($name.StartsWith('./')) { $name = $name.Substring(2) }
            if ($name -eq 'keel.exe') {
                if ($keelSeen -gt 0) { Throw-KeelError 'archive lists keel.exe twice' }
                $keelSeen = 1
                $keelEntry = $entry
            } elseif ($name -eq 'README.md') {
                if ($readmeSeen -gt 0) { Throw-KeelError 'archive lists README.md twice' }
                $readmeSeen = 1
            } elseif ([string]::IsNullOrEmpty($name)) {
                continue
            } else {
                Throw-KeelError "unexpected archive member: $($entry.FullName)"
            }
        }
        if ($null -eq $keelEntry) { Throw-KeelError 'archive does not contain keel.exe' }
        if ($keelEntry.Length -gt $MaxBytes) { Throw-KeelError "archive member keel.exe exceeds $MaxBytes bytes" }
        if (-not (Test-Path -LiteralPath $ExtractDir)) {
            [void][System.IO.Directory]::CreateDirectory($ExtractDir)
        }
        $dest = Join-Path $ExtractDir 'keel.exe'
        $inputStream = $keelEntry.Open()
        $outputStream = [System.IO.File]::Create($dest)
        try {
            $buffer = New-Object byte[] 65536
            $total = [long]0
            while ($true) {
                $read = $inputStream.Read($buffer, 0, $buffer.Length)
                if ($read -le 0) { break }
                $total += $read
                if ($total -gt $MaxBytes) { Throw-KeelError "archive member keel.exe exceeds $MaxBytes bytes" }
                $outputStream.Write($buffer, 0, $read)
            }
        } finally {
            $outputStream.Dispose()
            $inputStream.Dispose()
        }
        return $dest
    } finally {
        $zip.Dispose()
    }
}

# ---------------------------------------------------------------------------
# Platform detection and install
# ---------------------------------------------------------------------------

function Get-KeelPlatform {
    $rawOs = ''
    $envOs = (Get-KeelEnv 'KEEL_INSTALL_OS').Trim()
    if (-not [string]::IsNullOrEmpty($envOs)) {
        $rawOs = $envOs
    } elseif ((Get-KeelEnv 'OS') -eq 'Windows_NT') {
        $rawOs = 'windows'
    } elseif ([System.Environment]::OSVersion.Platform -eq [System.PlatformID]::Win32NT) {
        $rawOs = 'windows'
    } else {
        $rawOs = ([System.Environment]::OSVersion.Platform.ToString()).ToLowerInvariant()
    }
    $rawOs = $rawOs.ToLowerInvariant()
    if ($rawOs -eq 'windows' -or $rawOs -eq 'win32nt') {
        $os = 'windows'
    } else {
        Throw-KeelError "unsupported operating system: $rawOs (on macOS or Linux use: curl -fsSL https://keel.jixoai.com/install.sh | sh)"
    }

    $rawArch = (Get-KeelEnv 'KEEL_INSTALL_ARCH').Trim()
    if ([string]::IsNullOrEmpty($rawArch)) {
        $arch6432 = (Get-KeelEnv 'PROCESSOR_ARCHITEW6432').Trim()
        if (-not [string]::IsNullOrEmpty($arch6432)) { $rawArch = $arch6432 }
        else { $rawArch = (Get-KeelEnv 'PROCESSOR_ARCHITECTURE').Trim() }
    }
    $arch = $rawArch.ToLowerInvariant()
    if ($arch -eq 'amd64' -or $arch -eq 'x86_64') {
        return @{ Os = $os; Arch = 'amd64' }
    }
    if ($arch -eq 'arm64' -or $arch -eq 'aarch64') {
        Throw-KeelError "unsupported CPU architecture: $rawArch (the release publishes no Windows arm64 archive; only windows-amd64 is available)"
    }
    Throw-KeelError "unsupported CPU architecture: $rawArch (supported: amd64/x86_64)"
}

function Test-KeelPathHasDir([string]$Dir) {
    $sep = [System.IO.Path]::PathSeparator
    foreach ($entry in ([string]$env:PATH -split [regex]::Escape([string]$sep))) {
        if ($entry.TrimEnd('\/') -eq $Dir.TrimEnd('\/')) { return $true }
    }
    return $false
}

function Install-KeelWindows([string]$ExtractedBinary) {
    $local = (Get-KeelEnv 'LOCALAPPDATA').Trim()
    if ([string]::IsNullOrEmpty($local)) {
        Throw-KeelError 'LOCALAPPDATA is not set; cannot determine the Windows install directory'
    }
    $dir = Join-Path $local 'Keel'
    $target = Join-Path $dir 'keel.exe'
    if (Test-Path -LiteralPath $target) {
        $item = Get-Item -LiteralPath $target -Force
        if ($item.PSIsContainer -or (($item.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0)) {
            Throw-KeelError "refusing to replace non-regular file $target; remove it and rerun"
        }
    }
    if (-not (Test-Path -LiteralPath $dir)) {
        [void][System.IO.Directory]::CreateDirectory($dir)
    }
    $stage = Join-Path $dir ('.keel-install.' + [Guid]::NewGuid().ToString('N') + '.tmp')
    try {
        [System.IO.File]::Copy($ExtractedBinary, $stage, $true)
        $stageHash = Get-KeelFileSha256 $stage
        $sourceHash = Get-KeelFileSha256 $ExtractedBinary
        if ($stageHash -ne $sourceHash) {
            Throw-KeelError 'staged copy checksum mismatch'
        }
        if (Test-Path -LiteralPath $target) {
            # [NullString]::Value binds the optional backup path to null; a
            # plain $null binds as an empty string and Replace throws.
            [System.IO.File]::Replace($stage, $target, [NullString]::Value)
        } else {
            [System.IO.File]::Move($stage, $target)
        }
    } finally {
        if (Test-Path -LiteralPath $stage) {
            Remove-Item -LiteralPath $stage -Force -ErrorAction SilentlyContinue
        }
    }
    Write-KeelInfo "installed: $target (keel $($KeelVersion))"
    if (-not (Test-KeelPathHasDir $dir)) {
        Write-KeelInfo "note: $dir is not on PATH"
        Write-KeelInfo '      add it to your user PATH, or run the full path below'
    }
    Write-KeelInfo 'registering the user-level keel URL scheme and Start Menu shortcut (keel install --no-open --force)'
    $previousPreference = $ErrorActionPreference
    $code = 1
    try {
        $ErrorActionPreference = 'Continue'
        & $target install --no-open --force | Out-Host
        $code = $LASTEXITCODE
    } finally {
        $ErrorActionPreference = $previousPreference
    }
    if ($code -ne 0) {
        Throw-KeelError "keel install --no-open --force failed (exit $code); the verified binary is installed at $target"
    }
    Write-KeelInfo ''
    Write-KeelInfo 'next steps:'
    Write-KeelInfo "  & '$target' start      # start Keel (serves http://127.0.0.1:13750)"
    Write-KeelInfo "  & '$target' update     # update to the latest release"
    Write-KeelInfo "  & '$target' uninstall  # remove the app and shortcut (keeps data; --purge deletes data)"
}

function Invoke-KeelInstaller {
    $platform = Get-KeelPlatform
    $KeelOs = $platform.Os
    $KeelArch = $platform.Arch
    Write-KeelInfo ("detected " + $KeelOs + '/' + $KeelArch)

    $manifest = ''
    $envManifest = (Get-KeelEnv 'KEEL_INSTALL_MANIFEST').Trim()
    $envUpdateManifest = (Get-KeelEnv 'KEEL_UPDATE_MANIFEST').Trim()
    $envBase = (Get-KeelEnv 'KEEL_INSTALL_BASE').Trim()
    if (-not [string]::IsNullOrEmpty($envManifest)) {
        $manifest = $envManifest
    } elseif (-not [string]::IsNullOrEmpty($envUpdateManifest)) {
        $manifest = $envUpdateManifest
    } elseif (-not [string]::IsNullOrEmpty($envBase)) {
        $baseUrl = $envBase.TrimEnd('/')
        if ([string]::IsNullOrEmpty($baseUrl)) { Throw-KeelError 'KEEL_INSTALL_BASE is empty' }
        Assert-KeelUrl $baseUrl
        $manifest = $baseUrl + '/releases/latest'
    } else {
        $manifest = $KeelDefaultManifest
    }
    Assert-KeelUrl $manifest

    $rawTag = Find-KeelReleaseTag $manifest
    $tag = 'v' + $rawTag.TrimStart('v', 'V')
    $KeelVersion = $tag.TrimStart('v', 'V')
    Write-KeelWarn "resolved latest release: $tag"

    $asset = "keel-$($KeelVersion)-$($KeelOs)-$($KeelArch).zip"
    $downloadBase = Get-KeelDownloadBase $manifest $tag
    $sumsUrl = $downloadBase + '/SHA256SUMS.txt'
    $archiveUrl = $downloadBase + '/' + $asset

    Write-KeelInfo "downloading $asset and SHA256SUMS.txt"
    $sums = Invoke-KeelHttp -Url $sumsUrl -MaxBytes $KeelMaxSumsBytes -TimeoutMs 120000
    if ($sums.Status -ne 200) {
        Throw-KeelError "fetch $(Redact-KeelUrl $sums.FinalUrl): HTTP $($sums.Status)"
    }
    $expected = Get-KeelChecksumForAsset $sums.Bytes $asset
    if ([string]::IsNullOrEmpty($expected)) {
        Throw-KeelError "SHA256SUMS.txt has no valid SHA-256 entry for $asset"
    }

    $tmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ('keel-install-' + [Guid]::NewGuid().ToString('N'))
    [void][System.IO.Directory]::CreateDirectory($tmpDir)
    try {
        $archivePath = Join-Path $tmpDir $asset
        $archive = Invoke-KeelHttp -Url $archiveUrl -MaxBytes $KeelMaxArchiveBytes -TimeoutMs 1800000 -OutFile $archivePath
        if ($archive.Status -ne 200) {
            Throw-KeelError "fetch $(Redact-KeelUrl $archive.FinalUrl): HTTP $($archive.Status)"
        }
        $actual = Get-KeelFileSha256 $archivePath
        if ($actual -ne $expected) {
            Throw-KeelError "SHA-256 mismatch for $asset`: expected $expected, got $actual"
        }
        $extractDir = Join-Path $tmpDir 'extract'
        $binary = Expand-KeelBinaryFromZip $archivePath $extractDir $KeelMaxArchiveBytes
        if (-not (Test-KeelHostIsWindows)) {
            & chmod +x $binary
        }
        # Best-effort: clear the browser download mark so the first launch does
        # not prompt inside the generated app (keel install also clears it).
        if (Get-Command Unblock-File -ErrorAction SilentlyContinue) {
            try { Unblock-File -LiteralPath $binary -ErrorAction SilentlyContinue } catch { }
        }
        $previousPreference = $ErrorActionPreference
        $code = 1
        try {
            $ErrorActionPreference = 'Continue'
            $versionOutput = (& $binary 'version' 2>&1 | Out-String)
            $code = $LASTEXITCODE
        } finally {
            $ErrorActionPreference = $previousPreference
        }
        if ($code -ne 0) {
            Throw-KeelError "downloaded keel did not run (exit $code): $($versionOutput.Trim())"
        }
        $firstLine = (($versionOutput -split "\r?\n")[0]).Trim()
        $fields = @($firstLine -split '\s+')
        if ($fields.Length -lt 2 -or $fields[0] -ne 'keel') {
            Throw-KeelError 'downloaded binary printed unexpected version output'
        }
        $got = $fields[1].TrimStart('v', 'V')
        if ($got -ne $KeelVersion) {
            Throw-KeelError "downloaded binary reports $got, release is $($KeelVersion)"
        }
        $dryRun = ((Get-KeelEnv 'KEEL_INSTALL_DRY_RUN') -eq '1')
        if ($dryRun) {
            $local = (Get-KeelEnv 'LOCALAPPDATA').Trim()
            if ([string]::IsNullOrEmpty($local)) { $local = '%LOCALAPPDATA%' }
            $planned = Join-Path (Join-Path $local 'Keel') 'keel.exe'
            Write-KeelInfo "dry-run: verified keel $($KeelVersion); would install $planned and run keel.exe install --no-open --force"
            return
        }
        Install-KeelWindows $binary
    } finally {
        if (Test-Path -LiteralPath $tmpDir) {
            Remove-Item -LiteralPath $tmpDir -Recurse -Force -ErrorAction SilentlyContinue
        }
    }
}

Invoke-KeelInstaller
} finally {
    if ($KeelHadExitCode) { $global:LASTEXITCODE = $KeelPrevExitCode }
    else { Remove-Variable -Name LASTEXITCODE -Scope Global -ErrorAction SilentlyContinue }
}
}

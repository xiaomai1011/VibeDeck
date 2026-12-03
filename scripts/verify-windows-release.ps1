#Requires -Version 5.1
[CmdletBinding()]
param(
    [Parameter(Mandatory)] [string] $Directory,
    [Parameter(Mandatory)] [ValidatePattern('^[0-9A-Fa-f]{40}$')] [string] $PublisherThumbprint
)

$ErrorActionPreference = 'Stop'
$configPath = Join-Path (Split-Path -Parent $PSScriptRoot) 'mygo.json'
$config = Get-Content -LiteralPath $configPath -Raw -Encoding UTF8 | ConvertFrom-Json
$directoryInfo = Get-Item -LiteralPath $Directory
if ($directoryInfo -isnot [System.IO.DirectoryInfo]) {
    throw 'Directory must be the MyGo windows-amd64 artifact directory.'
}

$artifactNames = @(
    "$($config.name).exe"
    "$($config.slug)-setup-$($config.version)-amd64.exe"
)
$failures = @()
$verified = @(foreach ($name in $artifactNames) {
    $path = Join-Path $directoryInfo.FullName $name
    if (!(Test-Path -LiteralPath $path -PathType Leaf)) {
        $failures += "${name}: missing artifact."
        continue
    }

    $signature = Get-AuthenticodeSignature -LiteralPath $path
    if ($signature.Status -ne 'Valid') {
        $failures += "${name}: Authenticode status is $($signature.Status)."
        continue
    }
    if ($signature.SignatureType -ne 'Authenticode') {
        $failures += "${name}: missing embedded Authenticode signature."
        continue
    }
    $signer = $signature.SignerCertificate
    if ($null -eq $signer -or $signer.Thumbprint -ne $PublisherThumbprint) {
        $failures += "${name}: signer does not match the configured publisher certificate."
        continue
    }
    if ($signer.Issuer -eq $signer.Subject -or $null -eq $signature.TimeStamperCertificate) {
        $failures += "${name}: an issued publisher certificate and a trusted timestamp are required."
        continue
    }

    [pscustomobject]@{
        Artifact = $name
        SHA256 = (Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash
        Publisher = $signer.Subject
        Thumbprint = $signer.Thumbprint
    }
})

if ($failures.Count -gt 0) {
    throw ('Windows release rejected:' + [Environment]::NewLine + ($failures -join [Environment]::NewLine))
}
$verified

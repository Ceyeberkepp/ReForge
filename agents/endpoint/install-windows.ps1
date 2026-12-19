#Requires -RunAsAdministrator
[CmdletBinding()]
param(
    [Parameter(Mandatory=$true)][string]$Binary,
    [Parameter(Mandatory=$true)][ValidatePattern('^[a-fA-F0-9]{64}$')][string]$ExpectedSha256
)
$ErrorActionPreference = 'Stop'
$serviceName = 'ReForgeEndpoint'
$programDir = Join-Path $env:ProgramFiles 'ReForgeEndpoint'
$stateDir = Join-Path $env:ProgramData 'ReForgeEndpoint'
$target = Join-Path $programDir 'reforge-agent.exe'
$config = Join-Path $stateDir 'config.dpapi'
$pending = "$config.enroll"

if (Get-Service -Name $serviceName -ErrorAction SilentlyContinue) {
    throw 'Service already exists. Revoke the old enrollment and review upgrades manually.'
}
foreach ($path in @($programDir, $stateDir)) {
    if (Test-Path -LiteralPath $path) { throw "Refusing to overwrite existing directory: $path" }
}
$source = Get-Item -LiteralPath $Binary
if ($source.PSIsContainer -or (($source.Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0)) {
    throw 'Select a verified regular executable file.'
}
if ((Get-FileHash -LiteralPath $source.FullName -Algorithm SHA256).Hash -ne $ExpectedSha256) {
    throw 'Executable checksum mismatch.'
}

# Service creation through the local Service Control Manager (via CIM);
# the command line contains paths only, never enrollment credentials.
$command = '"' + $target + '" service "' + $config + '"'
$result = Invoke-CimMethod -ClassName Win32_Service -MethodName Create -Arguments @{
    Name=$serviceName
    DisplayName='ReForge Endpoint Agent'
    PathName=$command
    ServiceType=[uint32]16
    ErrorControl=[uint32]1
    StartMode='Automatic'
    DesktopInteract=$false
    StartName='NT AUTHORITY\LocalService'
    StartPassword=''
}
if ($result.ReturnValue -ne 0) { throw "Service creation failed: $($result.ReturnValue)" }
& "$env:SystemRoot\System32\sc.exe" sidtype $serviceName unrestricted
if ($LASTEXITCODE -ne 0) { throw 'Could not enable the service-specific SID.' }
$serviceSid = [System.Security.Principal.NTAccount]::new('NT SERVICE',$serviceName).Translate([System.Security.Principal.SecurityIdentifier])

# Use well-known administrator SIDs and the dedicated service SID, rather than
# granting access to every process running under the shared LocalService account.
function New-PrivateAgentDirectory([string]$Path, [bool]$Writable) {
    $dir = New-Item -ItemType Directory -Path $Path -ErrorAction Stop
    if (($dir.Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0) { throw "Reparse point rejected: $Path" }
    $acl = New-Object System.Security.AccessControl.DirectorySecurity
    $acl.SetAccessRuleProtection($true, $false)
    $admin = New-Object System.Security.Principal.SecurityIdentifier('S-1-5-32-544')
    $system = New-Object System.Security.Principal.SecurityIdentifier('S-1-5-18')
    $acl.SetOwner($admin)
    $inherit = [System.Security.AccessControl.InheritanceFlags]'ContainerInherit, ObjectInherit'
    $propagate = [System.Security.AccessControl.PropagationFlags]::None
    $allow = [System.Security.AccessControl.AccessControlType]::Allow
    foreach ($sid in @($admin,$system)) {
        $acl.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($sid,'FullControl',$inherit,$propagate,$allow))
    }
    $rights = if ($Writable) { 'Modify' } else { 'ReadAndExecute' }
    $acl.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($serviceSid,$rights,$inherit,$propagate,$allow))
    Set-Acl -LiteralPath $Path -AclObject $acl
    if (-not (Get-Acl -LiteralPath $Path).AreAccessRulesProtected) { throw "Private ACL verification failed: $Path" }
}
try {
New-PrivateAgentDirectory $programDir $false
New-PrivateAgentDirectory $stateDir $true
Copy-Item -LiteralPath $source.FullName -Destination $target
if ((Get-FileHash -LiteralPath $target -Algorithm SHA256).Hash -ne $ExpectedSha256) {
    throw 'Installed executable checksum mismatch.'
}

$origin = Read-Host 'Trusted ReForge HTTPS origin'
$uri = $null
if (-not [Uri]::TryCreate($origin,[UriKind]::Absolute,[ref]$uri) -or $uri.Scheme -ne 'https' -or -not $uri.Host -or $uri.UserInfo -or $uri.AbsolutePath -ne '/' -or $uri.Query -or $uri.Fragment) {
    throw 'An HTTPS server origin is required.'
}
$secure = Read-Host 'One-use enrollment token' -AsSecureString
$ptr = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($secure)
try {
    $token = [Runtime.InteropServices.Marshal]::PtrToStringBSTR($ptr)
    if ($token -notmatch '^[A-Za-z0-9_-]{43}$') { throw 'Invalid enrollment token format.' }
    $json = @{server=$origin;token=$token} | ConvertTo-Json -Compress
    [IO.File]::WriteAllText($pending,$json,[Text.UTF8Encoding]::new($false))
} finally {
    [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($ptr)
    $secure.Dispose()
    Remove-Variable token,json -ErrorAction SilentlyContinue
}

    Start-Service -Name $serviceName
    $deadline = (Get-Date).AddSeconds(35)
    do {
        Start-Sleep -Seconds 1
        $service = Get-Service -Name $serviceName
        if ($service.Status -eq 'Stopped') { throw 'Service stopped before enrollment completed.' }
        $saved = (Test-Path -LiteralPath $config) -and ((Get-Item -LiteralPath $config).Length -gt 0)
    } until ($saved -or (Get-Date) -ge $deadline)
    if (-not $saved) { throw 'The protected enrollment configuration was not saved.' }
    Write-Host 'Service started. Verify inventory check-in in the ReForge Hosts page.'
} catch {
    # Preserve any enrolled DPAPI file; an administrator must revoke/review
    # enrollment before reinstalling, because the token may be consumed.
    Stop-Service -Name $serviceName -ErrorAction SilentlyContinue
    if (Test-Path -LiteralPath $pending) { Remove-Item -LiteralPath $pending -Force }
    throw
}

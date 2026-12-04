function Find-JourneyVcVars {
    if ($env:OVERFIELD_VCVARS64) {
        if (!(Test-Path -LiteralPath $env:OVERFIELD_VCVARS64)) { throw 'OVERFIELD_VCVARS64 does not exist' }
        return $env:OVERFIELD_VCVARS64
    }
    $fallback = 'C:/Program Files (x86)/Microsoft Visual Studio/2022/BuildTools/VC/Auxiliary/Build/vcvars64.bat'
    if (Test-Path -LiteralPath $fallback) { return $fallback }
    $vswhere = Join-Path ${env:ProgramFiles(x86)} 'Microsoft Visual Studio/Installer/vswhere.exe'
    if (Test-Path -LiteralPath $vswhere) {
        $installation = & $vswhere -latest -products '*' -requires Microsoft.VisualStudio.Component.VC.Tools.x86.x64 -property installationPath
        if ($installation) {
            $candidate = Join-Path ($installation | Select-Object -First 1) 'VC/Auxiliary/Build/vcvars64.bat'
            if (Test-Path -LiteralPath $candidate) { return $candidate }
        }
    }
    throw 'Install Visual Studio Build Tools with Desktop development with C++, or set OVERFIELD_VCVARS64 to vcvars64.bat'
}

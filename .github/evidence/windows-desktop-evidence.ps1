param(
    [Parameter(Mandatory)][ValidateSet('Probe','Product')][string]$Phase,
    [Parameter(Mandatory)][string]$Output
)
$ErrorActionPreference = 'Stop'
New-Item -ItemType Directory -Force $Output | Out-Null
Start-Transcript -Path (Join-Path $Output "$Phase.log")
try {
Add-Type -AssemblyName System.Windows.Forms, System.Drawing
Add-Type @'
using System;
using System.Runtime.InteropServices;
public static class Desktop {
  [StructLayout(LayoutKind.Sequential)] public struct Point { public int X,Y; public Point(int x,int y){X=x;Y=y;} }
  [StructLayout(LayoutKind.Sequential)] public struct Rect { public int L,T,R,B; public Rect(int zero){L=T=R=B=zero;} }
  [DllImport("user32.dll")] public static extern bool SetProcessDpiAwarenessContext(IntPtr c);
  [DllImport("user32.dll")] public static extern IntPtr OpenInputDesktop(uint flags, bool inherit, uint access);
  [DllImport("user32.dll")] public static extern bool CloseDesktop(IntPtr desktop);
  [DllImport("user32.dll")] public static extern bool SetWindowPos(IntPtr hwnd, IntPtr after,int x,int y,int w,int h,uint flags);
  [DllImport("user32.dll")] public static extern bool GetClientRect(IntPtr hwnd, out Rect r);
  [DllImport("user32.dll")] public static extern bool ClientToScreen(IntPtr hwnd, ref Point p);
  [DllImport("user32.dll")] public static extern bool SetCursorPos(int x,int y);
  [DllImport("user32.dll")] public static extern bool GetCursorPos(out Point p);
  [DllImport("user32.dll")] public static extern IntPtr WindowFromPoint(Point p);
  [DllImport("user32.dll")] public static extern IntPtr GetAncestor(IntPtr h,uint flags);
  [DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
  [DllImport("user32.dll")] public static extern void mouse_event(uint flags,uint x,uint y,uint data,UIntPtr extra);
  [DllImport("user32.dll",SetLastError=true)] public static extern IntPtr GetDC(IntPtr hwnd);
  [DllImport("user32.dll")] public static extern int ReleaseDC(IntPtr hwnd,IntPtr dc);
  [DllImport("gdi32.dll",SetLastError=true)] public static extern bool BitBlt(IntPtr dst,int x,int y,int w,int h,IntPtr src,int sx,int sy,uint rop);
  [DllImport("dwmapi.dll")] public static extern int DwmFlush();
  [StructLayout(LayoutKind.Sequential)] public struct Margins {
    public int Left,Right,Top,Bottom;
    public Margins(int all) { Left=Right=Top=Bottom=all; }
  }
  [DllImport("dwmapi.dll")] public static extern int DwmExtendFrameIntoClientArea(IntPtr hwnd, ref Margins margins);
  [DllImport("dwmapi.dll")] public static extern int DwmSetWindowAttribute(IntPtr hwnd,int attr,ref int value,int size);
  [DllImport("user32.dll",EntryPoint="SystemParametersInfoW",CharSet=CharSet.Unicode,SetLastError=true)]
  public static extern bool GetWallpaper(uint action,uint chars,System.Text.StringBuilder text,uint flags);
  [DllImport("user32.dll",EntryPoint="SystemParametersInfoW",CharSet=CharSet.Unicode,SetLastError=true)]
  public static extern bool SetWallpaper(uint action,uint unused,string path,uint flags);
  [DllImport("gdi32.dll")] public static extern uint GetPixel(IntPtr dc,int x,int y);
  [DllImport("dwmapi.dll")] public static extern int DwmGetWindowAttribute(IntPtr hwnd,int attr,out int value,int size);
  [DllImport("dwmapi.dll")] public static extern int DwmIsCompositionEnabled([MarshalAs(UnmanagedType.Bool)]out bool enabled);
}
'@
[void][Desktop]::SetProcessDpiAwarenessContext([IntPtr](-4))
$screen = [System.Windows.Forms.Screen]::PrimaryScreen.WorkingArea
$bounds = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
function Pump([int]$ms) {
    $until = [DateTime]::UtcNow.AddMilliseconds($ms)
    do { [System.Windows.Forms.Application]::DoEvents(); Start-Sleep -Milliseconds 20 } until ([DateTime]::UtcNow -ge $until)
    [void][Desktop]::DwmFlush()
}
function Move-Real([IntPtr]$h,[int]$x,[int]$y) {
    $pt = [Desktop+Point]::new($x,$y)
    if (-not [Desktop]::ClientToScreen($h,[ref]$pt)) { throw 'ClientToScreen failed' }
    if (-not [Desktop]::SetCursorPos($pt.X,$pt.Y)) { throw 'SetCursorPos denied' }
    Pump 85
    $actual = [Desktop+Point]::new(0,0)
    if (-not [Desktop]::GetCursorPos([ref]$actual) -or $actual.X -ne $pt.X -or $actual.Y -ne $pt.Y) { throw "OS cursor not at target: $($pt.X),$($pt.Y)" }
    $over = [Desktop]::GetAncestor([Desktop]::WindowFromPoint($pt),2)
    if ($over -ne $h) { throw "Target HWND=$h is covered by HWND=$over at $($pt.X),$($pt.Y)" }
}
function Click-Real([IntPtr]$h,[int]$x,[int]$y) {
    Move-Real $h $x $y
    try { [Desktop]::mouse_event(2,0,0,0,[UIntPtr]::Zero); Pump 70 }
    finally { [Desktop]::mouse_event(4,0,0,0,[UIntPtr]::Zero); Pump 210 }
    if ([Desktop]::GetForegroundWindow() -ne $h) { throw "Real click did not activate expected HWND $h" }
    Write-Host "Native click activated HWND=$h client=$x,$y"
}
function Snap([IntPtr]$h,[string]$label) {
    $pt = [Desktop+Point]::new(0,0); $r = [Desktop+Rect]::new(0)
    if (-not [Desktop]::ClientToScreen($h,[ref]$pt) -or -not [Desktop]::GetClientRect($h,[ref]$r)) { throw 'Cannot resolve capture client' }
    $client = [Drawing.Rectangle]::new($pt.X,$pt.Y,$r.R,$r.B)
    if (-not $bounds.Contains($client)) { throw "Client not fully on primary screen: $client" }
    # Fail closed before capture if any regular grid of points is covered. Never save a full desktop image.
    for ($i=0; $i -lt 9; $i++) { for ($j=0; $j -lt 7; $j++) {
        $at = [Desktop+Point]::new($pt.X+16+[int](($r.R-32)*$i/8),$pt.Y+16+[int](($r.B-32)*$j/6))
        if ([Desktop]::GetAncestor([Desktop]::WindowFromPoint($at),2) -ne $h) { throw "Client covered at ($($at.X),$($at.Y)); no capture made" }
    }}
    Pump 180
    $bit = [Drawing.Bitmap]::new($r.R,$r.B,[Drawing.Imaging.PixelFormat]::Format24bppRgb)
    try {
        $g = [Drawing.Graphics]::FromImage($bit)
        $src = $dst = [IntPtr]::Zero
        try {
            $src = [Desktop]::GetDC([IntPtr]::Zero)
            if ($src -eq 0) { throw 'Cannot acquire on-screen DC' }
            $dst = $g.GetHdc()
            if (-not [Desktop]::BitBlt($dst,0,0,$r.R,$r.B,$src,$pt.X,$pt.Y,0x40CC0020)) {
                throw "Screen BitBlt failed: $([Runtime.InteropServices.Marshal]::GetLastWin32Error())"
            }
        } finally {
            if ($dst -ne 0) { $g.ReleaseHdc($dst) }
            if ($src -ne 0) { [void][Desktop]::ReleaseDC([IntPtr]::Zero,$src) }
            $g.Dispose()
        }
        $bit.Save((Join-Path $Output "$label.png"), [Drawing.Imaging.ImageFormat]::Png)
    } finally { $bit.Dispose() }
    $v = 0; $hr = [Desktop]::DwmGetWindowAttribute($h,38,[ref]$v,4)
    Write-Host "$label size=$($r.R)x$($r.B) hwnd=$h foreground=$([Desktop]::GetForegroundWindow()) DWM38=$v HRESULT=$hr"
}
function New-Swatch([string]$title,[string]$color,[int]$x,[int]$y,[int]$w,[int]$h) {
    $f = [System.Windows.Forms.Form]::new()
    $f.Text = $title
    $f.FormBorderStyle = 'None'
    $f.StartPosition = 'Manual'
    $f.Bounds = [Drawing.Rectangle]::new($x,$y,$w,$h)
    $f.BackColor = [Drawing.Color]::FromName($color)
    $f.Show(); Pump 240
    return $f
}
function Start-Case([string]$exe,[string]$tag,[string]$theme,[string]$mode) {
    $root = Join-Path $env:RUNNER_TEMP "modkeeper-proof-$tag"
    $cfg = New-Item -ItemType Directory -Path (Join-Path $root 'Modkeeper') -Force
    @"
[settings]
theme = "$theme"
accentColor = "default"
windowBackdrop = "$mode"
forgeEndpoint = "http://127.0.0.1:1"
"@ | Set-Content (Join-Path $cfg.FullName 'config.toml') -Encoding utf8NoBOM
    $p = Start-Process -FilePath $exe -WorkingDirectory $root -PassThru -Environment @{
        APPDATA = $root; LOCALAPPDATA = $root; USERPROFILE = $root; HOME = $root
    }
    try {
        $deadline = [DateTime]::UtcNow.AddSeconds(30)
        do {
            Pump 200; $p.Refresh()
            if ($p.HasExited) { throw "Application exited: $($p.ExitCode)" }
            $h = $p.MainWindowHandle
        } until (($h -ne 0 -and $p.Responding) -or [DateTime]::UtcNow -ge $deadline)
        if ($h -eq 0 -or -not $p.Responding) { throw 'No responding application HWND' }
        if (-not [Desktop]::SetWindowPos($h,[IntPtr]::Zero,$wx,$wy,$ww,$wh,4)) { throw 'Cannot size test window' }
        Pump 450
        return $p
    } catch {
        if (-not $p.HasExited) { $p.Kill() }
        $p.Dispose()
        throw
    }
}
function Stop-Case($p) {
    if (-not $p.HasExited) {
        [void]$p.CloseMainWindow()
        if (-not $p.WaitForExit(3500)) { $p.Kill() }
    }
    $p.Dispose()
}
Write-Host "OS=$((Get-CimInstance Win32_OperatingSystem).Caption) build=$([Environment]::OSVersion.Version) session=$((Get-Process -Id $PID).SessionId) interactive=$([Environment]::UserInteractive) screen=$bounds work=$screen"
$composition = $false; $hr = [Desktop]::DwmIsCompositionEnabled([ref]$composition)
Write-Host "DwmIsCompositionEnabled=$composition HRESULT=$hr"
if ($Phase -eq 'Probe') {
    $desktop = [Desktop]::OpenInputDesktop(0,$false,0x0101)
    if ($desktop -ne 0) { [void][Desktop]::CloseDesktop($desktop) }
    if (-not [Environment]::UserInteractive -or $desktop -eq 0) {
        Write-Host 'LIMITATION: no accessible interactive input desktop.'
        'interactive=false' >> $env:GITHUB_OUTPUT
        return
    }
    $a = $b = $null
    try {
        $a = New-Swatch 'Test window A' 'OrangeRed' ($screen.X+25) ($screen.Y+40) 160 120
        $b = New-Swatch 'Test window B' 'RoyalBlue' ($screen.X+220) ($screen.Y+40) 160 120
        $counter = [pscustomobject]@{clicks=0}
        $a.add_Click({$counter.clicks++}.GetNewClosure()); $b.add_Click({$counter.clicks++}.GetNewClosure())
        Click-Real $a.Handle 50 50
        Snap $a.Handle 'probe-test-window-a'
        Click-Real $b.Handle 50 50
        Snap $b.Handle 'probe-test-window-b'
        if ($counter.clicks -ne 2) { throw "Expected both Click handlers via OS input, got $($counter.clicks)" }
        foreach ($entry in @('a:OrangeRed','b:RoyalBlue')) {
            $letter,$expected = $entry.Split(':')
            $bmp = [Drawing.Bitmap]::new((Join-Path $Output "probe-test-window-$letter.png"))
            try {
                if ($bmp.GetPixel(50,50).ToArgb() -ne [Drawing.Color]::FromName($expected).ToArgb()) { throw 'Screen capture did not contain the test-window color' }
            } finally { $bmp.Dispose() }
        }
        Write-Host 'PASS: operating-system pointer, two actual Click handlers, foreground handoff, and known on-screen pixels.'
        'interactive=true' >> $env:GITHUB_OUTPUT
    } catch {
        Write-Host "LIMITATION: interactive proof failed: $_ at $($_.ScriptStackTrace)"
        'interactive=false' >> $env:GITHUB_OUTPUT
    } finally { if ($a) {$a.Dispose()}; if ($b) {$b.Dispose()} }
    return
}
$expected = '95eacd4e913a20d9bec324c6ab5180c63d4da27d'
$bins = @{}
Push-Location (Join-Path $env:GITHUB_WORKSPACE 'pr207')
try {
    $sha = (git rev-parse HEAD)
    if ($LASTEXITCODE -or $sha -ne $expected) { throw "Unexpected checkout $sha" }
    Write-Host "Build PR #207 $sha tree=$(git rev-parse 'HEAD^{tree}')"
    $archive = Join-Path $env:RUNNER_TEMP 'mica-product-source.zip'
    git archive --format=zip "--output=$archive" HEAD
    if ($LASTEXITCODE) { throw 'git archive failed' }
    foreach ($kind in 'product','unwashed') {
        $srcDir = Join-Path $env:RUNNER_TEMP "mica-source-$kind"
        Expand-Archive -LiteralPath $archive -DestinationPath $srcDir
        if ($kind -eq 'unwashed') {
            $file = Join-Path $srcDir 'uiapp/shell_view.go'
            $src = Get-Content -LiteralPath $file -Raw
            $needle = 'return s.Background(wash)'
            if ([regex]::Matches($src,[regex]::Escape($needle)).Count -ne 1) { throw 'Expected exactly one workspace wash expression' }
            $changed = $src.Replace($needle,'return s.Background(wash.Alpha(0))')
            [IO.File]::WriteAllText($file,$changed,[Text.UTF8Encoding]::new($false))
            Write-Host 'Diagnostic build only: workspace wash alpha 0 instead of .82/.86; root, off branch, settings, window material and chrome unchanged.'
            'uiapp/shell_view.go: return s.Background(wash) -> return s.Background(wash.Alpha(0))' | Set-Content (Join-Path $Output 'diagnostic-build.txt')
        }
        $exe = Join-Path $env:RUNNER_TEMP "mica-$kind.exe"
        Push-Location $srcDir
        try {
            go build -tags modkeeper_test_network -ldflags '-H=windowsgui' -o $exe .
            if ($LASTEXITCODE) { throw "go build failed for $kind" }
        } finally { Pop-Location }
        $bins[$kind] = $exe
    }
} finally { Pop-Location }

function Current-Wallpaper {
    $buf = [Text.StringBuilder]::new(32768)
    if (-not [Desktop]::GetWallpaper(0x73,32768,$buf,0)) { throw 'SPI_GETDESKWALLPAPER failed' }
    return $buf.ToString()
}
function Switch-Wallpaper([string]$path) {
    if (-not [Desktop]::SetWallpaper(0x14,0,$path,3)) { throw "SPI_SETDESKWALLPAPER failed: $([Runtime.InteropServices.Marshal]::GetLastWin32Error())" }
    Pump 2100
}
function New-Wallpaper([Drawing.Color]$color,[string]$name) {
    $path = Join-Path $env:RUNNER_TEMP "mica-synthetic-$name.bmp"
    $bmp = [Drawing.Bitmap]::new($bounds.Width,$bounds.Height,[Drawing.Imaging.PixelFormat]::Format24bppRgb)
    try {
        $g = [Drawing.Graphics]::FromImage($bmp)
        try { $g.Clear($color) } finally { $g.Dispose() }
        $bmp.Save($path,[Drawing.Imaging.ImageFormat]::Bmp)
    } finally { $bmp.Dispose() }
    return $path
}
function Confirm-Wallpaper([string]$id,[string]$path,[Drawing.Color]$target) {
    $confirmed = (Current-Wallpaper) -ieq $path
    $raw = 0xffffffff
    $dc = [Desktop]::GetDC([IntPtr]::Zero)
    if ($dc -ne 0) {
        try { $raw = [Desktop]::GetPixel($dc,$bounds.Right-105,[int]($screen.Height*.72)) }
        finally { [void][Desktop]::ReleaseDC([IntPtr]::Zero,$dc) }
    }
    # Only log an on-screen color if it matches the synthetic wallpaper.
    $expected = [uint32]($target.R + 256*$target.G + 65536*$target.B)
    $match = $raw -eq $expected
    Write-Host "Wallpaper $id SPI path matches=$confirmed visible synthetic swatch matches=$match"
}
function Run-DwmControl([string]$theme,[int]$requested,[string]$label) {
    $f = [System.Windows.Forms.Form]::new()
    try {
        $f.Text = 'Native DWM reference (no ModKeeper or MyGo surface)'
        $f.StartPosition = 'Manual'
        $f.Bounds = [Drawing.Rectangle]::new($wx,$wy,$ww,$wh)
        $f.BackColor = [Drawing.Color]::Black
        $h = $f.Handle
        $dark = if ($theme -eq 'dark') { 1 } else { 0 }
        $td = [Desktop]::DwmSetWindowAttribute($h,20,[ref]$dark,4)
        $m = [Desktop+Margins]::new(-1)
        $fr = [Desktop]::DwmExtendFrameIntoClientArea($h,[ref]$m)
        $hr = [Desktop]::DwmSetWindowAttribute($h,38,[ref]$requested,4)
        Write-Host "$label DwmSet material=$requested HR=$hr darkHR=$td extendHR=$fr"
        $f.Show()
        Pump 400
        Click-Real $h 135 88
        Snap $h $label
    } finally { $f.Dispose(); Pump 100 }
}

$wx = $screen.X+12; $wy = $screen.Y+14
$ww = [Math]::Min(1200,$screen.Width-104); $wh = [Math]::Min(800,$screen.Height-34)
if ($ww -lt 700 -or $wh -lt 480) { throw "Desktop too small for native journeys: $screen" }
if (-not $composition) { throw 'DWM composition unavailable' }
$desktopSettings = Get-ItemProperty 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Themes\Personalize' -Name EnableTransparency -ErrorAction SilentlyContinue
Write-Host "OS high contrast=$([System.Windows.Forms.SystemInformation]::HighContrast) EnableTransparency=$($desktopSettings.EnableTransparency)"
$failures = [Collections.Generic.List[string]]::new()
$originalWallpaper = Current-Wallpaper
$wallpaperChanged = $false
$swatches = [ordered]@{blue=[Drawing.Color]::FromArgb(24,76,222); orange=[Drawing.Color]::FromArgb(234,94,18)}
$modes = [ordered]@{off=1; mica=2; 'mica-alt'=4; acrylic=3}
try {
    foreach ($id in $swatches.Keys) {
        $wallpaper = New-Wallpaper $swatches[$id] $id
        try {
            Switch-Wallpaper $wallpaper
            $wallpaperChanged = $true
            Confirm-Wallpaper $id $wallpaper $swatches[$id]
        } catch { Write-Host "LIMITATION: could not install wallpaper $id : $_" }
        foreach ($theme in 'light','dark') { foreach ($mode in $modes.Keys) {
            $tag = "dwm-$id-$theme-$mode"
            try { Run-DwmControl $theme $modes[$mode] $tag }
            catch { $failures.Add("$tag $_"); Write-Host "Case failed: $tag $_" }
            foreach ($kind in 'product','unwashed') {
                # The diagnostic build has the identical Off branch, so only repeat material captures.
                if ($kind -eq 'unwashed' -and $mode -eq 'off') { continue }
                $tag = "$kind-$id-$theme-$mode"; $p = $null
                try {
                    $p = Start-Case $bins[$kind] $tag $theme $mode
                    $h = $p.MainWindowHandle
                    Click-Real $h 135 88
                    Snap $h $tag
                } catch { $failures.Add("$tag $_"); Write-Host "Case failed: $tag $_" }
                finally { if ($p) { Stop-Case $p } }
            }
        }}
    }
} finally {
    if ($wallpaperChanged) {
        Switch-Wallpaper $originalWallpaper
        Write-Host "Restored original wallpaper path=$((Current-Wallpaper) -ieq $originalWallpaper)"
    }
}
if ($failures.Count) { throw ($failures -join '; ') }
} finally { Stop-Transcript }

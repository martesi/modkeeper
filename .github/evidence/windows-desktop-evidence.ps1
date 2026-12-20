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
    if ([Desktop]::GetAncestor([Desktop]::WindowFromPoint($pt),2) -ne $h) { throw "Target is covered at $($pt.X),$($pt.Y)" }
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
function Find-Accent([string]$label,[string]$theme,[string]$kind) {
    $p = [Drawing.Bitmap]::new((Join-Path $Output "$label.png"))
    try {
        # The empty Registry has one solid blue action in the central pane.
        # The Create dialog has one in the right half, below the center.
        $y0 = if ($kind -eq 'create') { [int]($p.Height*.58) } else { [int]($p.Height*.44) }
        $x0 = if ($kind -eq 'create') { [int]($p.Width*.53) } else { [int]($p.Width*.37) }
        $endX = [int]($p.Width*.86); $endY = [int]($p.Height*.86)
        $counts = @{}; $points = @{}
        for ($y=$y0; $y -lt $endY; $y+=2) {
            for ($x=$x0; $x -lt $endX; $x+=2) {
                $c = $p.GetPixel($x,$y)
                $match = if ($theme -eq 'dark') { $c.B -gt 232 -and $c.G -gt 165 -and $c.G -lt 220 -and $c.R -lt 113 }
                    else { $c.B -gt 164 -and $c.G -gt 79 -and $c.G -lt 125 -and $c.R -lt 30 }
                if ($match) {
                    $key = $c.ToArgb()
                    $counts[$key] = 1+[int]$counts[$key]
                    if (-not $points.ContainsKey($key)) { $points[$key] = [Collections.Generic.List[Drawing.Point]]::new() }
                    $points[$key].Add([Drawing.Point]::new($x,$y))
                }
            }
        }
        $best = $counts.GetEnumerator() | Sort-Object Value -Descending | Select-Object -First 1
        if (-not $best -or $best.Value -lt 110) { throw "No solid $theme accent button found: $label" }
        $group = $points[$best.Key]
        $xmin = ($group | Measure-Object X -Minimum).Minimum; $xmax = ($group | Measure-Object X -Maximum).Maximum
        $ymin = ($group | Measure-Object Y -Minimum).Minimum; $ymax = ($group | Measure-Object Y -Maximum).Maximum
        if (($xmax-$xmin) -lt 55 -or ($ymax-$ymin) -lt 17 -or ($ymax-$ymin) -gt 48) { throw "Ambiguous accent shape in $label" }
        [Drawing.Point]::new([int](($xmin+$xmax)/2),[int](($ymin+$ymax)/2))
    } finally { $p.Dispose() }
}
function Colors([string]$tag,[Drawing.Point]$at) {
    $result = foreach ($suffix in 'rest','hover','leave','pressed','released') {
        $bmp = [Drawing.Bitmap]::new((Join-Path $Output "$tag-$suffix.png"))
        try {
            $c = $bmp.GetPixel($at.X-34,$at.Y+8)
            '#{0:x2}{1:x2}{2:x2}' -f $c.R,$c.G,$c.B
        } finally { $bmp.Dispose() }
    }
    "$tag," + ($result -join ',') | Add-Content (Join-Path $Output 'button-samples.csv')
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
$expected = [ordered]@{
    baseline = '457b8ad1c2246518dffed1ffd9f9173b48f6aa69'
    pr207 = '95eacd4e913a20d9bec324c6ab5180c63d4da27d'
    pr209 = 'cd435cac51d3d9a5c1cc5bafa773df0d7046f689'
}
$bins = @{}
foreach ($ref in $expected.Keys) {
    Push-Location (Join-Path $env:GITHUB_WORKSPACE $ref)
    try {
        $sha = (git rev-parse HEAD)
        if ($LASTEXITCODE -or $sha -ne $expected[$ref]) { throw "Unexpected checkout $ref $sha" }
        Write-Host "Build $ref $sha tree=$(git rev-parse 'HEAD^{tree}')"
        # Build directly from archived Git objects; checkout filters (including LFS)
        # and Windows worktree newline normalization must not change build inputs.
        $archive = Join-Path $env:RUNNER_TEMP "modkeeper-source-$ref.zip"
        $srcDir = Join-Path $env:RUNNER_TEMP "modkeeper-source-$ref"
        git archive --format=zip "--output=$archive" HEAD
        if ($LASTEXITCODE) { throw "git archive failed for $ref" }
        Expand-Archive -LiteralPath $archive -DestinationPath $srcDir
        $exe = Join-Path $env:RUNNER_TEMP "modkeeper-$ref.exe"
        Push-Location $srcDir
        try {
            go build -tags modkeeper_test_network -ldflags '-H=windowsgui' -o $exe .
            if ($LASTEXITCODE) { throw "go build failed for $ref" }
        } finally { Pop-Location }
        $bins[$ref] = $exe
    } finally { Pop-Location }
}
$wx = $screen.X+12; $wy = $screen.Y+14
$ww = [Math]::Min(1200,$screen.Width-104); $wh = [Math]::Min(800,$screen.Height-34)
if ($ww -lt 700 -or $wh -lt 480) { throw "Desktop too small for native journeys: $screen" }
$failures = [Collections.Generic.List[string]]::new()
if ($composition) {
    $back = $sentinel = $null
    try {
        $back = New-Swatch 'Synthetic backdrop source' 'OrangeRed' $wx $wy $ww $wh
        $sentinel = New-Swatch 'Synthetic focus target' 'RoyalBlue' ($wx+$ww+12) ($wy+100) 60 90
        foreach ($ref in 'baseline','pr207') { foreach ($mode in 'off','mica-alt','acrylic') {
            $tag = "$ref-backdrop-$mode"
            $p = $null
            try {
                $p = Start-Case $bins[$ref] $tag 'dark' $mode; $h = $p.MainWindowHandle
                Click-Real $h 135 88
                Snap $h "$tag-focused"
                Click-Real $sentinel.Handle 25 35
                Snap $h "$tag-unfocused"
                Click-Real $h 135 88
                Snap $h "$tag-refocused"
            } catch { $failures.Add("$tag $_"); Write-Host "Case failed: $tag $_" }
            finally { if ($p) { Stop-Case $p } }
        }}
    } finally { if ($sentinel) {$sentinel.Dispose()}; if ($back) {$back.Dispose()} }
} else { Write-Host 'LIMITATION: Desktop capture works, but DWM composition reports disabled.' }

'case,rest,hover,leave,pressed,released' | Set-Content (Join-Path $Output 'button-samples.csv')
foreach ($ref in 'baseline','pr209') { foreach ($theme in 'light','dark') {
    $tag = "$ref-create-$theme"; $p = $null
    try {
        $p = Start-Case $bins[$ref] $tag $theme 'off'; $h = $p.MainWindowHandle
        Click-Real $h 24 144
        Move-Real $h 68 205
        Snap $h "$tag-registry"
        $action = Find-Accent "$tag-registry" $theme 'registry'
        Click-Real $h $action.X $action.Y
        Move-Real $h 68 205
        Snap $h "$tag-rest"
        $button = Find-Accent "$tag-rest" $theme 'create'
        Write-Host "Create Library target ${tag}: $button"
        Move-Real $h $button.X $button.Y
        Snap $h "$tag-hover"
        Move-Real $h 68 205
        Snap $h "$tag-leave"
        Move-Real $h $button.X $button.Y
        try {
            [Desktop]::mouse_event(2,0,0,0,[UIntPtr]::Zero)
            Snap $h "$tag-pressed"
            Move-Real $h 68 205
        } finally { [Desktop]::mouse_event(4,0,0,0,[UIntPtr]::Zero) }
        Snap $h "$tag-released"
        Colors $tag $button
    } catch { $failures.Add("$tag $_"); Write-Host "Case failed: $tag $_" }
    finally { if ($p) { Stop-Case $p } }
}}
Get-Content (Join-Path $Output 'button-samples.csv') | Write-Host
if ($failures.Count) { throw ($failures -join '; ') }
} finally { Stop-Transcript }

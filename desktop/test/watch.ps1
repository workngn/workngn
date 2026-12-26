# Says five times a second how many windows of one program are open on Windows. Usage: watch.ps1 <path of the program>
param([string]$program)
Add-Type @"
using System; using System.Collections.Generic; using System.Runtime.InteropServices;
public static class Look {
  delegate bool Each(IntPtr window, IntPtr nothing);
  [DllImport("user32.dll")] static extern bool EnumWindows(Each each, IntPtr nothing);
  [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr window);
  [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr window, out uint program);
  public static int Count(HashSet<uint> programs) {
    int count = 0;
    EnumWindows((window, nothing) => { uint id; GetWindowThreadProcessId(window, out id); if (IsWindowVisible(window) && programs.Contains(id)) count++; return true; }, IntPtr.Zero);
    return count;
  }
}
"@
while ($true) {
  $own = New-Object 'System.Collections.Generic.HashSet[uint32]'
  Get-Process workngn -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $program } | ForEach-Object { [void]$own.Add($_.Id) }
  [Console]::Out.WriteLine([Look]::Count($own))
  Start-Sleep -Milliseconds 200
}

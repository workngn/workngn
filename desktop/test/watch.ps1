# Says five times a second how many windows of one program are open on Windows, and how large each one is and its class. Usage: watch.ps1 <path of the program>
param([string]$program)
Add-Type @"
using System; using System.Collections.Generic; using System.Runtime.InteropServices;
public static class Look {
  delegate bool Each(IntPtr window, IntPtr nothing);
  [DllImport("user32.dll")] static extern bool EnumWindows(Each each, IntPtr nothing);
  [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr window);
  [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr window, out uint program);
  [StructLayout(LayoutKind.Sequential)] struct Place { public int left, top, right, bottom; }
  [DllImport("user32.dll")] static extern bool GetWindowRect(IntPtr window, out Place place);
  [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int GetClassName(IntPtr window, System.Text.StringBuilder name, int longest);
  public static string Count(HashSet<uint> programs) {
    var sizes = new List<string>();
    EnumWindows((window, nothing) => { uint id; GetWindowThreadProcessId(window, out id); if (IsWindowVisible(window) && programs.Contains(id)) {
        var name = new System.Text.StringBuilder(256); GetClassName(window, name, 256);
        // A helper of the library for windows, for its own messages. It counts as visible, but shows nothing.
        if (name.ToString() == "Tao Thread Event Target") return true;
        Place p; GetWindowRect(window, out p); sizes.Add((p.right - p.left) + "x" + (p.bottom - p.top) + "=" + name.Replace(' ', '_'));
      } return true; }, IntPtr.Zero);
    return sizes.Count + ":" + String.Join(",", sizes);
  }
}
"@
while ($true) {
  $own = New-Object 'System.Collections.Generic.HashSet[uint32]'
  Get-Process workngn -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $program } | ForEach-Object { [void]$own.Add($_.Id) }
  [Console]::Out.WriteLine([Look]::Count($own))
  Start-Sleep -Milliseconds 200
}

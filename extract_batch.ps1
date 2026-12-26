# Runs hexextract over every downloaded Elektor PDF, one process per
# file with a hard kill on timeout (some malformed PDFs drive the PDF
# parser into an allocation loop). Resumable: files whose outputs
# already exist are skipped. A run writes to a folder of its own, and
# only the files of a successful one end up in $OutDir.
param(
    [string]$PdfDir = "elektor_pdfs",
    [string]$OutDir = "puzzles\elektor",
    [string]$Log = "$OutDir\extract.log",
    [int]$TimeoutSec = 90
)
$pp = "C:\Users\jaui\AppData\Local\Microsoft\WinGet\Packages\oschwartz10612.Poppler_Microsoft.Winget.Source_8wekyb3d8bbwe\poppler-25.07.0\Library\bin\pdftoppm.exe"
$tess = "C:\Program Files\Tesseract-OCR\tesseract.exe"

foreach ($tool in ".\hexextract.exe", $pp, $tess) {
    if (-not (Test-Path $tool)) {
        Write-Host "$tool not found (hexextract.exe: go build -o hexextract.exe ./cmd/hexextract)"
        exit 1
    }
}
New-Item -ItemType Directory -Force $OutDir, (Split-Path ([IO.Path]::GetFullPath([IO.Path]::Combine($PWD.Path, $Log)))) | Out-Null

# 2010-7_8 and 2010-07_08 are the same issue
function Get-IssueKey([string]$name) {
    if ($name -notmatch '(20\d\d)[-_ ]?([0-9][0-9,_]*)') { return $name -replace '\.pdf$', '' }
    $year = $Matches[1]
    $months = $Matches[2] -split '[,_]' | Where-Object { $_ } | ForEach-Object { $_.PadLeft(2, '0') }
    return "$year-$($months -join '_')"
}

# The process and everything it has started: the memory is used by
# pdftoppm and tesseract, and they would survive hexextract. Windows
# reuses process ids, so a child has to be younger than its parent.
function Get-ProcessTree($root) {
    $all = Get-CimInstance Win32_Process
    $tree = @($all | Where-Object { $_.ProcessId -eq $root.Id })
    for ($i = 0; $i -lt $tree.Count; $i++) {
        $parent = $tree[$i]
        $tree += @($all | Where-Object {
            $_.ParentProcessId -eq $parent.ProcessId -and $_.ProcessId -ne $parent.ProcessId -and
            $_.CreationDate -ge $parent.CreationDate
        })
    }
    return $tree
}

$stage = Join-Path ([IO.Path]::GetTempPath()) "hexextract_batch_$PID"
$oldLimit = $env:GOMEMLIMIT
try {
    $env:GOMEMLIMIT = "1GiB"
    foreach ($f in (Get-ChildItem "$PdfDir\*.pdf" | Sort-Object Name)) {
        $key = Get-IssueKey $f.Name
        $known = @(Get-ChildItem "$OutDir\*_mask.txt", "$OutDir\*_prevsolution.txt", "$OutDir\*_ocr.txt" |
            Where-Object { (Get-IssueKey ($_.Name -replace '_(mask|prevsolution|ocr)\.txt$', '')) -eq $key })
        if ($known | Where-Object Name -NotLike '*_ocr.txt') {
            continue
        }
        Remove-Item $stage -Recurse -Force -ErrorAction SilentlyContinue
        New-Item -ItemType Directory $stage | Out-Null
        # hexextract decides whether a file left over is still of use
        $known | Copy-Item -Destination $stage
        $out = "$stage\output.log"
        $t = [datetime]::Now
        $p = Start-Process -FilePath ".\hexextract.exe" `
            -ArgumentList @("-out", "`"$stage`"", "-pdftoppm", "`"$pp`"", "-tesseract", "`"$tess`"", "`"$($f.FullName)`"") `
            -NoNewWindow -PassThru -RedirectStandardOutput $out
        if (-not $p) { continue } # Start-Process has said why
        $null = $p.Handle # without it there is no ExitCode later
        $deadline = $t.AddSeconds($TimeoutSec)
        while (-not $p.WaitForExit(500) -and [datetime]::Now -lt $deadline) {
            # emergency brake well before the box starts swapping
            if ((Get-ProcessTree $p | Measure-Object WorkingSetSize -Sum).Sum -gt 3GB) { break }
        }
        if (-not $p.HasExited) {
            $tree = @(Get-ProcessTree $p)
            Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue
            $p.WaitForExit()
            foreach ($child in $tree) {
                $c = Get-Process -Id $child.ProcessId -ErrorAction SilentlyContinue
                if ($c -and $c.ProcessName -eq ($child.Name -replace '\.exe$', '')) {
                    $c | Stop-Process -Force -ErrorAction SilentlyContinue
                }
            }
            "HANG $($f.Name) [killed]" | Add-Content $Log
            continue
        }
        $secs = [int]([datetime]::Now - $t).TotalSeconds
        $lines = @(Get-Content $out | Where-Object { $_ -match '^(ok|FAIL)' })
        if (-not $lines) { $lines = @("FAIL $($f.Name): exit code $($p.ExitCode)") }
        # crops.ps1 needs the name: some issues have two PDFs
        $lines | ForEach-Object { "$_ [${secs}s] $($f.Name)" } | Add-Content $Log
        if ($p.ExitCode -eq 0 -and $lines[0] -match '^ok') {
            $known | Where-Object { -not (Test-Path "$stage\$($_.Name)") } | Remove-Item
            Get-ChildItem "$stage\*.txt" | Move-Item -Destination $OutDir -Force
        }
    }
} finally {
    $env:GOMEMLIMIT = $oldLimit
    Remove-Item $stage -Recurse -Force -ErrorAction SilentlyContinue
}
"BATCH-DONE" | Add-Content $Log

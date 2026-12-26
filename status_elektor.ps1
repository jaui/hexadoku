# Reports, per Elektor issue, what was extracted and whether the
# reconstructed puzzle passes validation. Used to pick the cases that
# still need visual transcription.
param([string]$Dir = "puzzles\elektor")

# 2010-7_8 und 2010-07_08 sind dasselbe Heft
function Get-IssueKey([string]$name) {
    $year, $months = $name -split '-', 2
    return "$year-$((($months -split '_') | ForEach-Object { $_.PadLeft(2, '0') }) -join '_')"
}

$pages = @{}
foreach ($l in Get-Content "$Dir\extract.log" -ErrorAction SilentlyContinue) {
    if ($l -match '^ok\s+(\S+):\s+p\.(\d+)') { $pages[(Get-IssueKey $Matches[1])] = [int]$Matches[2] }
}
$dropped = @{}
foreach ($l in Get-Content "$Dir\chain.log" -ErrorAction SilentlyContinue) {
    if ($l -match '^drop (\S+) solution: (\d+) damaged') { $dropped[(Get-IssueKey $Matches[1])] = [int]$Matches[2] }
}
$verdict = @{}
foreach ($l in Get-Content "$Dir\validate.log" -ErrorAction SilentlyContinue) {
    if ($l -match '^(PASS|WARN|FAIL|SPEC) (\S+)') { $verdict[(Get-IssueKey $Matches[2])] = $Matches[1] }
}

$files = Get-ChildItem "$Dir\20??-*.txt" -ErrorAction SilentlyContinue |
    Where-Object { $_.BaseName -match '^\d{4}-[\d_]*\d(_(mask|prevsolution|ocr))?$' }
$keys = $files | ForEach-Object { $_.BaseName -replace '_(mask|prevsolution|ocr)$', '' } | Sort-Object -Unique

$rows = @(foreach ($k in $keys) {
    $issue = Get-IssueKey $k
    [pscustomobject]@{
        Issue    = $k
        Page     = $(if ($pages.ContainsKey($issue)) { $pages[$issue] } else { '' })
        Mask     = $(if (Test-Path "$Dir\${k}_mask.txt") { 'x' } else { '' })
        Solution = $(if ($dropped.ContainsKey($issue)) { "drop($($dropped[$issue]))" } elseif (Test-Path "$Dir\${k}_prevsolution.txt") { 'x' } else { '' })
        Ocr      = $(if (Test-Path "$Dir\${k}_ocr.txt") { 'x' } else { '' })
        Puzzle   = $(if ($verdict.ContainsKey($issue)) { $verdict[$issue] } elseif (Test-Path "$Dir\$k.txt") { '?' } else { '-' })
    }
})
$rows | Format-Table -AutoSize
Write-Host ""
Write-Host ("Hefte: {0} | Masken: {1} | Lösungen ok: {2} | Lösungen verworfen: {3}" -f `
    $rows.Count, @($rows | Where-Object Mask).Count, @($rows | Where-Object { $_.Solution -eq 'x' }).Count, $dropped.Count)
$count = @{}
foreach ($v in 'PASS', 'WARN', 'FAIL', 'SPEC', '?', '-') { $count[$v] = @($rows | Where-Object { $_.Puzzle -eq $v }).Count }
Write-Host ("Rätsel: PASS {0} | WARN {1} | FAIL {2} | Sonderformat {3} | ungeprüft {4} | kein Rätsel {5}" -f `
    $count['PASS'], $count['WARN'], $count['FAIL'], $count['SPEC'], $count['?'], $count['-'])

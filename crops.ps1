# Exports the grid crops of one or more Elektor issues for visual
# transcription. The page number is taken from extract.log.
#   .\crops.ps1 2008-09 2009-01
[CmdletBinding(PositionalBinding = $false)]
param([Parameter(ValueFromRemainingArguments = $true)][string[]]$Issues,
      [ValidateRange(1, 16)][int]$Bands = 4,
      [string]$Out = "crops")

$pp = "C:\Users\jaui\AppData\Local\Microsoft\WinGet\Packages\oschwartz10612.Poppler_Microsoft.Winget.Source_8wekyb3d8bbwe\poppler-25.07.0\Library\bin\pdftoppm.exe"

# 2010-7_8 und 2010-07_08 sind dasselbe Heft
function Get-IssueKey([string]$name) {
    if ($name -notmatch '(20\d\d)[-_ ]?([0-9][0-9,_]*)') { return '' }
    $year = $Matches[1]
    $months = $Matches[2] -split '[,_]' | Where-Object { $_ } | ForEach-Object { $_.PadLeft(2, '0') }
    return "$year-$($months -join '_')"
}

$pages = @{}
$source = @{}
foreach ($l in Get-Content "puzzles\elektor\extract.log") {
    if ($l -match '^ok\s+(\S+):\s+p\.(\d+)') {
        $key = Get-IssueKey $Matches[1]
        $pages[$key] = [int]$Matches[2]
        $source[$key] = if ($l -match '\[\d+s\] (.+\.pdf)$') { $Matches[1] } else { '' }
    }
}

foreach ($issue in $Issues) {
    $key = Get-IssueKey $issue
    # Von manchen Heften gibt es zwei PDFs. Die Seitenzahl gilt für das, das
    # im Log steht; ohne Eintrag kommt das erste, in dem ein Gitter ist.
    $pdfs = @(Get-ChildItem "elektor_pdfs\*.pdf" | Where-Object { $key -and (Get-IssueKey $_.Name) -eq $key } |
        Sort-Object { $_.Name -ne $source[$key] }, Name)
    if (-not $pdfs) { Write-Host "kein PDF für $issue"; continue }
    if ($source[$key] -eq $pdfs[0].Name) { $pdfs = @($pdfs[0]) }
    $page = if ($pages.ContainsKey($key)) { $pages[$key] } else { -1 }
    Remove-Item "$Out\${key}_puzzle*.png", "$Out\${key}_solution*.png" -ErrorAction SilentlyContinue
    foreach ($pdf in $pdfs) {
        & .\hexextract.exe -crops $page -bands $Bands -out $Out -pdftoppm $pp $pdf.FullName |
            Where-Object { $_ -match 'lattice|auto-detected|no hexadoku' } |
            ForEach-Object { "$issue (p.$page, $($pdf.Name)): $_" }
        if ($LASTEXITCODE -eq 0) { break }
        Write-Host "$issue (p.$page): kein Ausschnitt aus $($pdf.Name)"
    }
}

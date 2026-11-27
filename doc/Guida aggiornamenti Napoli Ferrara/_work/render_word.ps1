param([string]$DocumentPath,[string]$PdfPath)
$ErrorActionPreference='Stop'
$wordApplication=$null
$wordDocument=$null
try {
    $wordApplication=New-Object -ComObject Word.Application
    $wordApplication.Visible=$false
    $wordApplication.DisplayAlerts=0
    $wordApplication.AutomationSecurity=3
    $wordDocument=$wordApplication.Documents.Open($DocumentPath,$false,$true,$false)
    $wordDocument.Repaginate()
    $wordDocument.ExportAsFixedFormat($PdfPath,17)
    Write-Output ('Rendered: '+$PdfPath)
} finally {
    if($null -ne $wordDocument) { $wordDocument.Close(0); [void][Runtime.InteropServices.Marshal]::ReleaseComObject($wordDocument) }
    if($null -ne $wordApplication) { $wordApplication.Quit(); [void][Runtime.InteropServices.Marshal]::ReleaseComObject($wordApplication) }
    [GC]::Collect()
    [GC]::WaitForPendingFinalizers()
}

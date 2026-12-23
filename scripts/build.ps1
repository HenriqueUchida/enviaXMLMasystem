# ==============================================================================
# Script de Build e Versionamento do CPEnviaXML
# ==============================================================================
# Uso:
#   .\scripts\build.ps1 -Version "1.0.0"
#   .\scripts\build.ps1 -Version "1.0.0" -Console
# ==============================================================================

[CmdletBinding()]
param (
    [Parameter(Mandatory = $false)]
    [string]$Version = "1.0.0",

    [Parameter(Mandatory = $false)]
    [string]$OutDir = "dist",

    [Parameter(Mandatory = $false)]
    [switch]$Console = $false
)

$ErrorActionPreference = "Stop"

Write-Host "==================================================" -ForegroundColor Cyan
Write-Host "  Compilando CPEnviaXML v$Version (windows/amd64)" -ForegroundColor Cyan
Write-Host "==================================================" -ForegroundColor Cyan

if (-not (Test-Path $OutDir)) {
    New-Item -ItemType Directory -Path $OutDir | Out-Null
}

$env:CGO_ENABLED = "0"
$env:GOOS = "windows"
$env:GOARCH = "amd64"

$guiFlag = if ($Console) { "" } else { "-H windowsgui" }
$ldflags = "$guiFlag -s -w -X 'acw-agentes/internal/mailer/ui.VersaoPadrao=$Version'".Trim()

$exeName = "CPEnviaXML-$Version.exe"
$caminhoSaida = Join-Path $OutDir $exeName

Write-Host "Configurações de compilação:" -ForegroundColor Gray
Write-Host "  CGO_ENABLED : $env:CGO_ENABLED"
Write-Host "  GOOS        : $env:GOOS"
Write-Host "  GOARCH      : $env:GOARCH"
Write-Host "  Modo        : $(if ($Console) { 'Console' } else { 'Bandeja / GUI (-H windowsgui)' })"

$tempoInicio = Get-Date
go build -ldflags $ldflags -o $caminhoSaida ./cmd/CPEnviaXML
if ($LASTEXITCODE -ne 0) {
    Write-Host "`n[ERRO] Falha na compilação!" -ForegroundColor Red
    exit 1
}

Copy-Item -Path $caminhoSaida -Destination "CPEnviaXML.exe" -Force
$duracao = ((Get-Date) - $tempoInicio).TotalSeconds
$tamanhoBytes = (Get-Item $caminhoSaida).Length
$tamanhoMB = [math]::Round($tamanhoBytes / 1MB, 2)

Write-Host "`n[SUCESSO] Binário gerado com sucesso!" -ForegroundColor Green
Write-Host "  Arquivo : $caminhoSaida"
Write-Host "  Raiz    : .\CPEnviaXML.exe"
Write-Host "  Tamanho : $tamanhoMB MB ($tamanhoBytes bytes)"
Write-Host "  Tempo   : $([math]::Round($duracao, 2)) segundos"
Write-Host "==================================================" -ForegroundColor Cyan

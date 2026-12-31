; Instalador para el usuario actual; no pide permisos de administrador.
; makensis -DVERSION=x.y.z -DSOURCE=carpeta -DOUTPUT=archivo installer.nsi
Unicode true
ManifestDPIAware true
SetDateSave off
SetCompressor /SOLID lzma
!include "MUI2.nsh"

!define UNINSTALL "Software\Microsoft\Windows\CurrentVersion\Uninstall\SecureVault"
!define WEBVIEW "Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"

Name "SecureVault"
OutFile "${OUTPUT}"
InstallDir "$LOCALAPPDATA\Programs\SecureVault"
InstallDirRegKey HKCU "${UNINSTALL}" "InstallLocation"
RequestExecutionLevel user

!define MUI_ICON "..\icons\icon.ico"
!define MUI_UNICON "..\icons\icon.ico"
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_RUN "$INSTDIR\SecureVault.exe"
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "Spanish"

Section
  SetOutPath "$INSTDIR"
  File "${SOURCE}\SecureVault.exe"
  File "${SOURCE}\LICENCIAS-DE-TERCEROS.txt"
  WriteUninstaller "$INSTDIR\Desinstalar.exe"
  CreateShortcut "$SMPROGRAMS\SecureVault.lnk" "$INSTDIR\SecureVault.exe"
  WriteRegStr HKCU "${UNINSTALL}" "DisplayName" "SecureVault"
  WriteRegStr HKCU "${UNINSTALL}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINSTALL}" "DisplayIcon" "$INSTDIR\SecureVault.exe"
  WriteRegStr HKCU "${UNINSTALL}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL}" "UninstallString" '"$INSTDIR\Desinstalar.exe"'
  WriteRegStr HKCU "${UNINSTALL}" "QuietUninstallString" '"$INSTDIR\Desinstalar.exe" /S'
  WriteRegDWORD HKCU "${UNINSTALL}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL}" "NoRepair" 1

  ; La interfaz necesita WebView2, que ya incluye Windows 11.
  ReadRegStr $0 HKLM "SOFTWARE\WOW6432Node\${WEBVIEW}" "pv"
  StrCmp $0 "" 0 webview_ok
  ReadRegStr $0 HKCU "Software\${WEBVIEW}" "pv"
  StrCmp $0 "" 0 webview_ok
  MessageBox MB_OK|MB_ICONEXCLAMATION "Falta Microsoft Edge WebView2. Instálalo desde https://developer.microsoft.com/microsoft-edge/webview2/ antes de abrir SecureVault." /SD IDOK
  webview_ok:
SectionEnd

; No elimina Vaults, identidades ni la lista de recientes.
Section "Uninstall"
  Delete "$INSTDIR\SecureVault.exe"
  Delete "$INSTDIR\LICENCIAS-DE-TERCEROS.txt"
  Delete "$INSTDIR\Desinstalar.exe"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\SecureVault.lnk"
  DeleteRegKey HKCU "${UNINSTALL}"
SectionEnd

Unicode true
ManifestDPIAware true
RequestExecutionLevel user
SetCompressor /SOLID lzma

!include "MUI2.nsh"
!include "x64.nsh"
!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\Lanvia"

Name "Lanvia"
OutFile "${OUTPUT}"
InstallDir "$LOCALAPPDATA\Programs\Lanvia"
VIProductVersion "${VERSION}.0"
VIAddVersionKey /LANG=1033 "FileDescription" "Lanvia Setup"
VIAddVersionKey /LANG=1033 "ProductName" "Lanvia"
VIAddVersionKey /LANG=1033 "FileVersion" "${VERSION}"
VIAddVersionKey /LANG=1033 "LegalCopyright" "Lanvia contributors"

!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"
!insertmacro MUI_LANGUAGE "SimpChinese"

LangString WrongArchitecture ${LANG_ENGLISH} "This installer requires Windows ${ARCH_LABEL}."
LangString WrongArchitecture ${LANG_SIMPCHINESE} "此安装包需要 Windows ${ARCH_LABEL}。"

Function .onInit
  ${IfNot} ${IsNativeMachineArchitecture} ${ARCH_MACHINE}
    MessageBox MB_OK|MB_ICONSTOP "$(WrongArchitecture)" /SD IDOK
    Abort
  ${EndIf}
FunctionEnd

Section "Lanvia"
  SetOutPath "$INSTDIR"
  File "${PAYLOAD}/Lanvia.exe"
  File "${PAYLOAD}/wintun.dll"
  File "${PAYLOAD}/Wintun-LICENSE.txt"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortcut "$SMPROGRAMS\Lanvia.lnk" "$INSTDIR\Lanvia.exe"

  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "Lanvia"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\Lanvia.exe"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "Publisher" "Lanvia"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoRepair" 1
SectionEnd

Section "Uninstall"
  Delete "$SMPROGRAMS\Lanvia.lnk"
  Delete "$INSTDIR\Lanvia.exe"
  Delete "$INSTDIR\wintun.dll"
  Delete "$INSTDIR\Wintun-LICENSE.txt"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
  DeleteRegKey HKCU "${UNINSTALL_KEY}"
SectionEnd

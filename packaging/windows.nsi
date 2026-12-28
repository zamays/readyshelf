; The Windows setup program. Installs for the current user only, so it needs no
; administrator password. Built by build.sh.
Unicode true
!include MUI2.nsh
Name "ReadyShelf"
OutFile "${OUT}"
RequestExecutionLevel user
InstallDir "$LOCALAPPDATA\Programs\ReadyShelf"
SetCompressor /SOLID lzma
!define UNINSTALL "Software\Microsoft\Windows\CurrentVersion\Uninstall\ReadyShelf"
!define MUI_ICON "${APP}\readyshelf.ico"
!define MUI_UNICON "${APP}\readyshelf.ico"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_RUN "$INSTDIR\readyshelf.exe"
!define MUI_FINISHPAGE_TEXT "ReadyShelf opens in your web browser. A black window stays open while it runs.$\r$\n$\r$\nYour downloads are kept in the ReadyShelf folder in your user folder."
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

Section
  SetOutPath "$INSTDIR"
  File "${APP}\*.*"
  WriteUninstaller "$INSTDIR\uninstall.exe"
  CreateShortcut "$SMPROGRAMS\ReadyShelf.lnk" "$INSTDIR\readyshelf.exe" "" "$INSTDIR\readyshelf.ico"
  CreateShortcut "$DESKTOP\ReadyShelf.lnk" "$INSTDIR\readyshelf.exe" "" "$INSTDIR\readyshelf.ico"
  WriteRegStr HKCU "${UNINSTALL}" "DisplayName" "ReadyShelf"
  WriteRegStr HKCU "${UNINSTALL}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINSTALL}" "DisplayIcon" "$INSTDIR\readyshelf.ico"
  WriteRegStr HKCU "${UNINSTALL}" "UninstallString" '"$INSTDIR\uninstall.exe"'
SectionEnd

; Removes the program only. The downloaded library is never touched.
Section "Uninstall"
  Delete "$SMPROGRAMS\ReadyShelf.lnk"
  Delete "$DESKTOP\ReadyShelf.lnk"
  Delete "$INSTDIR\*.exe"
  Delete "$INSTDIR\*.dll"
  Delete "$INSTDIR\*.txt"
  Delete "$INSTDIR\readyshelf.ico"
  Delete "$INSTDIR\LICENSE"
  RMDir "$INSTDIR"
  DeleteRegKey HKCU "${UNINSTALL}"
SectionEnd

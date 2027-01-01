; The Windows setup program. Installs for the current user only, so it needs no
; administrator password. Built by build.sh.
Unicode true
!include MUI2.nsh
!include FileFunc.nsh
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
!define MUI_FINISHPAGE_TEXT "ReadyShelf opens in your web browser. An icon beside the clock, perhaps behind the ^ arrow, shows that it is running.$\r$\n$\r$\nYour downloads are kept in the ReadyShelf folder in your user folder."
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

Section
  SetOutPath "$INSTDIR"
  File "${APP}\*.*"
  WriteUninstaller "$INSTDIR\uninstall.exe"
  ; ReadyShelf's "Update now" runs this with /UPDATE. Shortcuts that were
  ; deleted or moved then stay that way.
  ${GetParameters} $0
  ClearErrors
  ${GetOptions} $0 "/UPDATE" $1
  ${If} ${Errors}
    CreateShortcut "$SMPROGRAMS\ReadyShelf.lnk" "$INSTDIR\readyshelf.exe" "" "$INSTDIR\readyshelf.ico"
    CreateShortcut "$DESKTOP\ReadyShelf.lnk" "$INSTDIR\readyshelf.exe" "" "$INSTDIR\readyshelf.ico"
  ${EndIf}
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
  ; Kept by "Update now": the version before, and a download.
  RMDir /r "$INSTDIR\previous"
  RMDir /r "$INSTDIR\previous-old"
  RMDir /r "$INSTDIR\update"
  RMDir /r "$INSTDIR\update-swap"
  RMDir "$INSTDIR"
  DeleteRegKey HKCU "${UNINSTALL}"
SectionEnd

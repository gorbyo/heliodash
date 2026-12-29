; SPDX-License-Identifier: AGPL-3.0-only
; Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.
;
; The Windows installer; scripts/windows-installer.sh builds it. Installs for
; the current user without an administrator:
;
;   program          %LOCALAPPDATA%\Programs\HelioDash
;   settings, history  %LOCALAPPDATA%\HelioDash, which only the uninstaller
;                    removes, and only when the user agrees
;
; NSIS (https://nsis.sourceforge.io) puts its own code, under the zlib/libpng
; license, into the installer. Do not change the compressor to lzma: that
; module is under the Common Public License.

Unicode true
SetCompressor /SOLID zlib
ManifestDPIAware true
RequestExecutionLevel user

!include MUI2.nsh
!include x64.nsh
!include WinVer.nsh
!include FileFunc.nsh

!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\HelioDash"
!define STARTER "$INSTDIR\heliodash-start.exe"
; The exit code of "heliodash-start install" when HelioDash ran before.
!define WAS_RUNNING 10

Name "HelioDash"
OutFile "${OUTPUT}"
InstallDir "$LOCALAPPDATA\Programs\HelioDash"
BrandingText "HelioDash ${VERSION}"

VIProductVersion "${NUMBER}"
VIAddVersionKey ProductName "HelioDash"
VIAddVersionKey CompanyName "Oleh Horbachov (gorbyo)"
VIAddVersionKey ProductVersion "${VERSION}"
VIAddVersionKey FileVersion "${VERSION}"
VIAddVersionKey FileDescription "HelioDash Setup"
VIAddVersionKey LegalCopyright "Copyright 2026 Oleh Horbachov (gorbyo), AGPL-3.0-only"

!define MUI_ICON "heliodash.ico"
!define MUI_UNICON "heliodash.ico"
!define MUI_WELCOMEFINISHPAGE_BITMAP "welcome.bmp"
!define MUI_ABORTWARNING
!define MUI_COMPONENTSPAGE_NODESC
!define MUI_WELCOMEPAGE_TEXT "$(WelcomeText)"
!define MUI_FINISHPAGE_TEXT "$(FinishText)"
!define MUI_FINISHPAGE_RUN "${STARTER}"
!define MUI_FINISHPAGE_RUN_TEXT "$(FinishRun)"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

; The first language is for a Windows in neither.
!insertmacro MUI_LANGUAGE "English"
!insertmacro MUI_LANGUAGE "Ukrainian"

LangString WelcomeText ${LANG_ENGLISH} "HelioDash ${VERSION} will be installed for you, without an administrator.$\r$\n$\r$\nAn update keeps the settings and the history. If HelioDash is running, it will be stopped for the update."
LangString WelcomeText ${LANG_UKRAINIAN} "HelioDash ${VERSION} буде встановлено для вашого користувача, без прав адміністратора.$\r$\n$\r$\nПід час оновлення налаштування й історія зберігаються. Якщо HelioDash працює, на час оновлення його буде зупинено."
LangString FinishText ${LANG_ENGLISH} "HelioDash is installed. It runs without a window; its panel opens in the browser.$\r$\n$\r$\nTo open, restart or stop it, use HelioDash in the Start menu."
LangString FinishText ${LANG_UKRAINIAN} "HelioDash встановлено. Програма працює без вікна, її панель відкривається у браузері.$\r$\n$\r$\nВідкрити, перезапустити чи зупинити її можна в меню «Пуск», тека HelioDash."
LangString FinishRun ${LANG_ENGLISH} "Start HelioDash and open the panel"
LangString FinishRun ${LANG_UKRAINIAN} "Запустити HelioDash і відкрити панель"
LangString SectionProgram ${LANG_ENGLISH} "HelioDash"
LangString SectionProgram ${LANG_UKRAINIAN} "HelioDash"
LangString SectionAutostart ${LANG_ENGLISH} "Start when I sign in"
LangString SectionAutostart ${LANG_UKRAINIAN} "Запускати після входу у Windows"
LangString SectionDesktop ${LANG_ENGLISH} "Desktop shortcut"
LangString SectionDesktop ${LANG_UKRAINIAN} "Ярлик на робочому столі"
LangString ShortcutRestart ${LANG_ENGLISH} "Restart HelioDash"
LangString ShortcutRestart ${LANG_UKRAINIAN} "Перезапустити HelioDash"
LangString ShortcutStop ${LANG_ENGLISH} "Stop HelioDash"
LangString ShortcutStop ${LANG_UKRAINIAN} "Зупинити HelioDash"
LangString ShortcutData ${LANG_ENGLISH} "HelioDash data folder"
LangString ShortcutData ${LANG_UKRAINIAN} "Тека даних HelioDash"
LangString NeedsWindows ${LANG_ENGLISH} "HelioDash needs 64-bit Windows 10 or later."
LangString NeedsWindows ${LANG_UKRAINIAN} "HelioDash потребує 64-розрядної Windows 10 або новішої."
LangString NotStopped ${LANG_ENGLISH} "HelioDash could not be stopped or its data could not be prepared. Nothing was changed in the program. Close HelioDash and try again."
LangString NotStopped ${LANG_UKRAINIAN} "Не вдалося зупинити HelioDash або підготувати його дані. Програму не змінено. Закрийте HelioDash і спробуйте знову."
LangString DeleteData ${LANG_ENGLISH} "Delete the settings and the whole history as well?$\r$\n$\r$\n$LOCALAPPDATA\HelioDash$\r$\n$\r$\nThey cannot be recovered. Choose No to keep them for a later installation."
LangString DeleteData ${LANG_UKRAINIAN} "Видалити також налаштування й усю історію?$\r$\n$\r$\n$LOCALAPPDATA\HelioDash$\r$\n$\r$\nВідновити їх буде неможливо. «Ні» залишить їх для наступного встановлення."

Var WasRunning

; Removes the shortcuts in every language: the one of Windows can change.
!macro RemoveMenu
  Delete "$SMPROGRAMS\HelioDash\*.lnk"
  RMDir "$SMPROGRAMS\HelioDash"
!macroend

Section "$(SectionProgram)" SecProgram
  SectionIn RO

  ; The new starter stops a running HelioDash and brings over the data of a
  ; version that kept them beside the program.
  InitPluginsDir
  SetOutPath "$PLUGINSDIR"
  File "${FILES}/heliodash-start.exe"
  ExecWait '"$PLUGINSDIR\heliodash-start.exe" install' $WasRunning
  ${If} $WasRunning != 0
  ${AndIf} $WasRunning != ${WAS_RUNNING}
    MessageBox MB_OK|MB_ICONSTOP "$(NotStopped)" /SD IDOK
    SetErrorLevel 1
    Abort "$(NotStopped)"
  ${EndIf}

  SetOutPath "$INSTDIR"
  File "${FILES}/heliodash.exe"
  File "${FILES}/heliodash-start.exe"
  File "heliodash.ico"
  File "../../LICENSE"
  File "../../NOTICE"
  File "../../TRADEMARK.md"
  SetOutPath "$INSTDIR\LICENSES"
  File "../../LICENSES/Apache-2.0.txt"
  File "../../LICENSES/THIRD_PARTY.txt"
  File "NSIS.txt"

  ; The working folder of the shortcuts.
  SetOutPath "$INSTDIR"
  !insertmacro RemoveMenu
  CreateDirectory "$SMPROGRAMS\HelioDash"
  CreateShortcut "$SMPROGRAMS\HelioDash\HelioDash.lnk" "${STARTER}" "" "$INSTDIR\heliodash.ico"
  CreateShortcut "$SMPROGRAMS\HelioDash\$(ShortcutRestart).lnk" "${STARTER}" "restart" "$INSTDIR\heliodash.ico"
  CreateShortcut "$SMPROGRAMS\HelioDash\$(ShortcutStop).lnk" "${STARTER}" "stop" "$INSTDIR\heliodash.ico"
  CreateShortcut "$SMPROGRAMS\HelioDash\$(ShortcutData).lnk" "$LOCALAPPDATA\HelioDash"

  ; The optional sections put these back.
  Delete "$SMSTARTUP\HelioDash.lnk"
  Delete "$DESKTOP\HelioDash.lnk"

  WriteUninstaller "$INSTDIR\uninstall.exe"
  WriteRegStr HKCU "${UNINSTALL_KEY}" DisplayName "HelioDash"
  WriteRegStr HKCU "${UNINSTALL_KEY}" DisplayVersion "${VERSION}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" DisplayIcon "$INSTDIR\heliodash.ico"
  WriteRegStr HKCU "${UNINSTALL_KEY}" Publisher "Oleh Horbachov (gorbyo)"
  WriteRegStr HKCU "${UNINSTALL_KEY}" URLInfoAbout "https://heliodash.org"
  WriteRegStr HKCU "${UNINSTALL_KEY}" InstallLocation "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL_KEY}" UninstallString '"$INSTDIR\uninstall.exe"'
  WriteRegStr HKCU "${UNINSTALL_KEY}" QuietUninstallString '"$INSTDIR\uninstall.exe" /S'
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" NoModify 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" NoRepair 1
  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" EstimatedSize $0
SectionEnd

Section "$(SectionAutostart)" SecAutostart
  CreateShortcut "$SMSTARTUP\HelioDash.lnk" "${STARTER}" "run" "$INSTDIR\heliodash.ico"
SectionEnd

Section "$(SectionDesktop)" SecDesktop
  CreateShortcut "$DESKTOP\HelioDash.lnk" "${STARTER}" "" "$INSTDIR\heliodash.ico"
SectionEnd

Function .onInit
  ${IfNot} ${RunningX64}
  ${OrIfNot} ${AtLeastWin10}
    MessageBox MB_OK|MB_ICONSTOP "$(NeedsWindows)" /SD IDOK
    Abort
  ${EndIf}
  ; An update offers what the installation has.
  ${If} ${FileExists} "$INSTDIR\uninstall.exe"
    ${IfNot} ${FileExists} "$SMSTARTUP\HelioDash.lnk"
      !insertmacro UnselectSection ${SecAutostart}
    ${EndIf}
    ${IfNot} ${FileExists} "$DESKTOP\HelioDash.lnk"
      !insertmacro UnselectSection ${SecDesktop}
    ${EndIf}
  ${EndIf}
FunctionEnd

; A silent update has no last page to start HelioDash from.
Function .onInstSuccess
  ${If} ${Silent}
  ${AndIf} $WasRunning = ${WAS_RUNNING}
    Exec '"${STARTER}" run'
  ${EndIf}
FunctionEnd

Section "Uninstall"
  ExecWait '"$INSTDIR\heliodash-start.exe" stop'
  Delete "$SMSTARTUP\HelioDash.lnk"
  Delete "$DESKTOP\HelioDash.lnk"
  !insertmacro RemoveMenu
  ; File by file: the folder may hold something of the user's.
  Delete "$INSTDIR\heliodash.exe"
  Delete "$INSTDIR\heliodash-start.exe"
  Delete "$INSTDIR\heliodash.ico"
  Delete "$INSTDIR\LICENSE"
  Delete "$INSTDIR\NOTICE"
  Delete "$INSTDIR\TRADEMARK.md"
  Delete "$INSTDIR\LICENSES\Apache-2.0.txt"
  Delete "$INSTDIR\LICENSES\THIRD_PARTY.txt"
  Delete "$INSTDIR\LICENSES\NSIS.txt"
  RMDir "$INSTDIR\LICENSES"
  Delete "$INSTDIR\uninstall.exe"
  RMDir "$INSTDIR"
  DeleteRegKey HKCU "${UNINSTALL_KEY}"

  MessageBox MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2 "$(DeleteData)" /SD IDNO IDNO keep
    RMDir /r "$LOCALAPPDATA\HelioDash"
  keep:
SectionEnd

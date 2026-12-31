; SPDX-License-Identifier: AGPL-3.0-only
; Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.
;
; The Windows installer; scripts/windows-installer.sh builds it. Installs a
; service, which needs an administrator:
;
;   program          %ProgramFiles%\HelioDash
;   settings, history  %ProgramData%\HelioDash, which only the uninstaller
;                    removes, and only when the user agrees
;
; NSIS (https://nsis.sourceforge.io) puts its own code, under the zlib/libpng
; license, into the installer. Do not change the compressor to lzma: that
; module is under the Common Public License.

Unicode true
SetCompressor /SOLID zlib
ManifestDPIAware true
RequestExecutionLevel admin

!include MUI2.nsh
!include x64.nsh
!include WinVer.nsh
!include FileFunc.nsh

!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\HelioDash"
!define STARTER "$INSTDIR\heliodash-start.exe"
; With the shell context "all" $APPDATA is %ProgramData%.
!define DATA "$APPDATA\HelioDash"

Name "HelioDash"
OutFile "${OUTPUT}"
InstallDir "$PROGRAMFILES64\HelioDash"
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
!define MUI_FINISHPAGE_RUN
!define MUI_FINISHPAGE_RUN_FUNCTION OpenPanel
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

LangString WelcomeText ${LANG_ENGLISH} "HelioDash ${VERSION} will be installed as a Windows service: it runs from the start of the computer, before anyone signs in. Windows Firewall will let other devices of a private network reach it; the panel itself opens on this computer only until you change that.$\r$\n$\r$\nAn update keeps the settings and the history. If HelioDash is running, it will be stopped for the update."
LangString WelcomeText ${LANG_UKRAINIAN} "HelioDash ${VERSION} буде встановлено як службу Windows: вона працює від увімкнення комп'ютера, ще до входу користувача. Брандмауер Windows пускатиме до неї пристрої з приватної мережі, але сама панель відкрита лише на цьому комп'ютері, доки ви це не зміните.$\r$\n$\r$\nПід час оновлення налаштування й історія зберігаються. Якщо HelioDash працює, на час оновлення його буде зупинено."
LangString FinishText ${LANG_ENGLISH} "HelioDash runs in the background. Use HelioDash in the Start menu to open, restart or stop it.$\r$\n$\r$\nWhile the computer sleeps, it does not read the devices."
LangString FinishText ${LANG_UKRAINIAN} "HelioDash працює у фоні. Відкрити, перезапустити чи зупинити його можна в меню «Пуск».$\r$\n$\r$\nПоки комп'ютер спить, пристрої не читаються."
LangString FinishRun ${LANG_ENGLISH} "Open the panel"
LangString FinishRun ${LANG_UKRAINIAN} "Відкрити панель"
LangString SectionProgram ${LANG_ENGLISH} "HelioDash"
LangString SectionProgram ${LANG_UKRAINIAN} "HelioDash"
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
LangString DeleteData ${LANG_ENGLISH} "Delete the settings and the whole history as well?$\r$\n$\r$\n${DATA}$\r$\n$\r$\nThey cannot be recovered. Choose No to keep them for a later installation."
LangString DeleteData ${LANG_UKRAINIAN} "Видалити також налаштування й усю історію?$\r$\n$\r$\n${DATA}$\r$\n$\r$\nВідновити їх буде неможливо. «Ні» залишить їх для наступного встановлення."

Var OldProgram ; the folder of a version before the service, for one user
Var Quiet

; Removes the shortcuts in every language: the one of Windows can change.
!macro RemoveMenu
  Delete "$SMPROGRAMS\HelioDash\*.lnk"
  RMDir "$SMPROGRAMS\HelioDash"
!macroend

Section "$(SectionProgram)" SecProgram
  SectionIn RO

  ; The new starter stops a running HelioDash and brings over the data of a
  ; version before the service. The old data stay as they are.
  InitPluginsDir
  SetOutPath "$PLUGINSDIR"
  File "${FILES}/heliodash-start.exe"
  ExecWait '"$PLUGINSDIR\heliodash-start.exe" install $Quiet' $0
  ${If} $0 != 0
    MessageBox MB_OK|MB_ICONSTOP "$(NotStopped)" /SD IDOK
    SetErrorLevel 1
    Abort "$(NotStopped)"
  ${EndIf}
  ; Its own uninstaller removes the old program with its shortcuts; run
  ; silently, it keeps the data. With _? it can be waited for, but not delete
  ; itself.
  ${If} ${FileExists} "$OldProgram\uninstall.exe"
    ExecWait '"$OldProgram\uninstall.exe" /S _?=$OldProgram'
    Delete "$OldProgram\uninstall.exe"
    RMDir "$OldProgram"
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
  CreateShortcut "$SMPROGRAMS\HelioDash\$(ShortcutData).lnk" "${DATA}"

  ; The optional section puts it back.
  Delete "$DESKTOP\HelioDash.lnk"

  WriteUninstaller "$INSTDIR\uninstall.exe"
  WriteRegStr HKLM "${UNINSTALL_KEY}" DisplayName "HelioDash"
  WriteRegStr HKLM "${UNINSTALL_KEY}" DisplayVersion "${VERSION}"
  WriteRegStr HKLM "${UNINSTALL_KEY}" DisplayIcon "$INSTDIR\heliodash.ico"
  WriteRegStr HKLM "${UNINSTALL_KEY}" Publisher "Oleh Horbachov (gorbyo)"
  WriteRegStr HKLM "${UNINSTALL_KEY}" URLInfoAbout "https://heliodash.org"
  WriteRegStr HKLM "${UNINSTALL_KEY}" InstallLocation "$INSTDIR"
  WriteRegStr HKLM "${UNINSTALL_KEY}" UninstallString '"$INSTDIR\uninstall.exe"'
  WriteRegStr HKLM "${UNINSTALL_KEY}" QuietUninstallString '"$INSTDIR\uninstall.exe" /S'
  WriteRegDWORD HKLM "${UNINSTALL_KEY}" NoModify 1
  WriteRegDWORD HKLM "${UNINSTALL_KEY}" NoRepair 1
  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  WriteRegDWORD HKLM "${UNINSTALL_KEY}" EstimatedSize $0

  ; It tells itself what went wrong. The installation stays: the Start menu
  ; starts HelioDash once the reason is gone.
  ExecWait '"${STARTER}" register $Quiet'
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
  StrCpy $OldProgram "$LOCALAPPDATA\Programs\HelioDash"
  StrCpy $1 "$DESKTOP\HelioDash.lnk"
  SetShellVarContext all
  SetRegView 64
  ${If} ${Silent}
    StrCpy $Quiet "quiet"
  ${EndIf}
  ; An update offers what the installation has.
  ${If} ${FileExists} "$INSTDIR\uninstall.exe"
  ${OrIf} ${FileExists} "$OldProgram\uninstall.exe"
    ${IfNot} ${FileExists} "$DESKTOP\HelioDash.lnk"
    ${AndIfNot} ${FileExists} "$1"
      !insertmacro UnselectSection ${SecDesktop}
    ${EndIf}
  ${EndIf}
FunctionEnd

; The Explorer runs it as the user: a browser should not have the rights of the
; installer.
Function OpenPanel
  Exec '"$WINDIR\explorer.exe" "${STARTER}"'
FunctionEnd

Function un.onInit
  SetShellVarContext all
  SetRegView 64
  ${If} ${Silent}
    StrCpy $Quiet "quiet"
  ${EndIf}
FunctionEnd

Section "Uninstall"
  ExecWait '"$INSTDIR\heliodash-start.exe" remove $Quiet' $0
  ${If} $0 != 0
    SetErrorLevel 1
    Abort
  ${EndIf}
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
  DeleteRegKey HKLM "${UNINSTALL_KEY}"

  MessageBox MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2 "$(DeleteData)" /SD IDNO IDNO keep
    RMDir /r "${DATA}"
  keep:
SectionEnd

; MyGo installer hooks for Wenshu.
;
; MyGo itself registers the .pdf association for the current user from
; mygo.config.ts (ProgID cn.paperreader.app.wenshu.pdf) and removes it on
; uninstall. Older Electron-based builds used different ProgIDs and
; capabilities keys; these hooks clean them up so Explorer does not list
; duplicates or stale entries after switching to the single Go executable.

!define LEGACY_APP_NAME "纸间"
!define LEGACY_PROG_ID "PaperReader.pdf"
!define LEGACY_EXE_NAME "PaperReader.exe"
!define LEGACY_CAPABILITIES "PaperReader"
; electron-builder derived this uninstall key from the old appId cn.paperreader.app.
!define LEGACY_ELECTRON_UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\cf18e55e-e712-5ed1-bbcd-85167e8d8db1"

!macro WenshuRemoveLegacyAssociations
  ; Electron-era Wenshu file association and Settings > Default apps entries.
  DeleteRegKey HKCU "Software\Classes\Wenshu.pdf"
  DeleteRegKey HKCU "Software\Classes\Applications\Wenshu.exe"
  DeleteRegKey HKCU "Software\Wenshu"
  DeleteRegValue HKCU "Software\RegisteredApplications" "文疏"
  DeleteRegValue HKCU "Software\RegisteredApplications" "Wenshu"

  ; Pre-0.10.2 PaperReader registration.
  DeleteRegValue HKCU "Software\Classes\.pdf\OpenWithProgids" "${LEGACY_PROG_ID}"
  DeleteRegKey HKCU "Software\Classes\Applications\${LEGACY_EXE_NAME}"
  DeleteRegKey HKCU "Software\Classes\${LEGACY_PROG_ID}"
  DeleteRegKey HKCU "Software\${LEGACY_CAPABILITIES}"
  DeleteRegValue HKCU "Software\RegisteredApplications" "${LEGACY_CAPABILITIES}"
  DeleteRegValue HKCU "Software\RegisteredApplications" "${LEGACY_APP_NAME}"
!macroend

!macro WenshuRemoveLegacyShortcuts
  Delete "$DESKTOP\${LEGACY_APP_NAME}.lnk"
  Delete "$SMPROGRAMS\${LEGACY_APP_NAME}.lnk"
  Delete "$STARTMENU\${LEGACY_APP_NAME}.lnk"
  Delete "$SMPROGRAMS\..\${LEGACY_APP_NAME}.lnk"
  Delete "$DESKTOP\${LEGACY_CAPABILITIES}.lnk"
  Delete "$SMPROGRAMS\${LEGACY_CAPABILITIES}.lnk"
  Delete "$STARTMENU\${LEGACY_CAPABILITIES}.lnk"
  Delete "$SMPROGRAMS\..\${LEGACY_CAPABILITIES}.lnk"
!macroend

; An Electron installation used the same default folder and left its runtime
; next to Wenshu.exe, plus its own uninstall entry. The new files are already
; copied when customInstall runs; remove only the old runtime leftovers.
!macro WenshuRemoveLegacyElectronInstall
  DeleteRegKey HKCU "${LEGACY_ELECTRON_UNINSTALL_KEY}"
  Delete "$INSTDIR\Uninstall Wenshu.exe"
  Delete "$INSTDIR\uninstallerIcon.ico"
  Delete "$INSTDIR\*.dll"
  Delete "$INSTDIR\*.pak"
  Delete "$INSTDIR\*.bin"
  Delete "$INSTDIR\*.dat"
  Delete "$INSTDIR\*.txt"
  Delete "$INSTDIR\*.html"
  Delete "$INSTDIR\vk_swiftshader_icd.json"
  RMDir /r "$INSTDIR\locales"
  RMDir /r "$INSTDIR\resources"
!macroend

!macro customInstall
  !insertmacro WenshuRemoveLegacyAssociations
  !insertmacro WenshuRemoveLegacyShortcuts
  !insertmacro WenshuRemoveLegacyElectronInstall
  System::Call 'shell32::SHChangeNotify(i 0x08000000, i 0, p 0, p 0)'
!macroend

!macro customUnInstall
  !insertmacro WenshuRemoveLegacyAssociations
  !insertmacro WenshuRemoveLegacyShortcuts
  !insertmacro WenshuRemoveLegacyElectronInstall
!macroend

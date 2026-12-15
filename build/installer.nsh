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

!macro customInstall
  !insertmacro WenshuRemoveLegacyAssociations
  !insertmacro WenshuRemoveLegacyShortcuts
  System::Call 'shell32::SHChangeNotify(i 0x08000000, i 0, p 0, p 0)'
!macroend

!macro customUnInstall
  !insertmacro WenshuRemoveLegacyAssociations
  !insertmacro WenshuRemoveLegacyShortcuts
!macroend
